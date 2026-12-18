package main

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"sync"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"

	"github.com/gilbert-1705/pcl-spoolglow/internal/config"
	"github.com/gilbert-1705/pcl-spoolglow/internal/store"
)

// maxBody bounds a request body. A full list of printers is a few kB.
const maxBody = 64 << 10

// service is what the routes work on.
type service struct {
	cfg      config.Checked
	store    *store.Store
	painter  *painter
	follower interface{ snapshot() []printerInfo }
	access   checker
	// devices tells a removed printer from one the person may not see.
	devices interface {
		Get(ctx context.Context, params deviceapi.GetParams) (deviceapi.Device, error)
	}

	// saving makes one PUT /printers read, merge and write at a time.
	saving sync.Mutex
}

// controllerSet answers which controllers the options set.
func (s *service) controllerSet(n int) bool {
	_, ok := s.cfg.Endpoint(n)

	return ok
}

// setup is GET /setup and the answer to PUT /printers.
type setup struct {
	// Controllers lists the numbers of the controllers set in the options.
	// Their addresses stay with the operator's settings.
	Controllers []int `json:"controllers"`
	// Refused lists the controllers whose address in the options is not
	// usable, with why. Their strips stay dark until the option is fixed;
	// the address itself is never sent.
	Refused  []config.Refused `json:"refused"`
	Slots    int              `json:"slots"`
	Printers []store.Printer  `json:"printers"`
	// Orphans counts the strips of printers that were removed from Prusa
	// Connect. Nobody can see them, so DELETE /orphans removes them.
	Orphans int `json:"orphans"`
}

// printerView is one printer as GET /printers answers it.
type printerView struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Model     string       `json:"model,omitempty"`
	Connected bool         `json:"connected"`
	MMU       bool         `json:"mmu"`
	Active    int          `json:"active"`
	Busy      bool         `json:"busy"`
	Strip     *stripStatus `json:"strip,omitempty"`
}

// routes is the module's HTTP surface under /api/v1/modules/<namespace>/.
// The host takes view_resource on the module before a GET and
// operate_resource before anything else. A person sees, assigns and tests
// only printers they may observe.
func (s *service) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /setup", func(w http.ResponseWriter, req *http.Request) {
		writeJSON(w, http.StatusOK, s.setupFor(req.Context(), routesapi.PrincipalOf(req)))
	})

	mux.HandleFunc("GET /printers", func(w http.ResponseWriter, req *http.Request) {
		person := routesapi.PrincipalOf(req)
		out := []printerView{}

		for _, pr := range s.follower.snapshot() {
			if !mayObserve(req.Context(), s.access, person, pr.ID) {
				continue
			}

			view := printerView{
				ID: pr.ID, Name: pr.Name, Model: pr.Model, Connected: pr.Connected,
				MMU: pr.Spools.Fitted, Active: pr.Spools.Active, Busy: pr.Spools.Busy,
			}
			if st, ok := s.painter.status(pr.ID); ok {
				view.Strip = &st
			}

			out = append(out, view)
		}

		writeJSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("PUT /printers", func(w http.ResponseWriter, req *http.Request) {
		person := routesapi.PrincipalOf(req)

		var body struct {
			Printers []store.Printer `json:"printers"`
		}
		if !readJSON(w, req, &body) {
			return
		}

		s.saving.Lock()
		defer s.saving.Unlock()

		// A person replaces the strips of the printers they may observe;
		// the strips of every other printer stay as they are.
		next := make([]store.Printer, 0, len(body.Printers))
		for _, pr := range body.Printers {
			if !mayObserve(req.Context(), s.access, person, pr.DeviceID) {
				writeError(w, http.StatusForbidden, "you may not see one of these printers")

				return
			}

			next = append(next, pr)
		}

		for _, pr := range s.store.Printers() {
			if !mayObserve(req.Context(), s.access, person, pr.DeviceID) {
				next = append(next, pr)
			}
		}

		s.save(w, req, person, next)
	})

	// One printer's strip, from the card on that printer's page. The other
	// strips stay as they are.
	mux.HandleFunc("PUT /printers/{id}", func(w http.ResponseWriter, req *http.Request) {
		id := req.PathValue("id")

		var body store.Printer
		if !readJSON(w, req, &body) {
			return
		}

		if body.DeviceID != "" && body.DeviceID != id {
			writeError(w, http.StatusBadRequest, "the printer in the body is not the printer in the path")

			return
		}

		body.DeviceID = id
		s.changeOne(w, req, id, &body)
	})

	mux.HandleFunc("DELETE /printers/{id}", func(w http.ResponseWriter, req *http.Request) {
		s.changeOne(w, req, req.PathValue("id"), nil)
	})

	// The strips of removed printers: no person may observe such a printer,
	// so no one could remove its strip otherwise, and its LEDs would stay
	// taken.
	mux.HandleFunc("DELETE /orphans", func(w http.ResponseWriter, req *http.Request) {
		// Removing changes the strips of everyone, so only a person may do
		// it: a request the host did not authorize as anyone is refused.
		person := routesapi.PrincipalOf(req)
		if strings.TrimSpace(person) == "" {
			writeError(w, http.StatusForbidden, "only a signed-in person may remove strips")

			return
		}

		s.saving.Lock()
		defer s.saving.Unlock()

		next := []store.Printer{}
		for _, pr := range s.store.Printers() {
			if !s.removed(req.Context(), pr.DeviceID) {
				next = append(next, pr)
			}
		}

		s.save(w, req, person, next)
	})

	mux.HandleFunc("POST /test", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			DeviceID string `json:"device_id"`
			Slot     int    `json:"slot"`
		}
		if !readJSON(w, req, &body) {
			return
		}

		if !mayObserve(req.Context(), s.access, routesapi.PrincipalOf(req), body.DeviceID) {
			writeError(w, http.StatusForbidden, "you may not see this printer")

			return
		}

		switch err := s.painter.test(req.Context(), body.DeviceID, body.Slot); {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, errNotAssigned):
			writeError(w, http.StatusNotFound, err.Error())
		default:
			writeError(w, http.StatusBadGateway, err.Error())
		}
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "no such route")
	})

	return mux
}

// changeOne sets or, with a nil strip, removes the strip of one printer the
// person may observe, and answers like PUT /printers.
func (s *service) changeOne(w http.ResponseWriter, req *http.Request, id string, strip *store.Printer) {
	person := routesapi.PrincipalOf(req)

	if !mayObserve(req.Context(), s.access, person, id) {
		writeError(w, http.StatusForbidden, "you may not see this printer")

		return
	}

	s.saving.Lock()
	defer s.saving.Unlock()

	next := make([]store.Printer, 0, len(s.store.Printers())+1)
	for _, pr := range s.store.Printers() {
		if pr.DeviceID != id {
			next = append(next, pr)
		}
	}

	if strip != nil {
		next = append(next, *strip)
	}

	s.save(w, req, person, next)
}

// save writes the strips, repaints them after the answer and answers with
// the person's setup.
func (s *service) save(w http.ResponseWriter, req *http.Request, person string, next []store.Printer) {
	if err := s.store.Replace(next, s.controllerSet); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())

			return
		}

		writeError(w, http.StatusInternalServerError, "the settings could not be saved")

		return
	}

	// The strips are painted after the answer, so a slow controller does not
	// hold the page.
	go func(ctx context.Context) { s.painter.assign(ctx, s.store.Printers()) }(context.WithoutCancel(req.Context()))

	writeJSON(w, http.StatusOK, s.setupFor(req.Context(), person))
}

// setupFor answers the controllers and the strips of the printers person may
// observe.
func (s *service) setupFor(ctx context.Context, person string) setup {
	out := setup{
		Controllers: []int{}, Refused: s.cfg.Refused(), Slots: store.Slots, Printers: []store.Printer{},
	}

	for n := 1; n <= config.Controllers; n++ {
		if s.controllerSet(n) {
			out.Controllers = append(out.Controllers, n)
		}
	}

	for _, pr := range s.store.Printers() {
		switch {
		case mayObserve(ctx, s.access, person, pr.DeviceID):
			out.Printers = append(out.Printers, pr)
		case s.removed(ctx, pr.DeviceID):
			out.Orphans++
		}
	}

	return out
}

// removed reports whether a printer was removed from Prusa Connect. A
// printer that cannot be read for any other reason counts as still there.
func (s *service) removed(ctx context.Context, id string) bool {
	if s.devices == nil {
		return false
	}

	d, err := s.devices.Get(ctx, deviceapi.GetParams{ID: id})

	return errors.Is(err, deviceapi.ErrNoDevice) || err == nil && d.Retired
}

// readJSON reads a bounded JSON body that holds nothing it does not know,
// and answers 400 otherwise.
//
// Only application/json is taken. A browser sends a plain form or text
// from another site without asking the server first, but never JSON, so
// this keeps such a request from changing a strip.
func readJSON(w http.ResponseWriter, req *http.Request, into any) bool {
	media, _, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "send the request as application/json")

		return false
	}

	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxBody))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, "the request is not valid JSON for this route")

		return false
	}

	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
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
