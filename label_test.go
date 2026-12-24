package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// sheetPicture draws a picture with line printed at the rear edge: a block for
// each letter. shift moves it, in shares of the width; worn leaves out letters.
func sheetPicture(t *testing.T, line string, shift float64, worn int, mark bool) []byte {
	t.Helper()

	const w, h = 1920, 1080

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := uint8(50 + (x*7+y*13)%9)
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}

	// Something to compare in the bed region.
	for y := 600; y < 900; y++ {
		for x := 500; x < 700; x++ {
			img.Set(x, y, color.RGBA{120, 110, 90, 255})
		}
	}

	if mark {
		for y := 500; y < 700; y++ {
			for x := 800; x < 1100; x++ {
				img.Set(x, y, color.RGBA{230, 230, 230, 255})
			}
		}
	}

	for i := range len(line) {
		if line[i] == ' ' || i < worn {
			continue
		}

		tall := 6.0
		if line[i] == '-' || line[i] == '.' {
			tall = 1.5
		}

		for s := 0.12; s < 0.88; s += 0.02 {
			k := (float64(labelCells-len(line))/2 + float64(i) + s) / labelCells
			x := (1-k)*(1-2*k)*labelPath[0][0] + 4*k*(1-k)*labelPath[1][0] + k*(2*k-1)*labelPath[2][0]
			y := (1-k)*(1-2*k)*labelPath[0][1] + 4*k*(1-k)*labelPath[1][1] + k*(2*k-1)*labelPath[2][1]

			for v := -tall; v <= tall; v += 0.5 {
				img.Set(int(math.Round((x+shift)*w+v*0.45)), int(math.Round(y*h+v*0.9)), color.RGBA{200, 200, 200, 255})
			}
		}
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
		t.Fatal(err)
	}

	return out.Bytes()
}

func TestThePrintOfEverySheetIsRead(t *testing.T) {
	at, elsewhere := 40.0, 48.75

	for kind, line := range sheetLines {
		for _, shift := range []float64{0, 0.003, -0.003} {
			if got := readLabel(sheetPicture(t, line, shift, 0, false), &at); got != kind {
				t.Errorf("%s moved by %v reads as %q", kind, shift, got)
			}
		}
	}

	// Letters that are gone never turn one sheet into another.
	for kind, line := range sheetLines {
		for _, worn := range []int{1, 2, 3, 5} {
			if got := readLabel(sheetPicture(t, line, 0, worn, false), &at); got != "" {
				t.Errorf("%s without its first %d letters reads as %q", kind, worn, got)
			}
		}
	}

	line := sheetLines["textured"]
	for name, got := range map[string]string{
		"a worn print":            readLabel(sheetPicture(t, line, 0, 3, false), &at),
		"a print worn at its end": readLabel(sheetPicture(t, line[:36]+"       ", 0, 0, false), &at),
		"half a print":            readLabel(sheetPicture(t, line, 0, 20, false), &at),
		"no print":                readLabel(sheetPicture(t, "", 0, 0, false), &at),
		"another print":           readLabel(sheetPicture(t, "Decor sheet 1 /// prusa3d.com", 0, 0, false), &at),
		"another camera place":    readLabel(sheetPicture(t, line, 0.05, 0, false), &at),
		"another height":          readLabel(sheetPicture(t, line, 0, 0, false), &elsewhere),
		"no height":               readLabel(sheetPicture(t, line, 0, 0, false), nil),
		"no picture":              readLabel([]byte("x"), &at),
		"a small picture":         readLabel(scene{sheet: true}.jpeg(t), &at),
	} {
		if got != "" {
			t.Errorf("%s reads as %q", name, got)
		}
	}
}

func TestALookIsKeptUnderTheNameAPersonGives(t *testing.T) {
	plain := sheetPicture(t, sheetLines["satin"], 0, 0, false)
	turned := sheetPicture(t, sheetLines["satin"], 0, 0, true)
	camera := &fakeCamera{frames: [][]byte{plain}}
	g, base := newTestGuard(t, actionWarn, camera)
	g.devices = &heightDevices{fakeDevices: *base, z: []float64{40}, state: []string{"IDLE"}}
	s := &service{guard: g, access: fakeAccess{"user:op operate " + testDevice: true, "user:op observe " + testDevice: true, "user:v observe " + testDevice: true}}

	route := func(person, method, path string, q url.Values) (int, []byte) {
		q.Set("device", testDevice)
		rec := call(t, s, method, path+"?"+q.Encode(), person)

		return rec.Code, rec.Body.Bytes()
	}

	look := func() Look {
		code, body := route("user:op", "POST", "/look", url.Values{})

		var l Look
		if err := json.Unmarshal(body, &l); code != http.StatusOK || err != nil {
			t.Fatalf("POST /look = %d %s", code, body)
		}

		return l
	}

	if code, _ := route("user:v", "POST", "/look", url.Values{}); code != http.StatusForbidden {
		t.Fatalf("a viewer looked: %d", code)
	}

	first := look()
	if first.Type != "satin" || first.Known || len(g.references(testDevice)) != 0 {
		t.Fatalf("first look = %+v, want an unknown satin sheet and nothing stored", first)
	}

	keep := func(name string, at time.Time) int {
		code, _ := route("user:op", "POST", "/reference", url.Values{"name": {name}, "check": {at.Format(time.RFC3339Nano)}})

		return code
	}

	if code := keep("Sheet 1", first.At); code != http.StatusOK {
		t.Fatalf("keep = %d", code)
	}

	if refs := g.references(testDevice); len(refs) != 1 || refs[0].Type != "satin" || refs[0].Z == nil || *refs[0].Z != 40 {
		t.Fatalf("references = %+v", refs)
	}

	if l := look(); !l.Known || l.Sheet != "Sheet 1" {
		t.Fatalf("second look = %+v, want it known", l)
	}

	camera.frames = [][]byte{turned}
	if l := look(); l.Known || l.Type != "satin" {
		t.Fatalf("the turned sheet = %+v, want an unknown satin sheet", l)
	}

	if code := keep("Sheet 1", first.At); code != http.StatusConflict {
		t.Fatalf("an older look was kept: %d", code)
	}

	// The print is named on a failed check as well, and never makes it pass.
	if c := g.check(context.Background(), testDevice, "test", ""); c.Outcome != outcomeFail || c.Type != "satin" || c.Sheet != "" {
		t.Fatalf("check = %+v", c)
	}

	if code, _ := route("user:v", "POST", "/rename", url.Values{"from": {"Sheet 1"}, "to": {"Satin"}}); code != http.StatusForbidden {
		t.Fatalf("a viewer renamed: %d", code)
	}

	for to, want := range map[string]int{"": http.StatusBadRequest, "a\nb": http.StatusBadRequest} {
		if code, _ := route("user:op", "POST", "/rename", url.Values{"from": {"Sheet 1"}, "to": {to}}); code != want {
			t.Fatalf("rename to %q = %d", to, code)
		}
	}

	if code, _ := route("user:op", "POST", "/rename", url.Values{"from": {"None"}, "to": {"Satin"}}); code != http.StatusNotFound {
		t.Fatalf("an unknown sheet was renamed: %d", code)
	}

	if code, _ := route("user:op", "POST", "/rename", url.Values{"from": {"Sheet 1"}, "to": {"Satin"}}); code != http.StatusOK || g.references(testDevice)[0].Name != "Satin" {
		t.Fatalf("rename = %d, %+v", code, g.references(testDevice))
	}
}

// References of 0.1.2 carry no type; it is read once.
func TestStoredReferencesAreRead(t *testing.T) {
	g, _ := newTestGuard(t, actionWarn, &fakeCamera{})
	z := 40.0

	if err := g.remember(testDevice, reference{Name: "Sheet 1", Z: &z}, sheetPicture(t, sheetLines["pp"], 0, 0, false)); err != nil {
		t.Fatal(err)
	}

	old := g.references(testDevice)
	old[0].Type, old[0].Read = "", false

	if err := g.store.writeIndex(testDevice, old); err != nil {
		t.Fatal(err)
	}

	if refs := g.references(testDevice); refs[0].Type != "pp" || refs[0].Name != "Sheet 1" {
		t.Fatalf("references = %+v", refs)
	}
}
