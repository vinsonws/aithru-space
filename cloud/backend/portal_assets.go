package main

import (
	"mime"
	"net/http"
	"regexp"
	"strings"
)

// Only the subapp build's immutable chunks qualify. Entry HTML, asset indexes
// and application data must go through the live portal on every request.
var buildAsset = regexp.MustCompile(`^/_apps/[a-z0-9][a-z0-9._-]*/assets/[a-zA-Z0-9_.-]+-[a-zA-Z0-9_-]{8}\.(js|mjs|css)$`)

func cacheableBuildAsset(r *http.Request, resp *http.Response) bool {
	if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.ForceQuery ||
		r.Header.Get("Range") != "" || r.Header.Get("Authorization") != "" ||
		resp.StatusCode != http.StatusOK || resp.Header.Get("Set-Cookie") != "" ||
		!buildAsset.MatchString(r.URL.EscapedPath()) {
		return false
	}
	policy := resp.Header.Values("Cache-Control")
	if len(policy) != 1 || !strings.EqualFold(policy[0], "public, max-age=31536000, immutable") {
		return false
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return false
	}
	if strings.HasSuffix(r.URL.Path, ".css") {
		return media == "text/css"
	}
	return media == "text/javascript" || media == "application/javascript"
}
