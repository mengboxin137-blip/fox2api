package repository

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/MACOS-DO/sub4api/internal/service"
)

// Rust forwarder routing: selected accounts send chatgpt.com traffic through
// the local Rust sidecar so TLS/HTTP2 fingerprints match the official Codex
// client stack. Enabled only when CODEX_RUST_FORWARDER_URL is set and the
// account ID is listed in CODEX_RUST_FORWARDER_ACCOUNT_IDS (comma separated).
// On any forwarder transport error the request falls back to the direct path.
func rustForwarderTarget(req *http.Request, accountID int64) (string, bool) {
	base := strings.TrimSpace(os.Getenv("CODEX_RUST_FORWARDER_URL"))
	if base == "" || req == nil || req.URL == nil {
		return "", false
	}
	if !strings.EqualFold(req.URL.Host, "chatgpt.com") {
		return "", false
	}
	for _, part := range strings.Split(os.Getenv("CODEX_RUST_FORWARDER_ACCOUNT_IDS"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id == accountID {
			return base, true
		}
	}
	return "", false
}

// tryRustForwarder attempts the request through the sidecar. It returns
// (resp, true, nil) on success, (nil, false, nil) when routing does not
// apply or the sidecar failed and the caller should fall back to direct.
func (s *httpUpstreamService) tryRustForwarder(req *http.Request, proxyURL string, accountID int64, accountConcurrency int) (*http.Response, bool) {
	base, ok := rustForwarderTarget(req, accountID)
	if !ok {
		return nil, false
	}
	target, err := url.Parse(base)
	if err != nil || target.Host == "" {
		return nil, false
	}

	// Buffer the body so a fallback retry can resend it.
	var bodyBytes []byte
	if req.Body != nil && req.Body != http.NoBody {
		bodyBytes, err = io.ReadAll(req.Body)
		if err != nil {
			return nil, false
		}
		_ = req.Body.Close()
		req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(bodyBytes)), nil
		}
	}

	clone := req.Clone(req.Context())
	clone.URL.Scheme = target.Scheme
	clone.URL.Host = target.Host
	clone.Host = ""
	if bodyBytes != nil {
		clone.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		clone.ContentLength = int64(len(bodyBytes))
	}
	if proxyURL != "" {
		clone.Header.Set("X-Egress-Proxy", proxyURL)
	}

	entry, err := s.acquireClientWithProfile("", accountID, accountConcurrency, service.HTTPUpstreamProfileDefault)
	if err != nil {
		return nil, false
	}
	resp, err := doUpstreamRequest(entry.client, clone, s.upstreamDrainTimeout())
	if err != nil {
		atomic.AddInt64(&entry.inFlight, -1)
		atomic.StoreInt64(&entry.lastUsed, time.Now().UnixNano())
		// Fall back to the direct path; restore the original body.
		if bodyBytes != nil {
			req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}
		return nil, false
	}
	resp.Body = wrapTrackedBody(resp.Body, func() {
		atomic.AddInt64(&entry.inFlight, -1)
		atomic.StoreInt64(&entry.lastUsed, time.Now().UnixNano())
	})
	return resp, true
}
