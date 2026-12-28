package enrollment

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vinsonws/aithru-space/shared/credential"
)

func TestFreshGrantPreservesFirstCandidate(t *testing.T) {
	var valid atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !valid.Load() || r.URL.Path == "/api/gateway/verify" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path != "/api/gateway/register" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		var e credential.Enrollment
		json.NewDecoder(r.Body).Decode(&e)
		json.NewEncoder(w).Encode(credential.Registration{Org: "east", Binding: "binding", CredentialID: e.CredentialID})
	}))
	defer server.Close()
	cfg := server.Client().Transport.(*http.Transport).TLSClientConfig
	path := filepath.Join(t.TempDir(), "identity")
	attempt := func() (Identity, error) {
		code, _ := credential.Token()
		if err := os.WriteFile(path+".code", []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
		return Enroll(context.Background(), cfg, server.URL, path, path+".code", "", nil)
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

func TestEndpoints(t *testing.T) {
	for _, tc := range []struct{ base, origin, wss string }{
		{"https://CLOUD.example:443/", "https://cloud.example", "cloud.example:443"},
		{"https://192.168.1.29", "https://192.168.1.29", "192.168.1.29:443"},
		{"https://[::1]:8443", "https://[::1]:8443", "[::1]:8443"},
	} {
		origin, wss, err := Endpoints(tc.base)
		if err != nil || origin != tc.origin || wss != tc.wss {
			t.Errorf("%s: got %s %s %v", tc.base, origin, wss, err)
		}
	}
	for _, base := range []string{"", "http://cloud", "https://", "https://:443", "https://a:b@cloud", "https://cloud/secret", "https://cloud/%2f", "https://cloud//", "https://cloud?token", "https://cloud#", "https://cloud:0", "https://cloud:65536", "https://cloud:"} {
		if _, _, err := Endpoints(base); err == nil {
			t.Errorf("accepted %q", base)
		}
	}
}

func TestPrivateCodeAndTrust(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "/not-allowed", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "identity")
	code, _ := credential.Token()
	if err := os.WriteFile(path+".code", []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path+".code", 0644); err != nil {
		t.Fatal(err)
	}
	cfg := server.Client().Transport.(*http.Transport).TLSClientConfig
	attempt := func(config *tls.Config) {
		t.Helper()
		if _, err := Enroll(t.Context(), config, server.URL, path, path+".code", "", nil); err == nil {
			t.Fatal("unexpected success")
		}
	}
	attempt(cfg)
	if err := os.Chmod(path+".code", 0600); err != nil {
		t.Fatal(err)
	}
	attempt(&tls.Config{RootCAs: x509.NewCertPool()})
	if requests.Load() != 0 {
		t.Fatal("code sent despite trust or permission error")
	}
	attempt(cfg)
	if requests.Load() != 1 {
		t.Fatal("followed registration redirect")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected promotion")
	}
}

func TestRecoveryWithOnlyCandidateSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity")
	key, _ := credential.Token()
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var req struct{ ID, Secret string }
		if r.URL.Path != "/api/gateway/verify" || json.NewDecoder(r.Body).Decode(&req) != nil || req.ID != "candidate" || req.Secret != key {
			t.Error("unexpected recovery request")
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(credential.Registration{Org: "east", Binding: "a", CredentialID: req.ID})
	}))
	defer server.Close()
	cfg := server.Client().Transport.(*http.Transport).TLSClientConfig
	pending := Identity{Cloud: server.URL, ID: "candidate", Secret: key}
	if err := writeIdentity(path+".pending", pending); err != nil {
		t.Fatal(err)
	}
	if _, err := Enroll(t.Context(), cfg, server.URL+"/other", path, "", "", nil); err == nil {
		t.Fatal("invalid origin")
	}
	if _, err := Enroll(t.Context(), cfg, "https://other.example", path, "", "", nil); err == nil {
		t.Fatal("different Cloud")
	}
	for range 2 {
		got, err := Enroll(t.Context(), cfg, server.URL, path, "", "", nil)
		if err != nil || got.Org != "east" || got.Binding != "a" || got.ID != pending.ID {
			t.Fatal("failed to recover saved candidate", err)
		}
	}
	if requests.Load() != 1 {
		t.Fatal("re-enrolled on restart")
	}
	if _, err := os.Stat(path + ".pending"); !os.IsNotExist(err) {
		t.Fatal("candidate not cleared")
	}
}

func TestRotationRequiresSameBindingAndExplicitCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity")
	key, _ := credential.Token()
	code, _ := credential.Token()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/gateway/register":
			var req credential.Enrollment
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Current == nil || req.Current.Secret != key || req.Current.Binding != "a" {
				t.Error("missing rotation proof")
			}
			json.NewEncoder(w).Encode(credential.Registration{Org: "east", Binding: "b", CredentialID: req.CredentialID})
		case "/api/gateway/rotation":
			var req credential.RotationCheck
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Secret != key || req.Binding != "a" || !req.Cancel {
				t.Error("invalid cancellation proof")
			}
			io.WriteString(w, `{"state":"cancelled"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	cfg := server.Client().Transport.(*http.Transport).TLSClientConfig
	original := Identity{Cloud: server.URL, Org: "east", Binding: "a", ID: "old", Secret: key}
	if err := writeIdentity(path, original); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".code", []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Enroll(t.Context(), cfg, server.URL, path, path+".code", "", nil); err == nil {
		t.Fatal("accepted a different binding")
	}
	candidate, err := readIdentity(path + ".pending")
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := readIdentity(path); err != nil || saved != original {
		t.Fatal("lost original identity")
	}
	if _, err := Enroll(t.Context(), cfg, server.URL, path, path+".code", "incorrect", nil); err == nil {
		t.Fatal("cancelled another candidate")
	}
	got, err := Enroll(t.Context(), cfg, server.URL, path, path+".code", candidate.ID, nil)
	if err != nil || got != original {
		t.Fatal("failed to recover predecessor", err)
	}
	for _, suffix := range []string{".code", ".pending"} {
		if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
			t.Fatal("cancellation left", suffix)
		}
	}
}

type testResolver struct {
	local  Organization
	decide func() error
}

func (r *testResolver) Discover(context.Context) (Organization, error) { return r.local, nil }
func (r *testResolver) Confirm(context.Context, string, credential.Preview, Organization) error {
	return r.decide()
}

func TestOrganizationConfirmationAndRecovery(t *testing.T) {
	var registrations atomic.Int32
	var previews atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if bytes.Contains(raw, []byte("org_private")) || bytes.Contains(raw, []byte("tokyo")) {
			t.Error("private mapping sent to Cloud")
		}
		switch r.URL.Path {
		case "/api/gateway/registration/preview":
			previews.Add(1)
			json.NewEncoder(w).Encode(credential.Preview{Org: "east", Binding: "binding", Purpose: "activate", ExpiresAt: time.Now().Add(time.Minute)})
		case "/api/gateway/register":
			var e credential.Enrollment
			if json.Unmarshal(raw, &e) != nil || e.Code == "" {
				t.Error("bad enrollment")
			}
			registrations.Add(1)
			json.NewEncoder(w).Encode(credential.Registration{Org: "east", Binding: "binding", CredentialID: e.CredentialID})
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
		}
	}))
	defer server.Close()
	cfg := server.Client().Transport.(*http.Transport).TLSClientConfig
	path := filepath.Join(t.TempDir(), "id")
	local := Organization{ID: "org_private", Name: "Tokyo", Slug: "tokyo"}
	resolver := &testResolver{local: local, decide: func() error { return ErrCancelled }}
	enroll := func(code string) (Identity, error) {
		file := ""
		if code != "" {
			file = path + ".code"
			if err := os.WriteFile(file, []byte(code), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return Enroll(t.Context(), cfg, server.URL, path, file, "", resolver)
	}
	code, _ := credential.Token()
	for range 2 {
		if _, e := enroll(code); !errors.Is(e, ErrCancelled) {
			t.Fatal("ignored cancellation", e)
		}
	}
	if previews.Load() != 1 || registrations.Load() != 0 {
		t.Fatal("retried or consumed cancelled grant")
	}
	code, _ = credential.Token()
	resolver.decide = func() error { return nil }
	saved, e := enroll(code)
	if e != nil || saved.LocalID != local.ID || saved.Approval != "administrator" || saved.Org != "east" || registrations.Load() != 1 {
		t.Fatal("missing mapping", e)
	}
	resolver.decide = func() error { t.Fatal("repeated confirmation"); return nil }
	got, e := enroll("")
	if e != nil || got != saved {
		t.Fatal("restart failed", e)
	}
	resolver.local.ID = "different"
	if _, e = enroll(""); !errors.Is(e, ErrChanged) {
		t.Fatal("accepted changed ID", e)
	}
	resolver.local = local
	saved.LocalID = ""
	if err := writeIdentity(path, saved); err != nil {
		t.Fatal(err)
	}
	if _, e = enroll(""); !errors.Is(e, ErrChanged) {
		t.Fatal("accepted missing mapping", e)
	}
}
