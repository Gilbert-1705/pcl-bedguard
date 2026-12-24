package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// The camera sees the bed differently at every height, so a check only means
// something at the height the reference was taken at. On a Prusa CORE One the
// bed waits at one height for minutes while it heats up after a print starts,
// with the head parked: that is the moment to check.
const (
	// heightTolerance is how far the bed may be from the reference height, in mm.
	heightTolerance = 1.0
	// heightSteady is how long the bed has to stay at that height before the
	// frames are taken.
	heightSteady = 3 * time.Second
	// heightWait is how long a start waits for the bed to reach that height.
	heightWait = 15 * time.Minute
	// startGrace is how long after a start a state such as IDLE or FINISHED is
	// taken for the print before: the start is reported before the printer's
	// next telemetry says PRINTING.
	startGrace = 30 * time.Second
	// heightPoll is how often the bed height is read while waiting.
	heightPoll = time.Second
)

// meta is what is stored beside a printer's reference picture.
type meta struct {
	// Z is the bed height the reference was taken at, nil when the printer
	// did not report one.
	Z *float64 `json:"z,omitempty"`
}

func (p pictures) metaPath(device string) (string, error) {
	file, err := p.path(device, pictureReference)
	if err != nil {
		return "", err
	}

	return filepath.Join(filepath.Dir(file), "reference.json"), nil
}

// readMeta answers the stored meta, or an empty one.
func (p pictures) readMeta(device string) meta {
	file, err := p.metaPath(device)
	if err != nil {
		return meta{}
	}

	data, err := os.ReadFile(file) // #nosec G304 -- built from a checked id and a fixed name
	if err != nil {
		return meta{}
	}

	var m meta
	if json.Unmarshal(data, &m) != nil {
		return meta{}
	}

	return m
}

func (p pictures) writeMeta(device string, m meta) error {
	file, err := p.metaPath(device)
	if err != nil {
		return err
	}

	data, err := json.Marshal(m)
	if err != nil {
		return err
	}

	tmp := file + ".tmp"
	if err = os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}

	return os.Rename(tmp, file)
}

func (p pictures) removeMeta(device string) {
	if file, err := p.metaPath(device); err == nil {
		_ = os.Remove(file)
	}
}

var errNoHeight = errors.New("the printer reports no bed height")

// bedHeight reads the printer's bed height (/axis/z) and its state.
func bedHeight(ctx context.Context, devices devices, device string) (float64, string, error) {
	d, err := devices.Get(ctx, deviceapi.GetParams{ID: device})
	if err != nil {
		return 0, "", err
	}

	var state string
	_ = json.Unmarshal(d.State["/state"], &state)

	raw, ok := d.State["/axis/z"]
	if !ok {
		return 0, state, errNoHeight
	}

	var z float64
	if err := json.Unmarshal(raw, &z); err != nil || math.IsNaN(z) || math.IsInf(z, 0) {
		return 0, state, errNoHeight
	}

	return z, state, nil
}

// atHeight reports whether z is the reference height.
func atHeight(z, want float64) bool { return math.Abs(z-want) <= heightTolerance }

// stoppedStates are printer states in which the print that started is over.
var stoppedStates = map[string]bool{"IDLE": true, "FINISHED": true, "STOPPED": true, "READY": true, "ERROR": true}

// waitForHeight waits until the bed has stood at want for heightSteady. It
// answers false with a reason when the print ends, the wait runs out or ctx
// ends. sleep is time.Sleep in a running module; tests shorten it.
func (g *guard) waitForHeight(ctx context.Context, device string, want float64) (bool, string) {
	start := g.now()
	deadline := start.Add(heightWait)

	var (
		since   time.Time
		running bool // the printer was seen printing since the start
	)

	for {
		z, state, err := bedHeight(ctx, g.devices, device)

		switch {
		case err != nil:
			since = time.Time{}
		case stoppedStates[state]:
			if running || g.now().Sub(start) >= startGrace {
				return false, "the print ended before the bed reached the height of the reference"
			}

			since = time.Time{}
		case atHeight(z, want):
			if since.IsZero() {
				since = g.now()
			}

			if g.now().Sub(since) >= heightSteady {
				return true, ""
			}
		default:
			since = time.Time{}
		}

		if err == nil && !stoppedStates[state] {
			running = true
		}

		if g.now().After(deadline) {
			return false, "the bed did not reach the height of the reference in time"
		}

		if err := g.sleep(ctx, heightPoll); err != nil {
			return false, "the extension stopped while waiting"
		}
	}
}
