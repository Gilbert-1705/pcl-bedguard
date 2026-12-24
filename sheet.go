package main

// The region is a rectangle, the sheet is not: on a CORE One the gantry runs
// across the picture, and in front of the sheet lies the box that catches
// waste filament. What lies in there changes with every print and is not on
// the plate.
//
// On a CORE One with the Buddy3D camera in its own mount and the bed at the
// height of the check, the sheet is always at the same place in the picture.
// Then only what is on it counts. That the camera looks from that place is not
// taken for granted: the print along the rear edge has to be readable in the
// reference (label.go), and it is looked for at that place only. Any other
// reference is compared over the whole region, as before.

// sheetPoint is a place in the picture, in percent of its width and height.
type sheetPoint [2]float64

// sheetAreas are the two parts of the sheet the camera sees, behind and in
// front of the gantry, in pixels of a picture of 1920 × 1080. They stay a
// little off the edges, for a camera or a sheet that sits slightly different.
var sheetAreas = [][][2]float64{
	{{345, 358}, {500, 545}, {690, 418}, {745, 378}, {1215, 82}, {1070, 12}, {935, 12}},
	{
		{752, 830}, {960, 1020}, {1010, 1062}, {1045, 1062}, {1140, 945}, {1215, 870}, {1395, 655}, {1495, 505},
		{1600, 335}, {1605, 312}, {1565, 270}, {1455, 208}, {1240, 425}, {1100, 545}, {907, 728},
	},
}

// sheetLeast is the least share of the region that has to show the sheet. With
// less, the region was meant for something else and the mask would leave the
// check nearly blind.
const sheetLeast = 0.1

// sheetMask says which pixels of a thumb show the sheet.
type sheetMask [thumbW * thumbH]bool

// maskOf answers the sheet within region, nil when region hardly shows it.
func maskOf(region rect) *sheetMask {
	var (
		mask sheetMask
		n    int
	)

	for i := range mask {
		x := float64(region.X) + float64(region.W)*(float64(i%thumbW)+0.5)/thumbW
		y := float64(region.Y) + float64(region.H)*(float64(i/thumbW)+0.5)/thumbH

		for _, area := range sheetAreas {
			if within(area, x*1920/100, y*1080/100) {
				mask[i] = true
				n++
			}
		}
	}

	if float64(n) < sheetLeast*float64(len(mask)) {
		return nil
	}

	return &mask
}

// within answers whether a point lies inside a polygon.
func within(area [][2]float64, x, y float64) bool {
	in := false

	for i, a := range area {
		b := area[(i+1)%len(area)]
		if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
			in = !in
		}
	}

	return in
}

// showsPlace reports whether the reference proves that the sheet is at its
// known place in the picture.
func (r reference) showsPlace() bool {
	return r.Type != "" && r.Z != nil && atHeight(*r.Z, labelHeight)
}

// sheetOutline is sheetAreas in percent of the picture, for the tab.
func sheetOutline() [][]sheetPoint {
	out := make([][]sheetPoint, len(sheetAreas))

	for i, area := range sheetAreas {
		for _, p := range area {
			out[i] = append(out[i], sheetPoint{100 * p[0] / 1920, 100 * p[1] / 1080})
		}
	}

	return out
}
