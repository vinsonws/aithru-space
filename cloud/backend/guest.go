package main

import (
	"net/http"

	"github.com/vinsonws/aithru-space/shared/workspace"
)

// An optional restore on the share page may report "no login here". The hint
// never authorizes a request, changes a login, or gets forwarded to Gateway.
func shareProbe(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.EscapedPath() == "/api/auth/session/restore" &&
		r.Header.Get("X-Space-Share") == "1" && r.Header.Get("X-Space-Generation") == ""
}

func guestRequest(r *http.Request) bool {
	return r.Header.Get("X-Space-Generation") == "" && r.Header.Get("Upgrade") == "" &&
		r.Header.Get("Service-Worker") == "" && len(r.Trailer) == 0 &&
		(r.Method != http.MethodPost || r.Header.Get("Sec-Fetch-Site") != "cross-site") &&
		workspace.GuestAllowed(r.Method, r.URL.EscapedPath())
}

// Build from a positive list. In particular no browser credentials, member
// activity, forwarded identity, method overrides, or tunnel headers survive.
func setGuestHeaders(out *http.Request, binding string) {
	h := make(http.Header)
	for _, key := range []string{
		"Accept", "Accept-Encoding", "Accept-Language", "Content-Type", "Range", "If-Range",
		"If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since", "X-Request-Id",
	} {
		if values := out.Header.Values(key); len(values) != 0 {
			h[key] = values
		}
	}
	if workspace.IsGuestAPI(out.URL.EscapedPath()) {
		for _, key := range []string{"X-Agent-Access-Proof", "X-Drive-Access-Proof", "X-Agenda-Access-Proof",
			"X-Page-Share-Proof", "X-Page-Media", "X-Page-Media-Key"} {
			if value := out.Header.Get(key); value != "" {
				h.Set(key, value)
			}
		}
	}
	if out.Method == http.MethodPost {
		// portal has already checked the browser's origin.
		h.Set("Origin", "http://platform")
	}
	h.Set("X-Space-Guest", "share")
	h.Set("X-Space-Binding", binding)
	out.Header, out.Trailer = h, nil
}
