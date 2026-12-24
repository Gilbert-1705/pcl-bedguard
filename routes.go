package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sync"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

// service is what the routes work on.
type service struct {
	guard  *guard
	access checker
	// ffmpegProblem is why ffmpeg cannot run, empty when it can or is not
	// needed (snapshot camera).
	ffmpegProblem func(ctx context.Context) string
}

// status is GET /status for one printer.
type status struct {
	// Configured is false while no camera is set.
	Configured bool `json:"configured"`
	// Watched is true when this printer is the one the camera looks at.
	Watched bool `json:"watched"`
	// Action is off, warn or pause.
	Action string `json:"action"`
	// Region is the part of the picture that is compared, in percent.
	Region rect `json:"region"`
	// Tolerance is how much of the bed may differ, in percent.
	Tolerance int `json:"tolerance"`
	// Reference is true when a reference picture is stored.
	Reference bool `json:"reference"`
	// ReferenceZ is the bed height of the reference, if the printer reported one.
	ReferenceZ *float64 `json:"reference_z,omitempty"`
	// Last is the last check of this printer, if any.
	Last *Check `json:"last,omitempty"`
	// CanPause is true when the module itself may operate this printer,
	// that is when somebody gave it the operator grant on the tab.
	CanPause bool `json:"can_pause"`
	// Problem is a setup problem the tab shows, such as a missing ffmpeg.
	Problem string `json:"problem,omitempty"`
}

// routes is the module's HTTP surface under /api/v1/modules/<namespace>/.
// The host takes view_resource on the module before a GET and
// operate_resource before anything else. On top of that, a person sees a
// printer's pictures only when they may observe it, and takes, removes or
// tests its reference only when they may operate it.
func (s *service) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /status", func(w http.ResponseWriter, req *http.Request) {
		device, ok := s.allowed(w, req, actionObserve)
		if !ok {
			return
		}

		writeJSON(w, http.StatusOK, s.statusOf(req.Context(), device))
	})

	mux.HandleFunc("GET /picture", func(w http.ResponseWriter, req *http.Request) {
		device, ok := s.allowed(w, req, actionObserve)
		if !ok {
			return
		}

		which := req.URL.Query().Get("which")
		if which != pictureReference && which != pictureLast {
			writeError(w, http.StatusBadRequest, "which has to be reference or last")

			return
		}

		data, err := s.guard.store.read(device, which)
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "there is no such picture")

			return
		}

		// Only a JPEG leaves this route: a stored file that does not start
		// like one is not sent.
		if err != nil || len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
			writeError(w, http.StatusInternalServerError, "the picture could not be read")

			return
		}

		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		// A JPEG served as image/jpeg with nosniff, not HTML.
		_, _ = w.Write(data) // nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter, go.lang.security.audit.xss.no-direct-write-to-responsewriter
	})

	mux.HandleFunc("POST /reference", func(w http.ResponseWriter, req *http.Request) {
		device, ok := s.allowed(w, req, actionOperate)
		if !ok || !s.watched(w, device) {
			return
		}

		frames, err := s.guard.camera.grab(req.Context(), 1)
		if err != nil {
			writeError(w, http.StatusBadGateway, "the camera could not be read: "+err.Error())

			return
		}

		if _, err = thumbnail(frames[0], s.guard.settings.region); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "the picture cannot be used as a reference: "+err.Error())

			return
		}

		if err = s.guard.store.write(device, pictureReference, frames[0]); err != nil {
			writeError(w, http.StatusInternalServerError, "the reference could not be stored")

			return
		}

		// The height the reference was taken at; a print start waits for it.
		var m meta
		if z, _, err := bedHeight(req.Context(), s.guard.devices, device); err == nil {
			m.Z = &z
		}

		if err = s.guard.store.writeMeta(device, m); err != nil {
			writeError(w, http.StatusInternalServerError, "the reference could not be stored")

			return
		}

		writeJSON(w, http.StatusOK, s.statusOf(req.Context(), device))
	})

	mux.HandleFunc("DELETE /reference", func(w http.ResponseWriter, req *http.Request) {
		device, ok := s.allowed(w, req, actionOperate)
		if !ok {
			return
		}

		if err := s.guard.store.remove(device, pictureReference); err != nil {
			writeError(w, http.StatusInternalServerError, "the reference could not be removed")

			return
		}

		s.guard.store.removeMeta(device)

		writeJSON(w, http.StatusOK, s.statusOf(req.Context(), device))
	})

	mux.HandleFunc("POST /test", func(w http.ResponseWriter, req *http.Request) {
		device, ok := s.allowed(w, req, actionOperate)
		if !ok || !s.watched(w, device) {
			return
		}

		// A test only shows the result; it never pauses.
		writeJSON(w, http.StatusOK, s.guard.check(req.Context(), device, "test", ""))
	})

	return mux
}

// allowed reads ?device= and answers whether the person may do action on it.
// It writes the refusal itself.
func (s *service) allowed(w http.ResponseWriter, req *http.Request, action string) (string, bool) {
	device := req.URL.Query().Get("device")
	if !validDevice.MatchString(device) {
		writeError(w, http.StatusBadRequest, "device names no printer")

		return "", false
	}

	if !may(req.Context(), s.access, routesapi.PrincipalOf(req), action, device) {
		writeError(w, http.StatusForbidden, "you may not "+action+" this printer")

		return "", false
	}

	return device, true
}

// watched answers whether the camera looks at device and writes the refusal
// when not.
func (s *service) watched(w http.ResponseWriter, device string) bool {
	if s.guard.camera == nil {
		writeError(w, http.StatusConflict, "no camera is set (camera_url)")

		return false
	}

	if s.guard.boundDevice() != device {
		writeError(w, http.StatusConflict, "the camera does not look at this printer (setting printer)")

		return false
	}

	return true
}

func (s *service) statusOf(ctx context.Context, device string) status {
	st := status{
		Configured: s.guard.camera != nil,
		Watched:    s.guard.boundDevice() == device,
		Action:     s.guard.settings.Action,
		Region:     s.guard.settings.region,
		Tolerance:  s.guard.settings.Tolerance,
		Reference:  s.guard.store.has(device, pictureReference),
		CanPause:   moduleMay(ctx, s.access, actionOperate, device),
		ReferenceZ: s.guard.store.readMeta(device).Z,
	}

	if st.Watched {
		st.Last = s.guard.lastCheck()

		if s.ffmpegProblem != nil {
			st.Problem = s.ffmpegProblem(ctx)
		}
	}

	return st
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"error": message})
}

// lateService answers the routes once configure has built the service, and
// 503 before that.
type lateService struct {
	mu      sync.Mutex
	handler http.Handler
}

func (l *lateService) set(s *service) {
	l.mu.Lock()
	l.handler = s.routes()
	l.mu.Unlock()
}

func (l *lateService) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	l.mu.Lock()
	h := l.handler
	l.mu.Unlock()

	if h == nil {
		writeError(w, http.StatusServiceUnavailable, "the extension is starting")

		return
	}

	h.ServeHTTP(w, req)
}
