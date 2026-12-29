package workspace

import (
	"net/http"
	"regexp"
)

// Both ends of the tunnel check the same escaped, workspace-relative path.
// Never decode a separator, dot segment, or another layer of escaping.
var (
	guestEntry  = regexp.MustCompile("^/api/portal/apps/" + appKey + "/shared-entry$")
	guestModule = regexp.MustCompile(`^/_apps/` + appKey + `/modules/[a-f0-9]{64}/shared/(style\.css|(index|view|chunk-[A-Za-z0-9_-]+)\.mjs)$`)
	guestAPI    = regexp.MustCompile(`^/_apps/` + appKey + `/shared/api(` + resourcePart + `)*/?$`)
	wujieIndex  = regexp.MustCompile(`^/_apps/` + appKey + `/$`)
	// Platform and Wujie bundles, plus the static viewers used in Drive previews.
	guestAsset = regexp.MustCompile(`^(/_apps/` + appKey + `)?/assets/([A-Za-z0-9_~-][A-Za-z0-9._~-]*/)*[A-Za-z0-9_~-][A-Za-z0-9._~-]*\.(js|mjs|css|woff2?|ttf|otf|wasm|svg|ico|png|jpe?g|webp|gif|avif|json|bcmap|pfb|ftl|xml|txt)$`)
	driveAsset = regexp.MustCompile(`^/_apps/drive/(pdfviewer\.html|locales/[a-zA-Z-]+/[a-zA-Z0-9_-]+\.json|assets/drawio/index\.html|static/img/viewers/[a-zA-Z0-9_-]+\.(png|svg))$`)
	drawioIcon = regexp.MustCompile(`^/_apps/drive/assets/drawio/img/lib/([a-zA-Z0-9_-]+/)+([a-zA-Z0-9_(),-]|%20)+\.svg$`)
)

// IsGuestAPI identifies calls that may carry an application access proof.
func IsGuestAPI(escapedPath string) bool { return guestAPI.MatchString(escapedPath) }

func GuestAllowed(method, escapedPath string) bool {
	switch method {
	case http.MethodGet, http.MethodHead:
		if method == http.MethodGet && (guestEntry.MatchString(escapedPath) || guestModule.MatchString(escapedPath)) {
			return true
		}
		return share.MatchString(escapedPath) || IsGuestAPI(escapedPath) ||
			guestAsset.MatchString(escapedPath) || driveAsset.MatchString(escapedPath) ||
			drawioIcon.MatchString(escapedPath) || wujieIndex.MatchString(escapedPath)
	case http.MethodPost:
		return IsGuestAPI(escapedPath)
	default:
		return false
	}
}
