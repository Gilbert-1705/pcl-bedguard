package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gilbert-1705/pcl-spoolglow/internal/config"
	"github.com/gilbert-1705/pcl-spoolglow/internal/store"
	"github.com/gilbert-1705/pcl-spoolglow/internal/wled"
)

// A controller whose address is not usable is listed as refused, with why and
// without its address; the strips on the other controllers keep working and
// can still be saved.
func TestARefusedControllerLeavesTheOthersWorking(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	good := checked(t)
	err = st.Replace([]store.Printer{
		{DeviceID: "a1", Controller: 1, LEDs: 10},
		{DeviceID: "b2", Controller: 2, LEDs: 5},
	}, func(n int) bool { _, ok := good.Endpoint(n); return ok })
	if err != nil {
		t.Fatal(err)
	}

	// The operator mistypes controller_2 after both strips were saved.
	settings := config.Settings{
		Controller1: "http://a.example", Controller2: "https://b.example:8443/x",
		Brightness: 100, IdleColor: config.IdleWhite, IdleBrightness: 40, White: config.WhiteChannel,
		ActiveColor: "#FF0000", FinishedColor: "#00FF00", Refresh: "30s",
	}

	cfg, err := settings.Check()
	if err != nil {
		t.Fatalf("one bad address stopped the module: %v", err)
	}

	out := &fakeSender{}
	p := newPainter(cfg, out, quiet())
	out.settle = p.settle
	p.assign(context.Background(), st.Printers())
	p.settle()

	if out.count(endpointA) == 0 {
		t.Fatal("the strip on the good controller stayed dark")
	}

	for endpoint := range out.sent {
		if strings.Contains(endpoint, "b.example") {
			t.Fatalf("the refused controller was sent to: %s", endpoint)
		}
	}

	s := &service{
		cfg: cfg, store: st, painter: p,
		follower: fixedPrinters{{ID: "a1", Name: "A", Connected: true}, {ID: "b2", Name: "B", Connected: true}},
		access:   &fakeAccess{observes: map[string][]string{"ann": {"a1", "b2"}}},
		devices:  knownDevices{"a1": true, "b2": true},
	}

	w := call(t, s, "ann", http.MethodGet, "/setup", "")

	var got setup
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", w.Code, w.Body)
	}

	if len(got.Controllers) != 1 || got.Controllers[0] != 1 {
		t.Errorf("controllers %v, want only 1", got.Controllers)
	}

	if len(got.Refused) != 1 || got.Refused[0] != (config.Refused{Controller: 2, Problem: wled.ProblemScheme}) {
		t.Errorf("refused %+v, want controller 2 for its scheme", got.Refused)
	}

	if len(got.Printers) != 2 {
		t.Errorf("printers %+v, want both strips kept", got.Printers)
	}

	if strings.Contains(w.Body.String(), "example") || strings.Contains(w.Body.String(), "8443") {
		t.Fatalf("a controller address leaked: %s", w.Body)
	}

	// The strip on the good controller can still be changed; the one on the
	// refused controller is kept as it is.
	w = call(t, s, "ann", http.MethodPut, "/printers/a1",
		`{"device_id":"a1","controller":1,"leds":12,"first":0,"gap":0,"reverse":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("saving next to a refused controller: status %d, body %s", w.Code, w.Body)
	}

	// A changed strip cannot go on the refused controller.
	w = call(t, s, "ann", http.MethodPut, "/printers/b2",
		`{"device_id":"b2","controller":2,"leds":6,"first":0,"gap":0,"reverse":false}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a changed strip on the refused controller: status %d, want 422", w.Code)
	}
}

// Without refused controllers the list is empty, not null, so the page can
// read it as it is.
func TestSetupAnswersAnEmptyRefusedList(t *testing.T) {
	s, _ := testService(t)

	w := call(t, s, "ann", http.MethodGet, "/setup", "")
	if !strings.Contains(w.Body.String(), `"refused":[]`) {
		t.Fatalf("body %s, want an empty refused list", w.Body)
	}
}
