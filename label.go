package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"slices"
	"strings"
)

// Prusa prints what a sheet is along its rear edge, in letters of one width,
// centred, always at the same place. On a CORE One with the Buddy3D camera in
// its own mount and the bed at the height of the check, that line is always
// at the same place in the picture as well.
//
// So nothing has to read letters: the words alone tell the sheets apart. For
// every known line it is known where a letter has to be and where a gap. A
// line counts as read only when every letter is brighter than every gap. A
// worn, covered or unknown print, or another camera position, reads as "".

// sheetLines are the prints, by the type the tab names.
var sheetLines = map[string]string{
	"smooth":   "SMOOTH PEI SHEET by Prusa3D.com",
	"textured": "TEXTURED POWDER-COATED SHEET by Prusa3D.com",
	"satin":    "SATIN POWDER-COATED SHEET by Prusa3D.com",
	"pp":       "PP POWDER-COATED SHEET by Prusa3D.com",
	"pa":       "PA NYLON POWDER-COATED SHEET by Prusa3D.com",
}

const (
	// labelHeight is the bed height, in mm, for which labelPath holds.
	labelHeight = 40.0
	// labelCells is the length of the longest line, in letters.
	labelCells = 43
	// labelSteps is how many samples one letter gets along the line.
	labelSteps = 8
	// labelAlong is how far the line may be moved along itself, in samples: a
	// camera that was taken off and put back. It stays below one letter,
	// because the lines differ by one and a half letters and more: TEXTURED
	// with its first letters worn off would read as SATIN further along.
	labelAlong = 6
	// labelAcross is the same across the line, in thousandths of the width.
	labelAcross = 5
	// labelClear is how far the darkest letter has to be above the brightest
	// gap, as a share of the usual distance of the two.
	labelClear = 0.25
	// labelContrast is the least usual distance, in brightness steps.
	labelContrast = 25.0
)

// labelPath is the middle of the longest line at its start, middle and end,
// in shares of the picture width and height, measured on a CORE One.
var labelPath = [3][2]float64{{0.2600, 0.2169}, {0.3657, 0.1098}, {0.4587, 0.0316}}

// readLabel answers the type of the sheet in the picture, "" when its print
// cannot be read. z is the bed height the picture was taken at.
func readLabel(data []byte, z *float64) string {
	if z == nil || !atHeight(*z, labelHeight) {
		return ""
	}

	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1280 || config.Width*config.Height > maxPixels ||
		math.Abs(float64(config.Width)/float64(config.Height)-16.0/9) > 0.01 {
		return ""
	}

	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}

	// The best place of each type; the types compete.
	clear := map[string]float64{}

	for across := -labelAcross; across <= labelAcross; across++ {
		for along := -labelAlong; along <= labelAlong; along++ {
			ink := labelInk(img, float64(along)/labelSteps, float64(across)/1000)
			for kind, line := range sheetLines {
				clear[kind] = max(clear[kind], lineClear(ink, line))
			}
		}
	}

	best, second, kind := 0.0, 0.0, ""

	for k, c := range clear {
		switch {
		case c > best:
			best, second, kind = c, best, k
		case c > second:
			second = c
		}
	}

	if best < labelClear || best-second < labelClear/2 {
		return ""
	}

	return kind
}

// labelInk is the brightness along the line, labelSteps samples a letter,
// averaged over the height of the letters. The line is looked for along
// letters further on and across, in shares of the width, below its place.
func labelInk(img image.Image, along, across float64) []float64 {
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	ink := make([]float64, labelCells*labelSteps)

	at := func(u float64) (x, y float64) {
		t := u / labelCells
		k := [3]float64{(1 - t) * (1 - 2*t), 4 * t * (1 - t), t * (2*t - 1)}

		for i, p := range labelPath {
			x += k[i] * p[0] * w
			y += k[i] * p[1] * h
		}

		return x, y
	}

	// Letters are about 0.0057 of the width high; the line of the print area
	// runs close below them.
	const rows = 7

	half := 0.0018 * w

	for i := range ink {
		u := (float64(i)+0.5)/labelSteps + along
		x, y := at(u)
		x1, y1 := at(u + 0.1)
		length := math.Hypot(x1-x, y1-y)
		nx, ny := -(y1-y)/length, (x1-x)/length

		for r := range rows {
			v := across*w + half*(2*float64(r)/(rows-1)-1)
			px := b.Min.X + int(math.Round(x+v*nx))
			py := b.Min.Y + int(math.Round(y+v*ny))

			if !image.Pt(px, py).In(b) {
				continue
			}

			red, green, blue, _ := img.At(px, py).RGBA()
			ink[i] += luma([3]float64{float64(red), float64(green), float64(blue)}) / 257 / rows
		}
	}

	return ink
}

// lineClear is how clearly the line is there: the darkest letter over the
// brightest gap, as a share of the usual distance; 0 when it is not.
func lineClear(ink []float64, line string) float64 {
	// A shorter line is centred, so it can start in the middle of a letter.
	start := (labelCells - len(line)) * labelSteps / 2

	var letters, gaps []float64

	cell := func(i int) (float64, bool) {
		from := start + i*labelSteps
		if from < 0 || from+labelSteps > len(ink) {
			return 0, false
		}

		// The edges of a cell belong to its neighbours as well.
		var sum float64
		for _, v := range ink[from+1 : from+labelSteps-1] {
			sum += v
		}

		return sum / (labelSteps - 2), true
	}

	for i := -labelCells; i < 2*labelCells; i++ {
		v, inside := cell(i)

		switch {
		case !inside:
		case i < 0 || i >= len(line) || line[i] == ' ':
			gaps = append(gaps, v)
		case strings.IndexByte("-.", line[i]) < 0: // too little ink to count
			letters = append(letters, v)
		}
	}

	slices.Sort(letters)
	slices.Sort(gaps)

	usual := letters[len(letters)/2] - gaps[len(gaps)/2]
	if usual < labelContrast {
		return 0
	}

	return max(0, (letters[0]-gaps[len(gaps)-1])/usual)
}
