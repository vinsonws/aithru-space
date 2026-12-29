// Command gateway serves local HTTP services over LAN sites and Cloud tunnels.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/vinsonws/aithru-space/gateway/internal/enrollment"
	"github.com/vinsonws/aithru-space/gateway/internal/relay"
	"github.com/vinsonws/aithru-space/shared/credential"
	"github.com/vinsonws/aithru-space/shared/tunnel"
)

type cloudConfig struct {
	devResolver         enrollment.Resolver
	addr                map[string]string
	cancelRotation      string
	fixed               string
	id, secretFile      string
	ca, base            string
	stateFile, codeFile string
}

var transportPriority = []string{"quic", "tcp", "wss"}

func (c *cloudConfig) deriveEndpoints() error {
	_, addr, err := enrollment.Endpoints(c.base)
	if err != nil {
		return err
	}
	if wss := c.addr["wss"]; wss != "" && wss != addr {
		return errors.New("WSS endpoint must match Cloud URL")
	}
	for _, p := range transportPriority {
		if c.addr[p] == "" {
			c.addr[p] = addr
		}
	}
	return nil
}

func (c cloudConfig) transportTLS(p string, cfg *tls.Config) *tls.Config {
	if p != "tcp" {
		return cfg
	}
	// Offer ALPN even for a standalone -tcp address. Legacy dedicated
	// listeners may ignore it, but a shared web port must opt in before HELLO.
	tcp := cfg.Clone()
	tcp.NextProtos = []string{tunnel.ALPN}
	if strings.EqualFold(c.addr["tcp"], c.addr["wss"]) {
		tcp.VerifyConnection = func(state tls.ConnectionState) error {
			if state.NegotiatedProtocol != tunnel.ALPN {
				return errors.New("Cloud did not negotiate the TCP tunnel protocol")
			}
			return nil
		}
	}
	return tcp
}

// The development build supplies the default when no Cloud flags are given.
var devTunnel func(context.Context, relay.Routes, []string) error
var devCheckPlatform func(context.Context, string) error
var devLogf = func(string, ...any) {}

func run(parent context.Context) error {
	cloud := cloudConfig{addr: make(map[string]string)}
	for _, p := range transportPriority {
		flag.Func(p, "cloud "+p+" host:port", func(addr string) error {
			cloud.addr[p] = addr
			return nil
		})
	}
	flag.StringVar(&cloud.fixed, "transport", "auto", "auto, quic, tcp or wss")
	flag.StringVar(&cloud.id, "credential-id", "", "registered credential ID")
	flag.StringVar(&cloud.secretFile, "secret-file", "", "file containing a base64url 32-byte secret")
	flag.StringVar(&cloud.ca, "ca", "", "additional trusted cloud CA PEM")
	flag.StringVar(&cloud.base, "cloud-url", "", "HTTPS registration origin")
	flag.StringVar(&cloud.stateFile, "identity-file", "", "private persistent gateway identity file")
	flag.StringVar(&cloud.codeFile, "registration-code-file", "", "one-time registration or rotation code file")
	listen := flag.String("listen", "", "LAN HTTP(S) listen address")
	cert := flag.String("cert", "", "LAN HTTPS certificate PEM")
	key := flag.String("key", "", "LAN HTTPS private key PEM")
	statusHost := flag.String("status-host", "", "LAN host[:port] for the Gateway status endpoint")
	ipSite := flag.String("ip-site", "", "service to serve on the listener's own IP and port")
	publishedPort := flag.Uint("published-port", 0, "browser-visible LAN port")
	publishedIP := flag.Bool("published-ip", false, "accept IP-literal hosts behind container port publishing")
	var sites []string
	flag.Func("site", "LAN host[:port]=service (repeatable)", func(s string) error {
		sites = append(sites, s)
		return nil
	})
	flag.StringVar(&cloud.cancelRotation, "cancel-rotation", "", "explicitly cancel an unredeemed rotation by pending credential ID")
	flag.Parse()
	platformWeb := os.Getenv("GATEWAY_PLATFORM_WEB_URL")
	config, err := relay.ParseUpstreams(platformWeb, flag.Args())
	if err != nil {
		return err
	}
	services, err := relay.NewRoutes(config, os.Getenv("GATEWAY_PLATFORM_API_URL"))
	if err != nil {
		return err
	}
	defer services.Close()
	ctx, stop := context.WithCancel(parent)
	defer stop()
	var endpointErr error
	if cloud.base != "" {
		endpointErr = cloud.deriveEndpoints()
		if cloud.stateFile == "" {
			cloud.stateFile = ".cache/space-gateway/identity.json"
		}
	}
	explicitTunnel := cloud.hasTunnelConfig()
	autoEnroll := devTunnel != nil && !explicitTunnel && endpointErr == nil
	var order []string
	for _, p := range transportPriority {
		if cloud.fixed != "auto" && cloud.fixed != p {
			continue
		}
		if addr := cloud.addr[p]; addr != "" {
			h, _, err := net.SplitHostPort(addr)
			if err != nil || h == "" {
				return fmt.Errorf("invalid %s endpoint", p)
			}
		} else if !autoEnroll {
			continue
		}
		order = append(order, p)
	}
	connect := func() error {
		if endpointErr != nil {
			return endpointErr
		}
		if autoEnroll {
			return devTunnel(ctx, services, order)
		}
		return cloud.connect(ctx, services, order)
	}
	if devTunnel != nil {
		port := os.Getenv("SPACE_GATEWAY_DEV_PORT")
		if port == "" {
			port = "80"
		}
		if *listen == "" {
			host := "127.0.0.1"
			if services["platform"] != nil {
				host = ""
			}
			*listen = net.JoinHostPort(host, port)
		}
		if *statusHost == "" {
			_, listenPort, err := net.SplitHostPort(*listen)
			if err != nil {
				return err
			}
			*statusHost = net.JoinHostPort("localhost", listenPort)
			if listenPort == "80" {
				*statusHost = "localhost"
			}
		}
	}
	if *listen != "" && *ipSite == "" && services["platform"] != nil && (devTunnel != nil || platformWeb != "") {
		*ipSite = "platform"
	}
	if endpointErr == nil && len(order) == 0 && (*listen == "" || explicitTunnel || cloud.fixed != "auto") {
		return errors.New("no configured endpoint for selected transport")
	}
	if len(services) == 0 && (len(order) != 0 && !autoEnroll || *statusHost == "") {
		return errors.New("supply at least one service as name=http(s)://host:port")
	}
	if web := config["platform"]; devCheckPlatform != nil && web != "" {
		if err := devCheckPlatform(ctx, web); err != nil {
			return err
		}
	}
	if *listen == "" {
		if *publishedIP || len(sites) != 0 || *statusHost != "" || *ipSite != "" || *cert != "" || *key != "" {
			return errors.New("LAN sites and certificates require -listen")
		}
		return connect()
	}
	if *publishedPort > 65535 {
		return errors.New("invalid published port")
	}
	services.StartManagement(ctx, os.Getenv("GATEWAY_MANAGEMENT_HOST"), order)
	handler, err := services.LANHandler(*statusHost, sites, *ipSite, *publishedIP, uint16(*publishedPort))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	if *cert != "" || *key != "" {
		pair, err := tls.LoadX509KeyPair(*cert, *key)
		if err != nil {
			return err
		}
		server.TLSConfig = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	defer l.Close()
	defer func() {
		if err := server.Close(); err != nil {
			log.Printf("Failed to close LAN listener: %v", err)
		} else {
			devLogf("LAN listener closed addr=%s", l.Addr())
		}
	}()
	https := server.TLSConfig != nil
	served := make(chan error, 1)
	go func() {
		if https {
			served <- server.ServeTLS(l, "", "")
		} else {
			served <- server.Serve(l)
		}
	}()
	log.Printf("Gateway listening on %s services=%d lan_sites=%d", l.Addr(), len(services), len(sites))
	for _, site := range sites {
		devLogf("LAN site %s", site)
	}
	scheme := "http"
	if https {
		scheme = "https"
	}
	if *ipSite != "" {
		log.Printf("LAN entry %s://<Gateway-IP>:%d/ service=%s", scheme, l.Addr().(*net.TCPAddr).Port, *ipSite)
	}
	if *statusHost != "" {
		log.Printf("Gateway health %s://%s/api/health", scheme, *statusHost)
	}
	if len(order) != 0 || endpointErr != nil {
		done := make(chan struct{})
		go func() {
			defer close(done)
			services.ConnectionState("connecting")
			if err := connect(); err != nil && ctx.Err() == nil {
				if errors.Is(err, enrollment.ErrCancelled) {
					services.ConnectionState("pairing_cancelled")
				} else {
					services.ConnectionState("rejected")
				}
				log.Printf("Cloud tunnel stopped. LAN listener remains active: %v", err)
			}
		}()
		// Let QUIC send its close frame and the dev runner remove its temporary identity.
		defer func() { stop(); <-done }()
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-served:
		return err
	}
}

func (c cloudConfig) hasTunnelConfig() bool {
	return c.addr["quic"] != "" || c.addr["tcp"] != "" || c.addr["wss"] != "" ||
		c.id != "" || c.secretFile != "" || c.ca != "" || c.base != "" ||
		c.stateFile != "" || c.codeFile != ""
}

func (c cloudConfig) connect(ctx context.Context, services relay.Routes, order []string) error {
	log.Printf("Connecting to Cloud transports=%s services=%d", strings.Join(order, ","), len(services))
	cfg := &tls.Config{MinVersion: tls.VersionTLS13}
	if c.ca != "" {
		pem, err := os.ReadFile(c.ca)
		if err != nil {
			return err
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			return err
		}
		cfg.RootCAs = roots
		if !roots.AppendCertsFromPEM(pem) {
			return errors.New("invalid CA file")
		}
	}
	var secret, binding string
	if c.stateFile != "" || c.base != "" || c.codeFile != "" {
		if c.id != "" || c.secretFile != "" || c.stateFile == "" || c.base == "" {
			return errors.New("enrollment requires a Cloud URL and a private identity file")
		}
		resolver := services.Resolver()
		if c.devResolver != nil {
			resolver = c.devResolver
		}
		if resolver == nil && devTunnel == nil {
			return errors.New("registration requires a Platform service")
		}
		var identity enrollment.Identity
		for {
			var err error
			identity, err = enrollment.Enroll(ctx, cfg, c.base, c.stateFile, c.codeFile, c.cancelRotation, resolver)
			if !errors.Is(err, enrollment.ErrPreviewUnavailable) && !errors.Is(err, enrollment.ErrUnavailable) && !errors.Is(err, enrollment.ErrChanged) {
				if err != nil {
					return err
				}
				break
			}
			state := "organization_unavailable"
			if errors.Is(err, enrollment.ErrChanged) {
				state = "organization_changed"
			}
			if errors.Is(err, enrollment.ErrPreviewUnavailable) {
				state = "offline"
			}
			services.ConnectionState(state)
			log.Printf("Cloud registration on hold: %v", err)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
			}
		}
		services.SetMapping(identity)
		log.Printf("Device identity ready org=%s binding=%s credential_id=%s", identity.Org, identity.Binding, identity.ID)
		binding = identity.Binding
		c.id = identity.ID
		secret = identity.Secret
	} else {
		if !tunnel.ValidID.MatchString(c.id) {
			return errors.New("invalid credential ID")
		}
		raw, err := os.ReadFile(c.secretFile)
		if err != nil {
			return err
		}
		secret = strings.TrimSpace(string(raw))
		if credential.Digest(secret) == nil {
			return errors.New("invalid device secret")
		}
	}
	hello := tunnel.Message{Type: "HELLO", Version: tunnel.Version, ID: c.id, Secret: secret}
	endpoints := make([]relay.Endpoint, len(order))
	for i, p := range order {
		endpoints[i] = relay.Endpoint{Protocol: p, Address: c.addr[p], TLS: c.transportTLS(p, cfg)}
	}
	dial := func(index int, current *relay.Link, checkOnly bool) (*relay.Link, error) {
		return services.Connect(ctx, endpoints[index], hello, binding, current, checkOnly)
	}
	delay := time.Second
	// Give each transport one fast recovery attempt until a session stays healthy.
	fastRetryUsed := make(map[string]bool)
	for ctx.Err() == nil {
		restartRound := false
		var lastFailure error
		for i, p := range order {
			devLogf("Connecting to Cloud tunnel transport=%s addr=%s", p, c.addr[p])
			services.ConnectionState("connecting")
			current, readyAt, err := maintainLink(order, i, dial)
			if current != i {
				// An upgrade follows several minutes of stable uptime.
				clear(fastRetryUsed)
				delay = time.Second
				p = order[current]
			}
			if ctx.Err() != nil {
				if !readyAt.IsZero() {
					devLogf("Cloud tunnel closed transport=%s uptime=%s", p, time.Since(readyAt).Round(time.Millisecond))
				}
				return nil
			}
			if errors.Is(err, tunnel.ErrPaused) {
				services.ConnectionState("paused")
				log.Print("Organization paused. Rechecking in 30 seconds")
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(30 * time.Second):
				}
				restartRound = true
				break
			}
			if _, badCert := errors.AsType[*tls.CertificateVerificationError](err); badCert || errors.Is(err, tunnel.ErrRejected) {
				return fmt.Errorf("gateway authentication (%s): %w", p, err)
			}
			lastFailure = fmt.Errorf("%s: %w", p, err)
			if readyAt.IsZero() {
				devLogf("Connection attempt failed transport=%s error=%v", p, err)
				continue
			}
			log.Printf("Cloud tunnel disconnected unexpectedly transport=%s uptime=%s error=%v", p, time.Since(readyAt).Round(time.Millisecond), err)
			if time.Since(readyAt) >= time.Minute {
				clear(fastRetryUsed)
				delay = time.Second
			}
			if fastRetryUsed[p] {
				devLogf("short-lived session transport=%s; trying remaining candidates", p)
				continue
			}
			fastRetryUsed[p] = true
			restartRound = true
			break
		}
		if restartRound {
			continue
		}
		wait := delay/2 + rand.N(delay/2)
		switch {
		case errors.Is(lastFailure, enrollment.ErrUnavailable):
			services.ConnectionState("organization_unavailable")
		case errors.Is(lastFailure, enrollment.ErrChanged):
			services.ConnectionState("organization_changed")
		default:
			services.ConnectionState("offline")
		}
		log.Printf("Cloud unavailable. Retrying in %s. Last connection error=%v", wait.Round(time.Millisecond), lastFailure)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		delay = min(30*time.Second, delay*2)
	}
	return nil
}

func main() {
	started := time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()

	var err error
	select {
	case err = <-done:
	case sig := <-signals:
		signal.Stop(signals)
		if sig == os.Interrupt {
			log.Print("Received Ctrl-C (SIGINT). Stopping Gateway")
		} else {
			log.Print("Received SIGTERM. Stopping Gateway")
		}
		cancel()
		err = <-done
		if errors.Is(err, context.Canceled) {
			err = nil
		}
	}
	if err != nil {
		log.Fatalf("Gateway exited with an error: %v", err)
	}
	log.Printf("Gateway exited uptime=%s", time.Since(started).Round(time.Millisecond))
}
