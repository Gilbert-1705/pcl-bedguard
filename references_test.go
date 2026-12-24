package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func remember(t *testing.T, g *guard, name string, z float64, s scene) {
	t.Helper()

	if err := g.remember(testDevice, reference{Name: name, Z: &z}, s.jpeg(t)); err != nil {
		t.Fatal(err)
	}
}

func look(t *testing.T, g *guard, s scene) Check {
	t.Helper()

	g.camera = &fakeCamera{frames: [][]byte{s.jpeg(t)}}

	return g.check(context.Background(), testDevice, "test", "")
}

func TestATurnedSheetPassesOnceItWasShown(t *testing.T) {
	g, _ := newTestGuard(t, actionWarn, &fakeCamera{})
	turned := scene{sheet: true, stain: true, noiseSeed: 3}

	remember(t, g, "Textured", 40, scene{sheet: true})

	if c := look(t, g, turned); c.Outcome != outcomeFail || c.Sheet != "" {
		t.Fatalf("an unknown stain = %+v, want a failed check without a sheet", c)
	}

	remember(t, g, "Textured", 40, scene{sheet: true, stain: true, noiseSeed: 8})

	c := look(t, g, turned)
	if c.Outcome != outcomePass || c.Sheet != "Textured" || !c.SheetSure {
		t.Fatalf("the known stain = %+v, want a pass on Textured", c)
	}

	if c = look(t, g, scene{sheet: true, stain: true, part: true}); c.Outcome != outcomeFail {
		t.Fatalf("a part on the turned sheet = %+v, want a failed check", c)
	}

	if c = look(t, g, scene{}); c.Outcome != outcomeFail {
		t.Fatalf("a missing sheet = %+v, want a failed check", c)
	}
}

func TestTheSheetIsNamed(t *testing.T) {
	g, _ := newTestGuard(t, actionWarn, &fakeCamera{})
	remember(t, g, "Textured", 40, scene{sheet: true})
	remember(t, g, "Satin", 40, scene{satin: true})

	for name, s := range map[string]scene{
		"Textured": {sheet: true, noiseSeed: 4, bright: 0.8},
		"Satin":    {satin: true, noiseSeed: 5},
	} {
		if c := look(t, g, s); c.Outcome != outcomePass || c.Sheet != name || !c.SheetSure {
			t.Errorf("%s = %+v", name, c)
		}
	}
}

func TestTwoSheetsThatLookTheSameAreNotCertain(t *testing.T) {
	g, _ := newTestGuard(t, actionWarn, &fakeCamera{})
	remember(t, g, "One", 40, scene{sheet: true, noiseSeed: 1})
	remember(t, g, "Two", 40, scene{sheet: true, noiseSeed: 2})

	if c := look(t, g, scene{sheet: true, noiseSeed: 3}); c.Outcome != outcomePass || c.Sheet == "" || c.SheetSure {
		t.Fatalf("check = %+v, want a pass with an uncertain sheet", c)
	}
}

func TestOnlyReferencesAtTheHeightCount(t *testing.T) {
	g, base := newTestGuard(t, actionPause, &fakeCamera{frames: [][]byte{scene{sheet: true, noiseSeed: 9}.jpeg(t)}})
	d := &heightDevices{fakeDevices: *base, z: []float64{72.2, 40}}
	g.devices = d
	fakeClock(g)

	// The picture that fits was taken at another height, so it says nothing.
	remember(t, g, "Elsewhere", 48.75, scene{sheet: true})
	remember(t, g, "Here", 40, scene{})

	g.onEvent(context.Background(), startEvent(t, testDevice, g.now()), g.now())

	if last := g.lastCheck(); last == nil || last.Outcome != outcomeFail || last.RefZ == nil || *last.RefZ != 40 || len(d.commands) != 1 {
		t.Fatalf("check = %+v, want a failed check against the reference at 40", last)
	}
}

func TestTheReferenceOf010IsTakenOver(t *testing.T) {
	g, _ := newTestGuard(t, actionWarn, &fakeCamera{})

	if err := g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t)); err != nil {
		t.Fatal(err)
	}

	folder := filepath.Join(g.store.dir, testDevice)
	if err := os.WriteFile(filepath.Join(folder, "reference.json"), []byte(`{"z":48.75}`), 0o600); err != nil {
		t.Fatal(err)
	}

	first, again := g.references(testDevice), g.references(testDevice)
	if len(first) != 1 || first[0].Z == nil || *first[0].Z != 48.75 || first[0].Name != "" || len(again) != 1 || again[0].ID != first[0].ID {
		t.Fatalf("references = %+v, then %+v", first, again)
	}

	if g.store.has(testDevice, pictureReference) {
		t.Fatal("reference.jpg is still there")
	}

	if c := look(t, g, scene{sheet: true, noiseSeed: 2}); c.Outcome != outcomePass || c.Sheet != "" {
		t.Fatalf("check = %+v, want a pass without a name", c)
	}
}

func TestTheReferencesAreBounded(t *testing.T) {
	g, _ := newTestGuard(t, actionWarn, &fakeCamera{})
	for range maxReferences {
		remember(t, g, "Textured", 40, scene{sheet: true})
	}

	if err := g.remember(testDevice, reference{Name: "One more"}, []byte{1}); err == nil {
		t.Fatal("one reference too many was stored")
	}
}

func TestAPersonAcceptsTheLastCheck(t *testing.T) {
	g, _ := newTestGuard(t, actionWarn, &fakeCamera{})
	s := &service{guard: g, access: fakeAccess{"user:op operate " + testDevice: true, "user:op observe " + testDevice: true, "user:v observe " + testDevice: true}}
	turned := scene{sheet: true, stain: true, noiseSeed: 3}

	remember(t, g, "Textured", 40, scene{sheet: true})

	seen := look(t, g, turned)
	accept := func(person string, at time.Time) int {
		q := url.Values{"device": {testDevice}, "name": {"Textured"}, "check": {at.Format(time.RFC3339Nano)}}

		return call(t, s, "POST", "/reference?"+q.Encode(), person).Code
	}

	if code := accept("user:v", seen.At); code != http.StatusForbidden {
		t.Fatalf("a viewer accepted a check: %d", code)
	}

	if code := accept("user:op", seen.At.Add(-time.Second)); code != http.StatusConflict {
		t.Fatalf("an older check was accepted: %d", code)
	}

	if code := accept("user:op", seen.At); code != http.StatusOK {
		t.Fatalf("the last check was refused: %d", code)
	}

	if c := look(t, g, turned); c.Outcome != outcomePass || c.Sheet != "Textured" {
		t.Fatalf("check = %+v, want a pass", c)
	}

	// Removing that one brings the failure back and leaves the other.
	refs := g.references(testDevice)
	if rec := call(t, s, "DELETE", "/reference?device="+testDevice+"&id="+refs[1].ID, "user:op"); rec.Code != http.StatusOK {
		t.Fatalf("DELETE = %d %s", rec.Code, rec.Body)
	}

	if left := g.references(testDevice); len(left) != 1 || left[0].ID != refs[0].ID {
		t.Fatalf("left = %+v", left)
	}

	if rec := call(t, s, "GET", "/picture?which=reference&id="+refs[0].ID+"&device="+testDevice, "user:v"); rec.Code != http.StatusOK {
		t.Fatalf("GET /picture = %d", rec.Code)
	}

	var st status
	if err := json.Unmarshal(call(t, s, "GET", "/status?device="+testDevice, "user:v").Body.Bytes(), &st); err != nil || len(st.References) != 1 {
		t.Fatalf("status = %+v, %v", st, err)
	}
}

func TestSheetNames(t *testing.T) {
	for raw, want := range map[string]string{" Glatt PEI ": "Glatt PEI", "Größe 1": "Größe 1", "": "", "  ": "", "a\nb": "", strings.Repeat("x", 41): "", "\xff": ""} {
		got, err := sheetName(raw)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("sheetName(%q) = %q, %v", raw, got, err)
		}
	}
}

func TestAPartAsBrightAsTheSheetIsSeen(t *testing.T) {
	g, _ := newTestGuard(t, actionWarn, &fakeCamera{})
	remember(t, g, "Gold", 40, scene{sheet: true})

	if c := look(t, g, scene{sheet: true, orange: true, noiseSeed: 5}); c.Outcome != outcomeFail || c.Result.Changed < 3 {
		t.Fatalf("an orange part on the gold sheet = %+v", c.Result)
	}
}
