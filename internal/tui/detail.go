// Does:  Shows one hit's full record and links in a scrolling panel, with drill-downs to its subdomains and a link's hits.
// Holds: A common link never opens the explorer, and the subdomain drill-down needs a count of more than one hit.

package tui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/link"
)

type DetailModel struct {
	hit            domain.Hit
	store          Store
	viewport       viewport.Model
	width          int
	height         int
	ready          bool
	subdomainCount int
	countLoaded    bool
	facts          []link.Count
	// Does:  Indexes the link chosen with n and N into facts; -1 while none is chosen.
	factCursor int
	statusText string
}

func NewDetailModel(hit domain.Hit, store Store) DetailModel {
	return DetailModel{
		hit:        hit,
		store:      store,
		factCursor: -1,
	}
}

func (m DetailModel) Init() tea.Cmd {
	return tea.Batch(m.loadSubdomainCountCmd(), m.loadFactsCmd())
}

func (m DetailModel) Update(msg tea.Msg) (DetailModel, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resize(msg), nil

	case SubdomainCountMsg:
		if msg.BaseDomain == m.hit.BaseDomain {
			m.subdomainCount = msg.Count
			m.countLoaded = true
			m.refresh()
		}
		return m, nil

	case FactsLoadedMsg:
		if msg.Domain == m.hit.Domain {
			m.facts = msg.Facts
			m.statusText = msg.Failed
			m.factCursor = -1
			m.refresh()
		}
		return m, nil

	case tea.KeyPressMsg:
		if handled, model, keyCmd := m.handleKey(msg); handled {
			return model, keyCmd
		}
	}

	if m.ready {
		m.viewport, cmd = m.viewport.Update(msg)
	}
	return m, cmd
}

func (m DetailModel) resize(msg tea.WindowSizeMsg) DetailModel {
	m.width = msg.Width
	m.height = msg.Height
	// Why: Tab bar (3), panel borders (2) and help bar (1) take 6 rows.
	contentHeight := m.height - 6
	if contentHeight < 1 {
		contentHeight = 1
	}
	contentWidth := m.width - 4
	if contentWidth < 20 {
		contentWidth = 20
	}
	if !m.ready {
		m.viewport = viewport.New(viewport.WithWidth(contentWidth), viewport.WithHeight(contentHeight))
		// Why: Bubbles viewports pan wide lines on h, l, Left and Right by default; this view never pans.
		m.viewport.SetHorizontalStep(0)
		m.ready = true
	} else {
		m.viewport.SetWidth(contentWidth)
		m.viewport.SetHeight(contentHeight)
	}
	m.refresh()
	return m
}

// Does:  Redraws the content and scrolls the chosen link into view.
func (m *DetailModel) refresh() {
	if !m.ready {
		return
	}
	content, chosenLine := m.renderContent()
	m.viewport.SetContent(content)
	if chosenLine >= 0 {
		m.viewport.EnsureVisible(chosenLine, 0, 0)
	}
}

func (m DetailModel) handleKey(msg tea.KeyPressMsg) (handled bool, model DetailModel, cmd tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		return true, m, func() tea.Msg { return SwitchViewMsg{View: viewExplorer} }
	case "n":
		return true, m.moveFact(1), nil
	case "N":
		return true, m.moveFact(-1), nil
	case "enter":
		if m.factCursor >= 0 {
			model, cmd := m.pivotFact()
			return true, model, cmd
		}
		if m.countLoaded && m.subdomainCount > 1 && m.hit.BaseDomain != "" {
			baseDomain := m.hit.BaseDomain
			fromDomain := m.hit.Domain
			return true, m, func() tea.Msg {
				return ShowSubdomainsMsg{BaseDomain: baseDomain, FromDomain: fromDomain}
			}
		}
	}
	return false, m, nil
}

func (m DetailModel) moveFact(step int) DetailModel {
	n := len(m.facts)
	if n == 0 {
		return m
	}
	switch {
	case m.factCursor >= 0:
		m.factCursor = (m.factCursor + step + n) % n
	case step > 0:
		m.factCursor = 0
	default:
		m.factCursor = n - 1
	}
	m.statusText = ""
	m.refresh()
	return m
}

func (m DetailModel) pivotFact() (DetailModel, tea.Cmd) {
	c := m.facts[m.factCursor]
	if factIsCommon(c) {
		m.statusText = fmt.Sprintf("common link: more than %d hits carry it, so it opens no list", link.MaxHits)
		return m, nil
	}
	kind, value := string(c.Fact.Kind()), c.Fact.Value()
	return m, func() tea.Msg { return ShowFactMsg{Kind: kind, Value: value} }
}

// Why: HitFacts stops counting at MaxHits + 1, which is how storage marks a fact as common.
func factIsCommon(c link.Count) bool {
	return c.Hits > link.MaxHits
}

func (m DetailModel) View() string {
	if !m.ready {
		return "Initializing detail view..."
	}

	tabBar := renderTabBar(viewDetail, m.width, "")
	panelTitle := m.buildPanelTitle()
	contentPanel := renderTitledPanel(panelTitle, m.viewport.View(), m.width)

	sep := StyleHelpDesc.Render("  ")
	helpBar := " " + StyleHelpKey.Render("Esc") + StyleHelpDesc.Render("=back") + sep +
		StyleHelpKey.Render("j/k") + StyleHelpDesc.Render("=scroll")

	if len(m.facts) > 0 {
		helpBar += sep + StyleHelpKey.Render("n/N") + StyleHelpDesc.Render("=links")
	}
	switch {
	case m.factCursor >= 0:
		helpBar += sep + StyleHelpKey.Render("Enter") + StyleHelpDesc.Render("=link's hits")
	case m.countLoaded && m.subdomainCount > 1:
		helpBar += sep + StyleHelpKey.Render("Enter") + StyleHelpDesc.Render("=subdomains")
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, contentPanel, helpBar)
}

func (m DetailModel) buildPanelTitle() string {
	var parts []string

	if m.hit.Bookmarked {
		parts = append(parts, StyleBookmarked.Render("*"))
	}

	sevStyle := SeverityStyle(string(m.hit.Severity))
	parts = append(parts, sevStyle.Render(m.hit.Domain))

	title := strings.Join(parts, " ")

	sevTag := sevStyle.Render(string(m.hit.Severity))
	scoreTag := sevStyle.Render(fmt.Sprintf("Score: %d", m.hit.Score))

	title += " ── " + sevTag + " ── " + scoreTag
	if m.statusText != "" {
		title += " ── " + m.statusText
	}
	return title
}

func renderDottedSep(width int) string {
	if width < 1 {
		width = 1
	}
	return StyleDottedSep.Render(strings.Repeat("┄", width))
}

func (m DetailModel) renderContent() (content string, chosenLine int) {
	var b strings.Builder
	contentWidth := m.width - 4
	if contentWidth < 20 {
		contentWidth = 20
	}
	sepWidth := contentWidth - 2

	b.WriteString("\n")
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("Certificate") + "\n")
	b.WriteString("  " + renderDottedSep(sepWidth) + "\n")
	b.WriteString(renderField("Issuer Org", m.hit.Issuer))
	b.WriteString(renderField("Issuer CN", m.hit.IssuerCN))
	if !m.hit.CertNotBefore.IsZero() {
		b.WriteString(renderField("Cert Not Before", m.hit.CertNotBefore.Format("2006-01-02 15:04:05 UTC")))
	}

	m.renderScoring(&b, sepWidth)
	m.renderSANs(&b, sepWidth)
	m.renderEnrichment(&b, sepWidth)
	m.renderCampaignAndPage(&b, sepWidth)
	chosenLine = m.renderLinks(&b, sepWidth)

	if m.countLoaded && m.subdomainCount > 1 && m.hit.BaseDomain != "" {
		b.WriteString("\n")
		b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("Related Subdomains") + "\n")
		b.WriteString("  " + renderDottedSep(sepWidth) + "\n")
		b.WriteString(renderField("Base Domain", m.hit.BaseDomain))
		countStr := fmt.Sprintf("%d (Enter to view)", m.subdomainCount)
		b.WriteString(renderField("Subdomains", countStr))
	}

	b.WriteString("\n")
	if !m.hit.CreatedAt.IsZero() {
		b.WriteString(renderField("First Seen", m.hit.CreatedAt.Format("2006-01-02 15:04:05")))
	}
	if !m.hit.UpdatedAt.IsZero() {
		b.WriteString(renderField("Last Updated", m.hit.UpdatedAt.Format("2006-01-02 15:04:05")))
	}

	return b.String(), chosenLine
}

func (m DetailModel) renderScoring(b *strings.Builder, sepWidth int) {
	b.WriteString("\n")
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("Scoring") + "\n")
	b.WriteString("  " + renderDottedSep(sepWidth) + "\n")
	if len(m.hit.Keywords) > 0 {
		b.WriteString(renderField("Keywords", strings.Join(m.hit.Keywords, ", ")))
	} else {
		b.WriteString(renderField("Keywords", "(none)"))
	}
	if len(m.hit.Signals) > 0 {
		b.WriteString(renderField("Signals", strings.Join(m.hit.Signals, ", ")))
	}
	if len(m.hit.Held) > 0 {
		held := make([]string, 0, len(m.hit.Held))
		for _, p := range m.hit.Held {
			entry := fmt.Sprintf("%s +%d", p.Signal, p.Points)
			if p.Detail != "" {
				entry += " (" + p.Detail + ")"
			}
			held = append(held, entry)
		}
		b.WriteString(renderField("Held", strings.Join(held, ", ")))
	}
	if m.hit.Category != "" {
		b.WriteString(renderField("Category", m.hit.Category))
	}
	b.WriteString(renderField("CT Log", m.hit.CTLog))
	b.WriteString(renderField("Profile", m.hit.Profile))
	b.WriteString(renderField("Session", m.hit.Session))
}

func (m DetailModel) renderSANs(b *strings.Builder, sepWidth int) {
	b.WriteString("\n")
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("SANs") + "\n")
	b.WriteString("  " + renderDottedSep(sepWidth) + "\n")
	if len(m.hit.SANDomains) == 0 {
		b.WriteString("    (none)\n")
		return
	}
	for _, san := range m.hit.SANDomains {
		fmt.Fprintf(b, "    %s\n", san)
	}
}

func (m DetailModel) renderEnrichment(b *strings.Builder, sepWidth int) {
	if m.hit.LiveCheckedAt.IsZero() {
		return
	}

	b.WriteString("\n")
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("Enrichment") + "\n")
	b.WriteString("  " + renderDottedSep(sepWidth) + "\n")

	liveStr := lipgloss.NewStyle().Foreground(colorHighSeverity).Render("No")
	if m.hit.IsLive {
		liveStr = StyleLiveDomain.Render("Yes")
	}
	b.WriteString(renderField("Live", liveStr))

	if len(m.hit.ResolvedIPs) > 0 {
		b.WriteString(renderField("Resolved IPs", strings.Join(m.hit.ResolvedIPs, ", ")))
	} else {
		b.WriteString(renderField("Resolved IPs", "(none)"))
	}

	if m.hit.HostingProvider != "" {
		b.WriteString(renderField("Hosting", m.hit.HostingProvider))
	}

	if m.hit.HTTPStatus > 0 {
		b.WriteString(renderField("HTTP Status", strconv.Itoa(m.hit.HTTPStatus)))
	}

	b.WriteString(renderField("Last Checked", m.hit.LiveCheckedAt.Format("2006-01-02 15:04:05")))
}

func (m DetailModel) renderCampaignAndPage(b *strings.Builder, sepWidth int) {
	if m.hit.CampaignID == 0 && m.hit.PageTitle == "" && m.hit.FaviconSHA256 == "" {
		return
	}

	b.WriteString("\n")
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("Campaign and Page") + "\n")
	b.WriteString("  " + renderDottedSep(sepWidth) + "\n")

	if m.hit.CampaignID != 0 {
		b.WriteString(renderField("Campaign", strconv.FormatInt(m.hit.CampaignID, 10)))
	}
	if m.hit.PageTitle != "" {
		b.WriteString(renderField("Page Title", m.hit.PageTitle))
	}
	if m.hit.FaviconSHA256 != "" {
		// Why: The hash is copied whole into query --favicon, and beside its label it is cut below 84 columns.
		fmt.Fprintf(b, "  %s\n    %s\n", StyleHelpKey.Render("Favicon SHA-256:"), m.hit.FaviconSHA256)
	}
}

// Does:  Writes the Links section and returns the content line of the chosen link, or -1 when none is chosen.
func (m DetailModel) renderLinks(b *strings.Builder, sepWidth int) int {
	if len(m.facts) == 0 {
		return -1
	}

	b.WriteString("\n")
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("Links") + "\n")
	b.WriteString("  " + renderDottedSep(sepWidth) + "\n")

	chosenLine := -1
	for i, c := range m.facts {
		label := string(c.Fact.Kind())
		if info, ok := link.Info(c.Fact.Kind()); ok {
			label = info.Label
		}
		count := fmt.Sprintf("%d hits", c.Hits)
		if factIsCommon(c) {
			count = "common"
		}
		marker := "  "
		if i == m.factCursor {
			marker = "> "
			chosenLine = strings.Count(b.String(), "\n")
		}
		fmt.Fprintf(b, "  %s%s  %-24s  %s\n", marker, StyleHelpKey.Width(28).Render(label), truncate(c.Fact.Value(), 24), count)
	}
	return chosenLine
}

func renderField(label, value string) string {
	if value == "" {
		value = "(empty)"
	}
	return fmt.Sprintf("  %s  %s\n",
		StyleHelpKey.Width(16).Render(label+":"),
		value,
	)
}

func (m DetailModel) loadFactsCmd() tea.Cmd {
	domainName := m.hit.Domain
	if m.store == nil {
		return func() tea.Msg { return FactsLoadedMsg{Domain: domainName} }
	}
	store := m.store
	return func() tea.Msg {
		facts, err := store.HitFacts(context.Background(), domainName)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			return FactsLoadedMsg{Domain: domainName, Failed: "links not read: the hit is no longer stored"}
		case err != nil:
			// Why: A storage error's text can quote stored values, so the view states the failure in its own words.
			return FactsLoadedMsg{Domain: domainName, Failed: "links not read: store error"}
		}
		return FactsLoadedMsg{Domain: domainName, Facts: facts}
	}
}

func (m DetailModel) loadSubdomainCountCmd() tea.Cmd {
	if m.store == nil || m.hit.BaseDomain == "" {
		return func() tea.Msg {
			return SubdomainCountMsg{BaseDomain: m.hit.BaseDomain, Count: 0}
		}
	}
	store := m.store
	baseDomain := m.hit.BaseDomain
	return func() tea.Msg {
		count, err := store.CountByBaseDomain(context.Background(), baseDomain)
		if err != nil {
			return SubdomainCountMsg{BaseDomain: baseDomain, Count: 0}
		}
		return SubdomainCountMsg{BaseDomain: baseDomain, Count: count}
	}
}
