package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
	quic "github.com/quic-go/quic-go"
)

const ALPN = "aithru-tunnel/1"
const WSPath = "/tunnel"

type Session interface {
	Open(context.Context) (net.Conn, error)
	Accept(context.Context) (net.Conn, error)
	Close() error
}

type quicSession struct{ *quic.Conn }

type quicStream struct {
	*quic.Stream
	conn *quic.Conn
}

func (s quicStream) LocalAddr() net.Addr  { return s.conn.LocalAddr() }
func (s quicStream) RemoteAddr() net.Addr { return s.conn.RemoteAddr() }
func (s quicStream) Close() error         { s.CancelRead(0); return s.Stream.Close() }

func QUICSession(c *quic.Conn) Session { return quicSession{c} }
func (s quicSession) Open(ctx context.Context) (net.Conn, error) {
	st, err := s.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	return quicStream{st, s.Conn}, nil
}
func (s quicSession) Accept(ctx context.Context) (net.Conn, error) {
	st, err := s.AcceptStream(ctx)
	if err != nil {
		return nil, err
	}
	return quicStream{st, s.Conn}, nil
}
func (s quicSession) Close() error { return s.CloseWithError(0, "session closed") }

type multiplex struct{ *yamux.Session }

func (s multiplex) Open(ctx context.Context) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.Session.Open()
}
func (s multiplex) Accept(ctx context.Context) (net.Conn, error) {
	c, err := s.AcceptStreamWithContext(ctx)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func Mux(conn net.Conn, client bool) (Session, error) {
	conf := yamux.DefaultConfig()
	conf.EnableKeepAlive = false // The authenticated control stream checks liveness.
	conf.StreamOpenTimeout = HandshakeTimeout
	conf.ConnectionWriteTimeout = OpenTimeout
	conf.StreamCloseTimeout = 10 * time.Second
	conf.LogOutput = io.Discard
	var mux *yamux.Session
	var err error
	if client {
		mux, err = yamux.Client(conn, conf)
	} else {
		mux, err = yamux.Server(conn, conf)
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return multiplex{mux}, nil
}

func WSConn(ws *websocket.Conn) net.Conn {
	c := websocket.NetConn(context.Background(), ws, websocket.MessageBinary)
	// NetConn removes the default limit. Yamux frames fit well below 1 MiB.
	ws.SetReadLimit(1 << 20)
	return c
}

func Dial(ctx context.Context, protocol, addr string, conf *tls.Config) (Session, error) {
	switch protocol {
	case "quic":
		cfg := conf.Clone()
		cfg.NextProtos = []string{ALPN}
		c, err := quic.DialAddr(ctx, addr, cfg, QUICConfig())
		if err != nil {
			return nil, err
		}
		return QUICSession(c), nil
	case "tcp":
		d := tls.Dialer{Config: conf}
		c, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		return Mux(c, true)
	case "wss":
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = conf.Clone()
		tr.Protocols = new(http.Protocols)
		tr.Protocols.SetHTTP1(true)
		client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		ws, _, err := websocket.Dial(ctx, "wss://"+strings.TrimSuffix(addr, ":443")+WSPath, &websocket.DialOptions{HTTPClient: client})
		if err != nil {
			tr.CloseIdleConnections()
			return nil, err
		}
		return Mux(WSConn(ws), true)
	default:
		return nil, errors.New("invalid transport")
	}
}

func QUICConfig() *quic.Config {
	return &quic.Config{MaxIdleTimeout: 60 * time.Second, MaxIncomingStreams: 128, MaxIncomingUniStreams: -1}
}
