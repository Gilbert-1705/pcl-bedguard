package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// maxFrameBytes bounds one JPEG read from the camera.
const maxFrameBytes = 16 << 20

// grabTimeout bounds one grab: connecting to the camera and reading the
// frames. A print start waits for it, so it is short.
const grabTimeout = 20 * time.Second

// frameGap is the time between two frames of one grab.
const frameGap = 500 * time.Millisecond

// grabber takes n frames from the camera, frameGap apart.
type grabber interface {
	grab(ctx context.Context, n int) ([][]byte, error)
}

// cameraFor picks how to read the camera from its address: an RTSP stream is
// decoded by ffmpeg, an HTTP address is asked for one JPEG per frame.
func cameraFor(settings Settings) (grabber, error) {
	address, err := url.Parse(settings.CameraURL)
	if err != nil {
		return nil, fmt.Errorf("camera_url is not an address: %w", err)
	}

	switch strings.ToLower(address.Scheme) {
	case "rtsp", "rtsps":
		return ffmpegCamera{ffmpeg: settings.FFmpeg, url: settings.CameraURL}, nil
	case "http", "https":
		return snapshotCamera{url: settings.CameraURL, client: cameraClient(10 * time.Second)}, nil
	default:
		return nil, fmt.Errorf("camera_url %q: only rtsp://, rtsps://, http:// and https:// are read", address.Redacted())
	}
}

// ffmpegCamera reads an RTSP stream through ffmpeg.
type ffmpegCamera struct {
	ffmpeg string
	url    string
}

// rtspProtocols are the only protocols ffmpeg may open for the camera stream:
// RTSP over TCP, the RTP inside it, and TLS for rtsps://. Nothing the camera
// answers can make ffmpeg read a file, an HTTP address or another protocol.
const rtspProtocols = "rtsp,rtp,tcp,udp,tls"

// grabArgs are ffmpeg's arguments for n frames, two a second, as JPEGs on
// its standard output. Only RTSP addresses reach ffmpeg in a running module
// (cameraFor); the tests also hand it local files, which keep ffmpeg's
// default protocols.
func (c ffmpegCamera) grabArgs(n int) []string {
	scheme, _, _ := strings.Cut(c.url, "://")

	input := []string{"-i", c.url}
	if s := strings.ToLower(scheme); s == "rtsp" || s == "rtsps" {
		input = []string{"-rtsp_transport", "tcp", "-protocol_whitelist", rtspProtocols, "-i", c.url}
	}

	return slices.Concat([]string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-threads", "1", "-filter_threads", "1",
	}, input, []string{
		"-an",
		"-vf", "fps=2",
		"-frames:v", strconv.Itoa(n),
		"-c:v", "mjpeg", "-q:v", "3",
		"-f", "image2pipe", "-",
	})
}

func (c ffmpegCamera) grab(ctx context.Context, n int) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, grabTimeout)
	defer cancel()

	// ffmpeg comes from the admin-only setting `ffmpeg`, no shell is involved
	// and the arguments are fixed. Why this is safe: docs/security-notes.md.
	cmd := exec.CommandContext(ctx, c.ffmpeg, c.grabArgs(n)...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command, go.lang.security.audit.dangerous-exec-command
	logged := newRedactedLog("ffmpeg: ", c.url)
	cmd.Stderr = logged
	cmd.WaitDelay = 5 * time.Second

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}

	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", c.ffmpeg, err)
	}

	var frames [][]byte

	readErr := splitJPEGs(stdout, func(jpeg []byte) {
		if len(frames) < n {
			frames = append(frames, jpeg)
		}
	})

	waitErr := cmd.Wait()
	logged.Flush()

	if len(frames) > 0 {
		return frames, nil
	}

	switch {
	case ctx.Err() != nil:
		return nil, errors.New("the camera sent no frame in time")
	case readErr != nil && !errors.Is(readErr, io.EOF):
		return nil, readErr
	case waitErr != nil:
		return nil, fmt.Errorf("ffmpeg ended without a frame: %w", waitErr)
	default:
		return nil, errors.New("the camera sent no frame")
	}
}

// splitJPEGs cuts a stream of concatenated JPEGs at their start and end
// markers. ffmpeg's MJPEG encoder writes no embedded thumbnails, so the first
// end marker after a start marker ends the picture.
func splitJPEGs(r io.Reader, each func([]byte)) error {
	in := bufio.NewReaderSize(r, 1<<20)

	var (
		current bytes.Buffer
		inside  bool
		prev    byte
	)

	for {
		b, err := in.ReadByte()
		if err != nil {
			return err
		}

		switch {
		case !inside && prev == 0xFF && b == 0xD8:
			inside = true

			current.Reset()
			current.Write([]byte{0xFF, 0xD8})
		case inside:
			current.WriteByte(b)

			if prev == 0xFF && b == 0xD9 {
				inside = false

				each(bytes.Clone(current.Bytes()))
			} else if current.Len() > maxFrameBytes {
				inside = false
			}
		}

		prev = b
	}
}

// snapshotCamera asks a URL that answers one JPEG.
type snapshotCamera struct {
	url    string
	client *http.Client
}

func (c snapshotCamera) grab(ctx context.Context, n int) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, grabTimeout)
	defer cancel()

	var (
		frames  [][]byte
		lastErr error
	)

	for i := range n {
		if i > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(frameGap):
			}

			if ctx.Err() != nil {
				break
			}
		}

		picture, err := fetchJPEG(ctx, c.client, c.url)
		if err != nil {
			lastErr = err
			c.logProblem(err)

			continue
		}

		frames = append(frames, picture)
	}

	if len(frames) == 0 {
		if lastErr == nil {
			lastErr = errors.New("the camera sent no frame in time")
		}

		return nil, plainProblem(lastErr)
	}

	return frames, nil
}

// logProblem writes the whole reason to the log, redacted.
func (c snapshotCamera) logProblem(err error) {
	logged := newRedactedLog("snapshot: ", c.url)
	_, _ = io.WriteString(logged, err.Error())
	logged.Flush()
}

// plainProblem is why the camera could not be read, for the tab. An error of
// the HTTP client quotes the whole address, which can hold credentials in its
// path or query and names a host of the operator's network. Whoever may see
// the printer reads this text, so the client's own words stay in the log.
func plainProblem(err error) error {
	var client *url.Error

	switch {
	case errors.Is(err, errRedirect):
		return errRedirect
	case !errors.As(err, &client):
		return err
	case client.Timeout():
		return errors.New("the camera did not answer in time")
	default:
		return errors.New("the camera could not be reached; the log says why")
	}
}

func fetchJPEG(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the camera answered %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFrameBytes+1))
	if err != nil {
		return nil, errors.New("the picture of the camera broke off")
	}

	if len(body) > maxFrameBytes || len(body) < 4 || body[0] != 0xFF || body[1] != 0xD8 {
		return nil, errors.New("the camera did not answer a JPEG")
	}

	return body, nil
}
