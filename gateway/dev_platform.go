//go:build space_dev

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"
)

func checkConfiguredPlatform(ctx context.Context, base string) error {
	endpoint, err := url.JoinPath(base, "api/system/bootstrap/status")
	if err != nil {
		return err
	}
	started := time.Now()
	log.Printf("Checking Platform readiness: GET %s (timeout 3s)", endpoint)
	if err := checkPlatformReady(ctx, endpoint); err != nil {
		return fmt.Errorf("Platform readiness check failed for %s: %w", endpoint, err)
	}
	log.Printf("Platform ready at %s: HTTP 200, initialization complete, elapsed=%s", base, time.Since(started).Round(time.Millisecond))
	return nil
}

func checkPlatformReady(ctx context.Context, endpoint string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	// Dial the configured upstream directly, as the service relay does.
	client := http.Client{
		Transport: &http.Transport{}, Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	const maxBody = 4096
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return err
	}
	var status struct{ Initialized, RequiresAdminSetup *bool }
	if len(body) > maxBody || json.Unmarshal(body, &status) != nil || status.Initialized == nil || status.RequiresAdminSetup == nil {
		return errors.New("response does not contain a valid Platform initialization status")
	}
	if !*status.Initialized || *status.RequiresAdminSetup {
		return errors.New("Platform initialization is incomplete")
	}
	return nil
}
