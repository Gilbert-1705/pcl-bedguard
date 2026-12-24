package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
)

// fakeCamera answers the frames it holds, or err.
type fakeCamera struct {
	frames [][]byte
	err    error
	asked  int
}

func (c *fakeCamera) grab(_ context.Context, n int) ([][]byte, error) {
	c.asked++
	if c.err != nil {
		return nil, c.err
	}

	return c.frames[:min(n, len(c.frames))], nil
}

// fakeDevices holds printers and records commands.
type fakeDevices struct {
	items    []deviceapi.Device
	commands []deviceapi.CommandParams
	refuse   error
	// answer, when set, answers a command instead of refuse.
	answer func() (deviceapi.Result, error)
	// files answers Files, live and held; asked are the paths asked for.
	files func(deviceapi.FilesParams) (deviceapi.Listing, error)
	asked []deviceapi.FilesParams
}

func (d *fakeDevices) Files(_ context.Context, p deviceapi.FilesParams) (deviceapi.Listing, error) {
	d.asked = append(d.asked, p)
	if d.files == nil {
		return deviceapi.Listing{}, errors.New("no file")
	}

	return d.files(p)
}

func (d *fakeDevices) List(context.Context, deviceapi.ListParams) (deviceapi.Page, error) {
	return deviceapi.Page{Items: d.items}, nil
}

func (d *fakeDevices) Get(_ context.Context, p deviceapi.GetParams) (deviceapi.Device, error) {
	for _, item := range d.items {
		if item.ID == p.ID {
			return item, nil
		}
	}

	return deviceapi.Device{}, errors.New("no such device")
}

func (d *fakeDevices) Command(_ context.Context, p deviceapi.CommandParams) (deviceapi.Result, error) {
	d.commands = append(d.commands, p)
	if d.answer != nil {
		return d.answer()
	}

	if d.refuse != nil {
		return deviceapi.Result{}, d.refuse
	}

	return deviceapi.Result{OK: true}, nil
}

const testDevice = "printer-1"

func newTestGuard(t *testing.T, action string, camera grabber) (*guard, *fakeDevices) {
	t.Helper()

	s := Settings{Action: action, Region: "20,30,60,60", Tolerance: 2, Sensitivity: 50, Frames: 3}
	if err := s.check(); err != nil {
		t.Fatal(err)
	}

	d := &fakeDevices{items: []deviceapi.Device{{ID: testDevice, Name: "Core One"}}}
	g := &guard{
		settings: s,
		camera:   camera,
		store:    pictures{dir: t.TempDir()},
		devices:  d,
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		spawn:    func(f func()) { f() },
	}

	if err := g.bind(context.Background()); err != nil {
		t.Fatal(err)
	}

	return g, d
}

func startEvent(t *testing.T, device string, at time.Time) json.RawMessage {
	t.Helper()

	data, _ := json.Marshal(event.JobStarted{JobID: "0190a000-0000-7000-8000-000000000001", DisplayName: "benchy.bgcode"})
	raw, err := json.Marshal(event.Envelope{
		Type: event.TypeDeviceJobStarted, Subject: "device:" + device, Time: at, Data: data,
	})
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

func TestAFailedCheckPausesThePrint(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)

	if err := g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t)); err != nil {
		t.Fatal(err)
	}

	g.onEvent(context.Background(), startEvent(t, testDevice, time.Now()), time.Now())

	last := g.lastCheck()
	if last == nil || last.Outcome != outcomeFail || last.Done != donePaused {
		t.Fatalf("check = %+v, want a failed check that paused", last)
	}

	if len(d.commands) != 1 || d.commands[0].Verb != verbPause || d.commands[0].ID != testDevice || d.commands[0].Principal != "" {
		t.Fatalf("commands = %+v, want one pause of the printer as the module", d.commands)
	}

	if !g.store.has(testDevice, pictureLast) {
		t.Fatal("the checked frame was not stored")
	}
}

func TestWarnDoesNotPause(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionWarn, camera)
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	g.onEvent(context.Background(), startEvent(t, testDevice, time.Now()), time.Now())

	if last := g.lastCheck(); last == nil || last.Outcome != outcomeFail || last.Done != doneWarned {
		t.Fatalf("check = %+v, want a failed check that warned", last)
	}

	if len(d.commands) != 0 {
		t.Fatalf("warn sent commands: %+v", d.commands)
	}
}

func TestAPassingCheckDoesNothing(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: true, noiseSeed: 9}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	g.onEvent(context.Background(), startEvent(t, testDevice, time.Now()), time.Now())

	if last := g.lastCheck(); last == nil || last.Outcome != outcomePass || last.Done != doneNothing {
		t.Fatalf("check = %+v, want a pass", last)
	}

	if len(d.commands) != 0 {
		t.Fatalf("a pass sent commands: %+v", d.commands)
	}
}

func TestTheBestFrameCounts(t *testing.T) {
	// The head hangs over the bed in the first frame and is gone in the second.
	camera := &fakeCamera{frames: [][]byte{scene{sheet: true, head: true}.jpeg(t), scene{sheet: true, noiseSeed: 3}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	g.onEvent(context.Background(), startEvent(t, testDevice, time.Now()), time.Now())

	if last := g.lastCheck(); last == nil || last.Outcome != outcomePass {
		t.Fatalf("check = %+v, want a pass from the head-free frame", last)
	}

	if len(d.commands) != 0 {
		t.Fatalf("commands = %+v, want none", d.commands)
	}
}

func TestACameraErrorNeverPauses(t *testing.T) {
	g, d := newTestGuard(t, actionPause, &fakeCamera{err: errors.New("connection refused")})
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	g.onEvent(context.Background(), startEvent(t, testDevice, time.Now()), time.Now())

	if last := g.lastCheck(); last == nil || last.Outcome != outcomeError {
		t.Fatalf("check = %+v, want an error", last)
	}

	if len(d.commands) != 0 {
		t.Fatalf("a camera error paused the print: %+v", d.commands)
	}
}

func TestNoReferenceSkips(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)

	g.onEvent(context.Background(), startEvent(t, testDevice, time.Now()), time.Now())

	if last := g.lastCheck(); last == nil || last.Outcome != outcomeSkipped {
		t.Fatalf("check = %+v, want skipped", last)
	}

	if camera.asked != 0 || len(d.commands) != 0 {
		t.Fatal("the camera was read or a command sent without a reference")
	}
}

func TestALateStartIsNotPaused(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	now := time.Now()
	g.onEvent(context.Background(), startEvent(t, testDevice, now.Add(-10*time.Minute)), now)

	if last := g.lastCheck(); last == nil || last.Outcome != outcomeSkipped {
		t.Fatalf("check = %+v, want skipped", last)
	}

	if camera.asked != 0 || len(d.commands) != 0 {
		t.Fatal("a late start was checked")
	}
}

func TestAnotherPrinterIsIgnored(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	g.onEvent(context.Background(), startEvent(t, "printer-2", time.Now()), time.Now())

	if g.lastCheck() != nil || camera.asked != 0 || len(d.commands) != 0 {
		t.Fatal("a start of another printer was checked")
	}
}

func TestATestNeverPauses(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	c := g.check(context.Background(), testDevice, "test", "")
	if c.Outcome != outcomeFail || c.Done != doneNothing || len(d.commands) != 0 {
		t.Fatalf("check = %+v, commands = %d; a test must only report", c, len(d.commands))
	}
}

func TestARefusedPauseIsReported(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)
	d.refuse = errors.New("forbidden")
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	g.onEvent(context.Background(), startEvent(t, testDevice, time.Now()), time.Now())

	last := g.lastCheck()
	if last == nil || last.Done != doneWarned || last.Message == "" {
		t.Fatalf("check = %+v, want a warning that names the refused pause", last)
	}
}

func TestOffChecksNothing(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionOff, camera)
	_ = g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t))

	g.onEvent(context.Background(), startEvent(t, testDevice, time.Now()), time.Now())

	if camera.asked != 0 || len(d.commands) != 0 {
		t.Fatal("action off read the camera or sent a command")
	}
}
