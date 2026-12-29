//go:build space_dev

package main

import (
	"bytes"
	"context"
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

	"github.com/vinsonws/aithru-space/gateway/internal/enrollment"
	"github.com/vinsonws/aithru-space/gateway/internal/relay"
	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

var devOrg string

func init() {
	flag.StringVar(&devOrg, "org", "", "organization to create or select in the development admin API")
	devLogf = log.Printf
	devTunnel = connectDevGateway
	devCheckPlatform = checkConfiguredPlatform
}

// The loopback-only dev runner deliberately replaces its disposable device
// every time it starts. A different organization still requires approval.
type developmentResolver struct{ enrollment.Resolver }

func (d developmentResolver) Confirm(ctx context.Context, cloud string, target credential.Preview, local enrollment.Organization) error {
	if target.Org == local.Slug {
		return nil
	}
	return d.Resolver.Confirm(ctx, cloud, target, local)
}

func connectDevGateway(ctx context.Context, services relay.Routes, order []string) error {
	org := devOrg
	if org == "" {
		org = "devorg"
		if resolver := services.Resolver(); resolver != nil {
			local, err := resolver.Discover(ctx)
			if err != nil {
				return err
			}
			org = local.Slug
		}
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
		addr: make(map[string]string), base: "https://" + addr,
		ca:        filepath.Join(os.Getenv("SPACE_DEV_DIR"), "tls.crt"),
		stateFile: filepath.Join(dir, "identity"), codeFile: filepath.Join(dir, "grant"),
	}
	if err := cfg.deriveEndpoints(); err != nil {
		return err
	}
	if local := services.Resolver(); local != nil {
		cfg.devResolver = developmentResolver{local}
	}
	log.Printf("Registering a new development Gateway with local Cloud at %s org=%s", cfg.base, org)
	for delay := time.Second; ; delay = min(15*time.Second, delay*2) {
		code, err := cfg.devGrant(ctx, org)
		if err == nil {
			log.Print("Cloud issued a one-time registration code. Enrolling Gateway identity")
			if err := os.WriteFile(cfg.codeFile, []byte(code), 0600); err != nil {
				return err
			}
			return cfg.connect(ctx, services, order)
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
func (c cloudConfig) devGrant(ctx context.Context, codeOrg string) (string, error) {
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
	payload := map[string]string{"Org": codeOrg, "Purpose": "activate"}
	found := false
	for _, org := range state.Organizations {
		if org.Code == codeOrg {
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
		if err := request(http.MethodPost, "/api/admin/organizations", map[string]string{"Org": codeOrg}, nil); err != nil {
			return "", err
		}
	}
	log.Printf("Requesting development Gateway registration org=%s replaces_existing=%t", codeOrg, payload["ReplacesID"] != "")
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
