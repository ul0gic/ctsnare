// Does:  Turns a page's form actions into the origins outside its registrable domain that its forms post to.
// Holds: A target is scheme, host and a port other than the default only, never a credential host, so no path, query or user info leaves the page.

package anatomy

import (
	"net/url"
	"slices"
	"strings"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

// Why: A form's action is a URL potentially surrounded by spaces (HTML Living Standard, form submission attributes), so they are not part of it.
const htmlSpace = "\t\n\f\r "

var defaultPorts = map[string]string{"http": "80", "https": "443"}

// Does:  Returns the origins the forms post to, in document order, and the count of distinct http or https origins whose host cannot be named.
func targets(actions []string, finalURL, ownBase string) (out []string, unnamed int) {
	base, err := url.Parse(finalURL)
	if err != nil {
		return nil, 0
	}
	refused := map[string]bool{}
	for _, action := range actions {
		ref, err := url.Parse(browserForm(action))
		if err != nil {
			continue
		}
		u := base.ResolveReference(ref)
		if u.Scheme != "http" && u.Scheme != "https" {
			continue
		}
		host, ok := domainutil.NormalizeHostname(u.Hostname())
		if !ok {
			refused[u.Scheme+"://"+strings.ToLower(u.Host)] = true
			continue
		}
		if domainutil.BaseDomain(host) == ownBase || slices.Contains(CredentialHosts[:], host) {
			continue
		}
		out = append(out, origin(u.Scheme, host, u.Port()))
	}
	return out, len(refused)
}

// Why: The WHATWG URL Standard's basic URL parser removes every ASCII tab or newline and, for a special scheme, accepts a backslash where a slash is expected.
func browserForm(action string) string {
	action = strings.Trim(action, htmlSpace)
	action = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(action)
	scheme := ""
	if i := strings.IndexByte(action, ':'); i > 0 && validScheme(action[:i]) {
		scheme = strings.ToLower(action[:i])
	}
	if _, special := defaultPorts[scheme]; special || scheme == "" {
		action = strings.ReplaceAll(action, "\\", "/")
	}
	return action
}

// Why: A scheme is a letter, then letters, digits, plus, hyphen or period (RFC 3986 section 3.1).
func validScheme(s string) bool {
	return s != "" && strings.IndexByte(letters, s[0]) >= 0 && strings.Trim(s, alphanumeric+"+-.") == ""
}

func origin(scheme, host, port string) string {
	if port == "" || port == defaultPorts[scheme] {
		return scheme + "://" + host
	}
	return scheme + "://" + host + ":" + port
}
