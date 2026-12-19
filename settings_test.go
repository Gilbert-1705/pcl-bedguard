package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func valid() Settings {
	return Settings{Action: "warn", Region: "0,0,100,100", Tolerance: 2, Sensitivity: 50, Frames: 4, FFmpeg: "ffmpeg"}
}

func TestSettingsRefuseBadValues(t *testing.T) {
	cases := map[string]func(*Settings){
		"action":          func(s *Settings) { s.Action = "explode" },
		"region count":    func(s *Settings) { s.Region = "0,0,100" },
		"region outside":  func(s *Settings) { s.Region = "50,0,60,100" },
		"region tiny":     func(s *Settings) { s.Region = "0,0,5,100" },
		"region text":     func(s *Settings) { s.Region = "a,b,c,d" },
		"tolerance":       func(s *Settings) { s.Tolerance = 51 },
		"sensitivity":     func(s *Settings) { s.Sensitivity = 0 },
		"frames":          func(s *Settings) { s.Frames = 11 },
		"camera scheme":   func(s *Settings) { s.CameraURL = "file:///etc/passwd" },
		"camera port":     func(s *Settings) { s.CameraURL = "http://camera.example:22/snap.jpg" },
		"camera no host":  func(s *Settings) { s.CameraURL = "rtsp://" },
		"camera ftp":      func(s *Settings) { s.CameraURL = "ftp://camera.example/x" },
		"region negative": func(s *Settings) { s.Region = "-1,0,50,50" },
	}

	for name, change := range cases {
		s := valid()
		change(&s)

		if err := s.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSettingsAcceptGoodValues(t *testing.T) {
	s := valid()
	s.CameraURL = "rtsp://camera.example:554/live"
	s.CameraUsername, s.CameraPassword = "viewer", "not-a-real-password"
	s.Action = " Pause "

	if err := s.check(); err != nil {
		t.Fatal(err)
	}

	if s.Action != actionPause || !strings.Contains(s.CameraURL, "viewer:") || !s.configured() {
		t.Fatalf("settings = %+v", s)
	}
}

func TestPicturesStayInTheirFolder(t *testing.T) {
	p := pictures{dir: t.TempDir()}

	for _, device := range []string{"", "..", "../x", "a/b", "a b", strings.Repeat("a", 129)} {
		if err := p.write(device, pictureReference, []byte{1}); err == nil {
			t.Errorf("device %q was written", device)
		}
	}

	if err := p.write("ok", "../../etc", []byte{1}); err == nil {
		t.Error("a picture name with a path was written")
	}

	if err := p.write("ok", pictureLast, []byte("x")); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Join(p.dir, "ok", "last.jpg"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("stored picture: %v, mode %v", err, info.Mode().Perm())
	}
}

func TestGrabArgsRestrictRTSP(t *testing.T) {
	args := ffmpegCamera{ffmpeg: "ffmpeg", url: "rtsp://camera.example/live"}.grabArgs(3)

	i := slices.Index(args, "-protocol_whitelist")
	if i < 0 || args[i+1] != rtspProtocols || !slices.Contains(args, "tcp") {
		t.Fatalf("args = %v", args)
	}

	if j := slices.Index(args, "-frames:v"); j < 0 || args[j+1] != "3" {
		t.Fatalf("args = %v", args)
	}
}

// TestFFmpegGrabsFrames runs the real ffmpeg on a local test video, when one
// is installed.
func TestFFmpegGrabsFrames(t *testing.T) {
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}

	video := filepath.Join(t.TempDir(), "bed.mp4")
	make := exec.Command(path, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=10",
		"-t", "3", "-pix_fmt", "yuv420p", video)
	if out, err := make.CombinedOutput(); err != nil {
		t.Fatalf("make the video: %v %s", err, out)
	}

	frames, err := ffmpegCamera{ffmpeg: path, url: video}.grab(context.Background(), 3)
	if err != nil || len(frames) != 3 {
		t.Fatalf("frames = %d, err = %v", len(frames), err)
	}

	if _, err = thumbnail(frames[0], full); err != nil {
		t.Fatalf("a grabbed frame is not usable: %v", err)
	}
}
