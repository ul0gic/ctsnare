// Does:  Tokenizes a body once for its first title, its password inputs and its form actions.
// Holds: The bytes are only tokenized, never parsed into a tree or run, and malformed markup ends the read with what came before it.

package anatomy

import (
	"bytes"

	"golang.org/x/net/html"
)

type markup struct {
	title          []byte
	titleSeen      bool
	passwordFields int
	actions        []string
}

func readMarkup(body []byte) markup {
	var m markup
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return m
		case html.StartTagToken, html.SelfClosingTagToken:
			m.tag(z, tt)
		}
	}
}

func (m *markup) tag(z *html.Tokenizer, tt html.TokenType) {
	name, hasAttr := z.TagName()
	switch string(name) {
	case "title":
		// Why: The stored title is the first title element's text, and a self-closing title tag opens no text here.
		if m.titleSeen || tt != html.StartTagToken {
			return
		}
		m.titleSeen = true
		if z.Next() == html.TextToken {
			m.title = bytes.Clone(z.Text())
		}
	case "input":
		if hasAttr && isPasswordInput(z) {
			m.passwordFields++
		}
	case "form":
		if action, ok := attr(z, hasAttr, "action"); ok {
			m.actions = append(m.actions, action)
		}
	}
}

// Why: The type attribute is an enumerated attribute, matched ignoring ASCII case only (HTML Living Standard, enumerated attributes).
func isPasswordInput(z *html.Tokenizer) bool {
	v, ok := attr(z, true, "type")
	return ok && asciiEqualFold(v, "password")
}

func attr(z *html.Tokenizer, hasAttr bool, name string) (string, bool) {
	for more := hasAttr; more; {
		var key, val []byte
		key, val, more = z.TagAttr()
		if string(key) == name {
			return string(val), true
		}
	}
	return "", false
}

func asciiEqualFold(s, t string) bool {
	if len(s) != len(t) {
		return false
	}
	for i := range len(s) {
		if lowerASCII(s[i]) != lowerASCII(t[i]) {
			return false
		}
	}
	return true
}

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}
