// Command cloud serves the Space control plane and its authenticated gateway tunnels.
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"
	quic "github.com/quic-go/quic-go"
	"github.com/vinsonws/aithru-space/cloud/backend/internal/access"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

type activeSession struct {
	protocol  string
	identity  access.Identity
	conn      tunnel.Session
	id        string
	gen       uint64
	transport *tunnel.HTTPTransport
	slots     chan struct{}
	waiters   chan struct{}
	users     sync.WaitGroup
}

type cloud struct {
	traffic      transfers
	requests     streams
	publicURL    *url.URL
	credential   string
	digest       []byte
	mu           sync.RWMutex
	active       map[string]*activeSession
	draining     map[*activeSession]struct{}
	db           *access.Store
	generation   atomic.Uint64
	publications map[string]*publication
}

func (c *cloud) acceptTCP(conn *tls.Conn) {
	s, err := tunnel.Mux(conn, false)
	if err == nil {
		c.accept(s, "tcp")
	}
}

func (c *cloud) accept(s tunnel.Session, protocol string) {
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), tunnel.HandshakeTimeout)
	defer cancel()
	ctrl, err := s.Accept(ctx)
	if err != nil {
		return
	}
	defer ctrl.Close()
	deadline, _ := ctx.Deadline()
	ctrl.SetDeadline(deadline)
	hello, err := tunnel.Read(ctrl)
	if err != nil {
		return
	}
	identity := access.Identity{Credential: hello.ID}
	authorized := false
	probe := hello.Type == "PROBE" && hello.Previous != ""
	if (hello.Type == "HELLO" && hello.Previous == "" || probe) && hello.Version == tunnel.Version {
		if c.db != nil {
			identity, err = c.db.Authenticate(ctx, hello.ID, hello.Secret)
			if errors.Is(err, access.ErrPaused) {
				tunnel.Write(ctrl, tunnel.Message{Type: "PAUSED"})
				tunnel.Read(ctrl)
				return
			}
			// A temporary database outage must not make the gateway discard a valid identity.
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return
			}
			authorized = err == nil
		} else {
			authorized = hello.ID == c.credential && tunnel.ValidSecret(hello.Secret, c.digest)
		}
	}
	if !authorized {
		tunnel.Write(ctrl, tunnel.Message{Type: "REJECT"})
		// Give a reliable stream time to deliver the rejection before closing QUIC.
		tunnel.Read(ctrl)
		return
	}
	a := &activeSession{
		protocol: protocol, identity: identity, conn: s, id: rand.Text(), gen: c.generation.Add(1),
		slots: make(chan struct{}, 96), waiters: make(chan struct{}, 32),
	}
	if probe {
		c.mu.RLock()
		ok := a.canReplace(c.active[identity.Binding], hello.Previous)
		c.mu.RUnlock()
		if !ok {
			return
		}
	}
	if err := tunnel.Write(ctrl, tunnel.Message{Type: "READY", ID: a.id, Service: identity.Binding, CanUpgrade: true}); err != nil {
		return
	}
	ack, err := tunnel.Read(ctrl)
	if err != nil || ack.Type != "READY_ACK" || ack.ID != a.id {
		return
	}
	a.transport = tunnel.NewHTTPTransport(&http.Transport{
		DialContext: a.dial, DisableCompression: true,
		MaxIdleConns: 16, MaxIdleConnsPerHost: 4,
		IdleConnTimeout: 30 * time.Second, ResponseHeaderTimeout: 65 * time.Second,
	})
	if !c.publish(ctx, a, ctrl, hello.Previous) {
		return
	}
	// A normal login commits credential rotation and the online event, so a
	// failed delivery must also record a disconnect for that session.
	if c.db != nil && !probe && c.sendPublished(ctrl, a) != nil {
		c.removeActive(a)
		a.transport.CloseIdleConnections()
		return
	}
	ctrl.SetDeadline(time.Time{})
	log.Printf("online credential=%s transport=%s session=%s", identity.Credential, protocol, a.id)
	if c.db != nil {
		go c.management(a)
	}
	tunnel.PingLoop(ctrl)
	c.removeActive(a)
	a.transport.CloseIdleConnections()
	log.Printf("offline session=%s", a.id)
}

var errBusy = errors.New("gateway stream capacity reached")

type leasedStream struct {
	net.Conn
	session *activeSession
	once    sync.Once
}

func (s *leasedStream) Close() error {
	var err error
	s.once.Do(func() {
		err = s.Conn.Close()
		<-s.session.slots
	})
	return err
}

func (a *activeSession) acquire(ctx context.Context) error {
	select {
	case a.slots <- struct{}{}:
		return nil
	default:
	}
	select {
	case a.waiters <- struct{}{}:
	default:
		return errBusy
	}
	defer func() { <-a.waiters }()
	select {
	case a.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return errBusy
	}
}

func (a *activeSession) dial(parent context.Context, _, addr string) (net.Conn, error) {
	service, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, tunnel.OpenTimeout)
	defer cancel()
	if err := a.acquire(ctx); err != nil {
		return nil, err
	}
	stream, err := a.conn.Open(ctx)
	if err != nil {
		<-a.slots
		return nil, err
	}
	stream = &leasedStream{Conn: stream, session: a}
	deadline, _ := ctx.Deadline()
	stream.SetDeadline(deadline)
	if err = tunnel.Write(stream, tunnel.Message{Type: "OPEN", Service: service}); err == nil {
		var reply tunnel.Message
		reply, err = tunnel.Read(stream)
		if err == nil && reply.Type != "OPEN_OK" {
			if reply.Type == "OPEN_ERR" {
				err = tunnel.ErrUnknownService
			} else {
				err = errors.New("invalid OPEN response")
			}
		}
	}
	if err != nil {
		stream.Close()
		return nil, err
	}
	stream.SetDeadline(time.Time{})
	return stream, nil
}

func (c *cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// This ingress is for local tools, pending the product's browser login.
	// A custom header and literal loopback Host also exclude cross-site forms and DNS rebinding.
	host, _, _ := net.SplitHostPort(r.Host)
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() || r.Header.Get("X-Aithru-Tunnel-Test") != "1" || r.Header.Get("Origin") != "" {
		http.Error(w, "local test client required", http.StatusForbidden)
		return
	}
	service, _, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/proxy/"), "/")
	if !strings.HasPrefix(r.URL.Path, "/proxy/") || !ok || !tunnel.ValidID.MatchString(service) {
		http.NotFound(w, r)
		return
	}
	a := c.borrow("")
	if a == nil {
		http.Error(w, "gateway_offline", 503)
		return
	}
	defer a.users.Done()
	proxy := &httputil.ReverseProxy{
		Rewrite: func(req *httputil.ProxyRequest) {
			req.Out.URL.Scheme = "http"
			req.Out.URL.Host = service
			req.Out.Host = service
			req.Out.Header.Del("X-Aithru-Tunnel-Test")
		},
		Transport: a.transport,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			switch {
			case errors.Is(err, errBusy):
				http.Error(w, "gateway_busy", 503)
			case errors.Is(err, tunnel.ErrUnknownService):
				http.Error(w, "service_unknown", 404)
			case errors.Is(err, context.DeadlineExceeded):
				http.Error(w, "gateway_timeout", 504)
			default:
				http.Error(w, "gateway_unavailable", 502)
			}
		},
	}
	http.StripPrefix("/proxy/"+service, proxy).ServeHTTP(w, r)
}

func run() error {
	cert := flag.String("cert", "", "server certificate PEM")
	key := flag.String("key", "", "server private key PEM")
	id := flag.String("credential-id", "", "pre-registered gateway credential ID")
	sum := flag.String("secret-sha256", "", "hex SHA-256 of the raw 32-byte gateway secret")
	ingress := flag.String("ingress", "127.0.0.1:9080", "loopback HTTP test ingress")
	quicAddr := flag.String("quic", "", "QUIC listen address (UDP)")
	tcpAddr := flag.String("tcp", "", "TLS listen address (same as -wss to share via ALPN)")
	wsAddr := flag.String("wss", "", "WSS listen address (TCP)")
	flag.Parse()
	host, _, err := net.SplitHostPort(*ingress)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("ingress requires a literal loopback address")
	}
	digest, err := hex.DecodeString(*sum)
	dsn := os.Getenv("SPACE_DATABASE_URL")
	if dsn != "" && (*sum != "" || *id != "" || *wsAddr == "") {
		return errors.New("database mode requires -wss and excludes static credentials")
	}
	if dsn == "" && (err != nil || len(digest) != 32 || !tunnel.ValidID.MatchString(*id)) {
		return errors.New("invalid credential ID or SHA-256 digest")
	}
	if *quicAddr == "" && *tcpAddr == "" && *wsAddr == "" {
		return errors.New("configure at least one tunnel listener")
	}
	_, err = tls.LoadX509KeyPair(*cert, *key)
	if err != nil {
		return err
	}
	cfg := &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		pair, err := tls.LoadX509KeyPair(*cert, *key)
		return &pair, err
	}, MinVersion: tls.VersionTLS13}
	c := &cloud{credential: *id, digest: digest, active: map[string]*activeSession{}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if dsn != "" {
		c.publicURL, err = configuredPublicURL()
		if err != nil {
			return err
		}
		setup, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		c.db, err = access.Open(setup, dsn)
		if err != nil {
			return err
		}
		defer c.db.Close()
		if err := bootstrapAdmin(setup, c.db); err != nil {
			return err
		}
		go c.watchCredentials(ctx)
	}
	errs := make(chan error, 4)
	if *quicAddr != "" {
		qcfg := cfg.Clone()
		qcfg.NextProtos = []string{tunnel.ALPN}
		l, err := quic.ListenAddr(*quicAddr, qcfg, tunnel.QUICConfig())
		if err != nil {
			return err
		}
		defer l.Close()
		go func() {
			for {
				conn, err := l.Accept(ctx)
				if err != nil {
					errs <- err
					return
				}
				go c.accept(tunnel.QUICSession(conn), "quic")
			}
		}()
	}
	if *tcpAddr != "" && *tcpAddr != *wsAddr {
		l, err := tls.Listen("tcp", *tcpAddr, cfg)
		if err != nil {
			return err
		}
		defer l.Close()
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					errs <- err
					return
				}
				go func() {
					hctx, cancel := context.WithTimeout(ctx, tunnel.HandshakeTimeout)
					defer cancel()
					tlsConn := conn.(*tls.Conn)
					if err := tlsConn.HandshakeContext(hctx); err != nil {
						conn.Close()
						return
					}
					c.acceptTCP(tlsConn)
				}()
			}
		}()
	}
	if *wsAddr != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("GET "+tunnel.WSPath, func(w http.ResponseWriter, r *http.Request) {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			s, err := tunnel.Mux(tunnel.WSConn(ws), false)
			if err == nil {
				c.accept(s, "wss")
			}
		})
		if c.db != nil {
			c.mountProduct(mux)
		}
		var handler http.Handler = mux
		if c.db != nil {
			handler = c.siteHandler(mux)
		}
		// ServeTLS adds HTTP ALPN entries. Keep the dedicated TCP listener independent.
		ws := &http.Server{Addr: *wsAddr, Handler: handler, TLSConfig: cfg.Clone(), ReadHeaderTimeout: tunnel.HandshakeTimeout}
		if *tcpAddr == *wsAddr {
			// A custom TLSNextProto map disables automatic HTTP/2 unless explicitly enabled.
			ws.Protocols = new(http.Protocols)
			ws.Protocols.SetHTTP1(true)
			ws.Protocols.SetHTTP2(true)
			ws.TLSConfig.NextProtos = []string{tunnel.ALPN}
			ws.TLSNextProto = map[string]func(*http.Server, *tls.Conn, http.Handler){
				tunnel.ALPN: func(_ *http.Server, conn *tls.Conn, _ http.Handler) {
					c.acceptTCP(conn)
				},
			}
		}
		defer ws.Close()
		listener, err := net.Listen("tcp", ws.Addr)
		if err != nil {
			return fmt.Errorf("listen HTTPS/WSS: %w", err)
		}
		go func() { errs <- ws.ServeTLS(listener, "", "") }()
		log.Printf("[Cloud] Listening for HTTPS/WSS on %s", listener.Addr())
	}
	httpServer := &http.Server{Addr: *ingress, Handler: c, ReadHeaderTimeout: tunnel.HandshakeTimeout}
	defer httpServer.Close()
	if c.db == nil {
		go func() { errs <- httpServer.ListenAndServe() }()
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-errs:
		return fmt.Errorf("listener: %w", err)
	}
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
