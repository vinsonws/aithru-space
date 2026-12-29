package main

// Pin the selected session for the entire handler, including any later dials
// and the lifetime of a streaming response or an upgraded connection.
func (c *cloud) borrow(binding string) *activeSession {
	c.mu.RLock()
	defer c.mu.RUnlock()
	a := c.active[binding]
	if a != nil {
		a.users.Add(1)
	}
	return a
}

// The caller holds c.mu for writing and has already replaced old in active.
// No new borrowers can increment old.users once the wait starts.
func (c *cloud) startDrain(old *activeSession) {
	if c.draining == nil {
		c.draining = make(map[*activeSession]struct{})
	}
	c.draining[old] = struct{}{}
	go func() {
		old.users.Wait()
		c.mu.Lock()
		_, pending := c.draining[old]
		delete(c.draining, old)
		c.mu.Unlock()
		if pending {
			old.transport.CloseIdleConnections()
			old.conn.Close()
		}
	}()
}
