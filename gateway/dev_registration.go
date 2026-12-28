//go:build space_dev

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vinsonws/aithru-space/gateway/internal/relay"
	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

var devLocalOrg string

func init() {
	flag.Func("local-org", "local Platform organization ID for automatic dev registration (legacy deployments only)", func(value string) error {
		id := strings.TrimSpace(value)
		if id == "" || len(id) > 200 {
			return errors.New("local Platform organization ID must contain 1 to 200 bytes")
		}
		devLocalOrg = id
		return nil
	})
	devLogf = log.Printf
	devTunnel = connectDevGateway
	devCheckPlatform = checkConfiguredPlatform
}

func connectDevGateway(ctx context.Context, services relay.Routes, org string) error {
	if org == "" {
		org = "devorg"
	}
	if !tunnel.ValidID.MatchString(org) || org != strings.ToLower(org) {
		return errors.New("dev org must be a lowercase Cloud organization code (1–63 characters)")
	}
	port := os.Getenv("SPACE_DEV_PORT")
	if port == "" {
		port = "18443"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("SPACE_DEV_PORT must be a local Cloud port between 1 and 65535")
	}
	addr := net.JoinHostPort("localhost", strconv.Itoa(n))
	runID := strings.ToLower(rand.Text())
	dir, err := os.MkdirTemp("", "space-gateway-dev-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("Failed to remove temporary development identity files: %v", err)
		} else {
			log.Print("Removed temporary development identity files")
		}
	}()
	cfg := cloudConfig{
		addr: map[string]*string{"wss": &addr}, base: "https://" + addr,
		ca:  filepath.Join(os.Getenv("SPACE_DEV_DIR"), "tls.crt"),
		org: org, gatewayID: "gateway-" + runID,
		stateFile: filepath.Join(dir, "identity"), codeFile: filepath.Join(dir, "grant"),
	}
	log.Printf("Registering a new development Gateway with local Cloud at %s org=%s gateway=%s", cfg.base, cfg.org, cfg.gatewayID)
	for delay := time.Second; ; delay = min(15*time.Second, delay*2) {
		code, err := cfg.devGrant(ctx)
		if err == nil {
			log.Print("Cloud issued a one-time registration code. Enrolling Gateway identity")
			if err := os.WriteFile(cfg.codeFile, []byte(code), 0600); err != nil {
				return err
			}
			return cfg.connect(ctx, services, []string{"wss"})
		}
		var networkError net.Error
		var certError *tls.CertificateVerificationError
		if ctx.Err() != nil || errors.As(err, &certError) ||
			!(errors.Is(err, os.ErrNotExist) || errors.As(err, &networkError) || errors.Is(err, errDevCloudBusy)) {
			return err
		}
		log.Printf("Local development Cloud is unavailable. Retrying registration in %s: %v", delay, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

var errDevCloudBusy = errors.New("development Cloud temporarily unavailable")

// Use the same authenticated grant API as the admin UI, over loopback TLS only.
func (c cloudConfig) devGrant(ctx context.Context) (string, error) {
	pem, err := os.ReadFile(c.ca)
	if err != nil {
		return "", err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return "", fmt.Errorf("invalid development Cloud certificate: %s", c.ca)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{
		Jar: jar, Timeout: 5 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	request := func(method, path string, payload map[string]string, result any) error {
		var body io.Reader
		if payload != nil {
			data, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			body = bytes.NewReader(data)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
		if err != nil {
			return err
		}
		req.Header.Set("Origin", c.base)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 500 || (resp.StatusCode == http.StatusConflict && path == "/api/admin/organizations") {
			return errDevCloudBusy
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("development Cloud %s returned %d", path, resp.StatusCode)
		}
		if result != nil {
			return json.NewDecoder(resp.Body).Decode(result)
		}
		return nil
	}
	if err := request(http.MethodPost, "/api/admin/login", map[string]string{"Login": "admin", "Password": "123456"}, nil); err != nil {
		return "", err
	}
	defer request(http.MethodPost, "/api/admin/logout", nil, nil)
	var state struct {
		Organizations []struct {
			Code     string
			Bindings []struct{ ID, State string }
		}
	}
	if err := request(http.MethodGet, "/api/admin/state", nil, &state); err != nil {
		return "", err
	}
	localOrg := devLocalOrg
	payload := map[string]string{"Org": c.org, "Gateway": c.gatewayID, "LocalOrg": localOrg, "Purpose": "activate"}
	found := false
	for _, org := range state.Organizations {
		if org.Code == c.org {
			found = true
			for _, binding := range org.Bindings {
				if binding.State == "active" {
					payload["ReplacesID"] = binding.ID
					break
				}
			}
			break
		}
	}
	if !found {
		if err := request(http.MethodPost, "/api/admin/organizations", map[string]string{"Org": c.org}, nil); err != nil {
			return "", err
		}
	}
	if localOrg == "" {
		localOrg = "existing binding or Cloud organization ID"
	}
	log.Printf("Requesting development Gateway registration org=%s local_org=%s gateway=%s replaces_existing=%t", c.org, localOrg, c.gatewayID, payload["ReplacesID"] != "")
	var grant struct{ Code string }
	err = request(http.MethodPost, "/api/admin/grants", payload, &grant)
	if err != nil {
		return "", err
	}
	if credential.Digest(grant.Code) == nil {
		return "", errors.New("invalid grant returned by development Cloud")
	}
	return grant.Code, nil
}
