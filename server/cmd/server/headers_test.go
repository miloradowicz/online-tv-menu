package main

import (
	"net/http"
	"testing"

	"github.com/miloradowicz/online-tv-menu/server/internal/adminapi"
)

// TestAPIAnswers checks what every /api/ answer carries (SPEC §4.4) and the catch-all: JSON answers,
// errors, redirects, a path no endpoint has and a method a path doesn't take; /health is left alone.
func TestAPIAnswers(t *testing.T) {
	st := startSignIn(t)
	b := newBrowser(t, st)
	for _, tt := range []struct {
		method, path string
		status       int
		code         adminapi.ErrorCode // the Error answered, if any
		allow        string
	}{
		{http.MethodGet, "/api/sign-in", http.StatusFound, "", ""},
		{http.MethodDelete, "/api/session", http.StatusUnauthorized, adminapi.ErrorCodeSessionNone, ""},
		{http.MethodGet, "/api/no-such-thing", http.StatusNotFound, adminapi.ErrorCodeNotFound, ""},
		{http.MethodPost, "/api/franchises/1/rename", http.StatusNotFound, adminapi.ErrorCodeNotFound, ""},
		{http.MethodPost, "/api/franchises/1", http.StatusMethodNotAllowed, "", "GET, HEAD, PATCH, DELETE"},
		{http.MethodGet, "/api/", http.StatusNotFound, adminapi.ErrorCodeNotFound, ""},
		{http.MethodPost, "/api/sign-in", http.StatusMethodNotAllowed, "", "GET, HEAD"},
		{http.MethodGet, "/api/session", http.StatusUnauthorized, adminapi.ErrorCodeSessionNone, ""},
		{http.MethodPut, "/api/session", http.StatusMethodNotAllowed, "", "GET, HEAD, DELETE"},
	} {
		resp, body := b.do(tt.method, b.admin+tt.path)
		name := tt.method + " " + tt.path
		if resp.StatusCode != tt.status {
			t.Errorf("%s = %d %s, want %d", name, resp.StatusCode, body, tt.status)
			continue
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q, want no-store", name, got)
		}
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options %q, want nosniff", name, got)
		}
		switch {
		case tt.code != "":
			if got := errorIn(t, body).Code; got != tt.code {
				t.Errorf("%s: code %s, want %s", name, got, tt.code)
			}
		case tt.allow != "":
			if got := resp.Header.Get("Allow"); got != tt.allow || body != "" {
				t.Errorf("%s: Allow %q, body %q; want Allow %q and no body", name, got, body, tt.allow)
			}
		}
	}

	resp, _ := b.do(http.MethodGet, b.admin+healthPath)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "" || resp.Header.Get("X-Content-Type-Options") != "" {
		t.Errorf("/health = %d with Cache-Control %q, X-Content-Type-Options %q; want 200 without them",
			resp.StatusCode, resp.Header.Get("Cache-Control"), resp.Header.Get("X-Content-Type-Options"))
	}
}
