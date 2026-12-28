package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/vinsonws/aithru-space/gateway/internal/enrollment"
	"github.com/vinsonws/aithru-space/shared/credential"
)

type mapping struct {
	local, binding, cloud, org string
}

type pairing struct {
	Cloud       string    `json:"cloud"`
	Org         string    `json:"org"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Challenge   string    `json:"challenge"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Replacement bool      `json:"replacement"`
	Binding     string    `json:"binding"`
	Decision    string    `json:"decision,omitempty"`
	localID     string
	done        chan struct{}
}

type pairingState struct {
	sync.Mutex
	current *pairing
}

func (routes Routes) Resolver() enrollment.Resolver {
	if s := routes["platform"]; s != nil && s.auth != nil {
		return &s.management
	}
	return nil
}

func (routes Routes) SetMapping(id enrollment.Identity) {
	if s := routes["platform"]; s != nil {
		s.management.mapping.Store(&mapping{id.LocalID, id.Binding, id.Cloud, id.Org})
	}
}

func (m *manager) Discover(ctx context.Context) (enrollment.Organization, error) {
	var org enrollment.Organization
	endpoint := m.auth.base + "/organization"
	if origin := os.Getenv("GATEWAY_ORGANIZATION_URL"); origin != "" {
		endpoint = strings.TrimRight(origin, "/") + "/api/internal/gateway/organization"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return org, enrollment.ErrUnavailable
	}
	resp, err := m.auth.client.Do(req)
	if err != nil {
		return org, enrollment.ErrUnavailable
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(raw) > 4096 {
		return org, enrollment.ErrUnavailable
	}
	if resp.StatusCode != 200 {
		var failure struct{ Error struct{ Code string } }
		_ = json.Unmarshal(raw, &failure)
		switch failure.Error.Code {
		case "AITHRU_SPACE_UNINITIALIZED", "AITHRU_SPACE_ORG_DISABLED", "AITHRU_SPACE_ORG_AMBIGUOUS":
			return org, errors.Join(enrollment.ErrUnavailable, errors.New(failure.Error.Code))
		}
		return org, enrollment.ErrUnavailable
	}
	if json.Unmarshal(raw, &org) != nil || !requestIDPattern.MatchString(org.ID) || strings.TrimSpace(org.Name) == "" || !requestIDPattern.MatchString(org.Slug) {
		return org, enrollment.ErrUnavailable
	}
	return org, nil
}

func (m *manager) Confirm(ctx context.Context, cloud string, v credential.Preview, local enrollment.Organization) error {
	// The unique challenge belongs to this invocation only. The enrollment
	// lock pins the grant and candidate until the decision is consumed.
	token, _ := credential.Token()
	p := &pairing{Cloud: cloud, Org: v.Org, Name: local.Name, Slug: local.Slug, Binding: v.Binding,
		Challenge: token, ExpiresAt: v.ExpiresAt, Replacement: v.ReplacesID != "", localID: local.ID, done: make(chan struct{})}
	m.pair.Lock()
	m.pair.current = p
	m.pair.Unlock()
	m.state.Store(&connectionState{"pairing", time.Now()})
	defer m.state.Store(&connectionState{"registering", time.Now()})
	timer := time.NewTimer(time.Until(v.ExpiresAt))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("pairing expired; request a new registration code")
	case <-p.done:
		if p.Decision == "cancel" {
			return enrollment.ErrCancelled
		}
		return nil
	}
}

func (m *manager) pairingHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	decision := r.PathValue("decision")
	var body struct{ Challenge string }
	if r.Method == "POST" {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		d.DisallowUnknownFields()
		if (decision != "confirm" && decision != "cancel") || d.Decode(&body) != nil || d.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid decision", 400)
			return
		}
	}
	m.pair.Lock()
	defer m.pair.Unlock()
	p := m.pair.current
	if p == nil || p.localID != r.Header.Get("X-Space-Local-Org-Id") || !time.Now().Before(p.ExpiresAt) {
		http.NotFound(w, r)
		return
	}
	if decision != "" {
		if body.Challenge != p.Challenge || (p.Decision != "" && p.Decision != decision) {
			http.Error(w, "stale decision", 409)
			return
		}
		if p.Decision == "" {
			p.Decision = decision
			close(p.done)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(p)
}

func (m *manager) checkLocal(ctx context.Context, binding string) error {
	id := m.mapping.Load()
	if id == nil || id.binding != binding || id.local == "" {
		return enrollment.ErrChanged
	}
	local, err := m.Discover(ctx)
	if err != nil {
		return err
	}
	if local.ID != id.local {
		return enrollment.ErrChanged
	}
	return nil
}

func (m *manager) monitor(ctx context.Context, binding string, stop context.CancelFunc) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if m.checkLocal(ctx, binding) != nil {
				stop()
				return
			}
		}
	}
}
