// Does:  Writes the plain-text lines that describe one observation, shared by the STIX note and the MISP comment.
// Holds: Remote text passes domainutil.Defang, a fact value keeping its _ and * so it still matches a search; probe times are cut to the day.

package intel

import (
	"strconv"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

func noteLines(o Observation) []string {
	lines := make([]string, 0, 8+len(o.Facts))
	lines = append(lines, "ctsnare heuristic score "+strconv.Itoa(o.Score)+" ("+o.Severity+"), not a verdict")
	if len(o.Signals) > 0 {
		signals := make([]string, 0, len(o.Signals))
		for _, s := range o.Signals {
			signals = append(signals, signalText(s))
		}
		lines = append(lines, "signals: "+strings.Join(signals, ", "))
	}
	if l := sourceLine(o); l != "" {
		lines = append(lines, l)
	}
	lines = append(lines, probeLine(o))
	if !o.LastLiveAt.IsZero() {
		lines = append(lines, "last seen live "+day(o.LastLiveAt))
	}
	if o.PageTitle != "" {
		lines = append(lines, "page title: "+domainutil.Defang(o.PageTitle))
	}
	if len(o.CloakReasons) > 0 {
		lines = append(lines, "page differed by client when checked on "+day(o.CloakCheckedAt)+": "+strings.Join(o.CloakReasons, ", "))
	}
	for _, f := range o.Facts {
		if l, ok := factLine(f); ok {
			lines = append(lines, l)
		}
	}
	return lines
}

func sourceLine(o Observation) string {
	parts := make([]string, 0, 3)
	if o.CTLog != "" {
		parts = append(parts, "seen in CT log "+o.CTLog)
	}
	if issuer := issuerText(o); issuer != "" {
		parts = append(parts, "certificate issued by "+issuer)
	}
	if !o.CertNotBefore.IsZero() {
		parts = append(parts, "not before "+o.CertNotBefore.UTC().Format(time.RFC3339))
	}
	return strings.Join(parts, ", ")
}

func issuerText(o Observation) string {
	switch {
	case o.IssuerCN == "":
		return domainutil.Defang(o.Issuer)
	case o.Issuer == "":
		return domainutil.Defang(o.IssuerCN)
	}
	return domainutil.Defang(o.IssuerCN + " " + o.Issuer)
}

func probeLine(o Observation) string {
	if !o.Probed {
		return "not probed"
	}
	state := "not answering"
	if o.IsLive {
		state = "live"
	}
	if o.LiveCheckedAt.IsZero() {
		return "probed: " + state
	}
	return "probed " + day(o.LiveCheckedAt) + ": " + state
}

// Does:  Defangs a held signal's detail, written as name (detail), while keeping the parentheses that set it apart.
func signalText(s string) string {
	name, detail, ok := strings.Cut(s, " (")
	if !ok || !strings.HasSuffix(detail, ")") {
		return domainutil.Defang(s)
	}
	return domainutil.Defang(name) + " (" + domainutil.Defang(strings.TrimSuffix(detail, ")")) + ")"
}

func factLine(f Fact) (string, bool) {
	v := defangValue(f.Value)
	switch f.Kind {
	case "email":
		// Why: Defang drops the @, so the word at keeps the local part and the domain recoverable.
		if i := strings.LastIndexByte(f.Value, '@'); i >= 0 {
			v = defangValue(f.Value[:i]) + " at " + defangValue(f.Value[i+1:])
		}
		return "seen in page source: email " + v, true
	case "target", "tgbot", "tgchat", "wallet":
		return "seen in page source: " + f.Kind + " " + v, true
	case "kit":
		return `rule "` + v + `" matched`, true
	case "asn":
		return "network when probed: " + v, true
	case "ns":
		return "nameserver when probed: " + v, true
	}
	return "", false
}

// Does:  Defangs a fact value but keeps each _ and *, which a searched-for handle or address holds as part of its text.
func defangValue(v string) string {
	var b strings.Builder
	start := 0
	for i := range len(v) {
		if v[i] == '_' || v[i] == '*' {
			b.WriteString(domainutil.Defang(v[start:i]))
			b.WriteByte(v[i])
			start = i + 1
		}
	}
	b.WriteString(domainutil.Defang(v[start:]))
	return b.String()
}

// Why: A probe time to the second, beside a named organisation, lets the probed server's operator find the request in a log.
func day(t time.Time) string {
	return t.UTC().Format(time.DateOnly)
}
