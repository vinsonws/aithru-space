package main

import (
	"context"
	"encoding/json"
	"github.com/vinsonws/aithru-space/shared/tunnel"
	"net"
	"time"
)

func (c *cloud) management(a *activeSession) {
	p := c.publicationFor(a.identity.Binding)
	slots := make(chan struct{}, 8)
	for {
		s, err := a.conn.Accept(context.Background())
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			s.Close()
			continue
		}
		go func(s net.Conn) {
			defer func() { <-slots }()
			s.SetDeadline(time.Now().Add(6 * time.Second))
			req, err := tunnel.Read(s)
			var cmd tunnel.Command
			if err != nil || req.Type != "MANAGE" || json.Unmarshal(req.Data, &cmd) != nil || !cmd.Valid() {
				s.Close()
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			// Serialize publication and removal of this connection with final authorization.
			p.RLock()
			c.mu.RLock()
			current := c.active[a.identity.Binding] == a
			c.mu.RUnlock()
			if !current {
				p.RUnlock()
				s.Close()
				return
			}
			// An authorized command may still be returning its result at handoff.
			a.users.Add(1)
			defer a.users.Done()
			defer s.Close()
			result, err := c.db.Manage(ctx, a.identity, cmd)
			p.RUnlock()
			if err == nil {
				tunnel.Write(s, tunnel.Message{Type: "RESULT", Data: result})
			}
		}(s)
	}
}
