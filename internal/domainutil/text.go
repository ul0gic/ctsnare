// Does:  Makes text from certificates, pages and lists inert in a terminal, in chat and Markdown, and in a spreadsheet cell.
// Holds: CleanText returns only printable runes, at most maxRunes of them, with no space at either end; hostname syntax passes unchanged.

package domainutil

import (
	"strings"
	"unicode"
)

func CleanText(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	// Why: Hostnames and most issuer text are already clean, so a stored row is read back without allocating.
	if plainASCII(s, maxRunes) {
		return s
	}
	var b strings.Builder
	b.Grow(min(len(s), maxRunes))
	written := 0
	inRun := false
	// Why: Ranging over a string yields U+FFFD for each invalid UTF-8 byte, and unicode.IsPrint accepts U+FFFD.
	for _, r := range s {
		if unicode.IsPrint(r) {
			inRun = false
		} else {
			if inRun {
				continue
			}
			inRun = true
			r = ' '
		}
		if r == ' ' && written == 0 {
			continue
		}
		b.WriteRune(r)
		written++
		if written == maxRunes {
			break
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func plainASCII(s string, maxRunes int) bool {
	if s == "" {
		return true
	}
	if len(s) > maxRunes || s[0] == ' ' || s[len(s)-1] == ' ' {
		return false
	}
	for i := range len(s) {
		if s[i] < ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

func Defang(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	pendingSpace := false
	for _, r := range s {
		if r != '.' && !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-,'", r) {
			pendingSpace = b.Len() > 0
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		if r == '.' {
			b.WriteString("[.]")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func CSVCell(s string) string {
	// Why: A cell starting with = + - or @ can run as a formula in a spreadsheet (CWE-1236).
	if s != "" && strings.IndexByte("=+-@", s[0]) >= 0 {
		return "'" + s
	}
	return s
}
