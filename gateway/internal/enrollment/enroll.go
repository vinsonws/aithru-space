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
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

type Identity struct {
	Org, Binding, Cloud, ID, Secret, GrantDigest string
	LocalID, Slug, Approval                      string
}

type Organization struct{ ID, Name, Slug string }

// Resolver is provided by the local Platform route, never by Cloud.
type Resolver interface {
	Discover(context.Context) (Organization, error)
	Confirm(context.Context, string, credential.Preview, Organization) error
}

var ErrPreviewUnavailable = errors.New("Cloud registration preview unavailable")
var ErrCancelled = errors.New("local pairing cancelled")
var ErrUnavailable = errors.New("Platform organization unavailable")
var ErrChanged = errors.New("Platform organization differs from saved binding")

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

func writeIdentity(path string, i Identity) error { return writePrivate(path, i) }

func writePrivate(path string, i any) error {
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

// Endpoints normalizes the enrollment origin and derives the default tunnel authority.
// Never include a potentially sensitive malformed URL in a diagnostic.
func Endpoints(base string) (origin, address string, err error) {
	invalid := errors.New("Cloud URL must be an HTTPS origin without credentials, path, query or fragment")
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(base, "?#") || (u.EscapedPath() != "" && u.EscapedPath() != "/") ||
		strings.HasSuffix(u.Host, ":") || strings.Contains(u.Hostname(), "%") {
		return "", "", invalid
	}
	port := 443
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return "", "", invalid
		}
	}
	address = net.JoinHostPort(strings.ToLower(u.Hostname()), strconv.Itoa(port))
	return "https://" + strings.TrimSuffix(address, ":443"), address, nil
}

func Enroll(ctx context.Context, cfg *tls.Config, base, path, codeFile, cancelID string, resolver Resolver) (Identity, error) {
	var empty Identity
	cancel := cancelID != ""
	origin, _, err := Endpoints(base)
	if err != nil {
		return empty, err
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
	if current.ID != "" && (current.Cloud != origin || current.Binding == "" || !tunnel.ValidID.MatchString(current.Org)) {
		return empty, errors.New("saved identity has a different Cloud or invalid binding")
	}
	code := ""
	fingerprint := ""
	if codeFile != "" {
		info, err := os.Lstat(codeFile)
		if err != nil {
			return empty, err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 256 {
			return empty, errors.New("registration code must be a small private regular file (0600)")
		}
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
	// A crash after the atomic promotion can leave the old pending file behind.
	if current.ID != "" && next.ID == current.ID && next.Secret == current.Secret && next.Cloud == origin && next.GrantDigest == current.GrantDigest {
		if err := os.Remove(pendingFile); err != nil {
			return empty, err
		}
		next = Identity{}
	}
	if next.ID != "" && (next.Cloud != origin || (current.ID != "" && (next.Org != current.Org || next.Binding != current.Binding || next.LocalID != current.LocalID))) {
		return empty, errors.New("pending identity belongs to a different installation")
	}
	if cancel && (current.ID == "" || next.ID == "" || next.ID != cancelID) {
		return empty, errors.New("rotation candidate mismatch")
	}
	if next.ID != "" && code != "" && next.GrantDigest != fingerprint && current.ID != "" {
		return empty, errors.New("resolve the pending rotation before replacing its code")
	}
	// A read-only secret mount may keep the consumed code across restarts.
	clearCode := func() {
		if code == "" {
			return
		}
		if raw, err := os.ReadFile(codeFile); err == nil && strings.TrimSpace(string(raw)) == code {
			if err := os.Remove(codeFile); err != nil {
				log.Print("Registration complete. Remove the consumed registration-code file from its mount.")
			}
		}
	}
	var local Organization
	if resolver != nil {
		local, err = resolver.Discover(ctx)
		if err != nil {
			return empty, err
		}
		for _, saved := range []Identity{current, next} {
			if saved.ID != "" && (saved.LocalID != local.ID || (saved.Approval != "administrator" && saved.Approval != "matched") || saved.Binding == "" || saved.Org == "") {
				return empty, ErrChanged
			}
		}
	}
	if next.ID == "" && current.ID != "" && (code == "" || fingerprint == current.GrantDigest) {
		clearCode()
		return current, nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = cfg.Clone()
	client := http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	post := func(endpoint string, payload, target any) (int, error) {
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
		if resp.StatusCode == http.StatusOK {
			raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 2049))
			if readErr != nil {
				return resp.StatusCode, readErr
			}
			if len(raw) > 2048 {
				return resp.StatusCode, errors.New("unexpected Cloud response size")
			}
			err = json.Unmarshal(raw, target)
		}
		return resp.StatusCode, err
	}
	prepare := func() error {
		if resolver == nil || current.ID != "" {
			return nil
		}
		var v credential.Preview
		status, e := post("/api/gateway/registration/preview", map[string]string{"Code": code}, &v)
		if e != nil {
			if _, badCert := errors.AsType[*tls.CertificateVerificationError](e); badCert {
				return e
			}
			return ErrPreviewUnavailable
		}
		if status >= 500 || status == http.StatusTooManyRequests {
			return ErrPreviewUnavailable
		}
		if status != 200 || !tunnel.ValidID.MatchString(v.Org) || !tunnel.ValidID.MatchString(v.Binding) ||
			v.Purpose != "activate" || !v.ExpiresAt.After(time.Now()) {
			return errors.New("registration preview unavailable or grant invalid")
		}
		approval := "matched"
		// A fresh machine cannot prove the predecessor's local organization.
		if v.Org != local.Slug || v.ReplacesID != "" {
			if e = resolver.Confirm(ctx, origin, v, local); e != nil {
				if errors.Is(e, ErrCancelled) {
					// Persist the cancellation even for a read-only code mount.
					if err := writePrivate(path+".cancelled", fingerprint); err != nil {
						return err
					}
					clearCode()
				}
				return e
			}
			approval = "administrator"
		}
		next.Org, next.Binding, next.LocalID, next.Slug, next.Approval = v.Org, v.Binding, local.ID, local.Slug, approval
		return nil
	}
	if current.ID == "" && fingerprint != "" {
		cancelled, e := os.ReadFile(path + ".cancelled")
		if e != nil && !os.IsNotExist(e) {
			return empty, e
		}
		var previous string
		if e == nil && json.Unmarshal(cancelled, &previous) != nil {
			return empty, errors.New("invalid cancellation record")
		}
		if previous == fingerprint {
			return empty, ErrCancelled
		}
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
		next = Identity{Org: current.Org, Binding: current.Binding, Cloud: origin, ID: id, Secret: key, GrantDigest: fingerprint, LocalID: current.LocalID, Slug: current.Slug, Approval: current.Approval}
		if err = prepare(); err != nil {
			return empty, err
		}
		if err := writeIdentity(pendingFile, next); err != nil {
			return empty, err
		}
	}
	if cancel {
		var checked struct{ State string }
		status, err := post("/api/gateway/rotation", credential.RotationCheck{
			Binding: current.Binding, ID: current.ID, Secret: current.Secret,
			CandidateID: next.ID, CandidateSecret: next.Secret, GrantDigest: next.GrantDigest, Cancel: true,
		}, &checked)
		if err != nil || status != 200 {
			return empty, errors.New("rotation unresolved; keeping both identities")
		}
		if checked.State == "registered" {
			if err := renameIdentity(pendingFile, path); err != nil {
				return empty, err
			}
			clearCode()
			return next, nil
		}
		if checked.State != "cancelled" {
			return empty, errors.New("rotation not cancelled")
		}
		if code != "" {
			if err := os.Remove(codeFile); err != nil {
				return empty, errors.New("remove the cancelled registration code and retry cancellation")
			}
		}
		if err := os.Remove(pendingFile); err != nil {
			return empty, err
		}
		return current, nil
	}
	// Recover an unacknowledged commit before trying a replacement grant.
	verify := code == "" || next.GrantDigest != fingerprint
	for delay := time.Second; ; delay = min(30*time.Second, 2*delay) {
		var registered credential.Registration
		var status int
		if verify {
			status, err = post("/api/gateway/verify", map[string]string{"ID": next.ID, "Secret": next.Secret}, &registered)
			if err == nil && status == http.StatusForbidden && code != "" && next.GrantDigest != fingerprint {
				// First enrollment was not committed. Retain the same candidate ID and
				// secret so a late commit and a fresh grant cannot create two identities.
				if err = prepare(); err != nil {
					return empty, err
				}
				next.GrantDigest = fingerprint
				if err := writeIdentity(pendingFile, next); err != nil {
					return empty, err
				}
				verify = false
				continue
			}
		} else {
			if resolver != nil {
				live, checkErr := resolver.Discover(ctx)
				if checkErr != nil {
					return empty, checkErr
				}
				if live.ID != next.LocalID || (current.ID == "" && live.Slug != next.Slug) {
					return empty, ErrChanged
				}
			}
			if resolver != nil && current.ID == "" {
				raw, readErr := os.ReadFile(codeFile)
				if readErr != nil || strings.TrimSpace(string(raw)) != code {
					return empty, errors.New("registration input changed; restart to review the new grant")
				}
			}
			e := credential.Enrollment{Code: code, CredentialID: next.ID, SecretDigest: hex.EncodeToString(credential.Digest(next.Secret))}
			if current.ID != "" {
				e.Current = &credential.Proof{ID: current.ID, Secret: current.Secret, Binding: current.Binding}
			}
			status, err = post("/api/gateway/register", e, &registered)
		}
		if err == nil && status == http.StatusOK {
			if registered.CredentialID != next.ID || !tunnel.ValidID.MatchString(registered.Org) ||
				registered.Org != strings.ToLower(registered.Org) || !tunnel.ValidID.MatchString(registered.Binding) ||
				(next.Org != "" && (registered.Org != next.Org || registered.Binding != next.Binding)) {
				return empty, errors.New("Cloud registration response does not match the candidate or active binding")
			}
			next.Org, next.Binding = registered.Org, registered.Binding
			// Persist the complete identity before removing either recovery input.
			if err := writeIdentity(path, next); err != nil {
				return empty, err
			}
			if err := os.Remove(pendingFile); err != nil {
				return empty, err
			}
			if next.GrantDigest == fingerprint {
				clearCode()
			} else if code != "" {
				log.Print("Recovered earlier registration. Remove the unused replacement code.")
			}
			return next, nil
		}
		if err != nil && status == http.StatusOK {
			return empty, errors.New("invalid registration response; candidate retained for verification")
		}
		if _, badCert := errors.AsType[*tls.CertificateVerificationError](err); badCert {
			return empty, err
		}
		if err == nil && status < 500 && status != http.StatusTooManyRequests {
			if !verify && status == http.StatusForbidden {
				verify = true
				continue
			}
			return empty, errors.New("registration rejected; check the grant or resolve the pending credential")
		}
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case <-time.After(delay):
		}
	}
}
