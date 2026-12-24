package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// pictures keeps the references and the last checked frame of each printer in
// the data directory, as <data>/<device id>/reference-<id>.jpg with
// references.json (references.go), last.jpg, and next.jpg of the last look. reference.jpg is the single
// reference of 0.1.0.
type pictures struct {
	dir string
}

// Which picture of a printer.
const (
	pictureReference = "reference"
	pictureLast      = "last"
	pictureNext      = "next" // of the last look (references.go)
)

// validDevice is what a device id may look like before it names a folder.
var validDevice = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

var errBadDevice = errors.New("not a valid printer id")

func (p pictures) path(device, which string) (string, error) {
	if !validDevice.MatchString(device) {
		return "", errBadDevice
	}

	if which != pictureReference && which != pictureLast && which != pictureNext {
		return "", fmt.Errorf("no picture %q", which)
	}

	return filepath.Join(p.dir, device, which+".jpg"), nil
}

// read answers the picture, or os.ErrNotExist.
func (p pictures) read(device, which string) ([]byte, error) {
	file, err := p.path(device, which)
	if err != nil {
		return nil, err
	}

	return os.ReadFile(file) // #nosec G304 -- the path is built from a checked id and a fixed name
}

// has reports whether the picture exists.
func (p pictures) has(device, which string) bool {
	file, err := p.path(device, which)
	if err != nil {
		return false
	}

	_, err = os.Stat(file)

	return err == nil
}

// write stores the picture atomically, readable only by the module.
func (p pictures) write(device, which string, data []byte) error {
	file, err := p.path(device, which)
	if err != nil {
		return err
	}

	return writeFile(file, data)
}

// writeFile replaces file in one step, readable only by the module.
func writeFile(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(file), ".tmp-*")
	if err != nil {
		return err
	}

	defer os.Remove(tmp.Name())

	if _, err = tmp.Write(data); err != nil {
		tmp.Close()

		return err
	}

	if err = tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmp.Name(), file)
}

// remove deletes the picture; a missing one is no error.
func (p pictures) remove(device, which string) error {
	file, err := p.path(device, which)
	if err != nil {
		return err
	}

	if err = os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}
