package main

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The ports module.yaml declares for camera_url are exactly the ports the
// process connects to (camera.go), so what an operator approves is what runs.
func TestTheDeclaredCameraPortsAreTheEnforcedOnes(t *testing.T) {
	text, err := os.ReadFile("module.yaml")
	if err != nil {
		t.Fatal(err)
	}

	line := regexp.MustCompile(`(?m)^\s*ports:\s*\[([0-9, ]+)\]`).FindSubmatch(text)
	if line == nil {
		t.Fatal("module.yaml declares no ports for camera_url")
	}

	var declared []int

	for _, part := range strings.Split(string(line[1]), ",") {
		port, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			t.Fatal(err)
		}

		declared = append(declared, port)
	}

	if !slices.Equal(declared, cameraPorts) {
		t.Fatalf("module.yaml declares %v, the process allows %v", declared, cameraPorts)
	}
}

// The version is the same in every place PCL or the builder reads it.
func TestTheVersionIsTheSameEverywhere(t *testing.T) {
	want := string(release)

	for file, pattern := range map[string]string{
		"module.yaml":     `(?m)^version:\s*(\S+)`,
		"openapi.json":    `"version":\s*"([^"]+)"`,
		"ui/package.json": `"version":\s*"([^"]+)"`,
	} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		got := regexp.MustCompile(pattern).FindSubmatch(text)
		if got == nil || string(got[1]) != want {
			t.Errorf("%s has version %q, main.go %q", file, got, want)
		}
	}
}
