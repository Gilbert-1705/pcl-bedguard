package config

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/gilbert-1705/pcl-spoolglow/internal/wled"
)

// defaults are the values module.yaml gives every option.
func defaults() Settings {
	return Settings{
		Brightness: 128, IdleColor: IdleWhite, IdleBrightness: 40, White: WhiteChannel,
		FollowChamber: true, ActiveColor: "#FF6A00", FilamentColor: true,
		FinishedColor: "#00CC44", Refresh: "30s",
	}
}

func TestDefaultsAreValid(t *testing.T) {
	got, err := defaults().Check()
	if err != nil {
		t.Fatal(err)
	}

	for n := 1; n <= Controllers; n++ {
		if _, ok := got.Endpoint(n); ok {
			t.Errorf("controller %d is set without an address", n)
		}
	}

	want := Look{
		Brightness: 128, Idle: wled.Color{0, 0, 0, 40}, Gap: wled.Off, FollowChamber: true,
		Active: wled.Color{255, 106, 0, 0}, FilamentColor: true,
		Finished: wled.Color{0, 0xCC, 0x44, 0}, FinishedOn: true, Refresh: 30 * time.Second,
	}
	if got.Look != want {
		t.Fatalf("look %+v, want %+v", got.Look, want)
	}
}

func TestControllers(t *testing.T) {
	s := defaults()
	s.Controller1 = "http://wled-a.example"
	s.Controller8 = "http://wled-b.example:80/"

	got, err := s.Check()
	if err != nil {
		t.Fatal(err)
	}

	if e, ok := got.Endpoint(1); !ok || e != "http://wled-a.example:80/json/state" {
		t.Errorf("controller 1 is %q, %v", e, ok)
	}

	if e, ok := got.Endpoint(8); !ok || e != "http://wled-b.example:80/json/state" {
		t.Errorf("controller 8 is %q, %v", e, ok)
	}

	for _, n := range []int{0, 2, 9} {
		if _, ok := got.Endpoint(n); ok {
			t.Errorf("controller %d answers", n)
		}
	}
}

// One unusable address refuses only its own controller; the others work.
func TestAnUnusableAddressRefusesOnlyItsController(t *testing.T) {
	s := defaults()
	s.Controller1 = "http://wled-a.example"
	s.Controller2 = "https://wled.example"
	s.Controller3 = "http://wled.example:8443/x"
	s.Controller4 = "http://user:pass@wled.example"
	s.Controller5 = "http://wled-b.example"

	got, err := s.Check()
	if err != nil {
		t.Fatalf("one bad address failed the whole check: %v", err)
	}

	for _, n := range []int{1, 5} {
		if _, ok := got.Endpoint(n); !ok {
			t.Errorf("controller %d is not usable", n)
		}
	}

	for _, n := range []int{2, 3, 4} {
		if _, ok := got.Endpoint(n); ok {
			t.Errorf("controller %d with a bad address answers", n)
		}
	}

	want := []Refused{
		{Controller: 2, Problem: wled.ProblemScheme},
		{Controller: 3, Problem: wled.ProblemPort},
		{Controller: 4, Problem: wled.ProblemUser},
	}
	if r := got.Refused(); !slices.Equal(r, want) {
		t.Errorf("refused %+v, want %+v", r, want)
	}
}

func TestNothingRefusedAnswersAnEmptyList(t *testing.T) {
	got, err := defaults().Check()
	if err != nil {
		t.Fatal(err)
	}

	if r := got.Refused(); r == nil || len(r) != 0 {
		t.Errorf("refused %#v, want an empty list", r)
	}
}

func TestMixedWhite(t *testing.T) {
	s := defaults()
	s.White = WhiteMixed

	got, err := s.Check()
	if err != nil {
		t.Fatal(err)
	}

	if got.Look.Idle != (wled.Color{40, 40, 40, 0}) {
		t.Fatalf("idle %v, want mixed white", got.Look.Idle)
	}
}

func TestCheckRefuses(t *testing.T) {
	cases := map[string]func(*Settings){
		"brightness 0":       func(s *Settings) { s.Brightness = 0 },
		"brightness 256":     func(s *Settings) { s.Brightness = 256 },
		"idle level 300":     func(s *Settings) { s.IdleBrightness = 300 },
		"bad idle colour":    func(s *Settings) { s.IdleColor = "blue" },
		"bad finished":       func(s *Settings) { s.FinishedColor = "green" },
		"unknown white":      func(s *Settings) { s.White = "warm" },
		"bad colour":         func(s *Settings) { s.ActiveColor = "orange" },
		"refresh too short":  func(s *Settings) { s.Refresh = "1s" },
		"refresh not a time": func(s *Settings) { s.Refresh = "often" },
	}

	for name, change := range cases {
		s := defaults()
		change(&s)

		if _, err := s.Check(); !errors.Is(err, ErrSettings) {
			t.Errorf("%s: err %v, want ErrSettings", name, err)
		}
	}
}

func TestIdleColourAndFinishedOff(t *testing.T) {
	s := defaults()
	s.IdleColor, s.IdleBrightness, s.FinishedColor = "#FF8000", 128, FinishedOff

	got, err := s.Check()
	if err != nil {
		t.Fatal(err)
	}

	if got.Look.Idle != (wled.Color{128, 64, 0, 0}) {
		t.Errorf("idle %v, want the colour at half brightness", got.Look.Idle)
	}

	if got.Look.FinishedOn {
		t.Error("finished_color off still shows a colour")
	}
}

func TestParseColor(t *testing.T) {
	for in, want := range map[string]wled.Color{
		"#000000":   {},
		"#FF6A00":   {255, 106, 0, 0},
		"#ff6a00":   {255, 106, 0, 0},
		"#11223380": {0x11, 0x22, 0x33, 0},
	} {
		got, err := ParseColor(in)
		if err != nil || got != want {
			t.Errorf("ParseColor(%q) = %v, %v; want %v", in, got, err, want)
		}
	}

	for _, bad := range []string{"", "FF6A00", "#FF6A0", "#GG0000", "#FF6A00F"} {
		if _, err := ParseColor(bad); err == nil {
			t.Errorf("ParseColor(%q) gave no error", bad)
		}
	}
}
