package main

import (
	"crypto/tls"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

func TestCloudTunnelAddresses(t *testing.T) {
	for _, tc := range []struct {
		base string
		addr map[string]string
		want map[string]string
	}{
		{"https://Cloud.example/", map[string]string{}, map[string]string{
			"quic": "cloud.example:443", "tcp": "cloud.example:443", "wss": "cloud.example:443",
		}},
		{"https://[::1]:8443", map[string]string{"tcp": "[::1]:9443"}, map[string]string{
			"quic": "[::1]:8443", "tcp": "[::1]:9443", "wss": "[::1]:8443",
		}},
		{"https://cloud.example", map[string]string{"quic": "quic.example:7443"}, map[string]string{
			"quic": "quic.example:7443", "tcp": "cloud.example:443", "wss": "cloud.example:443",
		}},
	} {
		c := cloudConfig{base: tc.base, addr: tc.addr}
		if err := c.deriveEndpoints(); err != nil || !maps.Equal(c.addr, tc.want) {
			t.Errorf("%s: derived %v, err=%v, want %v", tc.base, c.addr, err, tc.want)
		}
	}
	c := cloudConfig{base: "https://cloud.example", addr: map[string]string{"wss": "other.example:443"}}
	if c.deriveEndpoints() == nil {
		t.Fatal("accepted a WSS address outside the enrollment origin")
	}
}

func TestSharedTCPRequiresTunnelALPN(t *testing.T) {
	// Some HTTPS proxies complete TLS without selecting an ALPN protocol.
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.TLS = &tls.Config{NextProtos: []string{}}
	server.StartTLS()
	defer server.Close()
	c := cloudConfig{base: server.URL, addr: make(map[string]string)}
	if err := c.deriveEndpoints(); err != nil {
		t.Fatal(err)
	}
	cfg := server.Client().Transport.(*http.Transport).TLSClientConfig
	if s, err := tunnel.Dial(t.Context(), "tcp", c.addr["tcp"], c.transportTLS("tcp", cfg)); err == nil {
		s.Close()
		t.Fatal("opened a raw tunnel to an HTTPS proxy without ALPN")
	}
	// A failed TCP attempt must leave normal HTTPS usable for WSS.
	resp, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}
