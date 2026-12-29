package main

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"sync"
)

// ReverseProxy closes the backend on cancellation, but a hijacked TLS peer
// can leave its write side open indefinitely. Release both ends on revocation
// so an abandoned WebSocket cannot keep a retired tunnel alive.
type portalUpgradeWriter struct {
	http.ResponseWriter
	ctx context.Context
}

func (w portalUpgradeWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w portalUpgradeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, buf, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		context.AfterFunc(w.ctx, func() { conn.Close() })
	}
	return conn, buf, err
}

type inflight struct {
	ref, grant, org, binding string
	stop                     context.CancelFunc
}
type streams struct {
	sync.Mutex
	all map[*inflight]bool
}

func (c *cloud) track(ref, grant, org, binding string, stop context.CancelFunc) func() {
	item := &inflight{ref, grant, org, binding, stop}
	c.requests.Lock()
	if c.requests.all == nil {
		c.requests.all = make(map[*inflight]bool)
	}
	c.requests.all[item] = true
	c.requests.Unlock()
	return func() { c.requests.Lock(); delete(c.requests.all, item); c.requests.Unlock(); stop() }
}
func (c *cloud) interrupt(id string) {
	c.requests.Lock()
	defer c.requests.Unlock()
	for req := range c.requests.all {
		if req.ref == id || req.grant == id {
			req.stop()
		}
	}
}
func (c *cloud) interruptOrg(org string) {
	c.requests.Lock()
	defer c.requests.Unlock()
	for req := range c.requests.all {
		if req.org == org {
			req.stop()
		}
	}
}

// Cancel only the retired binding. A delayed completion must not interrupt
// requests on the new Gateway for the same organization.
func (c *cloud) interruptBinding(binding string) {
	c.requests.Lock()
	defer c.requests.Unlock()
	for req := range c.requests.all {
		if req.binding == binding {
			req.stop()
		}
	}
}
