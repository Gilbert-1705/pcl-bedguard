package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// paintPurge draws the first parts centimetres of the purge line, shift
// pixels beside its place.
func paintPurge(img draw.Image, shift float64, parts int, half float64, c [3]uint8) {
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	x0, y0 := purgeStart[0]*w, purgeStart[1]*h
	dx, dy := purgeEnd[0]*w-x0, purgeEnd[1]*h-y0
	length := math.Hypot(dx, dy)

	for s := 0.0; s <= length*float64(parts)/purgeParts; s += 0.5 {
		for v := -half; v <= half; v += 0.5 {
			img.Set(int(math.Round(x0+dx*s/length-dy/length*(v+shift))),
				int(math.Round(y0+dy*s/length+dx/length*(v+shift))), color.RGBA{c[0], c[1], c[2], 255})
		}
	}
}

// frontPicture is a gold sheet with white print and a dark edge where the
// purge line runs. dim is the light, paint adds to it.
func frontPicture(t *testing.T, dim float64, paint func(*image.RGBA)) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for y := range 1080 {
		for x := range 1920 {
			grain := float64((x*7+y*13)%23) - 11
			// Beyond the front edge of the sheet it is dark.
			beyond := 232*float64(x-1417)+164*float64(y-588) > 284*30

			c := [3]float64{190 + grain, 175 + grain, 140 + grain}
			if beyond {
				c = [3]float64{30, 30, 32}
			} else if (x/24+y/24)%5 == 0 {
				c = [3]float64{245, 245, 245}
			}

			img.Set(x, y, color.RGBA{uint8(c[0] * dim), uint8(c[1] * dim), uint8(c[2] * dim), 255})
		}
	}

	if paint != nil {
		paint(img)
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
		t.Fatal(err)
	}

	return out.Bytes()
}

var darkFilament = [3]uint8{35, 38, 45}

func purge(shift float64, parts int, c [3]uint8) func(*image.RGBA) {
	return func(img *image.RGBA) { paintPurge(img, shift, parts, 4.5, c) }
}

func TestThePurgeLineIsFound(t *testing.T) {
	at := 40.0
	clean := frontPicture(t, 1, nil)

	for name, picture := range map[string][]byte{
		"the long line":        frontPicture(t, 1, purge(0, 13, darkFilament)),
		"the short line":       frontPicture(t, 1, purge(0, 5, darkFilament)),
		"beside its place":     frontPicture(t, 1, purge(7, 13, darkFilament)),
		"on the other side":    frontPicture(t, 1, purge(-7, 13, darkFilament)),
		"in dimmer light":      frontPicture(t, 0.7, purge(0, 13, [3]uint8{25, 27, 32})),
		"with orange filament": frontPicture(t, 1, purge(0, 13, [3]uint8{235, 110, 20})),
	} {
		if findPurgeLine(picture, [][]byte{clean}, &at) == nil {
			t.Errorf("%s was not found", name)
		}
	}

	short := findPurgeLine(frontPicture(t, 1, purge(0, 5, darkFilament)), [][]byte{clean}, &at)
	if short == nil || short.X1 != 82.3 || short.X2 < 78 || short.X2 > 80 {
		t.Errorf("the short line is marked at %+v", short)
	}
}

func TestWhatIsNoPurgeLine(t *testing.T) {
	at, elsewhere := 40.0, 48.75
	clean := frontPicture(t, 1, nil)
	line := frontPicture(t, 1, purge(0, 13, darkFilament))

	box := func(x0, y0, x1, y1 int) func(*image.RGBA) {
		return func(img *image.RGBA) {
			draw.Draw(img, image.Rect(x0, y0, x1, y1), image.NewUniform(color.RGBA{30, 30, 30, 255}), image.Point{}, draw.Src)
		}
	}

	for name, got := range map[string]*purgeMark{
		"a clean sheet":         findPurgeLine(frontPicture(t, 1, nil), [][]byte{clean}, &at),
		"dimmer light":          findPurgeLine(frontPicture(t, 0.6, nil), [][]byte{clean}, &at),
		"a short rest":          findPurgeLine(frontPicture(t, 1, purge(0, 3, darkFilament)), [][]byte{clean}, &at),
		"a line far off":        findPurgeLine(frontPicture(t, 1, purge(-40, 13, darkFilament)), [][]byte{clean}, &at),
		"a part on the sheet":   findPurgeLine(frontPicture(t, 1, box(1430, 380, 1560, 560)), [][]byte{clean}, &at),
		"everything covered":    findPurgeLine(frontPicture(t, 1, box(1300, 300, 1700, 700)), [][]byte{clean}, &at),
		"a line in a reference": findPurgeLine(line, [][]byte{clean, line}, &at),
		"no reference":          findPurgeLine(line, nil, &at),
		"another height":        findPurgeLine(line, [][]byte{clean}, &elsewhere),
		"no height":             findPurgeLine(line, [][]byte{clean}, nil),
		"no picture":            findPurgeLine([]byte("x"), [][]byte{clean}, &at),
		"an unusable reference": findPurgeLine(line, [][]byte{[]byte("x")}, &at),
		"a picture of a scene":  findPurgeLine(scene{sheet: true}.jpeg(t), [][]byte{clean}, &at),
	} {
		if got != nil {
			t.Errorf("%s counts as a purge line: %+v", name, got)
		}
	}
}

// bedAt is the test printer with its bed at z.
func bedAt(z string) deviceapi.Device {
	return deviceapi.Device{ID: testDevice, Name: "Core One",
		State: map[string]json.RawMessage{"/axis/z": json.RawMessage(z), "/state": json.RawMessage(`"IDLE"`)}}
}

// The cells look only at region and pass; the line fails the check alone.
func TestAPurgeLineFailsTheCheckAlone(t *testing.T) {
	for _, action := range []string{actionWarn, actionPause} {
		camera := &fakeCamera{frames: [][]byte{frontPicture(t, 1, purge(0, 13, darkFilament))}}
		g, d := newTestGuard(t, action, camera)
		d.items = []deviceapi.Device{bedAt("40")}
		g.settings.region = rect{X: 10, Y: 60, W: 60, H: 35} // the line is not in it
		z := 40.0

		if err := g.remember(testDevice, reference{Name: "Textured", Z: &z, At: time.Now()}, frontPicture(t, 1, nil)); err != nil {
			t.Fatal(err)
		}

		c := g.check(context.Background(), testDevice, "print", "")
		if c.Purge == nil || c.Outcome != outcomeFail || c.Result == nil || !c.Result.Pass {
			t.Fatalf("%s: check = %+v, want one that fails for the line alone", action, c)
		}

		if want := map[string]int{actionWarn: 0, actionPause: 1}[action]; len(d.commands) != want {
			t.Errorf("%s: %d commands, want %d", action, len(d.commands), want)
		}

		if c = g.check(context.Background(), testDevice, "test", ""); c.Done != doneNothing {
			t.Errorf("%s: a check by hand did %s", action, c.Done)
		}

		camera.frames = [][]byte{frontPicture(t, 1, nil)}
		if c = g.check(context.Background(), testDevice, "print", ""); c.Outcome != outcomePass || c.Purge != nil {
			t.Errorf("%s: a clean sheet gives %+v", action, c)
		}
	}
}

func TestALookSaysThatALineIsThere(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{frontPicture(t, 1, purge(0, 13, darkFilament))}}
	g, d := newTestGuard(t, actionWarn, camera)
	d.items = []deviceapi.Device{bedAt("40")}
	z := 40.0

	if err := g.remember(testDevice, reference{Name: "Textured", Z: &z, At: time.Now()}, frontPicture(t, 1, nil)); err != nil {
		t.Fatal(err)
	}

	if seen, err := g.lookAt(context.Background(), testDevice); err != nil || seen.Purge == nil {
		t.Fatalf("look = %+v, %v; want the line", seen, err)
	}
}
