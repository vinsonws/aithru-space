package main

import (
	"net"
	"net/http"
	"testing"
	"testing/synctest"

	"github.com/vinsonws/aithru-space/cloud/backend/internal/access"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

func TestUpgradeRequiresCurrentSessionAndSameIdentity(t *testing.T) {
	id := access.Identity{Org: "org", Binding: "b", Credential: "key"}
	old := &activeSession{id: "live", identity: id, protocol: "tcp", gen: 4}
	c := &cloud{active: make(map[string]*activeSession)}
	if !c.publish(t.Context(), old, nil, "") {
		t.Fatal("initial publication failed")
	}
	for _, test := range []struct {
		name, previous, protocol string
		gen                      uint64
		identity                 access.Identity
	}{
		{"stale session", "former", "quic", 5, id},
		{"late acknowledgement", "live", "quic", 3, id},
		{"same priority", "live", "tcp", 5, id},
		{"downgrade", "live", "wss", 5, id},
		{"other device", "live", "quic", 5, access.Identity{Org: "org", Binding: "b", Credential: "other"}},
		{"other binding", "live", "quic", 5, access.Identity{Org: "org", Binding: "other", Credential: "key"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := &activeSession{id: "candidate", identity: test.identity, protocol: test.protocol, gen: test.gen}
			// Invalid candidates must be rejected before writing PUBLISHED.
			if c.publish(t.Context(), next, nil, test.previous) || c.active["b"] != old || len(c.draining) != 0 {
				t.Fatal("invalid upgrade changed the active route")
			}
		})
	}
}

func TestUpgradePublicationKeepsServingUntilConfirmed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := &drainConn{}
		old := &activeSession{id: "live", protocol: "wss", gen: 1, conn: conn, transport: tunnel.NewHTTPTransport(&http.Transport{})}
		next := &activeSession{id: "next", protocol: "quic", gen: 2}
		c := &cloud{active: make(map[string]*activeSession)}
		if !c.publish(t.Context(), old, nil, "") {
			t.Fatal("initial publication failed")
		}
		ctrl, peer := net.Pipe()
		peer.Close()
		if c.publish(t.Context(), next, ctrl, old.id) || c.active[""] != old || len(c.draining) != 0 || conn.closes != 0 {
			t.Fatal("failed publication disturbed the old session")
		}
		ctrl.Close()

		ctrl, peer = net.Pipe()
		defer ctrl.Close()
		defer peer.Close()
		result := make(chan bool, 1)
		go func() { result <- c.publish(t.Context(), next, ctrl, old.id) }()
		synctest.Wait() // The peer has not read PUBLISHED yet.
		request := c.borrow("")
		if request != old {
			t.Fatal("pending publication diverted a request")
		}
		m, err := tunnel.Read(peer)
		if err != nil || m.Type != "PUBLISHED" || m.ID != next.id || !<-result {
			t.Fatalf("publication failed: %v %v", m, err)
		}
		if c.active[""] != next || conn.closes != 0 {
			t.Fatal("new route not selected or original request interrupted")
		}
		request.users.Done()
		synctest.Wait()
		if conn.closes != 1 || len(c.draining) != 0 {
			t.Fatal("completed session was not released")
		}
	})
}
