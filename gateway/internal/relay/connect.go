package relay

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"time"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

func (services Routes) Connect(ctx context.Context, p, addr string, cfg *tls.Config, hello tunnel.Message, expectedBinding string) (time.Time, error) {
	if platform := services["platform"]; platform != nil && expectedBinding != "" {
		if err := platform.management.checkLocal(ctx, expectedBinding); err != nil {
			return time.Time{}, err
		}
	}
	setup, cancel := context.WithTimeout(ctx, tunnel.HandshakeTimeout)
	defer cancel()
	s, err := tunnel.Dial(setup, p, addr, cfg)
	if err != nil {
		return time.Time{}, err
	}
	defer s.Close()
	stop := context.AfterFunc(ctx, func() { s.Close() })
	defer stop()
	ctrl, err := s.Open(setup)
	if err != nil {
		return time.Time{}, err
	}
	defer ctrl.Close()
	deadline, _ := setup.Deadline()
	ctrl.SetDeadline(deadline)
	if err := tunnel.Write(ctrl, hello); err != nil {
		return time.Time{}, err
	}
	m, err := tunnel.Read(ctrl)
	if err != nil {
		return time.Time{}, err
	}
	if m.Type == "PAUSED" {
		tunnel.Write(ctrl, tunnel.Message{Type: "ACK"})
		return time.Time{}, tunnel.ErrPaused
	}
	if m.Type == "REJECT" {
		tunnel.Write(ctrl, tunnel.Message{Type: "ACK"})
		return time.Time{}, tunnel.ErrRejected
	}
	if (expectedBinding != "" && m.Service != expectedBinding) || (m.Service != "" && expectedBinding == "" && services["platform"] != nil) {
		return time.Time{}, tunnel.ErrRejected
	}
	if m.Type != "READY" || m.ID == "" {
		return time.Time{}, errors.New("invalid READY")
	}
	if err := tunnel.Write(ctrl, tunnel.Message{Type: "READY_ACK", ID: m.ID}); err != nil {
		return time.Time{}, err
	}
	if m.Service != "" {
		msg, err := tunnel.Read(ctrl)
		if err != nil || msg.Type != "PUBLISHED" || msg.ID != m.ID {
			return time.Time{}, errors.New("connection not published")
		}
		if platform := services["platform"]; platform != nil {
			ch := &channel{conn: s, binding: m.Service, origin: msg.Service, protocol: p, since: time.Now()}
			platform.management.live.Store(ch)
			defer platform.management.live.CompareAndSwap(ch, nil)
		}
	}
	ctrl.SetDeadline(time.Time{})
	cancel()
	readyAt := time.Now()
	log.Printf("online transport=%s session=%s", p, m.ID)
	live, end := context.WithCancel(ctx)
	defer end()
	if platform := services["platform"]; platform != nil && expectedBinding != "" {
		go platform.management.monitor(live, expectedBinding, end)
	}
	go func() {
		tunnel.Respond(ctrl)
		end()
	}()
	for {
		stream, err := s.Accept(live)
		if err != nil {
			return readyAt, err
		}
		go serveStream(live, stream, services)
	}
}
