package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
)

func TestTheFamilyOfAMaterial(t *testing.T) {
	for name, want := range map[string]string{
		"PETG": "PETG", "petg ": "PETG", "PET-G": "PETG", "PETG-CF": "PETG", "PET": "PET", "PET-CF": "PET-CF",
		"TPU95A": "TPU", "FLEX": "FLEX", "PLA+": "PLA", "PA11-CF": "PA", "PC Blend": "PC", "": "", "95": "",
	} {
		if got := materialFamily(name); got != want {
			t.Errorf("%q is %q, want %q", name, got, want)
		}
	}
}

// fileOf answers a file of these materials, live or as last read.
func fileOf(material string) func(deviceapi.FilesParams) (deviceapi.Listing, error) {
	return func(deviceapi.FilesParams) (deviceapi.Listing, error) {
		return deviceapi.Listing{Entry: &deviceapi.File{DisplayName: "part.bgcode", Material: material}}, nil
	}
}

func TestTheMaterialAgainstTheSheet(t *testing.T) {
	for _, c := range []struct {
		sheet, material, verdict string
		names                    []string
	}{
		{"smooth", "PETG", materialRisk, []string{"PETG"}},
		{"smooth", "PETG;PETG;PETG;PETG;PETG", materialRisk, []string{"PETG"}},
		{"smooth", "PETG;petg-cf; TPU95A", materialRisk, []string{"PETG", "petg-cf", "TPU95A"}},
		{"smooth", "PLA;PETG;PLA", materialSome, []string{"PLA", "PETG"}},
		{"smooth", "PLA", materialFine, []string{"PLA"}},
		{"smooth", ";;", materialUnknown, nil},
		{"smooth", "", materialUnknown, nil},
		{"textured", "PETG", materialFine, nil},
		{"satin", "PETG", materialFine, nil},
		{"", "PETG", materialUnknown, nil},
	} {
		g, d := newTestGuard(t, actionWarn, &fakeCamera{})
		d.files = fileOf(c.material)

		got := g.checkMaterial(context.Background(), testDevice, "/usb/PART~1.BGC", "part.bgcode", c.sheet)
		if got.Verdict != c.verdict || !slices.Equal(got.Materials, c.names) || (got.Problem != "") != (c.verdict == materialUnknown) {
			t.Errorf("%q on %q = %+v, want %s %v", c.material, c.sheet, got, c.verdict, c.names)
		}

		// The printer is asked only when a rule exists, by the path it takes.
		if want := map[bool]int{true: 1, false: 0}[c.sheet == "smooth"]; len(d.asked) != want {
			t.Errorf("%q: asked %d times, want %d", c.sheet, len(d.asked), want)
		} else if want == 1 && (d.asked[0].Path != "usb/PART~1.BGC" || d.asked[0].ID != testDevice || d.asked[0].Cached) {
			t.Errorf("asked for %+v", d.asked[0])
		}
	}
}

func TestAPrinterThatDoesNotAnswer(t *testing.T) {
	held := func(name string, err error) func(deviceapi.FilesParams) (deviceapi.Listing, error) {
		return func(p deviceapi.FilesParams) (deviceapi.Listing, error) {
			if !p.Cached {
				return deviceapi.Listing{}, err
			}

			return deviceapi.Listing{Entry: &deviceapi.File{DisplayName: name, Material: "PETG"}}, nil
		}
	}

	for _, c := range []struct {
		what, held, name, path string
		err                    error
		verdict, problem       string
	}{
		{"the same file was read before", "part.bgcode", "part.bgcode", "/usb/P~1.BGC", deviceapi.ErrNotReady, materialRisk, ""},
		{"another file had that short name", "old.bgcode", "part.bgcode", "/usb/P~1.BGC", deviceapi.ErrNotReady, materialUnknown, "did not say"},
		{"the start named no file", "", "", "/usb/P~1.BGC", deviceapi.ErrNotReady, materialUnknown, "did not say"},
		{"no permission", "old.bgcode", "part.bgcode", "/usb/P~1.BGC", deviceapi.ErrDenied, materialUnknown, "allow it on the tab"},
		{"no path", "part.bgcode", "part.bgcode", "", nil, materialUnknown, "names no material"},
	} {
		g, d := newTestGuard(t, actionWarn, &fakeCamera{})
		d.files = held(c.held, c.err)

		got := g.checkMaterial(context.Background(), testDevice, c.path, c.name, "smooth")
		if got.Verdict != c.verdict || !strings.Contains(got.Problem, c.problem) {
			t.Errorf("%s: %+v, want %s %q", c.what, got, c.verdict, c.problem)
		}
	}
}

// From the start of a print to the pause.
func TestAPrintThatWouldDamageTheSheet(t *testing.T) {
	smooth := sheetPicture(t, sheetLines["smooth"], 0, 0, false)

	for _, c := range []struct {
		name, action, material string
		on                     bool
		outcome, done          string
		commands               int
	}{
		{"warn", actionWarn, "PETG", true, outcomeFail, doneWarned, 0},
		{"pause", actionPause, "PETG", true, outcomeFail, donePaused, 1},
		{"switched off", actionPause, "PETG", false, outcomePass, doneNothing, 0},
		{"another material", actionPause, "PLA", true, outcomePass, doneNothing, 0},
		// Which slot prints is not known: that never pauses.
		{"several materials", actionPause, "PLA;PETG", true, outcomePass, doneNothing, 0},
		{"no material", actionPause, "", true, outcomePass, doneNothing, 0},
	} {
		g, d, _ := scrapGuard(t, c.action, smooth)
		g.settings.MaterialCheck = c.on
		d.items[0].State["/state"] = json.RawMessage(`"PRINTING"`)
		d.files = fileOf(c.material)
		g.spawn = func(f func()) { f() }
		clock := time.Now()
		g.now = func() time.Time { return clock }
		g.sleep = func(_ context.Context, wait time.Duration) error { clock = clock.Add(wait); return nil }

		data, err := json.Marshal(event.JobStarted{Path: "/usb/PART~1.BGC", DisplayName: "part.bgcode"})
		if err != nil {
			t.Fatal(err)
		}

		raw, err := json.Marshal(map[string]any{"specversion": "1.0", "id": "1", "source": "test", "type": event.TypeDeviceJobStarted,
			"subject": "device:" + testDevice, "time": clock, "data": json.RawMessage(data)})
		if err != nil {
			t.Fatal(err)
		}

		g.onEvent(context.Background(), raw, clock)

		got := g.lastCheck()
		if got == nil || got.Outcome != c.outcome || got.Done != c.done || len(d.commands) != c.commands {
			t.Errorf("%s: %+v, %d commands; want %s, %s, %d", c.name, got, len(d.commands), c.outcome, c.done, c.commands)

			continue
		}

		if (got.Material != nil) != c.on || got.File != "part.bgcode" {
			t.Errorf("%s: material %+v, file %q", c.name, got.Material, got.File)
		}

		if c.outcome == outcomeFail && !strings.Contains(got.Message, "PETG can damage the smooth sheet") {
			t.Errorf("%s: message %q", c.name, got.Message)
		}
	}
}

// A worn print does not hide the sheet when the bed matches a reference that
// shows it, and a check by hand asks for no file.
func TestTheSheetOfTheMatchingReferenceCounts(t *testing.T) {
	smooth := sheetPicture(t, sheetLines["smooth"], 0, 0, false)
	g, d, camera := scrapGuard(t, actionWarn, smooth)
	g.settings.MaterialCheck = true
	d.files = fileOf("PETG")

	camera.frames = [][]byte{sheetPicture(t, sheetLines["smooth"], 0, 20, false)}

	c := g.checkPrint(context.Background(), testDevice, "print", "part.bgcode", "/usb/a")
	if c.Type != "" || c.Material == nil || c.Material.Verdict != materialRisk {
		t.Fatalf("check = type %q, material %+v; want the risk by the reference", c.Type, c.Material)
	}

	d.asked = nil
	if c = g.check(context.Background(), testDevice, "test", ""); c.Material != nil || len(d.asked) != 0 {
		t.Fatalf("a check by hand: %+v, asked %d", c.Material, len(d.asked))
	}

	// A refused pause still tells.
	d.refuse, g.settings.Action = errors.New("denied"), actionPause
	if c = g.checkPrint(context.Background(), testDevice, "print", "part.bgcode", "/usb/a"); c.Done != doneWarned {
		t.Fatalf("a refused pause = %s", c.Done)
	}
}
