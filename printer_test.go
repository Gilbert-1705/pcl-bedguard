package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

func TestThePrinterOfTheSetting(t *testing.T) {
	one := deviceapi.Device{ID: "id-1", Name: "Core One"}
	two := deviceapi.Device{ID: "id-2", Name: "MK4S"}
	namedLikeOne := deviceapi.Device{ID: "id-3", Name: "id-1"}
	namesake := deviceapi.Device{ID: "id-4", Name: "core one"}
	retired := deviceapi.Device{ID: "id-5", Name: "Core One", Retired: true}

	for _, c := range []struct {
		name, want string
		devices    []deviceapi.Device
		id, err    string
	}{
		{"the only printer", "", []deviceapi.Device{one, retired}, "id-1", ""},
		{"no printer", "", nil, "", "no printer yet"},
		{"several and no setting", "", []deviceapi.Device{one, two}, "", "there are 2 printers"},
		{"by ID", "id-2", []deviceapi.Device{one, two}, "id-2", ""},
		{"by name", "mk4s", []deviceapi.Device{one, two}, "id-2", ""},
		{"by name, a retired namesake", "Core One", []deviceapi.Device{retired, one}, "id-1", ""},
		{"ID before a name, ID first", "id-1", []deviceapi.Device{one, namedLikeOne}, "id-1", ""},
		{"ID before a name, name first", "id-1", []deviceapi.Device{namedLikeOne, one}, "id-1", ""},
		{"ID before two names", "id-1", []deviceapi.Device{namedLikeOne, {ID: "id-6", Name: "ID-1"}, one}, "id-1", ""},
		{"a retired ID does not move to a name", "id-5", []deviceapi.Device{{ID: "id-6", Name: "id-5"}, retired}, "", "is retired"},
		{"two of the same name", "Core One", []deviceapi.Device{one, namesake}, "", "2 printers are called"},
		{"unknown", "XL", []deviceapi.Device{one, two}, "", "no printer has the name or ID"},
	} {
		t.Run(c.name, func(t *testing.T) {
			id, err := choosePrinter(c.want, c.devices)
			if id != c.id {
				t.Errorf("printer %q, want %q", id, c.id)
			}

			if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Errorf("error %v, want %q", err, c.err)
			}
		})
	}
}

// A second printer named like the ID in the setting must not stop the check.
func TestAPrinterNamedLikeTheIDDoesNotStopTheCheck(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: false}.jpeg(t)}}
	g, d := newTestGuard(t, actionPause, camera)
	g.settings.Printer = testDevice
	d.items = append([]deviceapi.Device{{ID: "printer-2", Name: testDevice}}, d.items...)
	g.device = ""

	if err := g.store.write(testDevice, pictureReference, scene{sheet: true}.jpeg(t)); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	g.onEvent(context.Background(), startEvent(t, testDevice, now), now)

	if len(d.commands) == 0 || d.commands[0].ID != testDevice {
		t.Fatalf("commands = %+v, want a pause of %s", d.commands, testDevice)
	}
}
