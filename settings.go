package main

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
)

// Settings is the module's configuration as module.yaml declares it. The
// host fills in every default and sends the result on plugin.configure.
type Settings struct {
	CameraURL      string `json:"camera_url"`
	CameraUsername string `json:"camera_username"`
	CameraPassword string `json:"camera_password"`
	Printer        string `json:"printer"`
	Action         string `json:"action"`
	Region         string `json:"region"`
	Tolerance      int    `json:"tolerance"`
	Sensitivity    int    `json:"sensitivity"`
	Frames         int    `json:"frames"`
	FFmpeg         string `json:"ffmpeg"`
	// MaterialCheck looks at a print start whether the material can damage the
	// sheet (material.go).
	MaterialCheck bool `json:"material_check"`

	region rect
}

// What a failed check does.
const (
	actionOff   = "off"
	actionWarn  = "warn"
	actionPause = "pause"
)

var errSettings = errors.New("the bed guard settings are not usable")

// rect is a part of the picture in percent: left, top, width, height.
type rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// full is the whole picture.
var full = rect{0, 0, 100, 100}

// parseRegion reads "left,top,width,height" in percent.
func parseRegion(text string) (rect, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return full, nil
	}

	parts := strings.Split(text, ",")
	if len(parts) != 4 {
		return rect{}, fmt.Errorf("%w: region is %q and has to be four numbers left,top,width,height", errSettings, text)
	}

	var n [4]int

	for i, part := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || v < 0 || v > 100 {
			return rect{}, fmt.Errorf("%w: region is %q; each number has to be 0 to 100", errSettings, text)
		}

		n[i] = v
	}

	r := rect{X: n[0], Y: n[1], W: n[2], H: n[3]}
	if r.W < 10 || r.H < 10 || r.X+r.W > 100 || r.Y+r.H > 100 {
		return rect{}, fmt.Errorf("%w: region is %q; it has to be at least 10 %% wide and high and lie inside the picture", errSettings, text)
	}

	return r, nil
}

// check validates the settings and fills in what is derived from them.
func (s *Settings) check() error {
	switch s.Action = strings.ToLower(strings.TrimSpace(s.Action)); s.Action {
	case "":
		s.Action = actionWarn
	case actionOff, actionWarn, actionPause:
	default:
		return fmt.Errorf("%w: action is %q and has to be off, warn or pause", errSettings, s.Action)
	}

	region, err := parseRegion(s.Region)
	if err != nil {
		return err
	}

	s.region = region

	if s.Tolerance < 0 || s.Tolerance > 50 {
		return fmt.Errorf("%w: tolerance is %d and has to be 0 to 50", errSettings, s.Tolerance)
	}

	if s.Sensitivity < 1 || s.Sensitivity > 100 {
		return fmt.Errorf("%w: sensitivity is %d and has to be 1 to 100", errSettings, s.Sensitivity)
	}

	if s.Frames < 1 || s.Frames > 10 {
		return fmt.Errorf("%w: frames is %d and has to be 1 to 10", errSettings, s.Frames)
	}

	if strings.TrimSpace(s.FFmpeg) == "" {
		s.FFmpeg = "ffmpeg"
	}

	if s.CameraURL == "" {
		return nil
	}

	if err := checkCameraURL(s.CameraURL); err != nil {
		return err
	}

	if s.CameraUsername != "" {
		address, err := url.Parse(s.CameraURL)
		if err != nil {
			return fmt.Errorf("%w: camera_url is not an address", errSettings)
		}

		address.User = url.UserPassword(s.CameraUsername, s.CameraPassword)
		s.CameraURL = address.String()
	}

	return nil
}

// configured reports whether a camera is set up at all. A module without one
// runs, says so on its tab and checks nothing.
func (s Settings) configured() bool { return s.CameraURL != "" }

// compareOptions turns the settings into the numbers the comparison uses.
func (s Settings) compareOptions() compareOptions {
	return compareOptions{
		Region: s.region,
		// sensitivity 1..100 maps to a mean difference per cell of 40 down
		// to 4 brightness steps on a log scale: 50 gives about 13. Measured on
		// a CORE One with a Buddy3D: the same sheet twice differs by 0 % at 8,
		// a missing sheet by 66 % at 12.
		CellThreshold: 40 * math.Pow(0.1, float64(s.Sensitivity-1)/99),
		Tolerance:     float64(s.Tolerance),
	}
}
