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
	Service     string        `yaml:"service"`
	PathPrefix  string        `yaml:"path_prefix"`
	Upstream    string        `yaml:"upstream"`
	StripPrefix bool          `yaml:"strip_prefix"`
	Actions     []ActionRoute `yaml:"actions"`
}

// Templates match full path segments; query parameters never select an action.
type ActionRoute struct {
	CacheRead    bool   `yaml:"cache_read" json:"-"`
	PersonalView bool   `yaml:"personal_view" json:"personalView,omitempty"`
	Method       string `yaml:"method" json:"method"`
	Path         string `yaml:"path" json:"path"`
	Action       string `yaml:"action" json:"action"`
	Background   bool   `yaml:"background" json:"-"`
	Stream       bool   `yaml:"stream" json:"-"`
}

var readPath = regexp.MustCompile(`^/api(/[A-Za-z0-9_-]+|/\{[a-zA-Z][a-zA-Z0-9]*\})+$`)
var resourceID = regexp.MustCompile(`^[A-Za-z0-9_:-][A-Za-z0-9_.:-]*$`)

func matchSegments(pattern, path string, templates bool) bool {
	a, b := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(a) != len(b) {
		return false
	}
	for i, part := range a {
		switch {
		case strings.HasPrefix(part, "{"):
			if !(templates && strings.HasPrefix(b[i], "{")) && !resourceID.MatchString(b[i]) {
				return false
			}
		case templates && strings.HasPrefix(b[i], "{"):
			if !resourceID.MatchString(part) {
				return false
			}
		case part != b[i]:
			return false
		}
	}
	return true
}

func (rule ActionRoute) matches(method, path string) bool {
	return method == rule.Method && matchSegments(rule.Path, path, false)
}

func validateActions(route Route) error {
	for i, rule := range route.Actions {
		if rule.CacheRead && (rule.Method != "GET" || route.Service != "agent" || rule.Action != "agent.user.personal.agent.use") {
			return fmt.Errorf("unsupported cached read on %s", rule.Path)
		}
		if strings.HasSuffix(rule.Path, "/stream") && !rule.Stream {
			return fmt.Errorf("stream route %s must enable continuous authorization", rule.Path)
		}
		write := rule.Method == "POST" || rule.Method == "PUT" || rule.Method == "PATCH" || rule.Method == "DELETE"
		if (rule.Stream && !rule.Background) || (rule.Method != "GET" && (!write || rule.Stream || rule.Background || rule.CacheRead)) || !readPath.MatchString(rule.Path) || !strings.HasPrefix(rule.Action, route.Service+".user.personal.") {
			return fmt.Errorf("invalid read action for %s: %s %s", route.Service, rule.Method, rule.Path)
		}
		for _, other := range route.Actions[:i] {
			if rule.Method == other.Method && matchSegments(rule.Path, other.Path, true) {
				return fmt.Errorf("overlapping action paths %q and %q", rule.Path, other.Path)
			}
		}
	}
	return nil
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
			if strings.HasPrefix(prefix, "/_apps/") || strings.HasPrefix(prefix, "/_auth/apps/") {
				return nil, fmt.Errorf("%s: %s is managed by Platform discovery; remove the static app route", filename, prefix)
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
		if err := validateActions(route); err != nil {
			return nil, err
		}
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
