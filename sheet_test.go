package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// withBox paints a box into a picture.
func withBox(t *testing.T, data []byte, box image.Rectangle, c color.RGBA) []byte {
	t.Helper()

	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, image.Point{}, draw.Src)
	draw.Draw(out, box, image.NewUniform(c), image.Point{}, draw.Src)

	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, out, &jpeg.Options{Quality: 88}); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

var (
	orange = color.RGBA{235, 113, 22, 255}

	wasteBox  = image.Rect(1160, 960, 1420, 1080)
	gantry    = image.Rect(640, 540, 800, 680)
	onSheet   = image.Rect(1050, 700, 1230, 860)
	rearSheet = image.Rect(500, 260, 680, 400)
)

func TestOnlyTheSheetCounts(t *testing.T) {
	legible := sheetPicture(t, sheetLines["textured"], 0, 0, false)
	worn := sheetPicture(t, sheetLines["textured"], 0, 20, false)

	for _, c := range []struct {
		name      string
		reference []byte
		refZ, z   string
		region    string
		box       image.Rectangle
		want      string
		masked    bool
	}{
		{"waste in the box", legible, "40", "40", "17,0,60,100", wasteBox, outcomePass, true},
		{"another gantry", legible, "40", "40", "17,0,60,100", gantry, outcomePass, true},
		{"a part in front", legible, "40", "40", "17,0,60,100", onSheet, outcomeFail, true},
		{"a part behind", legible, "40", "40", "17,0,60,100", rearSheet, outcomeFail, true},
		{"the whole picture as region", legible, "40", "40", "", onSheet, outcomeFail, true},
		// Nothing proves where the sheet is: everything counts.
		{"a print that cannot be read", worn, "40", "40", "17,0,60,100", wasteBox, outcomeFail, false},
		{"another height", legible, "48.75", "48.75", "17,0,60,100", wasteBox, outcomeFail, false},
		{"no reference at this height", legible, "40", "48.75", "17,0,60,100", wasteBox, outcomeFail, false},
		{"a region beside the sheet", legible, "40", "40", "0,60,38,40", image.Rect(100, 800, 350, 1000), outcomeFail, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, dev := newTestGuard(t, actionWarn, &fakeCamera{frames: [][]byte{c.reference}})
			g.settings.Region = c.region

			if err := g.settings.check(); err != nil {
				t.Fatal(err)
			}

			dev.items = []deviceapi.Device{bedAt(c.refZ)}
			z, _, err := bedHeight(context.Background(), dev, testDevice)
			if err != nil {
				t.Fatal(err)
			}

			if err = g.remember(testDevice, reference{Name: "A", Z: &z}, c.reference); err != nil {
				t.Fatal(err)
			}

			dev.items = []deviceapi.Device{bedAt(c.z)}

			if clean := g.check(context.Background(), testDevice, "test", ""); clean.Outcome != outcomePass {
				t.Fatalf("the same bed = %+v", clean)
			}

			g.camera = &fakeCamera{frames: [][]byte{withBox(t, c.reference, c.box, orange)}}

			got := g.check(context.Background(), testDevice, "test", "")
			if got.Outcome != c.want || got.Result == nil || got.Result.OnSheet != c.masked {
				t.Fatalf("outcome %s, result %+v; want %s, on the sheet %v", got.Outcome, got.Result, c.want, c.masked)
			}
		})
	}
}

// A mask may only take cells away: it never makes one differ.
func TestTheMaskAddsNoFinding(t *testing.T) {
	reference := sheetPicture(t, sheetLines["textured"], 0, 0, false)
	opts := defaultOptions(t)
	opts.Region = rect{17, 0, 60, 100}

	a, err := thumbnail(reference, opts.Region)
	if err != nil {
		t.Fatal(err)
	}

	for x := 300; x < 1700; x += 280 {
		for y := 0; y < 1080; y += 210 {
			b, err := thumbnail(withBox(t, reference, image.Rect(x, y, x+150, y+150), orange), opts.Region)
			if err != nil {
				t.Fatal(err)
			}

			opts.Sheet = nil
			plain, _ := compare(a, b, opts)
			opts.Sheet = maskOf(opts.Region)
			masked, _ := compare(a, b, opts)

			for i := range masked.Cells {
				if masked.Cells[i] && !plain.Cells[i] {
					t.Fatalf("cell %d differs only with the mask (box at %d,%d)", i, x, y)
				}
			}
		}
	}
}

func TestTheTabGetsTheOutline(t *testing.T) {
	g, dev := newTestGuard(t, actionWarn, &fakeCamera{})
	dev.items = []deviceapi.Device{bedAt("40")}
	g.settings.region = rect{17, 0, 60, 100}

	z := 40.0
	for _, worn := range []int{20, 0} {
		if err := g.remember(testDevice, reference{Name: "A", Z: &z}, sheetPicture(t, sheetLines["satin"], 0, worn, false)); err != nil {
			t.Fatal(err)
		}
	}

	s := &service{guard: g}
	st := s.statusOf(context.Background(), testDevice)

	if len(st.Sheet) != 2 || len(st.OnSheet) != 1 || st.OnSheet[0] != st.References[1].ID {
		t.Fatalf("outline of %d parts for %v, want 2 parts for the legible reference", len(st.Sheet), st.OnSheet)
	}

	for _, area := range st.Sheet {
		for _, p := range area {
			if p[0] < 0 || p[0] > 100 || p[1] < 0 || p[1] > 100 {
				t.Fatalf("%v lies outside the picture", p)
			}
		}
	}

	g.settings.region = rect{60, 80, 20, 20}
	if st = s.statusOf(context.Background(), testDevice); st.Sheet != nil || st.OnSheet != nil {
		t.Fatal("a region beside the sheet still gets an outline")
	}
}
