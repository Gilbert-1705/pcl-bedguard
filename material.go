package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// Some materials bond so well to the smooth PEI sheet that its surface comes
// off with the print. Prusa names PETG and flexible filament and asks for
// another sheet or a layer of glue. The camera already tells which sheet is on
// the bed (label.go), the print file which material it was sliced for.
//
// Nothing can see whether there is glue on the sheet. So a finding is a
// question to a person, who goes on with the print when there is.

// materialWait is how long the printer may take to say what a file is. It
// answers one question at a time, and the bed waits for minutes.
const materialWait = 10 * time.Second

// maxMaterials bounds how many different materials of a file are kept.
const maxMaterials = 16

// Verdicts of a material check.
const (
	// materialRisk: every material of the file can damage the sheet.
	materialRisk = "risk"
	// materialSome: some of them can. The file does not say which one of a
	// multi-material unit is printed, so this only tells.
	materialSome = "some"
	// materialFine: no rule speaks against it.
	materialFine = "fine"
	// materialUnknown: the sheet or the material is not known.
	materialUnknown = "unknown"
)

// stickToSheet are the materials that can damage a sheet, by the sheet type.
var stickToSheet = map[string]map[string]bool{
	"smooth": {"PETG": true, "PET": true, "TPU": true, "TPE": true, "TPEE": true, "FLEX": true},
}

// materialCheck is what the material check of a print start found.
type materialCheck struct {
	Verdict string `json:"verdict"`
	// Sheet is the type of the sheet (label.go), "" when it cannot be told.
	Sheet string `json:"sheet,omitempty"`
	// Materials are the different materials of the file, as the slicer wrote
	// them. Empty when they are not known or were not asked for.
	Materials []string `json:"materials,omitempty"`
	// Problem says why the verdict is unknown.
	Problem string `json:"problem,omitempty"`
}

var errNoMaterial = errors.New("the print file names no material")

// checkMaterial looks whether the print can damage the sheet. sheet is its
// type. The printer is asked for the material only when a rule exists for the
// sheet.
func (g *guard) checkMaterial(ctx context.Context, device, path, name, sheet string) *materialCheck {
	if sheet == "" {
		return &materialCheck{Verdict: materialUnknown, Problem: "the type of the sheet cannot be read"}
	}

	sticks, ruled := stickToSheet[sheet]
	if !ruled {
		return &materialCheck{Verdict: materialFine, Sheet: sheet}
	}

	c := &materialCheck{Sheet: sheet}

	materials, err := g.materialsOf(ctx, device, path, name)
	if err != nil {
		c.Verdict, c.Problem = materialUnknown, materialProblem(err)
		g.log.WarnContext(ctx, "material not read", "device", device, "problem", err.Error())

		return c
	}

	c.Materials = materials

	risky := 0

	for _, m := range materials {
		if sticks[materialFamily(m)] {
			risky++
		}
	}

	switch risky {
	case 0:
		c.Verdict = materialFine
	case len(materials):
		c.Verdict = materialRisk
	default:
		c.Verdict = materialSome
	}

	return c
}

// materialsOf asks the printer what the file of a print was sliced for. When
// it does not answer in time, what the server last read of the same file does.
func (g *guard) materialsOf(ctx context.Context, device, path, name string) ([]string, error) {
	path = strings.TrimPrefix(strings.TrimSpace(path), "/")
	if path == "" {
		return nil, errNoMaterial
	}

	askCtx, cancel := context.WithTimeout(ctx, materialWait)
	defer cancel()

	params := deviceapi.FilesParams{ID: device, Path: path, Limit: 1}

	listing, err := g.devices.Files(askCtx, params)
	if err == nil {
		return materialsIn(listing.Entry)
	}

	if ctx.Err() != nil {
		return nil, err
	}

	params.Cached = true

	heldCtx, cancelHeld := context.WithTimeout(ctx, materialWait)
	defer cancelHeld()

	// Printers reuse their short file names, so the name has to match too.
	held, heldErr := g.devices.Files(heldCtx, params)
	if heldErr != nil || held.Entry == nil || name == "" || held.Entry.DisplayName != name {
		return nil, err
	}

	return materialsIn(held.Entry)
}

// materialsIn answers the different materials of a file, in their order.
func materialsIn(file *deviceapi.File) ([]string, error) {
	if file == nil || file.Folder {
		return nil, errNoMaterial
	}

	var out []string

	seen := map[string]bool{}

	for part := range strings.SplitSeq(file.Material, ";") {
		m := strings.TrimSpace(part)
		if m == "" || seen[strings.ToUpper(m)] || len(out) == maxMaterials {
			continue
		}

		seen[strings.ToUpper(m)] = true

		out = append(out, m)
	}

	if len(out) == 0 {
		return nil, errNoMaterial
	}

	return out, nil
}

// materialFamily is the plastic of a material name: "PETG-CF" is PETG, "TPU95A"
// is TPU, "PLA+" is PLA. PrusaSlicer once called PETG "PET"; anything longer
// with that beginning is another plastic.
func materialFamily(name string) string {
	name = strings.ToUpper(strings.TrimSpace(name))
	if strings.HasPrefix(name, "PET-G") {
		return "PETG"
	}

	family := name
	if end := strings.IndexFunc(name, func(r rune) bool { return r < 'A' || r > 'Z' }); end >= 0 {
		family = name[:end]
	}

	if family == "PET" {
		return name
	}

	return family
}

// materialProblem says in plain words why the material is not known.
func materialProblem(err error) string {
	switch {
	case errors.Is(err, errNoMaterial):
		return err.Error()
	case errors.Is(err, deviceapi.ErrDenied):
		return "the extension may not ask the printer for the print file; allow it on the tab"
	default:
		return "the printer did not say what the print file is made for"
	}
}
