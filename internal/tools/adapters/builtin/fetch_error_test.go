package builtin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/tools/domain"
)

const l09Marker = "MARKER-L09-server-chosen"

// TestAFailedFetchsErrorIsTainted_REQ_SEC_006: Go's client quotes a redirect hop's URL — the
// server's choice — in the error of a fetch that then fails, refuses its scheme or cannot parse
// it. Such an error reaches the model as the call's result, so it is tainted, as a fetched page
// is (T-HRD-32, lead L09 of the 2026-11-30 audit). A URL refused before anything is sent is the
// model's own text and is not.
func TestAFailedFetchsErrorIsTainted_REQ_SEC_006(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/drop":
			w.Header().Set("Location", "/x?note="+l09Marker+"+TEXT")
			w.WriteHeader(http.StatusFound)
		case "/x":
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		case "/scheme":
			w.Header().Set("Location", "ftp://h/"+l09Marker)
			w.WriteHeader(http.StatusFound)
		case "/short":
			// A body shorter than it said: the read fails after the server answered.
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(l09Marker))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
		case "/huge":
			w.Header().Set("Location", "http://[::1"+l09Marker+strings.Repeat("x", 1<<20)+"/")
			w.WriteHeader(http.StatusFound)
		case "/unparseable":
			w.Header().Set("Location", "http://[::1"+l09Marker+"/")
			w.WriteHeader(http.StatusFound)
		}
	}))
	defer srv.Close()

	f := newFetchURL(FetchConfig{
		Forbidden: func(netip.AddrPort) bool { return false },
		Egress:    &memEgress{}, Redact: func(s string) string { return s },
	})
	for _, path := range []string{"/drop", "/scheme", "/unparseable"} {
		_, err := fetch(t, f, srv.URL+path)
		if err == nil || !strings.Contains(err.Error(), l09Marker) {
			t.Fatalf("%s: precondition: the error %v does not carry the server's text", path, err)
		}
		if !domain.IsTainted(err) {
			t.Errorf("%s: the error %q carries the server's text and is not tainted", path, err)
		}
	}
	if _, err := fetch(t, f, srv.URL+"/short"); err == nil || !domain.IsTainted(err) {
		t.Errorf("a body cut short: %v, want a tainted error", err)
	}
	// A server's text in an error is bounded as a page is: a Location of a megabyte that does
	// not parse is not handed to the model whole.
	if _, err := fetch(t, f, srv.URL+"/huge"); err == nil || !domain.IsTainted(err) || len(err.Error()) > maxFetchErrorBytes+64 {
		n := 0
		if err != nil {
			n = len(err.Error())
		}
		t.Errorf("a megabyte Location: %d bytes of error, tainted %v; want tainted and at most %d", n, domain.IsTainted(err), maxFetchErrorBytes)
	}
	if !domain.IsTainted(&domain.TaintedError{Err: errors.New("x")}) {
		t.Error("a *TaintedError is not read as tainted")
	}
	if _, err := fetch(t, f, "ftp://h/x"); err == nil || domain.IsTainted(err) {
		t.Errorf("a URL refused before it is sent: %v, want an untainted error", err)
	}
}
