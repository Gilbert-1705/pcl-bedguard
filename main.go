// Command bedguard checks a printer's bed with the camera when a print
// starts, for Prusa Connect Local.
//
// It follows the starts of prints through the host's event stream. When the
// printer the camera looks at starts a print, it takes a few frames, compares
// the bed with a reference picture of the empty, sheet-covered bed and, when
// too much of it differs, warns on the printer's tab or pauses the print.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/extension"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

const (
	name    = "bedguard"
	release = extension.Version("0.1.10")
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
		svc     = &lateService{}
	)

	methods[wirerpc.MethodConfigure] = wirerpc.ConfigureGranted(
		func(_ context.Context, settings Settings, grants wirerpc.Grants) error {
			if err := settings.check(); err != nil {
				return err
			}

			if grants.Data == "" {
				return errNoData
			}

			// The work starts on the first configure and lives as long as the
			// process: a changed setting restarts the module.
			started.Do(func() {
				g := &guard{
					settings: settings,
					store:    pictures{dir: grants.Data},
					devices:  deviceapi.NewClient(conn),
					log:      log,
				}

				if settings.configured() {
					camera, err := cameraFor(settings)
					if err != nil {
						log.Warn("camera not usable", "problem", err.Error())
					} else {
						g.camera = camera
					}
				}

				svc.set(&service{
					guard:         g,
					access:        accessapi.NewClient(conn),
					ffmpegProblem: ffmpegProblemFor(settings),
				})

				workers.Add(1)

				go func() {
					defer workers.Done()

					g.run(ctx, func(ctx context.Context, params busapi.SubscribeParams, onWindow func(busapi.Window) error) error {
						return busapi.Subscribe(ctx, conn, params, onWindow)
					})
				}()

				log.InfoContext(ctx, "bed guard configured", "action", settings.Action, "camera", settings.configured())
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

// ffmpegProblemFor answers why ffmpeg cannot run, for an RTSP camera. A
// snapshot camera needs no ffmpeg. It is asked each time the tab reads the
// status, so installing ffmpeg later takes effect without a restart.
func ffmpegProblemFor(settings Settings) func(ctx context.Context) string {
	address, err := url.Parse(settings.CameraURL)
	if err != nil || !strings.HasPrefix(strings.ToLower(address.Scheme), "rtsp") {
		return nil
	}

	return func(ctx context.Context) string {
		if _, err := checkFFmpeg(ctx, settings.FFmpeg); err != nil {
			return err.Error()
		}

		return ""
	}
}

// stdio is the channel the host handed this process.
type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return os.Stdin.Close() }
