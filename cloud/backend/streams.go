package main

import (
	"context"
	"sync"
)

type inflight struct {
	ref, grant, org string
	stop            context.CancelFunc
}
type streams struct {
	sync.Mutex
	all map[*inflight]bool
}

func (c *cloud) track(ref, grant, org string, stop context.CancelFunc) func() {
	item := &inflight{ref, grant, org, stop}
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
