package relay

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/vinsonws/aithru-space/shared/tunnel"
	"go.yaml.in/yaml/v3"
)

type Route struct {
	Service     string `yaml:"service"`
	PathPrefix  string `yaml:"path_prefix"`
	Upstream    string `yaml:"upstream"`
	StripPrefix bool   `yaml:"strip_prefix"`
}

// Prefixes are literal directory paths, never ServeMux patterns.
var literalPrefix = regexp.MustCompile(`^/([A-Za-z0-9._~-]+/)*$`)

func LoadRoutes(filename string, overrides []string) ([]Route, error) {
	var config struct {
		Routes []Route `yaml:"routes"`
	}
	named := make(map[string]int)
	if filename != "" {
		f, err := os.Open(filename)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		decoder := yaml.NewDecoder(f)
		decoder.KnownFields(true)
		if err := decoder.Decode(&config); err != nil {
			return nil, fmt.Errorf("%s: %w", filename, err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("%s: expected a single YAML document", filename)
		}
		prefixes := make(map[string]bool)
		for i, route := range config.Routes {
			prefix := route.PathPrefix
			if strings.HasPrefix(prefix, "/_apps/") || strings.HasPrefix(prefix, "/_auth/") {
				return nil, fmt.Errorf("%s: reserved Gateway path_prefix %q", filename, prefix)
			}
			if !literalPrefix.MatchString(prefix) || (prefix != "/" && path.Clean(prefix)+"/" != prefix) || prefixes[prefix] {
				return nil, fmt.Errorf("%s: invalid or duplicate path_prefix %q", filename, prefix)
			}
			if _, exists := named[route.Service]; exists || (route.Service == "platform") != (prefix == "/") {
				return nil, fmt.Errorf("%s: services must be unique and / belongs to platform (service %q)", filename, route.Service)
			}
			named[route.Service] = i
			prefixes[prefix] = true
		}
		if !prefixes["/"] {
			return nil, fmt.Errorf("%s: missing platform route at /", filename)
		}
	}

	seen := make(map[string]bool)
	for _, arg := range overrides {
		name, target, ok := strings.Cut(arg, "=")
		if !ok || seen[name] {
			return nil, fmt.Errorf("invalid or duplicate service mapping %q", name)
		}
		seen[name] = true
		if i, exists := named[name]; exists {
			config.Routes[i].Upstream = target
		} else {
			route := Route{Service: name, Upstream: target}
			if name == "platform" {
				route.PathPrefix = "/"
			}
			config.Routes = append(config.Routes, route)
		}
	}
	for _, route := range config.Routes {
		u, err := url.Parse(route.Upstream)
		if !tunnel.ValidID.MatchString(route.Service) {
			return nil, fmt.Errorf("invalid service %q", route.Service)
		}
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
			u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("invalid HTTP upstream for service %q", route.Service)
		}
	}
	return config.Routes, nil
}
