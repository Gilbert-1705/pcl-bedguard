package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// heightDevices reports the bed heights and states in turn, one per Get, and
// keeps the last one.
type heightDevices struct {
	fakeDevices
	z     []float64
	state []string
	gets  int
}

func (d *heightDevices) Get(_ context.Context, p deviceapi.GetParams) (deviceapi.Device, error) {
	i := min(d.gets, len(d.z)-1)
	d.gets++

	state := "PRINTING"
	if i < len(d.state) && d.state[i] != "" {
		state = d.state[i]
	}

	z, _ := json.Marshal(d.z[i])
	s, _ := json.Marshal(state)

	return deviceapi.Device{ID: p.ID, State: map[string]json.RawMessage{"/axis/z": z, "/state": s}}, nil
}

// fakeClock moves on by each pause.
func fakeClock(g *guard) {
	t := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return t }
	g.sleep = func(_ context.Context, d time.Duration) error { t = t.Add(d); return nil }
	g.spawn = func(f func()) { f() }
}

func newHeightGuard(t *testing.T, action string, frames [][]byte, z []float64, state []string) (*guard, *heightDevices) {
	t.Helper()

	g, base := newTestGuard(t, action, &fakeCamera{frames: frames})
	d := &heightDevices{fakeDevices: *base, z: z, state: state}
	g.devices = d
	fakeClock(g)

	ref := 40.0
	if err := g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t)); err != nil {
		t.Fatal(err)
	}

	if err := g.store.writeMeta(testDevice, meta{Z: &ref}); err != nil {
		t.Fatal(err)
	}

	return g, d
}

func TestAStartWaitsForTheReferenceHeight(t *testing.T) {
	// Parked at 72.2 first, then the bed comes to 40 and stays.
	z := []float64{72.2, 72.2, 72.2, 40, 40, 40, 40, 40, 40}
	g, d := newHeightGuard(t, actionPause, [][]byte{scene{sheet: false}.jpeg(t)}, z, nil)

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	last := g.lastCheck()
	if last == nil || last.Outcome != outcomeFail || last.Done != donePaused {
		t.Fatalf("check = %+v, want a failed check that paused", last)
	}

	if last.Z == nil || *last.Z != 40 || last.RefZ == nil || *last.RefZ != 40 {
		t.Fatalf("heights = %v / %v, want 40 / 40", last.Z, last.RefZ)
	}

	if d.gets < 6 {
		t.Fatalf("the height was read %d times; the check did not wait", d.gets)
	}
}

func TestAPassingBedAtTheHeightDoesNothing(t *testing.T) {
	z := []float64{40}
	g, d := newHeightGuard(t, actionPause, [][]byte{scene{sheet: true, noiseSeed: 4}.jpeg(t)}, z, nil)

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	if last := g.lastCheck(); last == nil || last.Outcome != outcomePass {
		t.Fatalf("check = %+v, want a pass", last)
	}

	if len(d.commands) != 0 {
		t.Fatalf("commands = %+v", d.commands)
	}
}

func TestAPrintThatEndsFirstIsNotChecked(t *testing.T) {
	z := []float64{72.2, 72.2, 225}
	state := []string{"", "", "STOPPED"}
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newHeightGuard(t, actionPause, nil, z, state)
	g.camera = camera

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	last := g.lastCheck()
	if last == nil || last.Outcome != outcomeSkipped || !strings.Contains(last.Message, "ended") {
		t.Fatalf("check = %+v, want skipped because the print ended", last)
	}

	if camera.asked != 0 || len(d.commands) != 0 {
		t.Fatal("the camera was read or a command sent")
	}
}

func TestTheWaitEnds(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newHeightGuard(t, actionPause, nil, []float64{72.2}, nil)
	g.camera = camera

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	last := g.lastCheck()
	if last == nil || last.Outcome != outcomeSkipped || !strings.Contains(last.Message, "in time") {
		t.Fatalf("check = %+v, want skipped because the bed never came", last)
	}

	if camera.asked != 0 || len(d.commands) != 0 {
		t.Fatal("the camera was read or a command sent")
	}
}

func TestABriefPassDoesNotCount(t *testing.T) {
	// The bed passes 40 on its way up for one reading only.
	z := []float64{72.2, 40, 15, 1.3, 1.3}
	state := []string{"", "", "", "", "FINISHED"}
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, _ := newHeightGuard(t, actionPause, nil, z, state)
	g.camera = camera

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	if camera.asked != 0 {
		t.Fatal("a bed that only passed the height was checked")
	}
}

func TestATestAtAnotherHeightSaysSo(t *testing.T) {
	g, _ := newHeightGuard(t, actionWarn, [][]byte{scene{sheet: true, noiseSeed: 5}.jpeg(t)}, []float64{225}, []string{"IDLE"})

	c := g.check(context.Background(), testDevice, "test", "")
	if !strings.Contains(c.Message, "225.0 mm") {
		t.Fatalf("message = %q, want a note on the other height", c.Message)
	}
}

func TestTheReferenceKeepsItsHeight(t *testing.T) {
	g, base := newTestGuard(t, actionWarn, &fakeCamera{frames: [][]byte{scene{sheet: true}.jpeg(t)}})
	g.devices = &heightDevices{fakeDevices: *base, z: []float64{40}}
	s := &service{guard: g, access: fakeAccess{"user:op operate " + testDevice: true, "user:op observe " + testDevice: true}}

	if rec := call(t, s, "POST", "/reference?device="+testDevice, "user:op"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"reference_z":40`) {
		t.Fatalf("POST /reference = %d %s", rec.Code, rec.Body)
	}

	if rec := call(t, s, "DELETE", "/reference?device="+testDevice, "user:op"); rec.Code != 200 || strings.Contains(rec.Body.String(), "reference_z") {
		t.Fatalf("DELETE /reference = %d %s", rec.Code, rec.Body)
	}
}

func TestALateStateDoesNotEndTheWait(t *testing.T) {
	// The start is reported while the printer still says FINISHED, then IDLE.
	z := []float64{72.2, 72.2, 72.2, 40}
	state := []string{"FINISHED", "IDLE", "", ""}
	g, d := newHeightGuard(t, actionPause, [][]byte{scene{sheet: false}.jpeg(t)}, z, state)

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	if last := g.lastCheck(); last == nil || last.Outcome != outcomeFail || len(d.commands) != 1 {
		t.Fatalf("check = %+v, commands = %d; want a failed check that paused", last, len(d.commands))
	}
}

func TestAStartThatNeverPrintsIsGivenUp(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newHeightGuard(t, actionPause, nil, []float64{40}, []string{"IDLE"})
	g.camera = camera

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	last := g.lastCheck()
	if last == nil || last.Outcome != outcomeSkipped || d.gets > 40 || camera.asked != 0 {
		t.Fatalf("check = %+v after %d reads, want skipped after the grace time", last, d.gets)
	}
}
