package enrollment

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vinsonws/aithru-space/shared/tunnel"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vinsonws/aithru-space/shared/credential"
)

type Identity struct{ Org, Gateway, Cloud, ID, Secret, GrantDigest string }

func readIdentity(path string) (Identity, error) {
	var i Identity
	info, err := os.Lstat(path)
	if err != nil {
		return i, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return i, errors.New("identity must be a private regular file (0600)")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return i, err
	}
	if err = json.Unmarshal(raw, &i); err != nil || credential.Digest(i.Secret) == nil || i.ID == "" {
		return i, errors.New("invalid saved identity")
	}
	return i, nil
}

func writeIdentity(path string, i Identity) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".space-identity-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(i); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return renameIdentity(f.Name(), path)
}

func renameIdentity(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func Enroll(ctx context.Context, cfg *tls.Config, base, org, gateway, path, codeFile string, cancelID ...string) (Identity, error) {
	var empty Identity
	if !tunnel.ValidID.MatchString(org) || strings.ToLower(org) != org || !tunnel.ValidID.MatchString(gateway) {
		return empty, errors.New("invalid organization or gateway identifier")
	}
	cancel := len(cancelID) > 0 && cancelID[0] != ""
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return empty, errors.New("registration cloud must be an HTTPS origin")
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return empty, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return empty, err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return empty, err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	current, err := readIdentity(path)
	if err != nil && !os.IsNotExist(err) {
		return empty, err
	}
	origin := strings.TrimRight(base, "/")
	matches := func(i Identity) bool { return i.Org == org && i.Gateway == gateway && i.Cloud == origin }
	if current.ID != "" && !matches(current) {
		return empty, errors.New("identity belongs to another organization, gateway or Cloud")
	}
	code := ""
	fingerprint := ""
	if codeFile != "" {
		raw, err := os.ReadFile(codeFile)
		if err != nil {
			return empty, err
		}
		code = strings.TrimSpace(string(raw))
		sum := credential.Digest(code)
		if sum == nil {
			return empty, errors.New("invalid registration code")
		}
		fingerprint = hex.EncodeToString(sum)
	}
	pendingFile := path + ".pending"
	next, err := readIdentity(pendingFile)
	if err != nil && !os.IsNotExist(err) {
		return empty, err
	}
	if next.ID != "" && !matches(next) {
		return empty, errors.New("pending identity belongs to a different installation")
	}
	if cancel && (current.ID == "" || next.ID == "" || next.ID != cancelID[0]) {
		return empty, errors.New("rotation candidate mismatch")
	}
	if next.ID != "" && code != "" && next.GrantDigest != fingerprint {
		if current.ID != "" {
			return empty, errors.New("resolve the pending rotation before replacing its code")
		}
		// A first enrollment has no previous identity to protect. Keep the SAME
		// key and credential ID across grant changes, including a lost ACK.
		// Cloud still verifies the grant and serializes activation.
		next.GrantDigest = fingerprint
		if err := writeIdentity(pendingFile, next); err != nil {
			return empty, err
		}
	}
	if next.ID == "" && current.ID != "" && (code == "" || fingerprint == current.GrantDigest) {
		return current, nil
	}
	if next.ID == "" {
		if code == "" {
			return empty, errors.New("first registration needs -registration-code-file")
		}
		key, _ := credential.Token()
		uuid := make([]byte, 16)
		rand.Read(uuid)
		uuid[6] = uuid[6]&15 | 64
		uuid[8] = uuid[8]&63 | 128
		id := fmt.Sprintf("%x-%x-%x-%x-%x", uuid[:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:])
		next = Identity{org, gateway, origin, id, key, fingerprint}
		if err := writeIdentity(pendingFile, next); err != nil {
			return empty, err
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = cfg.Clone()
	client := http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	var checked struct{ State string }
	post := func(endpoint string, payload any) (int, error) {
		body, err := json.Marshal(payload)
		if err != nil {
			return 0, err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", origin+endpoint, bytes.NewReader(body))
		if err != nil {
			return 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		if endpoint == "/api/gateway/rotation" && resp.StatusCode == 200 {
			err = json.NewDecoder(io.LimitReader(resp.Body, 2048)).Decode(&checked)
		}
		return resp.StatusCode, err
	}
	if cancel {
		status, err := post("/api/gateway/rotation", credential.RotationCheck{Org: org, Gateway: gateway, ID: current.ID, Secret: current.Secret, CandidateID: next.ID, CandidateSecret: next.Secret, GrantDigest: next.GrantDigest, Cancel: true})
		if err != nil || status != 200 {
			return empty, errors.New("rotation unresolved; keeping both identities")
		}
		if checked.State == "registered" {
			return next, renameIdentity(pendingFile, path)
		}
		if checked.State != "cancelled" {
			return empty, errors.New("rotation not cancelled")
		}
		if code != "" {
			if err := renameIdentity(codeFile, codeFile+".cancelled-"+next.ID); err != nil {
				return empty, err
			}
		}
		if err := os.Remove(pendingFile); err != nil {
			return empty, err
		}
		return current, nil
	}
	// Retry with the same persisted candidate, including after a lost registration response.
	for delay := time.Second; ; delay = min(30*time.Second, 2*delay) {
		status := 0
		if code != "" {
			status, err = post("/api/gateway/register", credential.Enrollment{Org: org, Gateway: gateway, Code: code, CredentialID: next.ID, SecretDigest: hex.EncodeToString(credential.Digest(next.Secret))})
		}
		if err == nil && status == http.StatusNoContent {
			break
		}
		if err == nil && status < 500 {
			status, err = post("/api/gateway/verify", map[string]string{"ID": next.ID, "Secret": next.Secret})
			if err == nil && status == http.StatusNoContent {
				break
			}
			if err == nil && status < 500 {
				return empty, errors.New("registration denied; check organization, gateway and grant")
			}
		}
		if _, badCert := errors.AsType[*tls.CertificateVerificationError](err); badCert {
			return empty, err
		}
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case <-time.After(delay):
		}
	}
	if err = renameIdentity(pendingFile, path); err != nil {
		return empty, err
	}
	return next, nil
}
