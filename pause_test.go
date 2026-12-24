package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// pauseGuard is a guard whose check fails, on a printer that goes through the
// states of at, one entry a second from the start of the print.
func pauseGuard(t *testing.T, at func(since time.Duration) string) (*guard, *fakeDevices, func() time.Duration) {
	t.Helper()

	g, d := newTestGuard(t, actionPause, &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}})
	if err := g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t)); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	clock := start
	since := func() time.Duration { return clock.Sub(start) }
	state := func() {
		d.items[0].State = map[string]json.RawMessage{"/state": json.RawMessage(`"` + at(since()) + `"`)}
	}

	state()

	g.now = func() time.Time { return clock }
	g.sleep = func(_ context.Context, wait time.Duration) error {
		clock = clock.Add(wait)
		state()

		return nil
	}
	// As the firmware of a CORE One answers.
	d.answer = func() (deviceapi.Result, error) {
		if at(since()) != "PRINTING" {
			return deviceapi.Result{MachineReason: "No print to pause"}, nil
		}

		return deviceapi.Result{OK: true}, nil
	}

	return g, d, since
}

func TestAPauseThatComesTooEarlyIsTriedAgain(t *testing.T) {
	for name, at := range map[string]func(time.Duration) string{
		"the print before is still shown": func(s time.Duration) string {
			if s < 7*time.Second {
				return "FINISHED"
			}

			return "PRINTING"
		},
		"a question on the display": func(s time.Duration) string {
			if s < 6*time.Minute {
				return "ATTENTION"
			}

			return "PRINTING"
		},
	} {
		g, d, _ := pauseGuard(t, at)
		g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

		last := g.lastCheck()
		if last.Done != donePaused || strings.Contains(last.Message, "pause") {
			t.Errorf("%s: %s, %q", name, last.Done, last.Message)
		}

		// One attempt at once, then only while the printer can take it.
		if len(d.commands) != 2 {
			t.Errorf("%s: %d commands, want 2", name, len(d.commands))
		}
	}
}

func TestAPauseIsNotTriedForever(t *testing.T) {
	for _, c := range []struct {
		name, state, message string
		ends                 time.Duration
	}{
		{"the print ended", "STOPPED", "the print ended", startGrace},
		{"paused by a person", "PAUSED", "paused already", pausePoll},
		{"the question stays", "ATTENTION", "could not be paused", pauseWait},
	} {
		g, _, since := pauseGuard(t, func(time.Duration) string { return c.state })
		g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

		last := g.lastCheck()
		if last.Done != doneWarned || !strings.Contains(last.Message, c.message) {
			t.Errorf("%s: %s, %q", c.name, last.Done, last.Message)
		}

		if since() < c.ends || since() > c.ends+2*pausePoll {
			t.Errorf("%s: ended after %s, want about %s", c.name, since(), c.ends)
		}
	}
}

func TestAMissingPermissionIsNotTriedAgain(t *testing.T) {
	g, d, _ := pauseGuard(t, func(time.Duration) string { return "PRINTING" })
	d.answer = func() (deviceapi.Result, error) { return deviceapi.Result{}, deviceapi.ErrDenied }
	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	if last := g.lastCheck(); len(d.commands) != 1 || !strings.Contains(last.Message, "allow it on the tab") {
		t.Fatalf("%d commands, %q", len(d.commands), last.Message)
	}
}

func TestALostAnswerIsTriedAgain(t *testing.T) {
	g, d, _ := pauseGuard(t, func(time.Duration) string { return "PRINTING" })
	d.answer = func() (deviceapi.Result, error) {
		if len(d.commands) < 3 {
			return deviceapi.Result{}, errors.New("no answer in time")
		}

		return deviceapi.Result{OK: true}, nil
	}
	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	if last := g.lastCheck(); last.Done != donePaused || len(d.commands) != 3 {
		t.Fatalf("%s after %d commands", last.Done, len(d.commands))
	}
}

// While a pause is tried, the tab says so, a check by hand works, and a newer
// start ends the attempts for the old print.
func TestANewerStartEndsTheAttempts(t *testing.T) {
	g, d, _ := pauseGuard(t, func(time.Duration) string { return "ATTENTION" })
	sleep := g.sleep
	waits := 0
	g.sleep = func(ctx context.Context, wait time.Duration) error {
		waits++

		if waits == 1 {
			if last := g.lastCheck(); last.Outcome != outcomeFail || !strings.Contains(last.Message, "trying again") {
				t.Errorf("while trying: %+v", last)
			}

			if c := g.check(context.Background(), testDevice, "test", ""); c.Done != doneNothing {
				t.Errorf("a check by hand: %+v", c)
			}

			g.mu.Lock()
			g.stopWait()
			g.mu.Unlock()
		}

		if ctx.Err() != nil {
			return ctx.Err()
		}

		return sleep(ctx, wait)
	}

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	if last := g.lastCheck(); waits != 1 || len(d.commands) != 1 || last.Trigger != "test" {
		t.Fatalf("%d waits, %d commands, last %+v", waits, len(d.commands), last)
	}
}

// A check by hand made while the pause is tried stays the last one.
func TestAPauseDoesNotReplaceANewerCheck(t *testing.T) {
	g, d, _ := pauseGuard(t, func(s time.Duration) string {
		if s < 5*time.Second {
			return "ATTENTION"
		}

		return "PRINTING"
	})
	sleep := g.sleep
	looked := false
	g.sleep = func(ctx context.Context, wait time.Duration) error {
		err := sleep(ctx, wait)

		if !looked {
			looked = true
			g.check(context.Background(), testDevice, "test", "")
		}

		return err
	}

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	if last := g.lastCheck(); last.Trigger != "test" || len(d.commands) != 2 {
		t.Fatalf("last %+v after %d commands", last, len(d.commands))
	}
}
