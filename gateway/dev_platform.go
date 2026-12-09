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
	log.Printf("检查 Platform GET %s (超时 3s)", endpoint)
	if err := checkPlatformReady(ctx, endpoint); err != nil {
		return fmt.Errorf("Platform 就绪检查失败 %s: %w", endpoint, err)
	}
	log.Printf("Platform 已就绪 %s，HTTP 200，初始化完成，耗时=%s", base, time.Since(started).Round(time.Millisecond))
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
		return errors.New("响应缺少有效的 Platform 初始化状态")
	}
	if !*status.Initialized || *status.RequiresAdminSetup {
		return errors.New("Platform 尚未完成初始化")
	}
	return nil
}
