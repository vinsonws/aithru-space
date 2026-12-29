package workspace

import (
	"strings"
	"testing"
)

func TestGuestAllowed(t *testing.T) {
	module := "/_apps/page/modules/" + strings.Repeat("a", 64)
	for _, path := range []string{
		"/apps/agent/shared/turns/a%3Ab", "/apps/drive/shared/resources/folder/f1",
		"/assets/index-b.1.js", "/assets/fonts/family-5.3.0/normal.woff2",
		"/_apps/reports/", "/_apps/reports/assets/report.css",
		"/_apps/drive/locales/en-US/application.json", "/_apps/drive/pdfviewer.html",
		"/_apps/drive/assets/pdfjs/web/viewer.mjs", "/_apps/drive/assets/drawio/index.html",
		"/_apps/drive/static/img/viewers/monaco.svg",
		"/_apps/drive/assets/drawio/img/lib/mscae/Azure%20API%20for%20FHIR.svg",
		"/api/portal/apps/agenda/shared-entry", module + "/shared/index.mjs",
		module + "/shared/chunk-X_9.mjs", module + "/shared/style.css",
	} {
		if !GuestAllowed("GET", path) || GuestAllowed("POST", path) {
			t.Errorf("expected read-only share asset %s", path)
		}
	}
	for _, path := range []string{
		"/_apps/agent/shared/api/threads/a%3A1/verify-code",
		"/_apps/drive/shared/api/drive/v1/resources/file/id/preview/related",
		"/_apps/page/shared/api/page/resource-media/id/activate",
		"/_apps/agenda/shared/api/items/r_123", "/_apps/app/shared/api",
	} {
		for _, method := range []string{"GET", "HEAD", "POST", "OPTIONS", "PUT", "DELETE", "PATCH", "CONNECT"} {
			want := method == "GET" || method == "HEAD" || method == "POST"
			if GuestAllowed(method, path) != want {
				t.Errorf("wrong guest policy for %s %s", method, path)
			}
		}
	}
	for _, path := range []string{
		"/", "/apps", "/sharing", "/admin", "/apps/agent", "/apps/page/shared/doc",
		"/assets/.env", "/assets/a.js.map", "/assets/../api/app.js", "/assets/%2e%2e/app.js",
		"/api/portal/apps", "/api/auth/session/restore", "/api/internal/gateway/organization",
		"/api/portal/apps/agent/shared-entry/extra", "/api/portal/apps/a%2fb/shared-entry",
		"/_apps/agent/service-worker.js", "/_apps/a/api/internal", "/_apps/a/shared/api-other",
		"/_apps/a/shared/api/../api", "/_apps/a/shared/api/%2E%2E", "/_apps/a/shared/api/a%252Fb",
		"/_apps/a/shared/api/a%5Cb", "/_apps/a/shared/api//x", "/_apps/a/shared/api/x;foo",
		module + "/index.json", module + "/app/index.mjs", module + "/widgets/w/index.mjs",
		module + "/shared/../app/index.mjs", "/_apps/a/modules/latest/shared/index.mjs",
	} {
		for _, m := range []string{"GET", "HEAD", "POST"} {
			if GuestAllowed(m, path) {
				t.Errorf("unexpected guest access to %s %s", m, path)
			}
		}
	}
}
