package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// placeholder values, no real access
const (
	testUser = "lab-cam"
	testPass = "lab only@value"
)

// refused answers the address of a port nobody listens on.
func refused(t *testing.T) string {
	t.Helper()

	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()

	return s.URL
}

func TestACameraErrorNeverShowsTheAddress(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() }))
	defer slow.Close()

	moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://other.invalid/snap?pwd="+url.QueryEscape(testPass))
		w.WriteHeader(http.StatusFound)
	}))
	defer moved.Close()

	for name, base := range map[string]string{"refused": refused(t), "slow": slow.URL, "redirect": moved.URL} {
		address, _ := url.Parse(base + "/key-in-path/snap.cgi")
		address.User = url.UserPassword(testUser, testPass)
		address.RawQuery = url.Values{"user": {testUser}, "pwd": {testPass}}.Encode()

		c := snapshotCamera{url: address.String(), client: cameraClient(200 * time.Millisecond)}

		_, err := c.grab(context.Background(), 1)
		if err == nil {
			t.Fatalf("%s: no error", name)
		}

		for _, secret := range []string{"lab", "value", "key-in-path", "127.0.0.1", "other.invalid", "://"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: %q shows %q", name, err, secret)
			}
		}
	}
}

func TestTheLogKeepsOnlySchemeAndHost(t *testing.T) {
	address := "rtsp://" + testUser + ":" + url.PathEscape(testPass) + "@camera.invalid:554/key-in-path?pwd=" + url.QueryEscape(testPass)

	var out bytes.Buffer

	l := newRedactedLog("ffmpeg: ", address)
	l.out = &out

	// Split in the middle of the address: a line is redacted whole.
	line := "[in#0] Error opening input " + address + ": Connection refused\nlogin " + testPass + " refused"
	_, _ = l.Write([]byte(line[:60]))
	_, _ = l.Write([]byte(line[60:]))
	l.Flush()

	for _, secret := range []string{testUser, "value", "key-in-path", "pwd"} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("the log shows %q: %s", secret, out.String())
		}
	}

	if !strings.Contains(out.String(), "@camera.invalid:554/…") || !strings.Contains(out.String(), "refused") {
		t.Errorf("the log no longer says which camera and why: %s", out.String())
	}
}

func TestOnlyTheDeclaredCameraAddressesAreTaken(t *testing.T) {
	for address, ok := range map[string]bool{
		"rtsp://camera.invalid/live":       true,
		"rtsps://camera.invalid/live":      true,
		"http://camera.invalid:8080/snap":  true,
		"https://camera.invalid/snap":      true,
		"http://camera.invalid:22/":        false,
		"https://camera.invalid:9443/":     false,
		"file:///etc/passwd":               false,
		"concat:a|b":                       false,
		"-i":                               false,
		"http://":                          false,
		"http://camera.invalid:99999/snap": false,
	} {
		if err := checkCameraURL(address); (err == nil) != ok {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestFFmpegMayOnlyOpenTheStream(t *testing.T) {
	args := ffmpegCamera{url: "RTSP://camera.invalid/live"}.grabArgs(4)

	i := slices.Index(args, "-protocol_whitelist")
	if i < 0 || args[i+1] != rtspProtocols || i > slices.Index(args, "-i") {
		t.Errorf("no whitelist before the input: %v", args)
	}
}

func TestARedirectStaysOnTheCamera(t *testing.T) {
	picture := []byte{0xFF, 0xD8, 0xFF, 0xD9}

	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/a" {
			http.Redirect(w, req, "/b", http.StatusFound)

			return
		}

		_, _ = w.Write(picture)
	}))
	defer s.Close()

	frames, err := snapshotCamera{url: s.URL + "/a", client: cameraClient(time.Second)}.grab(context.Background(), 1)
	if err != nil || !bytes.Equal(frames[0], picture) {
		t.Errorf("a redirect on the camera itself: %v", err)
	}
}

func TestSplitJPEGs(t *testing.T) {
	stream := []byte{1, 2, 0xFF, 0xD8, 7, 0xFF, 0xD9, 9, 0xFF, 0xD8, 8, 0xFF, 0xD9, 0xFF, 0xD8, 3}

	var got [][]byte

	_ = splitJPEGs(bytes.NewReader(stream), func(b []byte) { got = append(got, b) })

	if len(got) != 2 || got[0][2] != 7 || got[1][2] != 8 {
		t.Errorf("got %v", got)
	}
}
