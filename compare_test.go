package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"
)

// scene draws a synthetic camera picture: a background, a bed from 20 % to
// 80 % of the width and 30 % to 90 % of the height, and what lies on it.
type scene struct {
	sheet     bool    // a textured sheet covers the bed
	bright    float64 // light factor, 1 is normal
	stain     bool    // glue on the sheet, on one side only
	satin     bool    // another sheet: smooth and darker
	part      bool    // a part lies on the sheet
	orange    bool    // that part is orange and as bright as the sheet
	head      bool    // the print head hangs over the left of the bed
	noiseSeed uint64
}

func (s scene) jpeg(t *testing.T) []byte {
	t.Helper()

	const w, h = 640, 480

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	rng := rand.New(rand.NewPCG(s.noiseSeed, 7))

	light := s.bright
	if light == 0 {
		light = 1
	}

	for y := range h {
		for x := range w {
			v := 60.0 // housing

			inBed := x >= w*20/100 && x < w*80/100 && y >= h*30/100 && y < h*90/100
			switch {
			case inBed && s.sheet:
				// A gold sheet with a fine texture.
				v = 150 + 10*float64((x/3+y/3)%2)
			case inBed:
				// A dark bed with big white letters across it.
				v = 25
				if (y-h*45/100)/30 == 0 && y >= h*45/100 && (x/18)%2 == 0 && x > w*25/100 && x < w*75/100 {
					v = 230
				}
			}

			if s.satin && inBed {
				v = 110
				if y < h*36/100 && (x/12)%2 == 0 {
					v = 160 // the print along its edge
				}
			}

			if s.stain && x >= w*25/100 && x < w*34/100 && y >= h*70/100 && y < h*82/100 {
				v = 100
			}

			if s.part && x >= w*55/100 && x < w*65/100 && y >= h*60/100 && y < h*72/100 {
				v = 220
			}

			if s.head && x >= w*15/100 && x < w*35/100 && y >= h*20/100 && y < h*55/100 {
				v = 10
			}

			v = v*light + rng.NormFloat64()*3
			v = min(max(v, 0), 255)
			c := color.RGBA{uint8(v), uint8(v * 0.9), uint8(v * 0.6), 255}
			if s.orange && x >= w*55/100 && x < w*65/100 && y >= h*60/100 && y < h*72/100 {
				// 0.299 R + 0.587 G + 0.114 B is that of the sheet, about 139.
				c = color.RGBA{235, 113, 22, 255}
			}

			img.Set(x, y, c)
		}
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}

	return out.Bytes()
}

func defaultOptions(t *testing.T) compareOptions {
	t.Helper()

	s := Settings{Action: "warn", Region: "20,30,60,60", Tolerance: 2, Sensitivity: 50, Frames: 4}
	if err := s.check(); err != nil {
		t.Fatal(err)
	}

	return s.compareOptions()
}

func compareScenes(t *testing.T, ref, cur scene) Result {
	t.Helper()

	opts := defaultOptions(t)

	a, err := thumbnail(ref.jpeg(t), opts.Region)
	if err != nil {
		t.Fatal(err)
	}

	b, err := thumbnail(cur.jpeg(t), opts.Region)
	if err != nil {
		t.Fatal(err)
	}

	res, err := compare(a, b, opts)
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("%.1f %% of the bed changed", res.Changed)

	return res
}

func TestTheSameEmptySheetPasses(t *testing.T) {
	res := compareScenes(t, scene{sheet: true, noiseSeed: 1}, scene{sheet: true, noiseSeed: 2})
	if !res.Pass || res.Changed != 0 {
		t.Fatalf("an unchanged bed failed: %+v", res.Changed)
	}
}

func TestOtherLightPasses(t *testing.T) {
	res := compareScenes(t, scene{sheet: true, noiseSeed: 1}, scene{sheet: true, bright: 0.6, noiseSeed: 2})
	if !res.Pass {
		t.Fatalf("a darker chamber light failed the check: %.1f %% changed", res.Changed)
	}
}

func TestAMissingSheetFails(t *testing.T) {
	res := compareScenes(t, scene{sheet: true, noiseSeed: 1}, scene{sheet: false, noiseSeed: 2})
	if res.Pass || res.Changed < 50 {
		t.Fatalf("a bare bed passed or barely differed: %.1f %% changed", res.Changed)
	}
}

func TestAPartOnTheSheetFails(t *testing.T) {
	res := compareScenes(t, scene{sheet: true, noiseSeed: 1}, scene{sheet: true, part: true, noiseSeed: 2})
	if res.Pass {
		t.Fatalf("a part on the sheet passed: %.1f %% changed", res.Changed)
	}
}

func TestAFlatPictureIsRefused(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 320, 240))

	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := thumbnail(out.Bytes(), full); err == nil {
		t.Fatal("a black picture was accepted")
	}
}

func TestNotAJPEGIsRefused(t *testing.T) {
	if _, err := thumbnail([]byte("not a picture"), full); err == nil {
		t.Fatal("text was accepted as a picture")
	}
}

func TestAnotherShapeIsRefused(t *testing.T) {
	opts := defaultOptions(t)

	a, err := thumbnail(scene{sheet: true}.jpeg(t), opts.Region)
	if err != nil {
		t.Fatal(err)
	}

	wide := image.NewRGBA(image.Rect(0, 0, 960, 400))
	for y := range 400 {
		for x := range 960 {
			wide.Set(x, y, color.Gray{uint8((x + y) % 255)})
		}
	}

	var out bytes.Buffer
	if err = jpeg.Encode(&out, wide, nil); err != nil {
		t.Fatal(err)
	}

	b, err := thumbnail(out.Bytes(), opts.Region)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = compare(a, b, opts); err == nil {
		t.Fatal("pictures of different shape were compared")
	}
}
