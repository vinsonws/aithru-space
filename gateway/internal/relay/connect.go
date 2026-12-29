package relay

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"time"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

// Link owns its serving lifetime independently of subsequent promotions.
// Only the current link's completion drives the reconnect loop.
type Link struct {
	ID         string
	ReadyAt    time.Time
	CanUpgrade bool
	Done       <-chan error
	live       context.Context
}

type Endpoint struct {
	Protocol, Address string
	TLS               *tls.Config
}

// Connect authenticates a candidate against the current session. A check-only
// probe stops at READY: without READY_ACK Cloud never changes its routing.
func (services Routes) Connect(ctx context.Context, ep Endpoint, hello tunnel.Message, expectedBinding string, current *Link, checkOnly bool) (*Link, error) {
	dialCtx := ctx
	if current != nil {
		hello.Type, hello.Previous = "PROBE", current.ID
		dialCtx = current.live
	}
	if platform := services["platform"]; platform != nil && expectedBinding != "" {
		if err := platform.management.checkLocal(dialCtx, expectedBinding); err != nil {
			return nil, err
		}
	}
	setup, cancel := context.WithTimeout(dialCtx, tunnel.HandshakeTimeout)
	defer cancel()
	s, err := tunnel.Dial(setup, ep.Protocol, ep.Address, ep.TLS)
	if err != nil {
		return nil, err
	}
	// Once published the candidate must outlive the link that prompted it.
	stop := context.AfterFunc(ctx, func() { s.Close() })
	published := false
	defer func() {
		if !published {
			stop()
			s.Close()
		}
	}()
	ctrl, err := s.Open(setup)
	if err != nil {
		return nil, err
	}
	deadline, _ := setup.Deadline()
	ctrl.SetDeadline(deadline)
	if err := tunnel.Write(ctrl, hello); err != nil {
		return nil, err
	}
	m, err := tunnel.Read(ctrl)
	if err != nil {
		return nil, err
	}
	if m.Type == "PAUSED" || m.Type == "REJECT" {
		tunnel.Write(ctrl, tunnel.Message{Type: "ACK"})
		if m.Type == "PAUSED" {
			return nil, tunnel.ErrPaused
		}
		return nil, tunnel.ErrRejected
	}
	if (expectedBinding != "" && m.Service != expectedBinding) || (m.Service != "" && expectedBinding == "" && services["platform"] != nil) {
		return nil, tunnel.ErrRejected
	}
	if m.Type != "READY" || m.ID == "" || current != nil && !m.CanUpgrade {
		return nil, errors.New("invalid READY")
	}
	if err := setup.Err(); err != nil {
		return nil, err
	}
	if checkOnly {
		return nil, nil
	}
	if err := tunnel.Write(ctrl, tunnel.Message{Type: "READY_ACK", ID: m.ID}); err != nil {
		return nil, err
	}
	var ch *channel
	if m.Service != "" || current != nil {
		msg, err := tunnel.Read(ctrl)
		if err != nil || msg.Type != "PUBLISHED" || msg.ID != m.ID {
			return nil, errors.New("connection not published")
		}
		if platform := services["platform"]; platform != nil && m.Service != "" {
			ch = &channel{conn: s, binding: m.Service, origin: msg.Service, protocol: ep.Protocol, since: time.Now()}
			platform.management.live.Store(ch)
		}
	}
	ctrl.SetDeadline(time.Time{})
	live, end := context.WithCancel(ctx)
	done := make(chan error, 1)
	link := &Link{ID: m.ID, ReadyAt: time.Now(), CanUpgrade: m.CanUpgrade, Done: done, live: live}
	log.Printf("online transport=%s session=%s", ep.Protocol, m.ID)
	published = true
	go func() {
		err := services.serveLink(live, end, s, ctrl, ch)
		end()
		stop()
		ctrl.Close()
		s.Close()
		done <- err
	}()
	return link, nil
}

func (services Routes) serveLink(live context.Context, end context.CancelFunc, s tunnel.Session, ctrl net.Conn, ch *channel) error {
	if ch != nil {
		manager := &services["platform"].management
		defer manager.live.CompareAndSwap(ch, nil)
		go manager.monitor(live, ch.binding, end)
	}
	go func() {
		tunnel.Respond(ctrl)
		end()
	}()
	for {
		stream, err := s.Accept(live)
		if err != nil {
			return err
		}
		go serveStream(live, stream, services)
	}
}
