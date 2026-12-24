package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"slices"
)

// The bed is compared as a small colour picture, thumbW × thumbH pixels, cut
// into gridW × gridH cells. A cell differs from the reference when its pixels
// differ by more than CellThreshold steps (0..255) on average, in the colour
// channel that differs most: an orange part is as bright as a gold sheet, so
// brightness alone would not see it.
// Before that, the current picture is brought to the mean brightness of the
// reference, so a dimmer or brighter chamber light does not fail the check.
// That correction is limited to the factor maxGain either way: a missing
// sheet makes the bed far darker than any change of light, and correcting it
// fully would hide exactly that.
const (
	thumbW = 96
	thumbH = 64
	gridW  = 12
	gridH  = 8
	cellW  = thumbW / gridW
	cellH  = thumbH / gridH
)

// scoreCells is how many of the worst cells make up Result.Score.
const scoreCells = 4

// maxGain is the largest brightness correction, as a factor either way.
const maxGain = 2.0

// maxTint is how much further one colour channel may be corrected than the
// brightness, as a factor either way. It takes out a small change of the
// camera's white balance.
const maxTint = 1.1

// maxPixels bounds the pictures decoded: 8192 × 8192.
const maxPixels = 8192 * 8192

// compareOptions are the numbers the comparison uses (Settings.compareOptions).
type compareOptions struct {
	Region        rect
	CellThreshold float64 // mean difference, in brightness steps 0..255, that makes a cell differ
	Tolerance     float64 // percent of the cells that may differ
	// Sheet limits the comparison to the sheet (sheet.go); nil compares the
	// whole region.
	Sheet *sheetMask
}

// Result is what one comparison found.
type Result struct {
	// Changed is the share of the bed that differs from the reference, in
	// percent of the cells.
	Changed float64 `json:"changed"`
	// Cells marks the differing cells row by row, gridW × gridH, for the tab.
	Cells []bool `json:"cells"`
	// GridW and GridH are the size of Cells.
	GridW int `json:"grid_w"`
	GridH int `json:"grid_h"`
	// Score is how strongly the cells that differ most do so, in brightness
	// steps: the mean of the worst scoreCells cells. It tells sheets apart
	// that all pass.
	Score float64 `json:"score"`
	// OnSheet is true when only the sheet was compared, not the whole region.
	OnSheet bool `json:"on_sheet,omitempty"`
	// Pass is true when Changed is within the tolerance.
	Pass bool `json:"pass"`
}

var (
	errNotJPEG    = errors.New("the picture is not a JPEG")
	errTooLarge   = errors.New("the picture is too large")
	errFlat       = errors.New("the picture is flat (one colour); the camera may be covered or dark")
	errSizeChange = errors.New("the picture has another shape than the reference; take the reference again")
)

// thumb is the small picture of the bed region.
type thumb struct {
	px     [thumbW * thumbH][3]float64 // red, green, blue, 0..255
	mean   float64                     // mean brightness, 0..255
	tint   [3]float64                  // mean of each channel
	aspect float64                     // width / height of the source picture
}

// thumbnail decodes a JPEG, cuts out region and scales it to thumbW × thumbH
// pixels by averaging.
func thumbnail(data []byte, region rect) (*thumb, error) {
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errNotJPEG
	}

	if config.Width <= 0 || config.Height <= 0 || config.Width*config.Height > maxPixels {
		return nil, errTooLarge
	}

	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errNotJPEG, err)
	}

	b := img.Bounds()
	x0 := b.Min.X + b.Dx()*region.X/100
	y0 := b.Min.Y + b.Dy()*region.Y/100
	x1 := b.Min.X + b.Dx()*(region.X+region.W)/100
	y1 := b.Min.Y + b.Dy()*(region.Y+region.H)/100

	if x1-x0 < thumbW || y1-y0 < thumbH {
		return nil, errors.New("the bed region is smaller than the comparison grid; widen region or use a larger picture")
	}

	t := &thumb{aspect: float64(b.Dx()) / float64(b.Dy())}

	var (
		sums   [thumbW * thumbH][3]float64
		counts [thumbW * thumbH]int
	)

	// Every second pixel in each direction is plenty for a 96 × 64 average.
	for y := y0; y < y1; y += 2 {
		ty := (y - y0) * thumbH / (y1 - y0)
		for x := x0; x < x1; x += 2 {
			tx := (x - x0) * thumbW / (x1 - x0)
			i := ty*thumbW + tx
			r, g, b, _ := img.At(x, y).RGBA()
			sums[i][0] += float64(r) / 257
			sums[i][1] += float64(g) / 257
			sums[i][2] += float64(b) / 257
			counts[i]++
		}
	}

	for i := range sums {
		for c := range 3 {
			if counts[i] > 0 {
				t.px[i][c] = sums[i][c] / float64(counts[i])
			}

			t.tint[c] += t.px[i][c] / float64(len(t.px))
		}
	}

	mean := luma(t.tint)

	var variance float64
	for _, v := range t.px {
		variance += (luma(v) - mean) * (luma(v) - mean)
	}

	// A covered or switched-off camera gives one even colour.
	if math.Sqrt(variance/float64(len(t.px))) < 1 || mean < 2 {
		return nil, errFlat
	}

	t.mean = mean

	return t, nil
}

// luma is the brightness of a colour on the same 0..255 scale.
func luma(c [3]float64) float64 { return 0.299*c[0] + 0.587*c[1] + 0.114*c[2] }

// difference is how far two pixels are apart in the channel that differs most.
func difference(reference, current, gains [3]float64) float64 {
	var most float64
	for c := range 3 {
		most = max(most, math.Abs(reference[c]-gains[c]*current[c]))
	}

	return most
}

// compare measures how much of the bed in current differs from reference.
func compare(reference, current *thumb, opts compareOptions) (Result, error) {
	if math.Abs(reference.aspect-current.aspect) > 0.02 {
		return Result{}, errSizeChange
	}

	res := Result{Cells: make([]bool, gridW*gridH), GridW: gridW, GridH: gridH, OnSheet: opts.Sheet != nil}
	changed := 0
	means := make([]float64, 0, gridW*gridH)
	gain := min(max(reference.mean/current.mean, 1/maxGain), maxGain)

	var gains [3]float64
	for c := range 3 {
		gains[c] = min(max(reference.tint[c]/max(current.tint[c], 1), gain/maxTint), gain*maxTint)
	}

	for gy := range gridH {
		for gx := range gridW {
			var sum float64

			for y := gy * cellH; y < (gy+1)*cellH; y++ {
				for x := gx * cellW; x < (gx+1)*cellW; x++ {
					// Beside the sheet everything counts as alike, so a cell that
					// shows only a corner of it does not become more sensitive.
					if opts.Sheet != nil && !opts.Sheet[y*thumbW+x] {
						continue
					}

					sum += difference(reference.px[y*thumbW+x], current.px[y*thumbW+x], gains)
				}
			}

			means = append(means, sum/float64(cellW*cellH))

			if means[len(means)-1] > opts.CellThreshold {
				res.Cells[gy*gridW+gx] = true
				changed++
			}
		}
	}

	slices.Sort(means)

	for _, m := range means[len(means)-scoreCells:] {
		res.Score += m / scoreCells
	}

	res.Score = math.Round(100*res.Score) / 100
	res.Changed = math.Round(1000*float64(changed)/float64(gridW*gridH)) / 10
	res.Pass = res.Changed <= opts.Tolerance

	return res, nil
}
