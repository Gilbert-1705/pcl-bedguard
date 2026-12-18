// Package config reads and checks the module's options as module.yaml
// declares them. The host fills in every default and sends the result on
// plugin.configure.
//
// The options hold what an operator sets once at install: the addresses of
// the LED controllers and how the strips look. Which printer uses which
// controller, and how its strip is cut into slots, is kept by the module
// itself (internal/store) and edited on its settings page.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gilbert-1705/pcl-spoolglow/internal/wled"
)

// Controllers is how many controller addresses the options hold. Each needs
// its own option, because module.yaml declares every address the module
// connects to as one egress entry, and an egress entry names one option with
// one address.
const Controllers = 8

// ErrSettings is wrapped by every error about options that cannot be used.
var ErrSettings = errors.New("the spool light settings are not usable")

// White says how a slot is lit white.
const (
	// WhiteChannel uses the strip's own white LEDs (RGBW strips).
	WhiteChannel = "channel"
	// WhiteMixed mixes white from red, green and blue (RGB strips).
	WhiteMixed = "mixed"
)

// Settings is the options as the host sends them.
type Settings struct {
	Controller1 string `json:"controller_1"`
	Controller2 string `json:"controller_2"`
	Controller3 string `json:"controller_3"`
	Controller4 string `json:"controller_4"`
	Controller5 string `json:"controller_5"`
	Controller6 string `json:"controller_6"`
	Controller7 string `json:"controller_7"`
	Controller8 string `json:"controller_8"`

	Brightness     int    `json:"brightness"`
	IdleColor      string `json:"idle_color"`
	IdleBrightness int    `json:"idle_brightness"`
	White          string `json:"white"`
	FollowChamber  bool   `json:"follow_chamber"`
	ActiveColor    string `json:"active_color"`
	FilamentColor  bool   `json:"filament_color"`
	FinishedColor  string `json:"finished_color"`
	Refresh        string `json:"refresh"`
}

// IdleWhite is the idle_color that lights idle slots white, in the way the
// option white says.
const IdleWhite = "white"

// FinishedOff is the finished_color that shows nothing special after a
// print.
const FinishedOff = "off"

// Look is how every strip is painted.
type Look struct {
	Brightness int
	// Idle paints the slots not in use, at full idle brightness.
	Idle wled.Color
	Gap  wled.Color
	// FollowChamber scales Idle by the printer's chamber light.
	FollowChamber bool
	Active        wled.Color
	FilamentColor bool
	// Finished paints the whole strip after a print, when FinishedOn.
	Finished   wled.Color
	FinishedOn bool
	Refresh    time.Duration
}

// Checked is the options after Check.
type Checked struct {
	// Endpoints holds the state API of controller n at index n-1, and an
	// empty string for a controller the operator left empty or whose
	// address is not usable.
	Endpoints [Controllers]string
	// Problems holds why the address of controller n is not usable, at
	// index n-1, and an empty string for every other controller. Such a
	// controller is treated as not set: its strips stay dark, and every
	// other controller works.
	Problems [Controllers]wled.Problem
	Look     Look
}

// Refused is a controller whose address is not usable.
type Refused struct {
	Controller int          `json:"controller"`
	Problem    wled.Problem `json:"problem"`
}

// Refused lists the controllers whose address is not usable, by number.
func (c Checked) Refused() []Refused {
	out := []Refused{}

	for i, p := range c.Problems {
		if p != "" {
			out = append(out, Refused{Controller: i + 1, Problem: p})
		}
	}

	return out
}

// Endpoint answers the state API of controller n (1 to Controllers), and
// false when n is out of range or the controller is not set.
func (c Checked) Endpoint(n int) (string, bool) {
	if n < 1 || n > Controllers || c.Endpoints[n-1] == "" {
		return "", false
	}

	return c.Endpoints[n-1], true
}

func (s Settings) addresses() [Controllers]string {
	return [Controllers]string{
		s.Controller1, s.Controller2, s.Controller3, s.Controller4,
		s.Controller5, s.Controller6, s.Controller7, s.Controller8,
	}
}

// Check validates the options. An empty controller address is unused. An
// address that is not usable refuses only its own controller (see
// Checked.Problems), so one typo does not stop the strips on the others.
// Only options that shape every strip fail the whole check.
func (s Settings) Check() (Checked, error) {
	var out Checked

	look, err := s.look()
	if err != nil {
		return Checked{}, err
	}

	out.Look = look

	for i, address := range s.addresses() {
		if strings.TrimSpace(address) == "" {
			continue
		}

		endpoint, err := wled.Endpoint(address)
		if err != nil {
			var refused *wled.AddressError
			if !errors.As(err, &refused) {
				return Checked{}, fmt.Errorf("%w: controller_%d: %w", ErrSettings, i+1, err)
			}

			out.Problems[i] = refused.Problem

			continue
		}

		out.Endpoints[i] = endpoint
	}

	return out, nil
}

func (s Settings) look() (Look, error) {
	if s.Brightness < 1 || s.Brightness > 255 {
		return Look{}, fmt.Errorf("%w: brightness is %d and has to be 1 to 255", ErrSettings, s.Brightness)
	}

	if s.IdleBrightness < 0 || s.IdleBrightness > 255 {
		return Look{}, fmt.Errorf("%w: idle_brightness is %d and has to be 0 to 255", ErrSettings, s.IdleBrightness)
	}

	active, err := ParseColor(s.ActiveColor)
	if err != nil {
		return Look{}, fmt.Errorf("%w: active_color: %w", ErrSettings, err)
	}

	level := uint8(s.IdleBrightness)

	var idle wled.Color

	if c := strings.ToLower(strings.TrimSpace(s.IdleColor)); c != "" && c != IdleWhite {
		parsed, err := ParseColor(c)
		if err != nil {
			return Look{}, fmt.Errorf("%w: idle_color is %q and has to be %s or #rrggbb", ErrSettings, s.IdleColor, IdleWhite)
		}

		idle = parsed.Scaled(level)
	} else {
		switch strings.ToLower(strings.TrimSpace(s.White)) {
		case "", WhiteChannel:
			idle = wled.Color{0, 0, 0, level}
		case WhiteMixed:
			idle = wled.Color{level, level, level, 0}
		default:
			return Look{}, fmt.Errorf("%w: white is %q and has to be %s or %s", ErrSettings, s.White, WhiteChannel, WhiteMixed)
		}
	}

	var finished wled.Color

	finishedOn := false

	if c := strings.ToLower(strings.TrimSpace(s.FinishedColor)); c != "" && c != FinishedOff {
		if finished, err = ParseColor(c); err != nil {
			return Look{}, fmt.Errorf("%w: finished_color is %q and has to be %s or #rrggbb", ErrSettings, s.FinishedColor, FinishedOff)
		}

		finishedOn = true
	}

	refresh, err := time.ParseDuration(strings.TrimSpace(s.Refresh))
	if err != nil || refresh < 5*time.Second || refresh > 10*time.Minute {
		return Look{}, fmt.Errorf("%w: refresh is %q and has to be a duration from 5s to 10m", ErrSettings, s.Refresh)
	}

	return Look{
		Brightness: s.Brightness, Idle: idle, Gap: wled.Off, FollowChamber: s.FollowChamber,
		Active: active, FilamentColor: s.FilamentColor,
		Finished: finished, FinishedOn: finishedOn, Refresh: refresh,
	}, nil
}

// ParseColor reads #rrggbb, or #rrggbbaa as a printer reports a filament
// colour (the alpha is dropped). The white channel stays off.
func ParseColor(text string) (wled.Color, error) {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, "#") || (len(t) != 7 && len(t) != 9) {
		return wled.Color{}, errors.New("a colour is written #rrggbb")
	}

	var c wled.Color

	for i := range 3 {
		v, err := strconv.ParseUint(t[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return wled.Color{}, errors.New("a colour is written #rrggbb")
		}

		c[i] = uint8(v)
	}

	return c, nil
}
