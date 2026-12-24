package main

import (
	"image"
	"math"
)

// A cell of the comparison averages over some 100 × 135 pixels. A strip of
// filament or another small scrap is lost in it, although it is plain to see.
// So a sheet that passes is looked at once more, in small blocks.
//
// The grain of the sheet, the light and glue change single blocks. A scrap
// changes many of them next to each other. It counts only when no reference
// shows it at that place.

const (
	// scrapW and scrapH cut the picture into blocks, 8 × 8 pixels of a picture
	// of 1920 × 1080: about 4 mm at the front of the sheet, more at the rear.
	scrapW = 240
	scrapH = 135
	// scrapContrast is the least difference from every reference, in brightness
	// steps of the channel that differs most.
	scrapContrast = 40.0
	// scrapLeast is how many blocks have to hang together. Measured on a CORE
	// One: 50 to 53 for a dark strip of filament in the middle, up to 13 for
	// glue that a reference does not show, 0 between two kinds of sheet.
	scrapLeast = 16
	// scrapSlack is how many blocks a picture may be shifted against the
	// reference.
	scrapSlack = 1
	// scrapAround is how far around a block the light is measured, in blocks.
	scrapAround = 8
	// scrapPurge is how far beside the purge line, in pixels of a picture 1920
	// wide, blocks belong to it once it was found.
	scrapPurge = 30.0
)

// scrapMark is one part of a scrap, in percent of the picture, for the tab.
type scrapMark struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// scrapBlocks are the mean colours of the blocks.
type scrapBlocks [scrapW * scrapH][3]float64

// scrapSheet says which blocks show the sheet, scrapNear which ones are read:
// those and their neighbours.
var scrapSheet, scrapNear = func() (sheet, near [scrapW * scrapH]bool) {
	for i := range sheet {
		x, y := (float64(i%scrapW)+0.5)*1920/scrapW, (float64(i/scrapW)+0.5)*1080/scrapH

		for _, area := range sheetAreas {
			sheet[i] = sheet[i] || within(area, x, y)
		}
	}

	for i := range sheet {
		if sheet[i] {
			around(i, scrapSlack, func(j int) { near[j] = true })
		}
	}

	return sheet, near
}()

// around calls do for every block at most by away from block i.
func around(i, by int, do func(j int)) {
	x, y := i%scrapW, i/scrapW

	for v := max(0, y-by); v <= min(scrapH-1, y+by); v++ {
		for u := max(0, x-by); u <= min(scrapW-1, x+by); u++ {
			do(v*scrapW + u)
		}
	}
}

// findScraps answers where something small lies on the sheet in current that
// none of the references shows, nil when there is nothing. The caller makes
// sure that the sheet is at its known place (reference.showsPlace). z is the
// bed height the picture was taken at, purge the purge line already found.
func findScraps(current []byte, references [][]byte, z *float64, purge *purgeMark) []scrapMark {
	img := placedPicture(current, z)
	if img == nil {
		return nil
	}

	var (
		blocks = scrapBlocksOf(img)
		apart  *[scrapW * scrapH]float64
	)

	for _, data := range references {
		ref := placedPicture(data, z)
		if ref == nil {
			continue
		}

		reference := scrapBlocksOf(ref)
		d := scrapApart(reference, blocks)

		if apart == nil {
			apart = d

			continue
		}

		for i := range apart {
			apart[i] = min(apart[i], d[i])
		}
	}

	if apart == nil {
		return nil
	}

	var differs [scrapW * scrapH]bool
	for i := range differs {
		differs[i] = apart[i] > scrapContrast && !(purge != nil && besidePurge(i))
	}

	return scrapMarks(&differs)
}

// scrapBlocksOf averages the blocks that are needed.
func scrapBlocksOf(img image.Image) *scrapBlocks {
	var out scrapBlocks

	b := img.Bounds()

	for i := range out {
		if !scrapNear[i] {
			continue
		}

		x0, x1 := i%scrapW*b.Dx()/scrapW, (i%scrapW+1)*b.Dx()/scrapW
		y0, y1 := i/scrapW*b.Dy()/scrapH, (i/scrapW+1)*b.Dy()/scrapH

		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				red, green, blue, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				out[i][0] += float64(red) / 257
				out[i][1] += float64(green) / 257
				out[i][2] += float64(blue) / 257
			}
		}

		for c := range out[i] {
			out[i][c] /= float64((x1 - x0) * (y1 - y0))
		}
	}

	return &out
}

// scrapApart is how far each block of the sheet is from the reference, after
// the light around it was matched.
func scrapApart(reference, current *scrapBlocks) *[scrapW * scrapH]float64 {
	var out [scrapW * scrapH]float64

	for i := range out {
		if !scrapSheet[i] {
			continue
		}

		var want, have, gains [3]float64

		around(i, scrapAround, func(j int) {
			if scrapSheet[j] {
				for c := range want {
					want[c] += reference[j][c]
					have[c] += current[j][c]
				}
			}
		})

		for c := range gains {
			gains[c] = min(max(want[c]/max(have[c], 1), 1/maxGain), maxGain)
		}

		// A picture may be shifted by a part of a block, so an edge may have any
		// colour between those of the blocks around it.
		low, high := reference[i], reference[i]

		around(i, scrapSlack, func(j int) {
			for c := range low {
				low[c], high[c] = min(low[c], reference[j][c]), max(high[c], reference[j][c])
			}
		})

		for c, v := range current[i] {
			out[i] = max(out[i], low[c]-gains[c]*v, gains[c]*v-high[c])
		}
	}

	return &out
}

// besidePurge reports whether a block lies on the place of the purge line.
func besidePurge(i int) bool {
	x, y := (float64(i%scrapW)+0.5)*1920/scrapW, (float64(i/scrapW)+0.5)*1080/scrapH
	x0, y0 := purgeStart[0]*1920, purgeStart[1]*1080
	dx, dy := purgeEnd[0]*1920-x0, purgeEnd[1]*1080-y0
	along := min(max(((x-x0)*dx+(y-y0)*dy)/(dx*dx+dy*dy), 0), 1)

	return math.Hypot(x-x0-along*dx, y-y0-along*dy) <= scrapPurge
}

// scrapMarks collects the blocks that hang together in large enough groups,
// each row of them as one mark.
func scrapMarks(differs *[scrapW * scrapH]bool) []scrapMark {
	var keep, seen [scrapW * scrapH]bool

	for i := range differs {
		if !differs[i] || seen[i] {
			continue
		}

		group := []int{i}
		seen[i] = true

		for at := 0; at < len(group); at++ {
			around(group[at], 1, func(j int) {
				if differs[j] && !seen[j] {
					seen[j] = true
					group = append(group, j)
				}
			})
		}

		if len(group) >= scrapLeast {
			for _, j := range group {
				keep[j] = true
			}
		}
	}

	var out []scrapMark

	for y := range scrapH {
		for x := 0; x < scrapW; x++ {
			from := x
			for x < scrapW && keep[y*scrapW+x] {
				x++
			}

			if x > from {
				out = append(out, scrapMark{X: 100 * float64(from) / scrapW, Y: 100 * float64(y) / scrapH,
					W: 100 * float64(x-from) / scrapW, H: 100.0 / scrapH})
			}
		}
	}

	return out
}
