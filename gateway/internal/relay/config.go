package relay

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

// Explicit service arguments override the deployment's Platform Web address.
func ParseUpstreams(platformWeb string, args []string) (map[string]string, error) {
	upstreams := make(map[string]string)
	for _, arg := range args {
		name, target, ok := strings.Cut(arg, "=")
		if _, duplicate := upstreams[name]; !ok || duplicate || !tunnel.ValidID.MatchString(name) {
			return nil, fmt.Errorf("invalid or duplicate service mapping %q", name)
		}
		upstreams[name] = target
	}
	if _, specified := upstreams["platform"]; !specified && platformWeb != "" {
		upstreams["platform"] = platformWeb
	}
	for name, target := range upstreams {
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
			u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("invalid HTTP upstream for service %q", name)
		}
	}
	return upstreams, nil
}
