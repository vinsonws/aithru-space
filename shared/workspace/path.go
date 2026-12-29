// Package workspace defines the public workspace address and the subset of
// browser destinations that can be carried through Cloud sign-in.
package workspace

import (
	"regexp"
	"strings"
)

var orgCode = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func Base(org string) string { return "/o/" + org + "/space" }

// Split takes the escaped URL path. Never interpret encoded separators or
// decode an organization name twice. Leave the application suffix untouched.
func Split(path string) (org, suffix string, ok bool) {
	rest, ok := strings.CutPrefix(path, "/o/")
	if !ok {
		return "", "", false
	}
	org, rest, ok = strings.Cut(rest, "/")
	if !ok || !orgCode.MatchString(org) || (rest != "space" && !strings.HasPrefix(rest, "space/")) {
		return "", "", false
	}
	return org, strings.TrimPrefix(rest, "space"), true
}

const appKey = `[a-z0-9][a-z0-9._~-]{0,99}`

// The sharing SDK permits colon in IDs. Providers may encode it as %3A.
const resourcePart = `/[A-Za-z0-9_~-]([A-Za-z0-9._:~-]|%3[Aa]){0,255}`

var page = regexp.MustCompile(`^(/apps(/` + appKey + `)?|/sharing([?]tab=(links|received))?)$`)
var share = regexp.MustCompile(`^/apps/` + appKey + `/shared(` + resourcePart + `){2,3}$`)

// LoginTarget separates the intended organization from a local page path.
// Accept old generic bookmarks, but never infer the owner of an old share.
func LoginTarget(next string) (org, path string) {
	org, path, ok := Split(next)
	if !ok {
		path, ok = strings.CutPrefix(next, "/space")
	}
	if ok && (page.MatchString(path) || org != "" && share.MatchString(path)) {
		return org, path
	}
	return "", ""
}
