package main

import (
	"image"
	"math"
)

// A cell of the comparison averages over some 100 × 135 pixels. A strip of
// filament or another small scrap is lost in it, although it is plain to see.
// So a sheet that passes is looked at twice more:
//
//   - in blocks of 8 pixels, for anything that changes many of them next to
//     each other (scrapGroups),
//   - in blocks of 4 pixels, for a thin thread: weaker, but in a line, with
//     nothing beside it (scrapThreads).
//
// The grain of the sheet, the light and glue change single blocks or a patch
// of them. What is found counts only when no reference shows it at that place.

const (
	// scrapContrast is the least difference of a block from every reference, in
	// brightness steps of the channel that differs most.
	scrapContrast = 40.0
	// scrapLeast is how many blocks have to hang together. Measured on a CORE
	// One: 50 to 53 for a dark strip of filament in the middle, up to 13 for
	// glue that a reference does not show, 0 between two kinds of sheet.
	scrapLeast = 16

	// threadContrast is scrapContrast for a thread.
	threadContrast = 25.0
	// threadLength is how long a piece of thread is looked for, in blocks: 60
	// pixels of a picture 1920 wide, nearly 3 cm at the front of the sheet.
	threadLength = 15
	// threadLeast is how many of them have to show it, less those that differ
	// beside it. Measured: 15 for threads of 3 to 4 pixels, up to 6 between two
	// kinds of sheet. Glue that no reference shows gave 12, but 15 when the only
	// reference was of another sheet: new glue can count as a thread.
	threadLeast = 14
	// threadBeside is how far beside the thread nothing may differ, in blocks.
	threadBeside = 3
	// threadBend is how far the thread may leave the straight line, in blocks.
	threadBend = 3
	// threadTurns is how many directions are tried.
	threadTurns = 32

	// scrapAround is how far around a block the light is measured, in pixels of
	// a picture 1920 wide.
	scrapAround = 60
	// scrapShift is how far a picture may be shifted against the reference, in
	// the same pixels.
	scrapShift = 8
	// scrapPurge is how far beside the purge line blocks belong to it once it
	// was found, in the same pixels.
	scrapPurge = 30.0
)

// scrapMark is one part of a scrap, in percent of the picture, for the tab.
type scrapMark struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// blockGrid cuts the picture into square blocks.
type blockGrid struct {
	w, h int
	size int // of a block, in pixels of a picture 1920 wide
	// sheet says which blocks show the sheet, near which ones are read: those
	// and their neighbours.
	sheet, near []bool
}

var (
	scrapGrid  = newBlockGrid(8)
	threadGrid = newBlockGrid(4)
)

func newBlockGrid(size int) *blockGrid {
	g := &blockGrid{w: 1920 / size, h: 1080 / size, size: size}
	g.sheet, g.near = make([]bool, g.w*g.h), make([]bool, g.w*g.h)

	for i := range g.sheet {
		x, y := g.middle(i)
		for _, area := range sheetAreas {
			g.sheet[i] = g.sheet[i] || within(area, x, y)
		}
	}

	for i := range g.sheet {
		if g.sheet[i] {
			g.around(i, scrapShift/size, func(j int) { g.near[j] = true })
		}
	}

	return g
}

// middle is the middle of a block in a picture of 1920 × 1080.
func (g *blockGrid) middle(i int) (x, y float64) {
	return (float64(i%g.w) + 0.5) * float64(g.size), (float64(i/g.w) + 0.5) * float64(g.size)
}

// around calls do for every block at most by away from block i.
func (g *blockGrid) around(i, by int, do func(j int)) {
	x, y := i%g.w, i/g.w

	for v := max(0, y-by); v <= min(g.h-1, y+by); v++ {
		for u := max(0, x-by); u <= min(g.w-1, x+by); u++ {
			do(v*g.w + u)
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
		coarse, fine = scrapGrid.blocks(img), threadGrid.blocks(img)
		apart, thin  []float64
	)

	for _, data := range references {
		ref := placedPicture(data, z)
		if ref == nil {
			continue
		}

		apart = least(apart, scrapGrid.apart(scrapGrid.blocks(ref), coarse))
		thin = least(thin, threadGrid.apart(threadGrid.blocks(ref), fine))
	}

	if apart == nil {
		return nil
	}

	marks := scrapGrid.marks(scrapGroups(scrapGrid, scrapGrid.over(apart, scrapContrast, purge)))

	return append(marks, threadGrid.marks(scrapThreads(threadGrid, threadGrid.over(thin, threadContrast, purge)))...)
}

// least keeps the smaller of two differences for every block.
func least(a, b []float64) []float64 {
	if a == nil {
		return b
	}

	for i := range a {
		a[i] = min(a[i], b[i])
	}

	return a
}

// blocks averages the blocks that are needed.
func (g *blockGrid) blocks(img image.Image) [][3]float64 {
	out := make([][3]float64, g.w*g.h)
	b := img.Bounds()

	for i := range out {
		if !g.near[i] {
			continue
		}

		x0, x1 := i%g.w*b.Dx()/g.w, (i%g.w+1)*b.Dx()/g.w
		y0, y1 := i/g.w*b.Dy()/g.h, (i/g.w+1)*b.Dy()/g.h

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

	return out
}

// sums answers, for every corner between blocks, the sum of the blocks of the
// sheet above and left of it.
func (g *blockGrid) sums(blocks [][3]float64) [][3]float64 {
	out := make([][3]float64, (g.w+1)*(g.h+1))

	for y := range g.h {
		var row [3]float64

		for x := range g.w {
			for c := range row {
				if g.sheet[y*g.w+x] {
					row[c] += blocks[y*g.w+x][c]
				}

				out[(y+1)*(g.w+1)+x+1][c] = out[y*(g.w+1)+x+1][c] + row[c]
			}
		}
	}

	return out
}

// apart is how far each block of the sheet is from the reference, after the
// light around it was matched.
func (g *blockGrid) apart(reference, current [][3]float64) []float64 {
	var (
		out        = make([]float64, len(current))
		want, have = g.sums(reference), g.sums(current)
		by         = (scrapAround + g.size/2) / g.size
	)

	for i := range out {
		if !g.sheet[i] {
			continue
		}

		x0, x1 := max(0, i%g.w-by), min(g.w, i%g.w+by+1)
		y0, y1 := max(0, i/g.w-by), min(g.h, i/g.w+by+1)
		box := func(s [][3]float64, c int) float64 {
			w := g.w + 1

			return s[y1*w+x1][c] - s[y0*w+x1][c] - s[y1*w+x0][c] + s[y0*w+x0][c]
		}

		// A picture may be shifted by a part of a block, so an edge may have any
		// colour between those of the blocks around it.
		low, high := reference[i], reference[i]

		g.around(i, scrapShift/g.size, func(j int) {
			for c := range low {
				low[c], high[c] = min(low[c], reference[j][c]), max(high[c], reference[j][c])
			}
		})

		for c, v := range current[i] {
			v *= min(max(box(want, c)/max(box(have, c), 1), 1/maxGain), maxGain)
			out[i] = max(out[i], low[c]-v, v-high[c])
		}
	}

	return out
}

// over says which blocks differ by more than contrast. Those on the purge line
// do not count when it was found already.
func (g *blockGrid) over(apart []float64, contrast float64, purge *purgeMark) []bool {
	out := make([]bool, len(apart))
	for i := range out {
		out[i] = apart[i] > contrast && !(purge != nil && besidePurge(g.middle(i)))
	}

	return out
}

// besidePurge reports whether a point, in pixels of a picture of 1920 × 1080,
// lies on the place of the purge line.
func besidePurge(x, y float64) bool {
	x0, y0 := purgeStart[0]*1920, purgeStart[1]*1080
	dx, dy := purgeEnd[0]*1920-x0, purgeEnd[1]*1080-y0
	along := min(max(((x-x0)*dx+(y-y0)*dy)/(dx*dx+dy*dy), 0), 1)

	return math.Hypot(x-x0-along*dx, y-y0-along*dy) <= scrapPurge
}

// scrapGroups keeps the blocks that hang together in large enough groups.
func scrapGroups(g *blockGrid, differs []bool) []bool {
	keep, seen := make([]bool, len(differs)), make([]bool, len(differs))

	for i := range differs {
		if !differs[i] || seen[i] {
			continue
		}

		group := []int{i}
		seen[i] = true

		for at := 0; at < len(group); at++ {
			g.around(group[at], 1, func(j int) {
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

	return keep
}

// scrapThreads keeps the blocks that lie in a line with nothing beside it. The
// line may bend by one block from step to step, up to threadBend.
func scrapThreads(g *blockGrid, differs []bool) []bool {
	keep := make([]bool, len(differs))

	for i := range differs {
		if !differs[i] {
			continue
		}

		for turn := range threadTurns {
			sin, cos := math.Sincos(2 * math.Pi * float64(turn) / threadTurns)

			// at is the block that lies along steps on and across beside.
			at := func(along, across int) (int, bool) {
				x := i%g.w + int(math.Round(cos*float64(along)-sin*float64(across)))
				y := i/g.w + int(math.Round(sin*float64(along)+cos*float64(across)))

				if x < 0 || y < 0 || x >= g.w || y >= g.h {
					return 0, false
				}

				return y*g.w + x, differs[y*g.w+x]
			}

			var (
				line   [threadLength]int
				n      int
				beside int
				off    int
			)

			for along := range threadLength {
				for _, to := range [3]int{off, off - 1, off + 1} {
					if j, ok := at(along, to); ok && max(to, -to) <= threadBend {
						line[n], off = j, to
						n++

						break
					}
				}

				for _, side := range [2]int{off - threadBeside, off + threadBeside} {
					if _, ok := at(along, side); ok {
						beside++
					}
				}
			}

			if n-beside >= threadLeast {
				for _, j := range line[:n] {
					keep[j] = true
				}
			}
		}
	}

	return keep
}

// marks answers the kept blocks for the tab, each row of them as one mark.
func (g *blockGrid) marks(keep []bool) []scrapMark {
	var out []scrapMark

	w, h := float64(g.w), float64(g.h)

	for y := range g.h {
		for x := 0; x < g.w; x++ {
			from := x
			for x < g.w && keep[y*g.w+x] {
				x++
			}

			if x > from {
				out = append(out, scrapMark{X: 100 * float64(from) / w, Y: 100 * float64(y) / h,
					W: 100 * float64(x-from) / w, H: 100 / h})
			}
		}
	}

	return out
}
