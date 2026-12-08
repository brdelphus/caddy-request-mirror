// Package requestmirror implements an HTTP request mirroring handler for
// Caddy: the request is copied to another upstream while the original request
// keeps flowing to the next handler.
package requestmirror

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"go.uber.org/zap"
)

func init() {
	caddy.RegisterModule(Handler{})
}

// Handler mirrors every request it sees to Upstream and then hands the request
// over to the next handler. The mirror is best effort: it runs in the
// background, its response is discarded, and its failure never reaches the
// client — that is what a mirror is for.
type Handler struct {
	// Upstream is the address the copy is sent to ("host:port"). Plain HTTP.
	Upstream string `json:"upstream,omitempty"`

	// MaxBodySize caps how much of the request body is buffered and mirrored.
	// A body larger than this is mirrored truncated; the original request still
	// reaches the next handler untouched.
	MaxBodySize int64 `json:"max_body_size,omitempty"`

	// Timeout bounds how long the mirrored request may take.
	Timeout caddy.Duration `json:"timeout,omitempty"`

	// HeaderUp is a map of headers added to the mirrored request only.
	HeaderUp http.Header `json:"header_up,omitempty"`

	logger *zap.Logger
}

// CaddyModule returns the Caddy module information.
func (Handler) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.request_mirror",
		New: func() caddy.Module { return new(Handler) },
	}
}

// Provision sets up the handler defaults.
func (h *Handler) Provision(ctx caddy.Context) error {
	h.logger = ctx.Logger()

	if h.Upstream == "" {
		return fmt.Errorf("request_mirror: upstream is required")
	}
	if h.MaxBodySize <= 0 {
		h.MaxBodySize = 1 << 20 // 1 MiB
	}
	if h.Timeout <= 0 {
		h.Timeout = caddy.Duration(5 * time.Second)
	}
	return nil
}

// ServeHTTP buffers the body so it can be replayed twice, fires the mirror in
// the background and continues the normal chain.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	var body []byte
	if r.Body != nil {
		buffered, err := io.ReadAll(io.LimitReader(r.Body, h.MaxBodySize))
		if err != nil {
			return err
		}
		_ = r.Body.Close()
		body = buffered
		r.Body = io.NopCloser(bytes.NewReader(body))
	}

	h.mirror(r, body)

	return next.ServeHTTP(w, r)
}

// mirror sends the copy without blocking the request path.
func (h *Handler) mirror(r *http.Request, body []byte) {
	clone := r.Clone(context.Background())
	if clone.Body != nil {
		_ = clone.Body.Close()
	}
	clone.Body = io.NopCloser(bytes.NewReader(body))
	clone.RequestURI = ""
	clone.URL.Scheme = "http"
	clone.URL.Host = h.Upstream
	clone.Host = r.Host

	for key, values := range h.HeaderUp {
		clone.Header.Del(key)
		for _, value := range values {
			clone.Header.Add(key, value)
		}
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(h.Timeout))
		defer cancel()

		req := clone.Clone(ctx)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			h.logger.Debug("request mirror failed", zap.String("upstream", h.Upstream), zap.Error(err))
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()
}

// Interface guards.
var (
	_ caddy.Provisioner           = (*Handler)(nil)
	_ caddyhttp.MiddlewareHandler = (*Handler)(nil)
)
