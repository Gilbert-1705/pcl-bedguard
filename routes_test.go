package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

// fakeAccess allows the actions listed per person and device.
type fakeAccess map[string]bool // "person action device"

func (a fakeAccess) Check(_ context.Context, p accessapi.CheckParams) (accessapi.Decision, error) {
	return accessapi.Decision{Allowed: a[p.Subject+" "+p.Action+" "+p.ObjectID]}, nil
}

func call(t *testing.T, s *service, method, target, person string) *httptest.ResponseRecorder {
	t.Helper()

	path, query, _ := strings.Cut(target, "?")

	req, err := routesapi.Request{Method: method, Path: path, Query: query, Principal: person}.HTTP(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)

	return rec
}

func TestRoutesAskPerPrinter(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: true}.jpeg(t)}}
	g, _ := newTestGuard(t, actionPause, camera)
	s := &service{guard: g, access: fakeAccess{
		"user:viewer observe " + testDevice:   true,
		"user:operator observe " + testDevice: true,
		"user:operator operate " + testDevice: true,
	}}

	cases := []struct {
		method, target, person string
		want                   int
	}{
		{"GET", "/status?device=" + testDevice, "user:viewer", http.StatusOK},
		{"GET", "/status?device=" + testDevice, "user:stranger", http.StatusForbidden},
		{"GET", "/status?device=" + testDevice, "", http.StatusForbidden},
		{"GET", "/status?device=../etc", "user:viewer", http.StatusBadRequest},
		{"POST", "/reference?device=" + testDevice, "user:viewer", http.StatusForbidden},
		{"POST", "/test?device=" + testDevice, "user:viewer", http.StatusForbidden},
		{"DELETE", "/reference?device=" + testDevice, "user:viewer", http.StatusForbidden},
		{"POST", "/reference?device=" + testDevice, "user:operator", http.StatusBadRequest},
		{"POST", "/reference?name=%0a&device=" + testDevice, "user:operator", http.StatusBadRequest},
		{"POST", "/reference?name=Textured&device=" + testDevice, "user:operator", http.StatusOK},
		{"POST", "/reference?name=Textured&check=2026-12-24T10:00:00Z&device=" + testDevice, "user:operator", http.StatusConflict},
		{"POST", "/reference?name=Textured&check=x&device=" + testDevice, "user:operator", http.StatusBadRequest},
		{"GET", "/picture?device=" + testDevice + "&which=reference&id=../../x", "user:viewer", http.StatusBadRequest},
		{"GET", "/picture?device=" + testDevice + "&which=reference&id=00000000", "user:viewer", http.StatusNotFound},
		{"DELETE", "/reference?device=" + testDevice + "&id=../x", "user:operator", http.StatusBadRequest},
		{"DELETE", "/reference?device=" + testDevice + "&id=00000000", "user:operator", http.StatusNotFound},
		{"GET", "/picture?device=" + testDevice + "&which=../../x", "user:viewer", http.StatusBadRequest},
		{"GET", "/picture?device=" + testDevice + "&which=last", "user:stranger", http.StatusForbidden},
		{"POST", "/test?device=" + testDevice, "user:operator", http.StatusOK},
		{"DELETE", "/reference?device=" + testDevice, "user:operator", http.StatusOK},
	}

	for _, c := range cases {
		rec := call(t, s, c.method, c.target, c.person)
		if rec.Code != c.want {
			t.Errorf("%s %s as %q = %d %s, want %d", c.method, c.target, c.person, rec.Code, strings.TrimSpace(rec.Body.String()), c.want)
		}
	}

	if len(g.references(testDevice)) != 0 {
		t.Error("DELETE /reference left the reference")
	}
}

func TestReferenceNeedsTheWatchedPrinter(t *testing.T) {
	camera := &fakeCamera{frames: [][]byte{scene{sheet: true}.jpeg(t)}}
	g, _ := newTestGuard(t, actionWarn, camera)
	s := &service{guard: g, access: fakeAccess{"user:op operate printer-2": true}}

	if rec := call(t, s, "POST", "/reference?device=printer-2", "user:op"); rec.Code != http.StatusConflict {
		t.Fatalf("a reference for a printer the camera does not see = %d, want 409", rec.Code)
	}

	if camera.asked != 0 {
		t.Fatal("the camera was read for another printer")
	}
}

func TestStatusSaysWhetherTheModuleMayPause(t *testing.T) {
	g, _ := newTestGuard(t, actionPause, &fakeCamera{})
	s := &service{guard: g, access: fakeAccess{"user:v observe " + testDevice: true}}

	if rec := call(t, s, "GET", "/status?device="+testDevice, "user:v"); !strings.Contains(rec.Body.String(), `"can_pause":false`) {
		t.Fatalf("without the grant: %s", rec.Body)
	}

	s.access = fakeAccess{"user:v observe " + testDevice: true, " operate " + testDevice: true}

	if rec := call(t, s, "GET", "/status?device="+testDevice, "user:v"); !strings.Contains(rec.Body.String(), `"can_pause":true`) {
		t.Fatalf("with the grant: %s", rec.Body)
	}
}
