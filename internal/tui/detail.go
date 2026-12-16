// Does:  Shows one hit's full record in a scrolling panel, with a highlighted list of the links and subdomains that open other hits.
// Holds: Only a row that leads to at least one other stored hit can be highlighted or opened.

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
	// Does:  Indexes the highlighted row into openable().
	cursor     int
	statusText string
	trail      []string
}

// Does:  Names one row Enter can open: a link by its index in facts, or the subdomain list.
type detailRow struct {
	fact       int
	subdomains bool
}

func NewDetailModel(hit domain.Hit, store Store) DetailModel {
	return DetailModel{
		hit:   hit,
		store: store,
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
			m.cursor = 0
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

// Does:  Redraws the content, keeping the scroll position.
func (m *DetailModel) refresh() {
	if !m.ready {
		return
	}
	content, _ := m.renderContent()
	m.viewport.SetContent(content)
}

// Does:  Lists the rows Enter can open, in the order they are drawn.
func (m DetailModel) openable() []detailRow {
	var rows []detailRow
	for i, c := range m.facts {
		if c.Hits > 1 && !factIsCommon(c) {
			rows = append(rows, detailRow{fact: i})
		}
	}
	if m.hasSubdomains() {
		rows = append(rows, detailRow{subdomains: true})
	}
	return rows
}

func (m DetailModel) hasSubdomains() bool {
	return m.countLoaded && m.subdomainCount > 1 && m.hit.BaseDomain != ""
}

func (m DetailModel) handleKey(msg tea.KeyPressMsg) (handled bool, model DetailModel, cmd tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		return m.moveRow(-1)
	case "down", "j":
		return m.moveRow(1)
	case "enter":
		rows := m.openable()
		if m.cursor < len(rows) {
			return true, m, m.openRow(rows[m.cursor])
		}
		return true, m, nil
	}
	return false, m, nil
}

// Does:  Moves the highlight one row and scrolls it into view; past either end the key scrolls the page instead.
func (m DetailModel) moveRow(step int) (handled bool, model DetailModel, cmd tea.Cmd) {
	next := m.cursor + step
	if next < 0 || next >= len(m.openable()) {
		return false, m, nil
	}
	m.cursor = next
	content, chosenLine := m.renderContent()
	m.viewport.SetContent(content)
	if chosenLine >= 0 {
		m.viewport.EnsureVisible(chosenLine, 0, 0)
	}
	return true, m, nil
}

func (m DetailModel) openRow(row detailRow) tea.Cmd {
	if row.subdomains {
		baseDomain, fromDomain := m.hit.BaseDomain, m.hit.Domain
		return func() tea.Msg {
			return ShowSubdomainsMsg{BaseDomain: baseDomain, FromDomain: fromDomain, Label: "names under " + baseDomain}
		}
	}
	c := m.facts[row.fact]
	kind, value := string(c.Fact.Kind()), c.Fact.Value()
	label := factLabel(c) + " " + truncate(value, 16)
	return func() tea.Msg { return ShowFactMsg{Kind: kind, Value: value, Label: label} }
}

func factLabel(c link.Count) string {
	if info, ok := link.Info(c.Fact.Kind()); ok {
		return info.Label
	}
	return string(c.Fact.Kind())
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
	back := "=back"
	if hint := backHint(m.trail); hint != "" {
		back = hint
	}
	helpBar := " " + StyleHelpKey.Render("Esc") + StyleHelpDesc.Render(back) + sep
	if len(m.openable()) > 0 {
		helpBar += StyleHelpKey.Render("↑/↓") + StyleHelpDesc.Render("=pick a row") + sep +
			StyleHelpKey.Render("Enter") + StyleHelpDesc.Render("=open the sites on that row") + sep
	} else {
		helpBar += StyleHelpKey.Render("↑/↓") + StyleHelpDesc.Render("=scroll") + sep
	}
	helpBar += StyleHelpKey.Render("PgUp/PgDn") + StyleHelpDesc.Render("=scroll") + sep +
		StyleHelpKey.Render("?") + StyleHelpDesc.Render("=help")

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, contentPanel, helpBar)
}

func (m DetailModel) buildPanelTitle() string {
	var parts []string

	if m.hit.Bookmarked {
		parts = append(parts, StyleBookmarked.Render("*"))
	}

	sevStyle := SeverityStyle(string(m.hit.Severity))
	parts = append(parts, renderTrail(m.trail, sevStyle.Render(m.hit.Domain), max(20, m.width-30)))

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
	rows := m.openable()
	chosenLine = m.renderLinks(&b, sepWidth, rows)

	if m.hasSubdomains() {
		b.WriteString("\n")
		b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("Names under the same domain") + "\n")
		b.WriteString("  " + renderDottedSep(sepWidth) + "\n")
		text := fmt.Sprintf("%d stored names under %s", m.subdomainCount, m.hit.BaseDomain)
		if m.cursor == len(rows)-1 {
			chosenLine = strings.Count(b.String(), "\n")
			b.WriteString("  " + StyleRowChosen.Render("> "+text) + "\n")
		} else {
			b.WriteString("    " + text + "\n")
		}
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

// Does:  Writes the links that lead to other stored sites and returns the content line of the highlighted one, or -1.
func (m DetailModel) renderLinks(b *strings.Builder, sepWidth int, rows []detailRow) int {
	if len(m.facts) == 0 {
		return -1
	}

	b.WriteString("\n")
	b.WriteString("  " + lipgloss.NewStyle().Bold(true).Render("Other sites linked to this one") + "\n")
	b.WriteString("  " + renderDottedSep(sepWidth) + "\n")
	b.WriteString("  " + StyleHelpDesc.Render("Stored sites that share something with this one. A shared value is a lead, not proof.") + "\n")

	chosenLine, shown := -1, 0
	for i, c := range m.facts {
		if c.Hits <= 1 {
			continue
		}
		shown++
		value := truncate(c.Fact.Value(), 24)
		if factIsCommon(c) {
			text := fmt.Sprintf("%-28s  more than %d sites, too common to list  %s", factLabel(c), link.MaxHits, value)
			b.WriteString("    " + StyleHelpDesc.Render(text) + "\n")
			continue
		}
		text := fmt.Sprintf("%-28s  %d other sites  %s", factLabel(c), c.Hits-1, value)
		if m.cursor < len(rows) && !rows[m.cursor].subdomains && rows[m.cursor].fact == i {
			chosenLine = strings.Count(b.String(), "\n")
			b.WriteString("  " + StyleRowChosen.Render("> "+text) + "\n")
		} else {
			b.WriteString("    " + text + "\n")
		}
	}
	if shown == 0 {
		b.WriteString("    " + StyleHelpDesc.Render("None yet: nothing else stored shares this site's key, page or host.") + "\n")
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
