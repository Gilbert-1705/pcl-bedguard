package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
)

// verbPause pauses the running print.
var verbPause = string(connectorapi.Capability("core.command.pause_print"))

// staleStart is how old a print start may be and still be checked. The stream
// is not resumed after a restart, and a start the module hears late is not
// paused: the print may have been running for a while.
const staleStart = 2 * time.Minute

// devices is the part of the host's device API the module uses.
type devices interface {
	List(ctx context.Context, params deviceapi.ListParams) (deviceapi.Page, error)
	Get(ctx context.Context, params deviceapi.GetParams) (deviceapi.Device, error)
	Command(ctx context.Context, params deviceapi.CommandParams) (deviceapi.Result, error)
	Files(ctx context.Context, params deviceapi.FilesParams) (deviceapi.Listing, error)
}

// subscribeFunc opens the host's event stream, as busapi.Subscribe does.
type subscribeFunc func(ctx context.Context, params busapi.SubscribeParams, onWindow func(busapi.Window) error) error

// Check is one check of the bed, as the tab shows it.
type Check struct {
	At time.Time `json:"at"`
	// Trigger is "print" for a print start and "test" for a check by hand.
	Trigger string `json:"trigger"`
	// File is the print that started, when the start named it.
	File string `json:"file,omitempty"`
	// Result is the comparison of the best frame, nil when none was made.
	Result *Result `json:"result,omitempty"`
	// Outcome is pass, fail, skipped, error, or waiting while a print start
	// waits for the bed to reach the height of the reference.
	Outcome string `json:"outcome"`
	// Z is the bed height when the frames were taken, RefZ the height of the
	// reference that matched best; nil when the printer reports none.
	Z    *float64 `json:"z,omitempty"`
	RefZ *float64 `json:"ref_z,omitempty"`
	// Sheet is the name of the sheet that matched, SheetSure false when
	// another sheet matches nearly as well. Empty when nothing matched.
	Sheet     string `json:"sheet,omitempty"`
	SheetSure bool   `json:"sheet_sure,omitempty"`
	// Type is what the print of the sheet says (label.go), also when nothing
	// matched. It never makes a check pass.
	Type string `json:"type,omitempty"`
	// Purge is where the purge line of an earlier print lies on the sheet
	// (purge.go), nil when none was seen. It fails a check on its own.
	Purge *purgeMark `json:"purge,omitempty"`
	// Scraps is where something small lies on the sheet that no reference
	// shows (scrap.go), empty when nothing was seen. It fails a check on its
	// own and is looked for only when the comparison passes.
	Scraps []scrapMark `json:"scraps,omitempty"`
	// Material is what the material check of a print start found (material.go),
	// nil when none was made. The verdict risk fails a check on its own.
	Material *materialCheck `json:"material,omitempty"`
	// Reference is the id of the reference that matched best.
	Reference string `json:"reference,omitempty"`
	// Done is what the module did: nothing, warned or paused.
	Done string `json:"done"`
	// Message explains a skip, an error or a refused pause.
	Message string `json:"message,omitempty"`
}

// Outcomes and what was done.
const (
	outcomePass    = "pass"
	outcomeFail    = "fail"
	outcomeSkipped = "skipped"
	outcomeError   = "error"
	outcomeWaiting = "waiting"

	doneNothing = "nothing"
	doneWarned  = "warned"
	donePaused  = "paused"
)

// guard checks the bed when a print starts.
type guard struct {
	settings Settings
	camera   grabber // nil when no camera is set
	store    pictures
	devices  devices
	log      *slog.Logger

	mu sync.Mutex
	// device is the printer the camera looks at, empty until it is known.
	device string
	last   *Check
	looked *Look
	// checking makes one check at a time.
	checking sync.Mutex
	// refs guards the stored references. It is taken after checking.
	refs sync.Mutex
	// stopWait ends the work for the previous print start: its wait, its check
	// and its attempts to pause.
	stopWait context.CancelFunc

	// now, sleep and spawn are the clock, a pause and a goroutine; tests
	// replace them to run without waiting.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
	spawn func(func())
}

// defaults fills in the clock, pause and goroutine of a running module.
func (g *guard) defaults() {
	if g.now == nil {
		g.now = time.Now
	}

	if g.sleep == nil {
		g.sleep = func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		}
	}

	if g.spawn == nil {
		g.spawn = func(f func()) { go f() }
	}
}

// bind finds the printer the camera looks at from the setting printer.
func (g *guard) bind(ctx context.Context) error {
	page, err := g.devices.List(ctx, deviceapi.ListParams{Limit: 200})
	if err != nil {
		return fmt.Errorf("the printers could not be read: %w", err)
	}

	device, err := choosePrinter(strings.TrimSpace(g.settings.Printer), page.Items)
	if err != nil {
		return err
	}

	g.mu.Lock()
	g.device = device
	g.mu.Unlock()

	return nil
}

// choosePrinter answers the ID of the printer the setting printer names. An
// exact ID comes before every name: a name is free to choose, so a printer
// called like the ID of another one must not hide it. Of two printers with the
// same name it takes none.
func choosePrinter(want string, devices []deviceapi.Device) (string, error) {
	var found []string

	for _, d := range devices {
		if want != "" && d.ID == want {
			if d.Retired {
				return "", fmt.Errorf("the printer with the ID %q is retired", want)
			}

			return d.ID, nil
		}

		if !d.Retired && (want == "" || strings.EqualFold(strings.TrimSpace(d.Name), want)) {
			found = append(found, d.ID)
		}
	}

	switch {
	case len(found) == 1:
		return found[0], nil
	case want == "" && len(found) == 0:
		return "", errors.New("there is no printer yet")
	case want == "":
		return "", fmt.Errorf("there are %d printers; set the printer the camera looks at in the setting printer", len(found))
	case len(found) == 0:
		return "", fmt.Errorf("no printer has the name or ID %q", want)
	default:
		return "", fmt.Errorf("%d printers are called %q; set the ID of the printer in the setting printer", len(found), want)
	}
}

// boundDevice is the printer the camera looks at, or "".
func (g *guard) boundDevice() string {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.device
}

// lastCheck is the last check, or nil.
func (g *guard) lastCheck() *Check {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.last == nil {
		return nil
	}

	c := *g.last

	return &c
}

// run follows the starts of prints until ctx ends.
func (g *guard) run(ctx context.Context, subscribe subscribeFunc) {
	for ctx.Err() == nil {
		if g.boundDevice() == "" {
			if err := g.bind(ctx); err != nil {
				g.log.WarnContext(ctx, "printer not bound", "problem", err.Error())
			}
		}

		params := busapi.SubscribeParams{Types: []string{event.TypeDeviceJobStarted}}

		err := subscribe(ctx, params, func(window busapi.Window) error {
			for _, raw := range window.Events {
				g.onEvent(ctx, raw, time.Now())
			}

			return nil
		})
		if err != nil && ctx.Err() == nil {
			g.log.WarnContext(ctx, "print starts could not be followed", "problem", err.Error())
		}

		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

// onEvent checks the bed for one print start of the bound printer.
func (g *guard) onEvent(ctx context.Context, raw json.RawMessage, now time.Time) {
	var envelope event.Envelope
	if json.Unmarshal(raw, &envelope) != nil || envelope.Type != event.TypeDeviceJobStarted {
		return
	}

	device := deviceOf(envelope.Subject)
	if device == "" {
		return
	}

	if bound := g.boundDevice(); bound == "" {
		// A printer added after the start of the module.
		if g.bind(ctx) != nil || g.boundDevice() != device {
			return
		}
	} else if bound != device {
		return
	}

	var job event.JobStarted
	_ = json.Unmarshal(envelope.Data, &job)

	file := job.DisplayName
	if file == "" {
		file = job.Path
	}

	if !envelope.Time.IsZero() && now.Sub(envelope.Time) > staleStart {
		g.record(&Check{At: now, Trigger: "print", File: file, Outcome: outcomeSkipped, Done: doneNothing,
			Message: "the start of the print arrived too late to be checked"})

		return
	}

	g.startCheck(ctx, device, file, job.Path)
}

// startCheck checks the bed for a print start. With a reference height it
// first waits, without blocking the event stream, until the bed stands at
// that height; a new start ends the wait of the previous one.
func (g *guard) startCheck(ctx context.Context, device, file, path string) {
	g.defaults()

	g.mu.Lock()
	if g.stopWait != nil {
		g.stopWait()
	}

	waitCtx, cancel := context.WithCancel(ctx)
	g.stopWait = cancel
	g.mu.Unlock()

	want := heights(g.references(device))
	if len(want) == 0 || g.camera == nil || g.settings.Action == actionOff {
		g.spawn(func() {
			defer cancel()

			g.checkPrint(waitCtx, device, "print", file, path)
		})

		return
	}

	at := make([]string, len(want))
	for i, z := range want {
		at[i] = fmt.Sprintf("%.1f", z)
	}

	var ref *float64
	if len(want) == 1 {
		ref = &want[0]
	}

	g.record(&Check{At: g.now(), Trigger: "print", File: file, Outcome: outcomeWaiting, Done: doneNothing, RefZ: ref,
		Message: "waiting for the bed to stand at " + strings.Join(at, " or ") + " mm, the height of a reference"})

	g.spawn(func() {
		defer cancel()

		ok, reason := g.waitForHeight(waitCtx, device, want)
		if waitCtx.Err() != nil && ctx.Err() == nil {
			// A newer start took over.
			return
		}

		if !ok {
			g.record(&Check{At: g.now(), Trigger: "print", File: file, Outcome: outcomeSkipped, Done: doneNothing,
				RefZ: ref, Message: reason})

			return
		}

		g.checkPrint(waitCtx, device, "print", file, path)
	})
}

// check grabs frames, compares them with the reference and acts on a print
// start. A check by hand ("test") never pauses.
func (g *guard) check(ctx context.Context, device, trigger, file string) Check {
	return g.checkPrint(ctx, device, trigger, file, "")
}

// checkPrint is check for a print whose file lies at path on the printer.
func (g *guard) checkPrint(ctx context.Context, device, trigger, file, path string) Check {
	c := g.examine(ctx, device, trigger, file, path)
	if c.Done == doneWarned && g.settings.Action == actionPause {
		g.pause(ctx, device, &c)
	}

	return c
}

// examine is the check itself. It says what is wrong and pauses nothing.
func (g *guard) examine(ctx context.Context, device, trigger, file, path string) Check {
	g.checking.Lock()
	defer g.checking.Unlock()

	g.defaults()

	c := Check{At: g.now(), Trigger: trigger, File: file, Done: doneNothing}

	if z, _, err := bedHeight(ctx, g.devices, device); err == nil {
		c.Z = &z
	}

	defer func() {
		// A newer start took over: its own check is the last one.
		if ctx.Err() == nil {
			g.record(&c)
		}
	}()

	switch {
	case g.settings.Action == actionOff && trigger == "print":
		c.Outcome, c.Message = outcomeSkipped, "the check is switched off (action off)"

		return c
	case g.camera == nil:
		c.Outcome, c.Message = outcomeSkipped, "no camera is set (camera_url)"

		return c
	}

	refs := g.references(device)
	if len(refs) == 0 {
		c.Outcome, c.Message = outcomeSkipped, "there is no reference picture yet; take one on the tab"

		return c
	}

	refs, sameHeight := comparableAt(refs, c.Z)

	frames, err := g.camera.grab(ctx, g.settings.Frames)
	if err != nil {
		// A camera that does not answer never pauses a print.
		c.Outcome, c.Message = outcomeError, "the camera could not be read: "+err.Error()
		g.log.WarnContext(ctx, "camera not read", "problem", err.Error())

		return c
	}

	found, err := g.bestMatch(device, refs, frames, c.Z, g.settings.compareOptions())
	if err != nil {
		c.Outcome, c.Message = outcomeError, "no frame could be compared: "+err.Error()

		return c
	}

	best := found[0].result
	c.Result, c.RefZ, c.Reference = &best, found[0].ref.Z, found[0].ref.ID
	c.Sheet, c.SheetSure = sheetOf(found)
	c.Type = readLabel(found[0].frame, c.Z)

	if sameHeight {
		pictures := g.referencePictures(device, refs)
		c.Purge = findPurgeLine(found[0].frame, pictures, c.Z)

		if best.Pass && best.OnSheet {
			c.Scraps = findScraps(found[0].frame, pictures, c.Z, c.Purge)
		}
	}

	if trigger == "print" && g.settings.MaterialCheck {
		// The print on the sheet now counts, then that of the reference it matches.
		sheet := c.Type
		if sheet == "" && best.Pass {
			sheet = found[0].ref.Type
		}

		c.Material = g.checkMaterial(ctx, device, path, file, sheet)
	}

	risk := c.Material != nil && c.Material.Verdict == materialRisk

	if err := g.store.write(device, pictureLast, found[0].frame); err != nil {
		g.log.WarnContext(ctx, "last picture not stored", "problem", err.Error())
	}

	if !sameHeight {
		c.Message = fmt.Sprintf("the bed stands at %.1f mm, no reference was taken at that height; the result says little", *c.Z)
	}

	if best.Pass && c.Purge == nil && c.Scraps == nil && !risk {
		c.Outcome = outcomePass

		return c
	}

	c.Outcome = outcomeFail

	var why []string
	if c.Message != "" {
		why = append(why, c.Message)
	}

	if risk {
		why = append(why, strings.Join(c.Material.Materials, ", ")+" can damage the "+c.Material.Sheet+" sheet without a layer of glue")
	}

	if c.Purge != nil {
		why = append(why, "the purge line of an earlier print lies on the sheet")
	}

	if c.Scraps != nil {
		why = append(why, "something small lies on the sheet that no reference shows")
	}

	if !best.Pass {
		why = append(why, fmt.Sprintf("%.1f %% of the bed differ from the closest reference (tolerance %d %%)", best.Changed, g.settings.Tolerance))
	}

	c.Message = strings.Join(why, "; ")

	if trigger != "print" {
		return c
	}

	c.Done = doneWarned
	g.log.WarnContext(ctx, "bed check failed", "device", device, "changed_percent", best.Changed, "purge_line", c.Purge != nil, "scraps", c.Scraps != nil, "material_risk", risk)

	return c
}

const (
	// pauseWait is how long a pause is tried. The bed waits for minutes while
	// it heats up, and a question on the display can take longer.
	pauseWait = 15 * time.Minute
	// pausePoll is the time between two attempts.
	pausePoll = 2 * time.Second
)

// pause pauses the print of a failed check and keeps trying. A printer takes
// a pause only while it says PRINTING. A start is reported before that, and a
// check can be done seconds later when the bed already stands at the height of
// the reference; a question on the display is another state again. It ends when
// the print is paused or over, when the permission is missing, after
// pauseWait, or when a newer start takes over.
func (g *guard) pause(ctx context.Context, device string, c *Check) {
	found := c.Message
	start := g.now()
	running := false

	for {
		problem, final := g.pauseOnce(ctx, device)
		if ctx.Err() != nil {
			return
		}

		if problem == "" {
			c.Done, c.Message = donePaused, found
			g.amend(c)

			return
		}

		if !final && g.now().Sub(start) >= pauseWait {
			final = true
		}

		if final {
			c.Message = found + "; the print could not be paused: " + problem
			g.amend(c)
			g.log.WarnContext(ctx, "print not paused", "device", device, "problem", problem)

			return
		}

		c.Message = found + "; not paused yet, trying again: " + problem
		g.amend(c)

		for {
			if g.sleep(ctx, pausePoll) != nil {
				return
			}

			state := stateOf(ctx, g.devices, device)

			switch {
			case state == statePaused:
				c.Message = found + "; the print is paused already"
				g.amend(c)

				return
			case stoppedStates[state] && (running || g.now().Sub(start) >= startGrace):
				c.Message = found + "; the print ended before it could be paused"
				g.amend(c)

				return
			case state != "" && !stoppedStates[state]:
				running = true
			}

			// An unknown state is no reason to give up on the pause.
			if state == "" || state == statePrinting || g.now().Sub(start) >= pauseWait {
				break
			}
		}
	}
}

// States of a printer that matter for a pause.
const (
	statePrinting = "PRINTING"
	statePaused   = "PAUSED"
)

// pauseOnce sends one pause. problem is empty when the printer took it, final
// is true when another attempt cannot help.
func (g *guard) pauseOnce(ctx context.Context, device string) (problem string, final bool) {
	result, err := g.devices.Command(ctx, deviceapi.CommandParams{ID: device, Verb: verbPause})

	switch {
	case err != nil:
		return pauseProblem(err)
	case !result.OK && result.MachineReason == "":
		return "the printer refused", false
	case !result.OK:
		return "the printer refused: " + result.MachineReason, false
	default:
		return "", false
	}
}

// stateOf is the state the printer reports, "" when it cannot be read.
func stateOf(ctx context.Context, devices devices, device string) string {
	_, state, _ := bedHeight(ctx, devices, device)

	return state
}

// pauseProblem says why a pause failed in plain words, and whether another
// attempt cannot help.
func pauseProblem(err error) (problem string, final bool) {
	text := strings.ToLower(err.Error())
	if errors.Is(err, deviceapi.ErrDenied) || strings.Contains(text, "forbidden") || strings.Contains(text, "denied") {
		return "the extension may not operate this printer; allow it on the tab", true
	}

	return err.Error(), false
}

// record keeps a copy of c as the last check.
func (g *guard) record(c *Check) {
	kept := *c

	g.mu.Lock()
	defer g.mu.Unlock()

	g.last = &kept
}

// amend replaces the last check by what became of it, unless another one was
// made since.
func (g *guard) amend(c *Check) {
	kept := *c

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.last != nil && g.last.At.Equal(c.At) && g.last.Trigger == c.Trigger {
		g.last = &kept
	}
}

// deviceOf reads the device id out of an event subject "device:<id>".
func deviceOf(subject string) string {
	kind, id, found := strings.Cut(subject, ":")
	if !found || kind != string(event.KindDevice) {
		return ""
	}

	return id
}
