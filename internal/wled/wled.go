// Package wled sends the colours of the spool slots to a WLED controller
// through its JSON API (POST /json/state).
//
// The module paints the LEDs of segment 0 one range at a time ("i" with
// start, stop and colour). Ranges of other printers on the same controller
// stay as they are, so one controller can serve several printers.
package wled

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/gilbert-1705/pcl-spoolglow/internal/layout"
)

// Port is the only port the module connects to. It is declared under egress
// in module.yaml; an address with another port is refused.
const Port = "80"

// Timeout bounds one request to a controller.
const Timeout = 3 * time.Second

// dimLevel is the brightness of the active slot in the low half of a pulse.
const dimLevel = 64

// maxAnswer bounds how much of a controller's answer is read.
const maxAnswer = 64 << 10

// ErrAddress is wrapped by every error about a controller address.
var ErrAddress = errors.New("the WLED address is not usable")

// Problem names why a controller address is not usable. It never holds the
// address, so it can be shown to anyone who sees the settings page.
type Problem string

// The problems Endpoint reports.
const (
	ProblemNotAddress Problem = "not_address"
	ProblemScheme     Problem = "scheme"
	ProblemUser       Problem = "user"
	ProblemHost       Problem = "host"
	ProblemPort       Problem = "port"
	ProblemPath       Problem = "path"
	ProblemQuery      Problem = "query"
)

var problemText = map[Problem]string{
	ProblemNotAddress: "not an address",
	ProblemScheme:     "it has to start with http://",
	ProblemUser:       "it may not carry a user or password",
	ProblemHost:       "it names no host",
	ProblemPort:       "only port " + Port + " is allowed",
	ProblemPath:       "it may not have a path",
	ProblemQuery:      "it may not have a query or fragment",
}

// AddressError is the error Endpoint answers. It wraps ErrAddress.
type AddressError struct {
	Problem Problem
}

func (e *AddressError) Error() string {
	return ErrAddress.Error() + ": " + problemText[e.Problem]
}

func (e *AddressError) Unwrap() error { return ErrAddress }

func refuse(p Problem) (string, error) { return "", &AddressError{Problem: p} }

// Color is one LED colour with a separate white channel: red, green, blue,
// white, each 0 to 255. On an RGB strip the white value is ignored.
type Color [4]uint8

// ints answers the colour as numbers. A []uint8 would be written as base64.
func (c Color) ints() []int { return []int{int(c[0]), int(c[1]), int(c[2]), int(c[3])} }

// Scaled answers the colour at level/255 of its brightness, for pulsing.
func (c Color) Scaled(level uint8) Color {
	var out Color
	for i, v := range c {
		out[i] = uint8(uint16(v) * uint16(level) / 255)
	}

	return out
}

// Off is a dark LED.
var Off = Color{}

// Scene is what one printer's strip shows.
type Scene struct {
	Plan layout.Plan
	// Active is the slot in use, counted from 1, and 0 for none.
	Active int
	// ActiveColor paints the active slot.
	ActiveColor Color
	// Dim paints the active slot at a quarter of its colour: the low half of
	// a pulse while the MMU changes filament.
	Dim bool
	// Idle paints every other slot.
	Idle Color
	// Gap paints the LEDs between slots.
	Gap Color
}

// Ranges answers the scene as WLED's "i" list: start, stop and colour for
// each slot and gap, in the order of the plan.
func (s Scene) Ranges() []any {
	out := make([]any, 0, 3*(len(s.Plan.Slots)+len(s.Plan.Gaps)))

	for n, r := range s.Plan.Slots {
		c := s.Idle
		if n+1 == s.Active {
			c = s.ActiveColor
			if s.Dim {
				c = c.Scaled(dimLevel)
			}
		}

		out = append(out, r.Start, r.Stop, c.ints())
	}

	for _, r := range s.Plan.Gaps {
		out = append(out, r.Start, r.Stop, s.Gap.ints())
	}

	return out
}

// state is the body of POST /json/state.
type state struct {
	On  bool    `json:"on"`
	Bri int     `json:"bri"`
	Seg segment `json:"seg"`
}

type segment struct {
	ID int   `json:"id"`
	I  []any `json:"i"`
}

// Body is the JSON the module sends for one scene at a brightness of 1 to
// 255.
func Body(s Scene, brightness int) ([]byte, error) {
	return json.Marshal(state{On: true, Bri: brightness, Seg: segment{ID: 0, I: s.Ranges()}})
}

// Endpoint checks a controller address and answers the URL of its state API.
// Only plain http on port 80 is allowed, without user, path, query or
// fragment: WLED serves its API there, and module.yaml declares nothing else.
func Endpoint(address string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return refuse(ProblemNotAddress)
	}

	switch {
	case u.Scheme != "http":
		return refuse(ProblemScheme)
	case u.User != nil:
		return refuse(ProblemUser)
	case u.Hostname() == "":
		return refuse(ProblemHost)
	case u.Port() != "" && u.Port() != Port:
		return refuse(ProblemPort)
	case u.Path != "" && u.Path != "/":
		return refuse(ProblemPath)
	case u.RawQuery != "" || u.Fragment != "" || u.Opaque != "":
		return refuse(ProblemQuery)
	}

	return "http://" + net.JoinHostPort(u.Hostname(), Port) + "/json/state", nil
}

// Client sends scenes to controllers.
type Client struct {
	http *http.Client
}

// NewClient answers a client with a fixed timeout that follows no redirects
// and ignores proxy settings: a controller lives in the local network.
func NewClient() *Client {
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: Timeout}).DialContext,
		ResponseHeaderTimeout: Timeout,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}

	return &Client{http: &http.Client{
		Timeout:   Timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// Send posts one body to a controller's state API. endpoint comes from
// Endpoint.
func (c *Client) Send(ctx context.Context, endpoint string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build the request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("the controller did not answer: %s", reason(err))
	}
	defer resp.Body.Close()

	answer, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the controller answered HTTP %d", resp.StatusCode)
	}

	var ok struct {
		Success bool `json:"success"`
	}
	if json.Unmarshal(answer, &ok) != nil || !ok.Success {
		return errors.New("the controller did not confirm the colours")
	}

	return nil
}

// reason names why a request failed without the address: errors from
// net/http and net repeat the URL and the IP address, which do not belong
// in a log.
func reason(err error) string {
	var (
		dns     *net.DNSError
		timeout interface{ Timeout() bool }
	)

	switch {
	case errors.As(err, &dns):
		return "its name could not be resolved"
	case errors.Is(err, context.Canceled):
		return "the request was cancelled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "timed out"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "host not reachable"
	default:
		return "connection failed"
	}
}
