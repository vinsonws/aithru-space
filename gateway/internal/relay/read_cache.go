package relay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

const readWindow = 5 * time.Second

// Each gatewayAuth has one Platform authority and only the personal context can opt in.
type readKey struct {
	session     [sha256.Size]byte
	app, action string
	tunnel      bool
	member, org string
}

type readPermit struct {
	actor            identity
	expires, refresh time.Time
	scope            context.Context // cancelled on denial, logout, identity change or expiry without renewal
}

type readFailure struct {
	status int
	code   string
}

func (e *readFailure) sessionInvalid() bool {
	return e.status == 401 || e.code == "AITHRU_AUTH_USER_DISABLED" || e.code == "AITHRU_AUTH_ORG_MEMBER_REQUIRED"
}

type readFlight struct {
	done        chan struct{}
	interactive bool
	permit      readPermit
	failure     *readFailure
}

type readEntry struct {
	permit readPermit
	stop   context.CancelFunc
	timer  *time.Timer
	flight *readFlight
}

type readCache struct {
	mu         sync.Mutex
	entries    map[readKey]*readEntry
	loggingOut map[[sha256.Size]byte]int
}

func newReadCache() readCache {
	return readCache{entries: make(map[readKey]*readEntry), loggingOut: make(map[[sha256.Size]byte]int)}
}

func (e *readEntry) stopPermit() {
	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
	if e.stop != nil {
		e.stop()
		e.stop = nil
	}
	e.permit = readPermit{}
}

func (c *readCache) clearSessionLocked(session [sha256.Size]byte) {
	for k, e := range c.entries {
		if k.session == session {
			e.stopPermit()
			delete(c.entries, k)
		}
	}
}

func (c *readCache) invalidateSession(handle string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clearSessionLocked(sha256.Sum256([]byte(handle)))
}

// Fence concurrent reads before revoking on Platform. A detached flight cannot publish a permit.
func (c *readCache) beginLogout(handle string) func() {
	session := sha256.Sum256([]byte(handle))
	c.mu.Lock()
	c.loggingOut[session]++
	c.clearSessionLocked(session)
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.loggingOut[session]--
		if c.loggingOut[session] == 0 {
			delete(c.loggingOut, session)
		}
	}
}

func (a *gatewayAuth) fetchPermit(r *http.Request, k readKey, interactive bool) (readPermit, *readFailure) {
	activity := "background"
	if interactive {
		activity = "interactive"
	}
	payload, _ := json.Marshal(map[string]any{"app": k.app, "action": k.action, "context": map[string]string{"type": "personal"}, "activity": activity})
	start := time.Now()
	resp, err := a.request(r, "POST", "/authorize", bytes.NewReader(payload))
	unavailable := &readFailure{503, "GATEWAY_AUTH_UNAVAILABLE"}
	if err != nil {
		return readPermit{}, unavailable
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 {
		return readPermit{}, unavailable
	}
	if resp.StatusCode != 200 {
		var f struct{ Error struct{ Code string } }
		if (resp.StatusCode == 401 || resp.StatusCode == 403) && json.Unmarshal(data, &f) == nil && f.Error.Code != "" && f.Error.Code != "AITHRU_GATEWAY_CREDENTIAL_INVALID" {
			return readPermit{}, &readFailure{resp.StatusCode, f.Error.Code}
		}
		return readPermit{}, unavailable
	}
	var v struct {
		identity
		CheckedAt, ValidUntil time.Time
	}
	if json.Unmarshal(data, &v) != nil || !identityID.MatchString(v.UserID) || !identityID.MatchString(v.OrgID) || v.CheckedAt.IsZero() || v.ValidUntil.IsZero() {
		return readPermit{}, unavailable
	}
	if !matchesPortalBinding(r, v.UserID, v.OrgID) {
		return readPermit{}, &readFailure{403, "GATEWAY_MEMBER_MISMATCH"}
	}
	// Anchor the authority's remaining lifetime to the local monotonic request START.
	// Network and DB delays consume the window; host clock offsets cannot extend it.
	ttl := min(readWindow, v.ValidUntil.Sub(v.CheckedAt))
	expires := start.Add(ttl)
	if !time.Now().Before(expires) {
		return readPermit{}, unavailable
	}
	refresh := expires
	if ttl == readWindow {
		refresh = expires.Add(-500 * time.Millisecond)
	}
	return readPermit{actor: v.identity, expires: expires, refresh: refresh}, nil
}

// renewAfter is zero for a browser request and the previous expiry for a stream refresh.
func (a *gatewayAuth) acquire(r *http.Request, k readKey, interactive bool, renewAfter time.Time) (readPermit, *readFailure) {
	c := &a.cache
	for {
		c.mu.Lock()
		if c.loggingOut[k.session] > 0 {
			c.mu.Unlock()
			return readPermit{}, &readFailure{401, "AITHRU_AUTH_INVALID_TOKEN"}
		}
		e := c.entries[k]
		if e == nil {
			e = &readEntry{}
			c.entries[k] = e
		}
		if f := e.flight; f != nil {
			c.mu.Unlock()
			select {
			case <-r.Context().Done():
				return readPermit{}, &readFailure{503, "GATEWAY_AUTH_UNAVAILABLE"}
			case <-f.done:
			}
			if f.failure != nil {
				return readPermit{}, f.failure
			}
			// A background check never substitutes for an interactive idle-time update.
			if (!interactive || f.interactive) && f.permit.scope.Err() == nil && time.Now().Before(f.permit.expires) {
				return f.permit, nil
			}
			continue
		}
		if p := e.permit; !interactive && time.Now().Before(p.expires) && p.expires.After(renewAfter) {
			c.mu.Unlock()
			return p, nil
		}
		f := &readFlight{done: make(chan struct{}), interactive: interactive}
		e.flight = f
		c.mu.Unlock()
		p, fail := a.fetchPermit(r.WithContext(context.WithoutCancel(r.Context())), k, interactive)
		c.mu.Lock()
		switch {
		case c.entries[k] != e:
			fail = &readFailure{401, "AITHRU_AUTH_INVALID_TOKEN"}
		case fail != nil:
			if fail.sessionInvalid() {
				c.clearSessionLocked(k.session)
			} else {
				e.stopPermit()
				delete(c.entries, k)
			}
		default:
			if !time.Now().Before(e.permit.expires) || e.permit.actor != p.actor {
				e.stopPermit()
			}
			if e.stop == nil {
				p.scope, e.stop = context.WithCancel(context.Background())
			} else {
				p.scope = e.permit.scope
				e.timer.Stop()
			}
			e.permit = p
			e.timer = time.AfterFunc(time.Until(p.expires), func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				if c.entries[k] == e && e.permit.expires == p.expires {
					e.stopPermit()
					if e.flight == nil {
						delete(c.entries, k)
					}
				}
			})
		}
		e.flight = nil
		f.permit = p
		f.failure = fail
		close(f.done)
		c.mu.Unlock()
		return p, fail
	}
}

func (a *gatewayAuth) cachedRead(w http.ResponseWriter, r *http.Request, route Route, rule ActionRoute, next http.Handler) {
	handle := browserSession(r)
	if handle == "" {
		gatewayError(w, r, 401, "AITHRU_AUTH_INVALID_TOKEN")
		return
	}
	k := readKey{session: sha256.Sum256([]byte(handle)), app: route.Service, action: rule.Action}
	if r.Context().Value(tunnelRequest{}) != nil {
		k.tunnel = true
		k.member = r.Header.Get("X-Space-Member-Id")
		k.org = r.Header.Get("X-Space-Local-Org-Id")
		if !identityID.MatchString(k.member) || !identityID.MatchString(k.org) {
			gatewayError(w, r, 403, "GATEWAY_MEMBER_MISMATCH")
			return
		}
	}
	p, fail := a.acquire(r, k, !rule.Background, time.Time{})
	if fail != nil {
		if fail.sessionInvalid() {
			http.SetCookie(w, gatewayCookie(r, ""))
		}
		gatewayError(w, r, fail.status, fail.code)
		return
	}
	if !matchesPortalBinding(r, p.actor.UserID, p.actor.OrgID) || p.scope.Err() != nil || !time.Now().Before(p.expires) {
		gatewayError(w, r, 503, "GATEWAY_AUTH_UNAVAILABLE")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	ctx := context.WithValue(r.Context(), verifiedIdentityKey{}, p.actor)
	if rule.Stream {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(p.scope, cancel)
		defer stop()
		go a.refreshStream(r.Clone(ctx), k, p, cancel)
	}
	next.ServeHTTP(w, r.WithContext(ctx))
}

func (a *gatewayAuth) refreshStream(r *http.Request, k readKey, p readPermit, cancel context.CancelFunc) {
	for {
		timer := time.NewTimer(time.Until(p.refresh))
		select {
		case <-r.Context().Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if r.Context().Err() != nil {
			return
		}
		fresh, fail := a.acquire(r, k, false, p.expires)
		if fail != nil || fresh.scope != p.scope {
			cancel()
			return
		}
		p = fresh
	}
}
