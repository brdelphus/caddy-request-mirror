package requestmirror

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"go.uber.org/zap"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func newHandler(t *testing.T, upstream string) *Handler {
	t.Helper()
	h := &Handler{Upstream: upstream, logger: zap.NewNop()}
	h.MaxBodySize = 1 << 20
	h.Timeout = caddy.Duration(2 * time.Second)
	return h
}

// TestMirrorReachesTheUpstreamAndTheClientThePrimary is the whole contract: the
// client gets the answer of the next handler, and the mirror upstream receives
// the same request.
func TestMirrorReachesTheUpstreamAndTheClientThePrimary(t *testing.T) {
	var hits int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if got := r.Header.Get("X-Mirror"); got != "yes" {
			t.Errorf("mirrored request lost its headers: %q", got)
		}
		if r.URL.Path != "/mirrored" {
			t.Errorf("mirrored request lost its path: %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusTeapot)
	}))
	defer sink.Close()

	h := newHandler(t, sink.Listener.Addr().String())
	h.HeaderUp = http.Header{"X-Mirror": {"yes"}}

	next := caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("primary"))
		return nil
	})

	req := httptest.NewRequest(http.MethodPost, "/mirrored", http.NoBody)
	rec := httptest.NewRecorder()
	if err := h.ServeHTTP(rec, req, next); err != nil {
		t.Fatalf("ServeHTTP: %v", err)
	}

	if rec.Code != http.StatusOK || rec.Body.String() != "primary" {
		t.Fatalf("the client must get the primary response, got %d %q", rec.Code, rec.Body.String())
	}
	// The mirror is asynchronous; give it a moment.
	for i := 0; i < 100; i++ {
		if atomic.LoadInt32(&hits) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the mirror upstream never received the request")
}

// TestMirrorFailureDoesNotReachTheClient pins the fire-and-forget contract: a
// dead mirror upstream must not break the response.
func TestMirrorFailureDoesNotReachTheClient(t *testing.T) {
	h := newHandler(t, "127.0.0.1:1") // nothing listens there
	next := caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusOK)
		return nil
	})

	rec := httptest.NewRecorder()
	if err := h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody), next); err != nil {
		t.Fatalf("ServeHTTP: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected the primary response, got %d", rec.Code)
	}
}
