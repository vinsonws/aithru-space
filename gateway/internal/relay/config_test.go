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
		root + "  - {service: reports, path_prefix: /reports/, upstream: 'http://reports', actions: []}",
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
