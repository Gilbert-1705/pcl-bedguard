package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
)

// A CORE One wipes its nozzle before every print with one line along the front
// edge of the sheet, always at the same place: 13 cm with an MMU, the first
// 5 cm of them without. Left on the sheet, the next print wipes right over it.
//
// The comparison in cells does not see it: the line is about 9 pixels wide in
// a picture of 1920, a cell averages over some 100 × 135. So this place gets a
// look of its own, in a narrow band along the line, whatever region says.
// Averaged along the line, one centimetre at a time, the grain of the sheet
// goes away and the line stays.

const (
	// purgeParts is the length of the line in parts of one centimetre.
	purgeParts = 13
	// purgeSteps is how many samples are averaged along one part.
	purgeSteps = 12
	// purgeBand is how far the band goes to each side of the line. This and the
	// next widths are in pixels of a picture 1920 wide.
	purgeBand = 20
	// purgeSearch is how far from its place the middle of the line is looked for.
	purgeSearch = 10
	// purgeSlack is how far a picture may be shifted against the reference
	// without the edges of the print on the sheet counting as a difference.
	purgeSlack = 2
	// purgeContrast is the least difference from the reference, in brightness
	// steps. Measured: 82 to 174 with a dark line, up to 18 without one, up to
	// 38 with the picture shifted by 4 pixels.
	purgeContrast = 25.0
	// purgeClear is how many times stronger the line has to be than what is
	// beside it. A head, a gantry or a missing sheet changes both.
	purgeClear = 5.0
	// purgeRun is how many parts in a row have to show the line.
	purgeRun = 4
	// purgeBend is how far the line may move sideways from part to part.
	purgeBend = 3
)

// purgeStart and purgeEnd are the ends of the long line, in shares of the
// picture width and height, measured on a CORE One.
var (
	purgeStart = [2]float64{1581.0 / 1920, 356.0 / 1080}
	purgeEnd   = [2]float64{1417.0 / 1920, 588.0 / 1080}
)

// purgeMark is where the line was found, in percent of the picture, for the tab.
type purgeMark struct {
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
	X2 float64 `json:"x2"`
	Y2 float64 `json:"y2"`
}

// purgeStrip is the band along the line: for every part the mean colour at
// each distance from it.
type purgeStrip [purgeParts][2*purgeBand + 1][3]float64

// findPurgeLine answers where a purge line lies on the sheet in current, nil
// when there is none or it cannot be told. It counts only when it is in none
// of the references. z is the bed height the picture was taken at.
func findPurgeLine(current []byte, references [][]byte, z *float64) *purgeMark {
	img := placedPicture(current, z)
	if img == nil {
		return nil
	}

	var (
		strip = purgeStripOf(img)
		found *purgeMark
	)

	for _, data := range references {
		ref := placedPicture(data, z)
		if ref == nil {
			continue
		}

		reference := purgeStripOf(ref)

		from, to, ok := purgeIn(&reference, &strip)
		if !ok {
			return nil
		}

		place := func(part int) (x, y float64) {
			u := float64(part) / purgeParts

			return math.Round(1000*(purgeStart[0]+(purgeEnd[0]-purgeStart[0])*u)) / 10,
				math.Round(1000*(purgeStart[1]+(purgeEnd[1]-purgeStart[1])*u)) / 10
		}

		found = &purgeMark{}
		found.X1, found.Y1 = place(from)
		found.X2, found.Y2 = place(to)
	}

	return found
}

// placedPicture decodes a picture in which the places on the sheet are known:
// 16:9, not too small, with the bed at the height they were measured at. It
// answers nil for any other.
func placedPicture(data []byte, z *float64) image.Image {
	if z == nil || !atHeight(*z, labelHeight) {
		return nil
	}

	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1280 || config.Width*config.Height > maxPixels ||
		math.Abs(float64(config.Width)/float64(config.Height)-16.0/9) > 0.01 {
		return nil
	}

	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}

	return img
}

func purgeStripOf(img image.Image) purgeStrip {
	var strip purgeStrip

	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	x0, y0 := purgeStart[0]*w, purgeStart[1]*h
	dx, dy := purgeEnd[0]*w-x0, purgeEnd[1]*h-y0
	length := math.Hypot(dx, dy)
	nx, ny := -dy/length*w/1920, dx/length*w/1920

	for part := range strip {
		for i := range strip[part] {
			across := float64(i - purgeBand)

			for step := range purgeSteps {
				u := (float64(part) + (float64(step)+0.5)/purgeSteps) / purgeParts
				red, green, blue, _ := img.At(b.Min.X+int(math.Round(x0+dx*u+nx*across)),
					b.Min.Y+int(math.Round(y0+dy*u+ny*across))).RGBA()
				strip[part][i][0] += float64(red) / 257 / purgeSteps
				strip[part][i][1] += float64(green) / 257 / purgeSteps
				strip[part][i][2] += float64(blue) / 257 / purgeSteps
			}
		}
	}

	return strip
}

// purgeIn looks for a line in current that is not in reference and answers
// the longest run of parts that show it.
func purgeIn(reference, current *purgeStrip) (from, to int, ok bool) {
	start, last := -1, 0

	for part := range purgeParts {
		at, seen := purgePart(&reference[part], &current[part])

		switch {
		case !seen:
			start = -1

			continue
		case start < 0 || max(at-last, last-at) > purgeBend:
			start = part
		}

		last = at

		if part+1-start > to-from {
			from, to = start, part+1
		}
	}

	return from, to, to-from >= purgeRun
}

// purgePart answers whether one part shows the line, and how far from its place.
func purgePart(reference, current *[2*purgeBand + 1][3]float64) (at int, seen bool) {
	// What lies beside the line has to look alike, so it sets the light.
	var gains [3]float64

	for c := range gains {
		var want, have float64

		for i := range reference {
			if i <= purgeBand-purgeSearch || i >= purgeBand+purgeSearch {
				want += reference[i][c]
				have += current[i][c]
			}
		}

		gains[c] = min(max(want/max(have, 1), 1/maxGain), maxGain)
	}

	var apart [2*purgeBand + 1]float64

	for i := range apart {
		apart[i] = math.Inf(1)

		for j := max(0, i-purgeSlack); j <= min(len(apart)-1, i+purgeSlack); j++ {
			apart[i] = min(apart[i], difference(reference[j], current[i], gains))
		}
	}

	// The line is wider than the five pixels averaged here.
	var most float64

	for v := -purgeSearch; v <= purgeSearch; v++ {
		var sum float64
		for e := -2; e <= 2; e++ {
			sum += apart[purgeBand+v+e] / 5
		}

		if sum > most {
			most, at = sum, v
		}
	}

	var (
		beside float64
		n      int
	)

	for i, d := range apart {
		if off := max(i-purgeBand-at, purgeBand+at-i); off >= 8 && off <= 14 {
			beside += d
			n++
		}
	}

	return at, most >= purgeContrast && most >= purgeClear*beside/float64(n)
}
