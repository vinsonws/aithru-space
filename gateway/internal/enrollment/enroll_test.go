package enrollment

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/vinsonws/aithru-space/shared/credential"
)

func TestFreshGrantPreservesFirstCandidate(t *testing.T) {
	var valid atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !valid.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path != "/api/gateway/register" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	cfg := server.Client().Transport.(*http.Transport).TLSClientConfig
	path := filepath.Join(t.TempDir(), "identity")
	attempt := func() (Identity, error) {
		code, _ := credential.Token()
		if err := os.WriteFile(path+".code", []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
		return Enroll(context.Background(), cfg, server.URL, "east", "gateway", path, path+".code")
	}
	if _, err := attempt(); err == nil {
		t.Fatal("unexpected registration")
	}
	saved, err := readIdentity(path + ".pending")
	if err != nil {
		t.Fatal(err)
	}
	valid.Store(true)
	next, err := attempt()
	if err != nil || next.ID != saved.ID || next.Secret != saved.Secret || next.GrantDigest == saved.GrantDigest {
		t.Fatal("candidate lost or grant not replaced", err)
	}
	if err := writeIdentity(path+".pending", saved); err != nil {
		t.Fatal(err)
	}
	if _, err = attempt(); err == nil {
		t.Fatal("replaced unresolved rotation")
	}
}
