package wled

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gilbert-1705/pcl-spoolglow/internal/layout"
)

func TestEndpoint(t *testing.T) {
	good := map[string]string{
		"http://wled.example":    "http://wled.example:80/json/state",
		"http://wled.example/":   "http://wled.example:80/json/state",
		"http://wled.example:80": "http://wled.example:80/json/state",
		" http://192.0.2.10 ":    "http://192.0.2.10:80/json/state",
		"http://[2001:db8::1]":   "http://[2001:db8::1]:80/json/state",
	}
	for in, want := range good {
		got, err := Endpoint(in)
		if err != nil || got != want {
			t.Errorf("Endpoint(%q) = %q, %v; want %q", in, got, err, want)
		}
	}

	bad := map[string]Problem{
		"":                               ProblemScheme,
		"wled.example":                   ProblemScheme,
		"https://wled.example":           ProblemScheme,
		"ftp://wled.example":             ProblemScheme,
		"http://user:pass@wled.example":  ProblemUser,
		"http://wled.example:8080":       ProblemPort,
		"http://wled.example/json/state": ProblemPath,
		"http://wled.example/?x=1":       ProblemQuery,
		"http://wled.example/#top":       ProblemQuery,
		"http://:80":                     ProblemHost,
		"http://wled example\x7f":        ProblemNotAddress,
	}
	for in, want := range bad {
		_, err := Endpoint(in)

		var refused *AddressError
		if !errors.Is(err, ErrAddress) || !errors.As(err, &refused) || refused.Problem != want {
			t.Errorf("Endpoint(%q) err %v, want problem %q", in, err, want)
		}

		if err != nil && strings.Contains(err.Error(), "example") {
			t.Errorf("Endpoint(%q) err %q names the address", in, err)
		}
	}
}

func TestBody(t *testing.T) {
	plan, err := layout.Strip{LEDs: 20, Gap: 1, Slots: 3}.Cut()
	if err != nil {
		t.Fatal(err)
	}

	body, err := Body(Scene{
		Plan: plan, Active: 2,
		ActiveColor: Color{255, 0, 0, 0}, Idle: Color{0, 0, 0, 60}, Gap: Off,
	}, 128)
	if err != nil {
		t.Fatal(err)
	}

	// 18 lit LEDs: 6, 6, 6 with gaps at 6 and 13.
	want := `{"on":true,"bri":128,"seg":{"id":0,"i":[0,6,[0,0,0,60],7,13,[255,0,0,0],14,20,[0,0,0,60],6,7,[0,0,0,0],13,14,[0,0,0,0]]}}`
	if string(body) != want {
		t.Fatalf("body\n%s\nwant\n%s", body, want)
	}
}

func TestBodyWithoutActiveSlot(t *testing.T) {
	plan, _ := layout.Strip{LEDs: 10, Slots: 5}.Cut()

	body, _ := Body(Scene{Plan: plan, Active: 0, ActiveColor: Color{255}, Idle: Color{0, 0, 0, 50}}, 100)
	if strings.Contains(string(body), "[255,0,0,0]") {
		t.Fatalf("no slot is active, yet one is painted: %s", body)
	}
}

func TestSend(t *testing.T) {
	var got []byte

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/json/state" ||
			r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "wrong request", http.StatusBadRequest)

			return
		}

		got, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer server.Close()

	body := []byte(`{"on":true}`)
	if err := NewClient().Send(context.Background(), server.URL+"/json/state", body); err != nil {
		t.Fatal(err)
	}

	if string(got) != string(body) {
		t.Fatalf("controller got %s, want %s", got, body)
	}
}

func TestSendFailures(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"error status": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "busy", http.StatusServiceUnavailable)
		},
		"no confirmation": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]bool{"success": false})
		},
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.com/json/state", http.StatusFound)
		},
	} {
		server := httptest.NewServer(handler)

		if err := NewClient().Send(context.Background(), server.URL+"/json/state", []byte(`{}`)); err == nil {
			t.Errorf("%s: no error", name)
		}

		server.Close()
	}
}

// A failed request names the cause, not the address.
func TestSendErrorHidesAddress(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	endpoint := server.URL + "/json/state"
	server.Close()

	err := NewClient().Send(context.Background(), endpoint, []byte(`{}`))
	if err == nil {
		t.Fatal("no error from a closed server")
	}

	host := strings.TrimPrefix(server.URL, "http://")
	if strings.Contains(err.Error(), host) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("the error repeats the address: %v", err)
	}
}

func TestDimActiveSlot(t *testing.T) {
	plan, _ := layout.Strip{LEDs: 10, Slots: 5}.Cut()

	body, _ := Body(Scene{Plan: plan, Active: 1, ActiveColor: Color{255, 128, 0, 0}, Dim: true}, 100)
	if !strings.Contains(string(body), `0,2,[64,32,0,0]`) {
		t.Fatalf("slot 1 is not dimmed to a quarter: %s", body)
	}
}

func TestScaled(t *testing.T) {
	if got := (Color{255, 100, 0, 200}).Scaled(255); got != (Color{255, 100, 0, 200}) {
		t.Errorf("full scale changed the colour: %v", got)
	}

	if got := (Color{255, 100, 0, 200}).Scaled(0); got != Off {
		t.Errorf("zero scale is not off: %v", got)
	}
}
