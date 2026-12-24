package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// withStrip paints a strip of filament into a picture.
func withStrip(t *testing.T, data []byte, x0, y0, x1, y1, wide float64, c color.RGBA) []byte {
	t.Helper()

	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	out := image.NewRGBA(img.Bounds())
	length := math.Hypot(x1-x0, y1-y0)

	for y := range out.Bounds().Dy() {
		for x := range out.Bounds().Dx() {
			dx, dy := float64(x)-x0, float64(y)-y0
			along := (dx*(x1-x0) + dy*(y1-y0)) / length
			beside := math.Abs(dx*(y1-y0)-dy*(x1-x0)) / length

			if along >= 0 && along <= length && beside <= wide/2 {
				out.SetRGBA(x, y, c)
			} else {
				out.Set(x, y, img.At(x, y))
			}
		}
	}

	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, out, &jpeg.Options{Quality: 88}); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func scrapGuard(t *testing.T, action string, reference []byte) (*guard, *fakeDevices, *fakeCamera) {
	t.Helper()

	camera := &fakeCamera{frames: [][]byte{reference}}
	g, d := newTestGuard(t, action, camera)
	d.items = []deviceapi.Device{bedAt("40")}
	g.settings.region = rect{17, 0, 60, 100}
	rememberPicture(t, g, reference)

	return g, d, camera
}

func rememberPicture(t *testing.T, g *guard, data []byte) {
	t.Helper()

	z := 40.0
	if err := g.remember(testDevice, reference{Name: "Textured", Z: &z}, data); err != nil {
		t.Fatal(err)
	}
}

func TestSmallThingsOnTheSheet(t *testing.T) {
	clean := sheetPicture(t, sheetLines["textured"], 0, 0, false)
	strip := func(x0, y0, x1, y1, wide float64) []byte { return withStrip(t, clean, x0, y0, x1, y1, wide, orange) }

	g, _, camera := scrapGuard(t, actionWarn, clean)

	for name, c := range map[string]struct {
		picture []byte
		found   bool
	}{
		"a clean sheet":          {clean, false},
		"a strip in the middle":  {strip(1110, 530, 1182, 750, 9), true},
		"a strip at the rear":    {strip(600, 250, 780, 160, 7), true},
		"a strip outside region": {strip(1490, 260, 1560, 380, 12), true},
		"a crumb":                {strip(1100, 700, 1118, 700, 18), false},
		"a thin thread":          {strip(1110, 530, 1182, 750, 3), true},
		"a thin thread, rear":    {strip(600, 250, 700, 200, 3), true},
		"a short thread":         {strip(1110, 600, 1122, 636, 3), false},
		"a strip in the box":     {strip(1200, 1060, 1400, 860, 9), false},
	} {
		camera.frames = [][]byte{c.picture}

		got := g.check(context.Background(), testDevice, "test", "")
		if got.Result == nil || !got.Result.Pass {
			t.Fatalf("%s: the cells alone should pass: %+v", name, got.Result)
		}

		if (got.Scraps != nil) != c.found || (got.Outcome == outcomeFail) != c.found {
			t.Errorf("%s: outcome %s with %d marks, want found %v", name, got.Outcome, len(got.Scraps), c.found)
		}

		for _, m := range got.Scraps {
			if m.X < 0 || m.Y < 0 || m.W <= 0 || m.H <= 0 || m.X+m.W > 100 || m.Y+m.H > 100.001 {
				t.Errorf("%s: mark %+v lies outside the picture", name, m)
			}
		}
	}
}

func TestAScrapPausesAPrint(t *testing.T) {
	clean := sheetPicture(t, sheetLines["textured"], 0, 0, false)
	dirty := withStrip(t, clean, 1110, 530, 1182, 750, 9, orange)

	for action, want := range map[string]int{actionWarn: 0, actionPause: 1} {
		g, d, camera := scrapGuard(t, action, clean)

		camera.frames = [][]byte{dirty}
		if c := g.check(context.Background(), testDevice, "print", ""); c.Outcome != outcomeFail || len(d.commands) != want {
			t.Errorf("%s: %s, %d commands; want a failed check, %d", action, c.Outcome, len(d.commands), want)
		}

		camera.frames = [][]byte{clean}
		if c := g.check(context.Background(), testDevice, "print", ""); c.Outcome != outcomePass || len(d.commands) != want {
			t.Errorf("%s: a clean sheet gives %s, %d commands", action, c.Outcome, len(d.commands))
		}
	}
}

// A patch that lies in streaks, such as glue, is no thread: other streaks run
// close beside each of them.
func TestStreaksAreNoThread(t *testing.T) {
	at := 40.0
	clean := sheetPicture(t, sheetLines["textured"], 0, 0, false)
	streaks := clean

	for i := range 5 {
		streaks = withStrip(t, streaks, 1100, 600+12*float64(i), 1220, 600+12*float64(i), 3, orange)
	}

	fine := threadGrid.apart(threadGrid.blocks(placedPicture(clean, &at)), threadGrid.blocks(placedPicture(streaks, &at)))
	differs := threadGrid.over(fine, threadContrast, nil)

	inside := func(keep []bool) (n int) {
		for i, on := range keep {
			if y := i / threadGrid.w * threadGrid.size; on && y > 604 && y < 640 {
				n++
			}
		}

		return n
	}

	if inside(differs) == 0 {
		t.Fatal("the streaks are not seen at all; this test shows nothing")
	}

	if n := inside(scrapThreads(threadGrid, differs)); n != 0 {
		t.Fatalf("%d blocks of the patch count as a thread", n)
	}
}

// What a person keeps as a reference is not reported again, and a look does
// not call a bed known that shows something new.
func TestAKeptScrapIsKnown(t *testing.T) {
	clean := sheetPicture(t, sheetLines["textured"], 0, 0, false)
	glue := withStrip(t, clean, 700, 300, 900, 190, 14, color.RGBA{200, 205, 210, 255})

	g, _, camera := scrapGuard(t, actionWarn, clean)
	camera.frames = [][]byte{glue}

	if l, err := g.lookAt(context.Background(), testDevice); err != nil || l.Known || l.Scraps == nil {
		t.Fatalf("look = %+v, %v; want something new", l, err)
	}

	rememberPicture(t, g, glue)

	if l, err := g.lookAt(context.Background(), testDevice); err != nil || !l.Known || l.Scraps != nil {
		t.Fatalf("look = %+v, %v; want a known bed", l, err)
	}

	for _, frame := range [][]byte{glue, clean} {
		camera.frames = [][]byte{frame}
		if c := g.check(context.Background(), testDevice, "test", ""); c.Outcome != outcomePass {
			t.Fatalf("a kept picture gives %+v", c)
		}
	}
}

// Without the proof that the sheet is at its place nothing is looked for.
func TestNoScrapsWithoutAKnownPlace(t *testing.T) {
	worn := sheetPicture(t, sheetLines["textured"], 0, 20, false)
	g, _, camera := scrapGuard(t, actionWarn, worn)
	camera.frames = [][]byte{withStrip(t, worn, 1110, 530, 1182, 750, 9, orange)}

	if c := g.check(context.Background(), testDevice, "test", ""); c.Scraps != nil || c.Outcome != outcomePass {
		t.Fatalf("check = %+v, want no finding", c)
	}
}

// The purge line is reported as what it is, not a second time as a scrap.
func TestThePurgeLineIsNoScrap(t *testing.T) {
	at := 40.0
	clean := frontPicture(t, 1, nil)
	line := frontPicture(t, 1, purge(0, 13, darkFilament))

	mark := findPurgeLine(line, [][]byte{clean}, &at)
	if mark == nil {
		t.Fatal("no purge line")
	}

	if got := findScraps(line, [][]byte{clean}, &at, nil); got == nil {
		t.Fatal("the line is not seen in blocks; this test shows nothing")
	}

	if got := findScraps(line, [][]byte{clean}, &at, mark); got != nil {
		t.Fatalf("the purge line is also a scrap: %d marks", len(got))
	}
}

func TestLightAndAShiftAreNoScrap(t *testing.T) {
	at := 40.0
	clean := frontPicture(t, 1, nil)

	if got := findScraps(frontPicture(t, 0.7, nil), [][]byte{clean}, &at, nil); got != nil {
		t.Errorf("dimmer light gives %d marks", len(got))
	}

	img, err := jpeg.Decode(bytes.NewReader(clean))
	if err != nil {
		t.Fatal(err)
	}

	moved := image.NewRGBA(img.Bounds())
	draw.Draw(moved, moved.Bounds(), img, image.Pt(-4, -4), draw.Src)

	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, moved, &jpeg.Options{Quality: 88}); err != nil {
		t.Fatal(err)
	}

	if got := findScraps(buf.Bytes(), [][]byte{clean}, &at, nil); got != nil {
		t.Errorf("a picture moved by 4 pixels gives %d marks", len(got))
	}

	for _, c := range [][][]byte{nil, {[]byte("x")}} {
		if got := findScraps(clean, c, &at, nil); got != nil {
			t.Errorf("no usable reference gives %d marks", len(got))
		}
	}

	if got := findScraps([]byte("x"), [][]byte{clean}, &at, nil); got != nil {
		t.Errorf("no picture gives %d marks", len(got))
	}
}
