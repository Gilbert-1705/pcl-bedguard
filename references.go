package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A printer has several reference pictures, each under the name of the sheet
// it shows. The same sheet turned around, or with a glue stain, is another
// picture under the same name. A check passes when one of them matches, and
// the best match names the sheet.
const (
	// maxReferences bounds what one check compares and what is stored.
	maxReferences = 12
	// maxNameLength is the longest sheet name, in characters.
	maxNameLength = 40
	// sureMargin is how much worse, in brightness steps, the best picture of
	// every other sheet has to match before the name is given as certain.
	sureMargin = 1.5
)

// reference is one stored reference picture.
type reference struct {
	ID string `json:"id"`
	// Name is the sheet, empty for a reference taken before 0.1.1.
	Name string `json:"name"`
	// Z is the bed height it was taken at, nil when the printer reported none.
	Z  *float64  `json:"z,omitempty"`
	At time.Time `json:"at"`
	// Type is what the print of the sheet says (label.go), "" when it cannot
	// be read. Read is false until that was tried.
	Type string `json:"type,omitempty"`
	Read bool   `json:"read,omitempty"`
}

var (
	validReference = regexp.MustCompile(`^[0-9a-f]{8}$`)

	errBadReference   = errors.New("not a valid reference id")
	errNoReference    = errors.New("there is no such reference")
	errTooMany        = fmt.Errorf("there are %d references already; remove one first", maxReferences)
	errBadName        = fmt.Errorf("the name of the sheet has to be 1 to %d printable characters", maxNameLength)
	errCamera         = errors.New("the camera could not be read")
	errUnusable       = errors.New("the picture cannot be used as a reference")
	errNothingToStore = errors.New("that picture is not the last one any more; take it again")
)

// sheetName cleans a name a person typed.
func sheetName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if !utf8.ValidString(name) || name == "" || utf8.RuneCountInString(name) > maxNameLength ||
		strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", errBadName
	}

	return name, nil
}

func (p pictures) indexPath(device string) (string, error) {
	if !validDevice.MatchString(device) {
		return "", errBadDevice
	}

	return filepath.Join(p.dir, device, "references.json"), nil
}

func (p pictures) referencePath(device, id string) (string, error) {
	if !validDevice.MatchString(device) {
		return "", errBadDevice
	}

	if !validReference.MatchString(id) {
		return "", errBadReference
	}

	return filepath.Join(p.dir, device, "reference-"+id+".jpg"), nil
}

// references answers the stored references, oldest first. The caller holds
// guard.refs. A reference of 0.1.0 (reference.jpg, reference.json) is taken
// over the first time.
func (p pictures) references(device string) ([]reference, error) {
	index, err := p.indexPath(device)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(index) // #nosec G304 -- built from a checked id and a fixed name
	if errors.Is(err, os.ErrNotExist) {
		return p.takeOver(device)
	}

	if err != nil {
		return nil, err
	}

	var refs []reference
	if err = json.Unmarshal(data, &refs); err != nil {
		return nil, fmt.Errorf("references.json cannot be read: %w", err)
	}

	return p.readTypes(device, refs)
}

// readTypes reads the print on references stored before 0.1.3, once.
func (p pictures) readTypes(device string, refs []reference) ([]reference, error) {
	changed := false

	for i := range refs {
		if refs[i].Read {
			continue
		}

		data, err := p.readReference(device, refs[i].ID)
		if err != nil {
			continue
		}

		refs[i].Type, refs[i].Read, changed = readLabel(data, refs[i].Z), true, true
	}

	if !changed {
		return refs, nil
	}

	return refs, p.writeIndex(device, refs)
}

func (p pictures) takeOver(device string) ([]reference, error) {
	data, err := p.read(device, pictureReference)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	file, err := p.path(device, pictureReference)
	if err != nil {
		return nil, err
	}

	taken := time.Time{}
	if info, statErr := os.Stat(file); statErr == nil {
		taken = info.ModTime().UTC()
	}

	refs, err := p.addReference(device, nil, reference{Z: p.readMeta(device).Z, At: taken}, data)
	if err != nil {
		return nil, err
	}

	p.removeMeta(device)

	return refs, p.remove(device, pictureReference)
}

// addReference stores the picture and then the index with it.
func (p pictures) addReference(device string, refs []reference, r reference, data []byte) ([]reference, error) {
	if len(refs) >= maxReferences {
		return nil, errTooMany
	}

	var id [4]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}

	r.ID = hex.EncodeToString(id[:])
	r.Type, r.Read = readLabel(data, r.Z), true

	file, err := p.referencePath(device, r.ID)
	if err != nil {
		return nil, err
	}

	if err = writeFile(file, data); err != nil {
		return nil, err
	}

	refs = append(slices.Clone(refs), r)

	return refs, p.writeIndex(device, refs)
}

// removeReference takes the reference out of the index and deletes its
// picture; an empty id removes all of them.
func (p pictures) removeReference(device string, refs []reference, id string) error {
	keep := slices.DeleteFunc(slices.Clone(refs), func(r reference) bool { return id == "" || r.ID == id })
	if id != "" && len(keep) == len(refs) {
		return errNoReference
	}

	if err := p.writeIndex(device, keep); err != nil {
		return err
	}

	for _, r := range refs {
		if id != "" && r.ID != id {
			continue
		}

		file, err := p.referencePath(device, r.ID)
		if err != nil {
			return err
		}

		if err = os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	return nil
}

func (p pictures) readReference(device, id string) ([]byte, error) {
	file, err := p.referencePath(device, id)
	if err != nil {
		return nil, err
	}

	return os.ReadFile(file) // #nosec G304 -- built from checked ids and fixed names
}

func (p pictures) writeIndex(device string, refs []reference) error {
	index, err := p.indexPath(device)
	if err != nil {
		return err
	}

	if refs == nil {
		refs = []reference{}
	}

	data, err := json.Marshal(refs)
	if err != nil {
		return err
	}

	return writeFile(index, data)
}

// references answers a printer's references; none when they cannot be read,
// so a check is skipped rather than failed.
func (g *guard) references(device string) []reference {
	g.refs.Lock()
	defer g.refs.Unlock()

	refs, err := g.store.references(device)
	if err != nil {
		g.log.Warn("references not read", "problem", err.Error())

		return nil
	}

	return refs
}

// remember stores one more reference picture.
func (g *guard) remember(device string, r reference, data []byte) error {
	g.refs.Lock()
	defer g.refs.Unlock()

	refs, err := g.store.references(device)
	if err != nil {
		return err
	}

	_, err = g.store.addReference(device, refs, r, data)

	return err
}

// Look is one picture of the bed that a person may keep as a reference.
type Look struct {
	At time.Time `json:"at"`
	Z  *float64  `json:"z,omitempty"`
	// Type is what the print of the sheet says, "" when it cannot be read.
	Type string `json:"type,omitempty"`
	// Known is true when the bed matches a reference already, Sheet its name.
	Known bool   `json:"known"`
	Sheet string `json:"sheet,omitempty"`
	// Purge is where a purge line seems to lie, nil when none was seen. Only
	// the person can tell whether it may stay in a reference.
	Purge *purgeMark `json:"purge,omitempty"`
	// Scraps is where something small lies that no reference shows, such as a
	// scrap or new glue. The bed is not known then.
	Scraps []scrapMark `json:"scraps,omitempty"`

	device string
}

// lookAt takes one picture, says what is on it and keeps it until the next.
func (g *guard) lookAt(ctx context.Context, device string) (Look, error) {
	g.checking.Lock()
	defer g.checking.Unlock()

	g.defaults()

	frames, err := g.camera.grab(ctx, 1)
	if err != nil {
		return Look{}, fmt.Errorf("%w: %w", errCamera, err)
	}

	if _, err = thumbnail(frames[0], g.settings.region); err != nil {
		return Look{}, fmt.Errorf("%w: %w", errUnusable, err)
	}

	l := Look{At: g.now().UTC(), device: device}
	if z, _, err := bedHeight(ctx, g.devices, device); err == nil {
		l.Z = &z
	}

	l.Type = readLabel(frames[0], l.Z)

	if refs, sameHeight := comparableAt(g.references(device), l.Z); sameHeight && len(refs) > 0 {
		pictures := g.referencePictures(device, refs)
		l.Purge = findPurgeLine(frames[0], pictures, l.Z)

		if found, err := g.bestMatch(device, refs, frames, l.Z, g.settings.compareOptions()); err == nil && found[0].result.Pass {
			if found[0].result.OnSheet {
				l.Scraps = findScraps(frames[0], pictures, l.Z, l.Purge)
			}

			if l.Scraps == nil {
				l.Known, l.Sheet = true, found[0].ref.Name
			}
		}
	}

	if err = g.store.write(device, pictureNext, frames[0]); err != nil {
		return Look{}, err
	}

	g.mu.Lock()
	g.looked = &l
	g.mu.Unlock()

	return l, nil
}

// rename gives every reference of the sheet from the name to.
func (g *guard) rename(device, from, to string) error {
	g.refs.Lock()
	defer g.refs.Unlock()

	refs, err := g.store.references(device)
	if err != nil {
		return err
	}

	found := false

	for i := range refs {
		if refs[i].Name == from {
			refs[i].Name, found = to, true
		}
	}

	if !found {
		return errNoReference
	}

	return g.store.writeIndex(device, refs)
}

// rememberLast stores the picture of the last look or the last check as a
// reference: a person saw it and says the bed is fine. at names what the
// person saw, so a newer picture is never taken unseen.
func (g *guard) rememberLast(device, name string, at time.Time) error {
	g.checking.Lock()
	defer g.checking.Unlock()

	g.mu.Lock()
	looked := g.looked
	g.mu.Unlock()

	if looked != nil && looked.device == device && looked.At.Equal(at) {
		data, err := g.store.read(device, pictureNext)
		if err != nil {
			return errNothingToStore
		}

		return g.remember(device, reference{Name: name, Z: looked.Z, At: looked.At}, data)
	}

	last := g.lastCheck()
	if last == nil || last.Result == nil || !last.At.Equal(at) || g.boundDevice() != device {
		return errNothingToStore
	}

	data, err := g.store.read(device, pictureLast)
	if err != nil {
		return errNothingToStore
	}

	return g.remember(device, reference{Name: name, Z: last.Z, At: last.At}, data)
}

// forget removes one reference, or all with an empty id.
func (g *guard) forget(device, id string) error {
	g.refs.Lock()
	defer g.refs.Unlock()

	refs, err := g.store.references(device)
	if err != nil {
		return err
	}

	return g.store.removeReference(device, refs, id)
}

// heights are the different bed heights of the references.
func heights(refs []reference) []float64 {
	var out []float64

	for _, r := range refs {
		if r.Z != nil && !slices.ContainsFunc(out, func(z float64) bool { return atHeight(z, *r.Z) }) {
			out = append(out, *r.Z)
		}
	}

	return out
}

// comparableAt answers the references taken at the height the bed stands at. Without
// a known height that is all of them; with none at that height it is all of
// them too, and matching is false.
func comparableAt(refs []reference, z *float64) (use []reference, matching bool) {
	if z == nil {
		return refs, true
	}

	use = slices.DeleteFunc(slices.Clone(refs), func(r reference) bool { return r.Z != nil && !atHeight(*z, *r.Z) })
	if len(use) == 0 {
		return refs, false
	}

	return use, true
}

// referencePictures reads the pictures of refs; one that cannot be read is left out.
func (g *guard) referencePictures(device string, refs []reference) [][]byte {
	data := make([][]byte, 0, len(refs))

	for _, r := range refs {
		if stored, err := g.store.readReference(device, r.ID); err == nil {
			data = append(data, stored)
		}
	}

	return data
}

// match is the best comparison of one reference with the frames of a check.
type match struct {
	ref    reference
	result Result
	frame  []byte
}

func (m match) better(o match) bool {
	if m.result.Changed != o.result.Changed {
		return m.result.Changed < o.result.Changed
	}

	return m.result.Score < o.result.Score
}

// bestMatch compares every reference with every frame. z is the bed height the
// frames were taken at.
func (g *guard) bestMatch(device string, refs []reference, frames [][]byte, z *float64, opts compareOptions) ([]match, error) {
	var (
		current []*thumb
		data    [][]byte
		lastErr error
	)

	for _, f := range frames {
		t, err := thumbnail(f, opts.Region)
		if err != nil {
			lastErr = err

			continue
		}

		current, data = append(current, t), append(data, f)
	}

	var (
		found []match
		sheet *sheetMask
	)

	if z != nil && atHeight(*z, labelHeight) {
		sheet = maskOf(opts.Region)
	}

	for _, r := range refs {
		opts.Sheet = nil
		if r.showsPlace() {
			opts.Sheet = sheet
		}

		stored, err := g.store.readReference(device, r.ID)
		if err != nil {
			lastErr = errors.New("a reference picture cannot be read")

			continue
		}

		want, err := thumbnail(stored, opts.Region)
		if err != nil {
			lastErr = fmt.Errorf("a reference picture cannot be used: %w", err)

			continue
		}

		var best *match

		for i, t := range current {
			res, err := compare(want, t, opts)
			if err != nil {
				lastErr = err

				continue
			}

			if m := (match{ref: r, result: res, frame: data[i]}); best == nil || m.better(*best) {
				best = &m
			}
		}

		if best != nil {
			found = append(found, *best)
		}
	}

	if len(found) == 0 {
		if lastErr == nil {
			lastErr = errNoReference
		}

		return nil, lastErr
	}

	slices.SortStableFunc(found, func(a, b match) int {
		switch {
		case a.better(b):
			return -1
		case b.better(a):
			return 1
		default:
			return 0
		}
	})

	return found, nil
}

// sheetOf names the sheet of the best match. sure is false when a picture of
// another sheet matches nearly as well: two sheets that look the same to the
// camera cannot be told apart.
func sheetOf(found []match) (name string, sure bool) {
	best := found[0]
	if !best.result.Pass || best.ref.Name == "" {
		return "", false
	}

	other := math.Inf(1)

	for _, m := range found[1:] {
		if m.ref.Name != best.ref.Name {
			other = min(other, m.result.Score)
		}
	}

	return best.ref.Name, other-best.result.Score >= sureMargin
}
