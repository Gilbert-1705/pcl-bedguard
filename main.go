// Command spoolglow lights the spool of the MMU slot a printer is using,
// for Prusa Connect Local.
//
// It follows every printer's tool tree through the host's event stream. For
// each printer assigned on its settings page it paints an LED strip in front
// of the spools through a WLED controller: the active slot in its colour, the
// other slots white, and the active slot pulsing while the MMU changes
// filament.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/extension"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"

	"github.com/gilbert-1705/pcl-spoolglow/internal/config"
	"github.com/gilbert-1705/pcl-spoolglow/internal/store"
	"github.com/gilbert-1705/pcl-spoolglow/internal/wled"
)

const (
	name    = "spoolglow"
	release = extension.Version("0.2.3")
)

//go:embed openapi.json
var openAPI []byte

var errNoData = errors.New("the module was installed without its data directory; install it with -approve")

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	line, err := wire.Handshake{
		Protocol: wire.ProtocolMajor,
		MinMinor: wire.MinMinor,
		MaxMinor: wire.MaxMinor,
		Address:  wire.StdioAddress,
	}.Line()
	if err != nil {
		return fmt.Errorf("render the handshake: %w", err)
	}

	if _, err = os.Stdout.WriteString(line); err != nil {
		return fmt.Errorf("write the handshake: %w", err)
	}

	// Logs go to stderr, where the host collects them.
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	methods := wirerpc.Methods{}

	conn, err := wirerpc.NewConn(stdio{}, wirerpc.Options{Role: wirerpc.RoleChild, Methods: methods})
	if err != nil {
		return fmt.Errorf("build the session: %w", err)
	}

	methods[wirerpc.MethodInfo] = func(context.Context, wirerpc.Call) (any, error) {
		return routesapi.Describe(wirerpc.Info{
			Name:     name,
			Version:  release,
			Contract: wirerpc.Contract,
			Serves:   []wirerpc.Method{wirerpc.MethodConfigure},
		}, openAPI)
	}
	methods[wirerpc.MethodShutdown] = func(context.Context, wirerpc.Call) (any, error) {
		stop()

		return nil, nil
	}

	var (
		started sync.Once
		workers sync.WaitGroup
		// svc answers the routes once configure has run; before that every
		// route says the module is starting.
		svc = &lateService{}
	)

	methods[wirerpc.MethodConfigure] = wirerpc.ConfigureGranted(
		func(_ context.Context, held config.Settings, grants wirerpc.Grants) error {
			checked, err := held.Check()
			if err != nil {
				return err
			}

			// A controller with an unusable address is left out; the others
			// work. The log names the option, not the address.
			for _, r := range checked.Refused() {
				log.Warn("controller address not usable, its strips stay dark",
					"option", fmt.Sprintf("controller_%d", r.Controller), "problem", string(r.Problem))
			}

			if grants.Data == "" {
				return errNoData
			}

			printers, err := store.Open(grants.Data)
			if err != nil {
				return err
			}

			// The work starts on the first configure and lives as long as the
			// process: a changed setting restarts the module.
			started.Do(func() {
				p := newPainter(checked, wled.NewClient(), log)
				devices := deviceapi.NewClient(conn)
				f := newFollower(devices,
					func(ctx context.Context, params busapi.SubscribeParams, onWindow func(busapi.Window) error) error {
						return busapi.Subscribe(ctx, conn, params, onWindow)
					},
					func(ctx context.Context, d deviceapi.Device, s spools) { p.show(ctx, d.ID, s) },
					log)

				svc.set(&service{
					cfg: checked, store: printers, painter: p, follower: f,
					access: accessapi.NewClient(conn), devices: devices,
				})

				workers.Add(2)

				// Painting the strips may wait on controllers; configure
				// answers first.
				go func() { defer workers.Done(); p.assign(ctx, printers.Printers()); p.run(ctx) }()
				go func() { defer workers.Done(); f.run(ctx) }()

				log.InfoContext(ctx, "spool lights configured", "printers", len(printers.Printers()))
			})

			return nil
		})
	methods[routesapi.MethodServe] = routesapi.Serve(svc)

	fmt.Fprintf(os.Stderr, "%s %s is serving on stdio as pid %d\n", name, release, os.Getpid())

	if err = conn.Serve(ctx); err != nil && ctx.Err() == nil {
		return fmt.Errorf("serve: %w", err)
	}

	stop()
	workers.Wait()

	return nil
}

// stdio is the channel the host handed this process.
type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return os.Stdin.Close() }
