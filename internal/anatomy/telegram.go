// Does:  Finds Telegram bot ids and chat ids in a body, cuts token shapes in text down to their ids, and decides whether text is fit to share.
// Holds: A token's secret part is matched and skipped: no value, title or result built here holds a byte of it.

package anatomy

import (
	"bytes"
	"net/netip"
	"regexp"
	"strings"
)

// Why: Bot API requests are https://api.telegram.org/bot<token>/METHOD_NAME (Telegram Bot API documentation), which gives no token grammar, so the lengths follow its one example.
var botPattern = regexp.MustCompile(`bot(\d{6,12}):[A-Za-z0-9_-]{30,50}|(\d{6,12}):[A-Za-z0-9_-]{35}`)

// Why: Wider than either bot form on purpose, so whatever extraction reads as a token is never shared and never kept in a title.
var tokenShape = regexp.MustCompile(`(\d{6,}):[A-Za-z0-9_-]{30,}`)

const (
	minIDDigits   = 6
	maxIDDigits   = 12
	minSecretRun  = 30
	maxPathSecret = 50
)

var (
	telegramHost  = regexp.MustCompile(`[aA][pP][iI]\.[tT][eE][lL][eE][gG][rR][aA][mM]\.[oO][rR][gG]`)
	chatPattern   = regexp.MustCompile(`chat_id["' :=]{1,6}(-?\d{5,16}|@[A-Za-z][A-Za-z0-9_]{4,31})`)
	keyRun        = regexp.MustCompile(`[A-Za-z0-9_-]{30,}`)
	ipv4Pattern   = regexp.MustCompile(`\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}`)
	ipv6Run       = regexp.MustCompile(`[0-9A-Fa-f:.]+`)
	tokenAlphabet = alphanumeric + "_-"
	usernameChars = alphanumeric + "_"
)

func botIDs(body []byte, hostNamed bool) []string {
	if !hostNamed {
		return nil
	}
	var ids []string
	eachColon(body, botPattern, len("bot")+maxIDDigits, maxPathSecret, func(m []int) {
		idStart, idEnd, left := m[4], m[5], tokenAlphabet
		// Why: The path form's left side is the literal bot, so only its run after the colon must end free.
		if m[2] >= 0 {
			idStart, idEnd, left = m[2], m[3], ""
		}
		if free(body, idStart, m[1], left, tokenAlphabet) {
			ids = append(ids, string(body[idStart:idEnd]))
		}
	})
	return ids
}

func chatIDs(body []byte, hostNamed bool) []string {
	if !hostNamed {
		return nil
	}
	var ids []string
	scan(body, chatPattern, func(m []int) int {
		alphabet := digits
		if body[m[2]] == '@' {
			alphabet = usernameChars
		}
		// Why: Telegram reads a user name without regard to case, so two spellings of one channel are one value.
		if free(body, m[2], m[3], "", alphabet) {
			ids = append(ids, strings.ToLower(string(body[m[2]:m[3]])))
		}
		return m[1]
	})
	return ids
}

func withoutSecrets(text []byte) []byte {
	var out []byte
	last := 0
	eachColon(text, tokenShape, -1, -1, func(m []int) {
		out = append(out, text[last:m[3]]...)
		last = m[1]
	})
	if out == nil {
		return text
	}
	return append(out, text[last:]...)
}

// Does:  Calls fn in order with each match of re through a colon, run only on that colon's digits and token run, cut to before and after bytes unless negative.
func eachColon(b []byte, re *regexp.Regexp, before, after int, fn func(m []int)) {
	next := 0
	for pos := 0; ; {
		i := bytes.IndexByte(b[pos:], ':')
		if i < 0 {
			return
		}
		colon := pos + i
		pos = colon + 1
		start := runStart(b, colon, next, "bot"+digits)
		end := runEnd(b, colon+1, tokenAlphabet)
		if colon-runStart(b, colon, next, digits) < minIDDigits || end-colon-1 < minSecretRun {
			continue
		}
		if before >= 0 {
			start = max(start, colon-before)
			end = min(end, colon+1+after)
		}
		m := re.FindSubmatchIndex(b[start:end])
		if m == nil {
			continue
		}
		for k := range m {
			if m[k] >= 0 {
				m[k] += start
			}
		}
		fn(m)
		next = m[1]
		pos = max(pos, next)
	}
}

func Unshareable(s []byte) bool {
	return bytes.Contains(s, []byte("://")) || tokenShape.Match(s) || ipv4Pattern.Match(s) || hasKeyRun(s) || hasIPv6(s)
}

func hasKeyRun(s []byte) bool {
	for _, run := range keyRun.FindAll(s, -1) {
		if bytes.ContainsAny(run, letters) && bytes.ContainsAny(run, digits) {
			return true
		}
	}
	return false
}

func hasIPv6(s []byte) bool {
	for _, run := range ipv6Run.FindAll(s, -1) {
		if bytes.Count(run, []byte(":")) < 2 {
			continue
		}
		if _, err := netip.ParseAddr(strings.TrimRight(string(run), ".:")); err == nil {
			return true
		}
	}
	return false
}
