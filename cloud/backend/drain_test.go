package main

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

type drainConn struct {
	tunnel.Session
	closes int
}

func (c *drainConn) Close() error {
	c.closes++
	return nil
}

func TestDrainKeepsExistingRequestsOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := &drainConn{}
		old := &activeSession{conn: conn, transport: tunnel.NewHTTPTransport(&http.Transport{})}
		next := &activeSession{}
		c := &cloud{active: map[string]*activeSession{"": old}}
		download, socket := c.borrow(""), c.borrow("")
		c.mu.Lock()
		c.active[""] = next
		c.startDrain(old)
		c.mu.Unlock()
		current := c.borrow("")
		if current != next {
			t.Fatal("new request did not use the replacement")
		}
		defer current.users.Done()

		download.users.Done()
		time.Sleep(time.Hour)
		synctest.Wait()
		if _, ok := c.draining[old]; !ok || conn.closes != 0 {
			t.Error("closed the old tunnel with a live stream")
		}
		socket.users.Done()
		synctest.Wait()
		if len(c.draining) != 0 || conn.closes != 1 {
			t.Error("old tunnel did not close after its final stream")
		}
		c.removeActive(old)
		if c.active[""] != next {
			t.Fatal("late old-tunnel cleanup removed the replacement")
		}
	})
}

func TestDrainReleaseAfterForcedClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := &drainConn{}
		old := &activeSession{conn: conn, transport: tunnel.NewHTTPTransport(&http.Transport{})}
		c := &cloud{active: map[string]*activeSession{"": old}}
		request := c.borrow("")
		c.mu.Lock()
		delete(c.active, "")
		c.startDrain(old)
		c.mu.Unlock()
		c.removeActive(old)
		old.conn.Close()
		request.users.Done()
		synctest.Wait()
		if conn.closes != 1 || len(c.draining) != 0 || c.borrow("") != nil {
			t.Fatal("late release changed a forcibly closed tunnel")
		}
	})
}
