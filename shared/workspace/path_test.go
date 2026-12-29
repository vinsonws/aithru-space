package workspace

import (
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	for _, org := range []string{"1", "static", "space", "east_2-", strings.Repeat("a", 63)} {
		for _, path := range []string{"", "/", "/assets/index.js", "/_apps/drive/a%20b"} {
			code, suffix, ok := Split(Base(org) + path)
			if !ok || org != code || suffix != path {
				t.Errorf("split %q %q: %q %q %v", org, path, code, suffix, ok)
			}
		}
	}
	for _, bad := range []string{"/space/apps", "/o//space", "/o/West/space", "/o/-a/space", "/o/a/spaceX", "/o/a%2Fb/space", "/o/a/%73pace", "/o/%61/space", Base(strings.Repeat("x", 64))} {
		if _, _, ok := Split(bad); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestLoginTarget(t *testing.T) {
	for _, path := range []string{
		"/apps", "/sharing?tab=received", "/apps/agent",
		"/apps/agent/shared/turns/a.r1", "/apps/agent/shared/turns/msg:1",
		"/apps/agent/shared/turns/msg%3A2", "/apps/drive/shared/resources/file/Ab_12-3",
		"/apps/page/shared/documents/doc_1",
	} {
		if org, dest := LoginTarget(Base("acme") + path); org != "acme" || dest != path {
			t.Errorf("bad return for %q: %q %q", path, org, dest)
		}
	}
	if org, path := LoginTarget("/space/sharing?tab=links"); org != "" || path != "/sharing?tab=links" {
		t.Error("expected generic legacy bookmark")
	}
	for _, bad := range []string{
		"//other.example", "https://other.example/", "/space/apps/agent/shared/threads/123",
		"/o/a/space/login", "/o/a/space/admin", "/o/a/space/api/me", "/o/a/space/_apps/agent/api/threads",
		"/o/a/space/apps/agent/shared/../admin", "/o/a/space/apps/agent/shared/threads/%2F",
		"/o/a/space/apps/agent/shared/threads/123?token=x", "/o/a/space/sharing?tab=links&next=/admin",
		"/o/a/space/apps/agent/shared/threads/x#anything", "/o/a/space/apps/agent/shared/a/b/c/d",
	} {
		if org, path := LoginTarget(bad); org != "" || path != "" {
			t.Errorf("accepted %q", bad)
		}
	}
}
