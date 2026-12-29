package main

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/workspace"
)

func (c *cloud) publicWorkspace(w http.ResponseWriter, r *http.Request) {
	org, path, ok := workspace.Split(r.URL.EscapedPath())
	if !ok {
		http.NotFound(w, r)
		return
	}
	base := workspace.Base(org)
	if path == "" || path == "/" {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		http.Redirect(w, r, base+"/apps", http.StatusSeeOther)
		return
	}
	http.StripPrefix(base, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.portal(w, r, org)
	})).ServeHTTP(w, r)
}

func workspaceNavigation(r *http.Request, org string) bool {
	if r.Method != "GET" || r.Header.Get("Upgrade") != "" || r.Header.Get("Authorization") != "" {
		return false
	}
	path := r.URL.EscapedPath()
	if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/_apps/") || strings.HasPrefix(path, "/assets/") {
		return false
	}
	// Link readers may omit Fetch Metadata. Keep API clients on JSON errors.
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" {
		return mode == "navigate"
	}
	_, next := workspace.LoginTarget(workspace.Base(org) + pageDestination(r.URL))
	return next != ""
}

func pageDestination(u *url.URL) string {
	path := u.EscapedPath()
	if path == "/sharing" {
		if tab := u.Query().Get("tab"); tab == "links" || tab == "received" {
			path += "?tab=" + tab
		}
	}
	return path
}

// Retain the organization even when the page itself cannot be replayed.
func loginReturn(org, path string) string {
	base := workspace.Base(org)
	if _, next := workspace.LoginTarget(base + path); next == "" {
		path = "/apps"
	}
	return "/login?next=" + url.QueryEscape(base+path)
}

// Old links do not identify an organization. Redirect only generic pages,
// never a particular shared resource, an API call or an upgrade.
func (c *cloud) legacyWorkspace(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if (r.Method != "GET" && r.Method != "HEAD") || r.Header.Get("Upgrade") != "" {
		http.NotFound(w, r)
		return
	}
	path := pageDestination(r.URL)
	switch path {
	case "", "/":
		path = "/apps"
	case "/login":
		dest := "/login"
		if org, next := workspace.LoginTarget(r.URL.Query().Get("next")); org == "" && next != "" {
			dest += "?next=" + url.QueryEscape("/space"+next)
		}
		http.Redirect(w, r, dest, http.StatusSeeOther)
		return
	}
	if _, next := workspace.LoginTarget("/space" + path); next == "" {
		if strings.HasPrefix(path, "/apps/") && strings.Contains(path, "/shared/") {
			http.Error(w, "此分享链接缺少组织标识，请向分享者获取新链接。", http.StatusGone)
			return
		}
		http.NotFound(w, r)
		return
	}
	var org string
	err := c.db.QueryRowContext(r.Context(), "SELECT o.org_code"+activeMember, credential.Digest(cookie(r, "member"))).Scan(&org)
	if errors.Is(err, sql.ErrNoRows) {
		dest := "/login"
		if path != "/apps" {
			dest += "?next=" + url.QueryEscape("/space"+path)
		}
		http.Redirect(w, r, dest, http.StatusSeeOther)
		return
	}
	if err != nil {
		appError(w, err)
		return
	}
	http.Redirect(w, r, workspace.Base(org)+path, http.StatusSeeOther)
}

func workspaceHeaders(h http.Header, org string) {
	base := workspace.Base(org)
	// Gateway normalizes same-upstream redirects to root-relative paths.
	if loc, err := url.Parse(h.Get("Location")); err == nil && loc.Scheme == "" && loc.Host == "" &&
		strings.HasPrefix(loc.EscapedPath(), "/") && !strings.HasPrefix(loc.EscapedPath(), "//") {
		if loc.Path == "/login" {
			h.Set("Location", loginReturn(org, "/apps"))
		} else {
			h.Set("Location", base+loc.String())
		}
	}
	if paths := h.Get("X-Aithru-App-Paths"); paths != "" {
		var mounted []string
		for _, path := range strings.Fields(paths) {
			if strings.HasPrefix(path, "/space/apps/") {
				mounted = append(mounted, base+strings.TrimPrefix(path, "/space"))
			}
		}
		h.Set("X-Aithru-App-Paths", strings.Join(mounted, " "))
	}
}
