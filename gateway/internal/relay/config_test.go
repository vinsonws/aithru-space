package relay

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadRouteTable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "routes.yaml")
	const root = "routes:\n  - {service: platform, path_prefix: /, upstream: 'http://platform'}\n"
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(root + "  - {service: reports, path_prefix: /reports/, upstream: 'http://reports', strip_prefix: true}\n")
	config, err := LoadRoutes(file, []string{"reports=https://other", "echo=http://echo"})
	if err != nil || len(config) != 3 || !reflect.DeepEqual(config[1], Route{Service: "reports", PathPrefix: "/reports/", Upstream: "https://other", StripPrefix: true}) || config[2].PathPrefix != "" {
		t.Fatalf("unexpected routes: %+v, %v", config, err)
	}
	for _, input := range []string{
		"routes: []",
		root + "---\nroutes: []",
		root + "  - {service: reports, path_prefix: /_apps/reports/, upstream: 'http://stale'}",
		root + "listen: ':8080'",
		root + "  - {service: reports, path_prefix: /, upstream: 'http://reports'}",
		root + "  - {service: platform, path_prefix: /other/, upstream: 'http://other'}",
		root + "  - {service: reports, path_prefix: '/{anything}/', upstream: 'http://reports'}",
		root + "  - {service: reports, path_prefix: /other/../, upstream: 'http://reports'}",
		root + "  - {service: reports, path_prefix: /reports/, upstream: 'file:///tmp/report'}",
	} {
		write(input)
		if _, err := LoadRoutes(file, nil); err == nil {
			t.Errorf("accepted invalid route configuration %s", input)
		}
	}
}

func TestNestedGatewayReadPolicies(t *testing.T) {
	rule := ActionRoute{Method: "GET", Path: "/api/v1/threads/{threadId}/events/stream", Action: "agent.user.personal.agent.use", Background: true, Stream: true}
	if !rule.matches("GET", "/api/v1/threads/t:1/events/stream") || rule.matches("GET", "/api/v1/threads/t/1/events/stream") || rule.matches("POST", "/api/v1/threads/t/events/stream") {
		t.Fatal("invalid method or path boundary")
	}
	check := func(rules ...ActionRoute) error { return validateActions(Route{Service: "agent", Actions: rules}) }
	other := rule
	other.Path = "/api/v1/threads/known/{child}/stream"
	if check(rule, other) == nil {
		t.Fatal("accepted overlapping templates")
	}
	rule.Stream = false
	if check(rule) == nil {
		t.Fatal("accepted stream without reauthorization")
	}
}
