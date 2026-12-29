package main

import (
	"context"
	"log"
	"net"
	"sync"
	"time"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

// Publish, disconnect and command authorization must agree on the current
// session. A slow database call or handshake only serializes this binding.
type publication struct {
	sync.RWMutex
	generation uint64
}

func (c *cloud) publicationFor(binding string) *publication {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.publications == nil {
		c.publications = make(map[string]*publication)
	}
	if c.publications[binding] == nil {
		c.publications[binding] = &publication{}
	}
	return c.publications[binding]
}

func (c *cloud) removeActive(a *activeSession) {
	binding := a.identity.Binding
	p := c.publicationFor(binding)
	p.Lock()
	defer p.Unlock()
	c.mu.Lock()
	delete(c.draining, a)
	current := c.active[binding] == a
	if current {
		delete(c.active, binding)
	}
	c.mu.Unlock()
	if current && c.db != nil {
		record, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := c.db.Disconnected(record, a.identity); err != nil {
			log.Printf("could not record gateway disconnect (%T)", err)
		}
	}
}

func (a *activeSession) canReplace(old *activeSession, previous string) bool {
	if old == nil || old.id != previous || old.identity != a.identity {
		return false
	}
	return old.protocol == "wss" && (a.protocol == "tcp" || a.protocol == "quic") ||
		old.protocol == "tcp" && a.protocol == "quic"
}

func (c *cloud) sendPublished(ctrl net.Conn, a *activeSession) error {
	msg := tunnel.Message{Type: "PUBLISHED", ID: a.id}
	if c.publicURL != nil {
		msg.Service = c.publicURL.String()
	}
	return tunnel.Write(ctrl, msg)
}

// Only an explicit upgrade of the still-current connection can keep its
// predecessor alive. A competing login or a rotated credential cannot.
func (c *cloud) publish(ctx context.Context, a *activeSession, ctrl net.Conn, previous string) bool {
	binding := a.identity.Binding
	upgrade := previous != ""
	p := c.publicationFor(binding)
	p.Lock()
	defer p.Unlock()
	c.mu.RLock()
	old := c.active[binding]
	c.mu.RUnlock()
	if ctx.Err() != nil || a.gen <= p.generation || (upgrade && !a.canReplace(old, previous)) {
		return false
	}
	if c.db != nil {
		if upgrade {
			// Revalidate the live binding without recording a second login
			// or re-running credential rotation for the same gateway.
			valid, err := c.db.ValidCredentials(ctx, []string{a.identity.Credential})
			if err != nil || !valid[a.identity.Credential] {
				return false
			}
		} else if c.db.Ready(ctx, a.identity) != nil {
			return false
		}
	}
	// A failed upgrade must leave the existing route and streams intact.
	if upgrade && c.sendPublished(ctrl, a) != nil {
		return false
	}
	c.mu.Lock()
	c.active[binding] = a
	p.generation = a.gen
	var retired []*activeSession
	if upgrade {
		c.startDrain(old)
	} else {
		for d := range c.draining {
			if d.identity.Binding == binding {
				delete(c.draining, d)
				retired = append(retired, d)
			}
		}
	}
	c.mu.Unlock()
	for _, d := range retired {
		d.transport.CloseIdleConnections()
		d.conn.Close()
	}
	if old != nil {
		old.transport.CloseIdleConnections()
		if !upgrade {
			if c.db != nil {
				old.conn.Close()
			} else {
				time.AfterFunc(30*time.Second, func() { old.conn.Close() })
			}
		}
	}
	return true
}
