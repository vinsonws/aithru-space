package relay

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

type channel struct {
	conn                      tunnel.Session
	binding, origin, protocol string
	since                     time.Time
}
type manager struct {
	mapping    atomic.Pointer[mapping]
	pair       pairingState
	live       atomic.Pointer[channel]
	state      atomic.Pointer[connectionState]
	candidates []string
	apps       *appRegistry
	auth       *gatewayAuth
}

type connectionState struct {
	name string
	at   time.Time
}

func (routes Routes) ConnectionState(name string) {
	if platform := routes["platform"]; platform != nil {
		platform.management.state.Store(&connectionState{name, time.Now()})
	}
}

func (routes Routes) StartManagement(ctx context.Context, host string, candidates []string) {
	if host == "" || routes["platform"] == nil {
		return
	}
	routes["platform"].management.candidates = candidates
	port := "80"
	if h, p, err := net.SplitHostPort(host); err == nil {
		host, port = h, p
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) != 1 || (!ips[0].IP.IsPrivate() && !ips[0].IP.IsLoopback()) {
		log.Print("management disabled: unique private address required")
		return
	}
	addr := net.JoinHostPort(ips[0].String(), port)
	l, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("management disabled: %v", err)
		return
	}
	peer := "aithru-space-platform"
	if ips[0].IP.IsLoopback() {
		peer = ips[0].IP.String()
	}
	srv := &http.Server{Handler: managementPeer(peer, routes["platform"].management.handler()), ReadTimeout: 5 * time.Second, WriteTimeout: 12 * time.Second, MaxHeaderBytes: 8192}
	context.AfterFunc(ctx, func() { srv.Close() })
	go srv.Serve(l)
}

// The management alias exists only on the dedicated Docker network. Resolve
// on each request so a restarted Platform can change address. Never depend on
// a forwarded header, host alias, or an old DNS answer when resolution fails.
func managementPeer(peer string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if err == nil && (ip.IsPrivate() || ip.IsLoopback()) {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, peer)
			if err == nil && len(addrs) == 1 && addrs[0].IP.Equal(ip) {
				next.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	})
}

func (m *manager) handler() http.Handler {
	mux := http.NewServeMux()
	slots := make(chan struct{}, 8)
	mux.HandleFunc("GET /internal/cloud/pairing", m.pairingHandler)
	mux.HandleFunc("POST /internal/cloud/pairing/{decision}", m.pairingHandler)
	mux.HandleFunc("GET /internal/cloud/status", func(w http.ResponseWriter, r *http.Request) {
		s := m.live.Load()
		info := map[string]any{"online": s != nil, "process": "running", "checkedAt": time.Now(), "discovery": "unavailable", "auth": "unavailable"}
		info["configuredTransports"] = m.candidates
		info["connection"] = "unconfigured"
		if state := m.state.Load(); state != nil {
			info["connection"] = state.name
			info["changedAt"] = state.at
		}
		if m.apps != nil {
			if at := m.apps.lastDiscovery.Load(); at > 0 {
				info["lastDiscovery"] = time.Unix(at, 0)
			}
			if apps := m.apps.current.Load(); apps != nil {
				info["discovery"] = "ready"
				info["unavailableApps"] = apps.faults
				info["routes"] = len(apps.mounts)
			}
		}
		if m.auth != nil {
			if at := m.auth.lastBusiness.Load(); at > 0 {
				info["lastBusiness"] = time.Unix(at, 0)
			}
			if at := m.auth.lastVerified.Load(); at > 0 {
				info["lastVerified"] = time.Unix(at, 0)
			}
			ctx, cancel := context.WithTimeout(r.Context(), time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, "GET", m.auth.base+"/sessions/current", nil)
			if err == nil {
				if resp, err := m.auth.client.Do(req); err == nil {
					resp.Body.Close()
					if resp.StatusCode == 401 {
						info["auth"] = "reachable"
					}
				}
			}
		}
		if s != nil {
			if id := m.mapping.Load(); id != nil {
				info["cloudOrigin"] = id.cloud
				info["publicOrg"] = id.org
			}
			info["connection"] = "online"
			info["binding"] = s.binding
			info["publicUrl"] = s.origin
			info["since"] = s.since
			info["currentTransport"] = s.protocol
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(info)
	})
	relay := func(w http.ResponseWriter, r *http.Request) {
		var cmd struct {
			tunnel.Command
			LocalOrg string `json:"localOrg"`
		}
		if r.Method == "GET" {
			cmd.Action = "operation.get"
			cmd.Target = r.PathValue("id")
			cmd.Binding = r.Header.Get("X-Space-Binding")
			cmd.LocalOrg = r.Header.Get("X-Space-Local-Org-Id")
		} else {
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
			d.DisallowUnknownFields()
			if d.Decode(&cmd) != nil || d.Decode(new(any)) != io.EOF || cmd.Action == "operation.get" {
				gatewayError(w, r, 400, "INVALID_ACTION")
				return
			}
		}
		if !cmd.Valid() {
			gatewayError(w, r, 400, "INVALID_COMMAND")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fail := func(state string) { json.NewEncoder(w).Encode(map[string]string{"status": state}) }
		s := m.live.Load()
		id := m.mapping.Load()
		if s == nil || cmd.Binding != s.binding || id == nil || cmd.LocalOrg != id.local || m.checkLocal(r.Context(), s.binding) != nil {
			fail("not_sent")
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			fail("not_sent")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
		defer cancel()
		stream, err := s.conn.Open(ctx)
		if err != nil {
			fail("not_sent")
			return
		}
		defer stream.Close()
		deadline, _ := ctx.Deadline()
		stream.SetDeadline(deadline)
		data, _ := json.Marshal(cmd.Command)
		if tunnel.Write(stream, tunnel.Message{Type: "MANAGE", Data: data}) != nil {
			fail("pending")
			return
		}
		resp, err := tunnel.Read(stream)
		if err != nil || resp.Type != "RESULT" || len(resp.Data) == 0 {
			fail("pending")
			return
		}
		var reply map[string]json.RawMessage
		if json.Unmarshal(resp.Data, &reply) != nil || reply == nil || m.live.Load() != s {
			fail("pending")
			return
		}
		reply["cloudOrigin"], _ = json.Marshal(id.cloud)
		reply["publicOrg"], _ = json.Marshal(id.org)
		reply["binding"], _ = json.Marshal(id.binding)
		json.NewEncoder(w).Encode(reply)
	}
	mux.HandleFunc("POST /internal/cloud/request", relay)
	mux.HandleFunc("GET /internal/cloud/operations/{id}", relay)
	return mux
}
