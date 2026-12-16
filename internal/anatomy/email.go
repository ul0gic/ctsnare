// Does:  Finds email addresses in a body whose domain ends in a suffix the public suffix list names.
// Holds: A kept address is lower case and its domain is hostname syntax of two or more labels.

package anatomy

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

var emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,253}`)

const (
	localChars    = alphanumeric + "._%+-"
	domainChars   = alphanumeric + ".-"
	maxLocal      = 64
	maxDomain     = 253
	userinfoReach = 256
	urlStop       = "/?#\"'`<> \t\n\v\f\r"
)

func emails(body []byte) []string {
	var out []string
	listed := map[string]bool{}
	stop, scanned := -1, 0
	for pos := 0; ; {
		i := bytes.IndexByte(body[pos:], '@')
		if i < 0 {
			return out
		}
		at := pos + i
		start, end := emailWindow(body, pos, at)
		pos = at + 1
		m := emailPattern.FindIndex(body[start:end])
		if m == nil || !free(body, start+m[0], start+m[1], localChars, domainChars) {
			continue
		}
		pos = start + m[1]
		stop, scanned = lastStop(body, scanned, at, stop), at
		if inUserinfo(body, at, stop) || afterLoginColon(body, start+m[0]) {
			continue
		}
		if v, ok := emailValue(body[start+m[0]:at], body[at+1:pos], listed); ok {
			out = append(out, v)
		}
	}
}

// Does:  Bounds what the pattern can match around one @ (its local and domain runs, one byte past each limit), so it never runs on the whole body.
func emailWindow(body []byte, pos, at int) (start, end int) {
	start, end = at, at+1
	for start > pos && at-start <= maxLocal && strings.IndexByte(localChars, body[start-1]) >= 0 {
		start--
	}
	for end < len(body) && end-at-1 <= maxDomain && strings.IndexByte(domainChars, body[end]) >= 0 {
		end++
	}
	return start, end
}

// Does:  Returns the index of the last URL-ending byte in body[from:to], or stop when there is none.
func lastStop(body []byte, from, to, stop int) int {
	for i := from; i < to; i++ {
		if strings.IndexByte(urlStop, body[i]) >= 0 {
			stop = i
		}
	}
	return stop
}

// Why: User information is a login, and its part after the colon is a password (RFC 3986 section 3.2.1).
func inUserinfo(body []byte, at, lastStop int) bool {
	return lastStop >= 2 && lastStop >= at-userinfoReach+2 && body[lastStop] == '/' && body[lastStop-1] == '/' && body[lastStop-2] == ':'
}

// Why: A local part straight after a colon is the password half of a login however the URL around it is split, and mailto: alone introduces an address.
func afterLoginColon(body []byte, local int) bool {
	if local == 0 || body[local-1] != ':' {
		return false
	}
	return local < len("mailto:") || !asciiEqualFold(string(body[local-len("mailto:"):local-1]), "mailto")
}

// Does:  Builds the lower-case address when its domain qualifies, remembering each domain's answer in listed for the rest of the page.
func emailValue(local, domainPart []byte, listed map[string]bool) (string, bool) {
	host, ok := domainutil.NormalizeHostname(string(domainPart))
	if !ok || !strings.Contains(host, ".") {
		return "", false
	}
	known, seen := listed[host]
	if !seen {
		known = domainutil.HasListedSuffix(host)
		listed[host] = known
	}
	if !known {
		return "", false
	}
	return strings.ToLower(string(local)) + "@" + host, true
}
