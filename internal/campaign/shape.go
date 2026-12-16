// Does:  Reduces a registrable domain to its last label and the shape of its first label, the name part of a campaign key.
// Holds: Letter classes are fixed ASCII sets and length counts bytes, so a shape never depends on a Unicode table or locale.

package campaign

import (
	"strconv"
	"strings"
)

func Shape(baseDomain string) (suffix, shape string) {
	first, _, found := strings.Cut(baseDomain, ".")
	if found {
		suffix = baseDomain[strings.LastIndexByte(baseDomain, '.')+1:]
	}
	if strings.HasPrefix(first, "xn--") {
		return suffix, "idn"
	}
	length := "13+"
	if len(first) <= 12 {
		length = strconv.Itoa(len(first))
	}
	return suffix, labelClass(first) + ":" + length
}

func labelClass(label string) string {
	switch {
	case strings.Contains(label, "-"):
		return "hyph"
	case label != "" && strings.Trim(label, "0123456789") == "":
		return "digit"
	case label != "" && strings.Trim(label, "abcdefghijklmnopqrstuvwxyz") == "":
		return "alpha"
	}
	return "alnum"
}
