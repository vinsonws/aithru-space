package relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type moduleBinding struct {
	Release string   `json:"release"`
	Entries []string `json:"entries"`
}

type moduleFile struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// The index cache belongs to one immutable registry snapshot. Failed reads are retryable.
type moduleAssets struct {
	app       appBinding
	transport http.RoundTripper
	mu        sync.Mutex
	files     map[string]moduleFile
}

var modulePath = regexp.MustCompile(`^/modules/([a-f0-9]{64})/(app|shared|companion|widgets/[a-zA-Z0-9_-]{1,80})/(style\.css|(index|view|chunk-[a-zA-Z0-9_-]+)\.mjs)$`)

func (m *moduleAssets) serve(a *gatewayAuth, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		gatewayError(w, r, 405, "METHOD_NOT_ALLOWED")
		return
	}
	match := modulePath.FindStringSubmatch(r.URL.EscapedPath())
	modules := m.app.Modules
	if match == nil || (match[2] == "companion" && m.app.AppKey != "agent") || modules == nil || match[1] != modules.Release || !slices.Contains(modules.Entries, match[2]) {
		gatewayError(w, r, 404, "GATEWAY_MODULE_NOT_FOUND")
		return
	}
	guest := match[2] == "shared" && r.Context().Value(tunnelRequest{}) == nil && len(r.CookiesNamed(sessionCookie)) == 0
	if !guest && a.verifiedSession(w, r, nil) == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	files := m.index(ctx)
	if files == nil {
		gatewayError(w, r, 502, "GATEWAY_MODULE_INDEX_INVALID")
		return
	}
	name := match[2] + "/" + match[3]
	file, ok := files[name]
	if !ok {
		gatewayError(w, r, 404, "GATEWAY_MODULE_NOT_FOUND")
		return
	}
	kind := "text/javascript"
	if match[3] == "style.css" {
		kind = "text/css"
	}
	data, valid := m.read(ctx, name, kind, file.Size, file.SHA256)
	if !valid || int64(len(data)) != file.Size {
		gatewayError(w, r, 502, "GATEWAY_MODULE_ASSET_INVALID")
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(data)
}

func (m *moduleAssets) index(ctx context.Context) map[string]moduleFile {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.files != nil {
		return m.files
	}
	modules := m.app.Modules
	data, ok := m.read(ctx, "index.json", "application/json", 512<<10, modules.Release)
	var index struct {
		ABI     int                   `json:"abi"`
		AppKey  string                `json:"appKey"`
		Entries []string              `json:"entries"`
		Files   map[string]moduleFile `json:"files"`
	}
	if !ok || json.Unmarshal(data, &index) != nil || index.ABI != 1 || index.AppKey != m.app.AppKey || !slices.Equal(index.Entries, modules.Entries) {
		return nil
	}
	for _, entry := range modules.Entries {
		if index.Files[entry+"/index.mjs"].SHA256 == "" || index.Files[entry+"/style.css"].SHA256 == "" {
			return nil
		}
	}
	m.files = index.Files
	return m.files
}

// New requests carry no browser headers. RoundTrip never follows redirects.
func (m *moduleAssets) read(ctx context.Context, name, kind string, limit int64, digest string) ([]byte, bool) {
	if limit < 0 || limit > 32<<20 {
		return nil, false
	}
	url := strings.TrimSuffix(m.app.Endpoint, "/") + "/modules/" + m.app.Modules.Release + "/" + name
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := m.transport.RoundTrip(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit || (contentType != kind && !(kind == "text/javascript" && contentType == "application/javascript")) {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, false
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]) == digest
}
