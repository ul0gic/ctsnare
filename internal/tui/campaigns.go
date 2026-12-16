// Does:  Lists campaigns of names issued together with their state, shows the timeline of the one under the cursor and opens its hits.
// Holds: Campaigns are read only on entry and on r, one read at a time, and a failed read is shown as a failure, never as no campaigns.

package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ul0gic/ctsnare/internal/domain"
)

const campaignFirstSeenMinWidth = 110

// Why: A dark campaign's full timeline wraps to three lines at 80 columns, so the view keeps three under the table.
const campaignTimelineLines = 3

type CampaignsModel struct {
	table     table.Model
	campaigns []domain.Campaign
	loading   bool
	failed    bool
	store     domain.CampaignStore
	width     int
	height    int
	ready     bool
	showFirst bool
}

func NewCampaignsModel(store domain.CampaignStore) CampaignsModel {
	t := table.New(
		table.WithColumns(campaignTableColumns(false)),
		table.WithFocused(true),
		table.WithHeight(10),
	)

	s := table.DefaultStyles()
	s.Header = s.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(colorSubtle).
		BorderBottom(true).
		Bold(true)
	s.Selected = s.Selected.
		Foreground(colorStatusBg).
		Background(colorText).
		Bold(true)
	t.SetStyles(s)

	return CampaignsModel{
		table:     t,
		campaigns: make([]domain.Campaign, 0),
		store:     store,
	}
}

func (m CampaignsModel) Update(msg tea.Msg) (CampaignsModel, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resize(msg), nil

	case CampaignsLoadedMsg:
		return m.handleCampaignsLoaded(msg), nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m CampaignsModel) resize(msg tea.WindowSizeMsg) CampaignsModel {
	m.width = msg.Width
	m.height = msg.Height
	// Why: Tab bar (3), panel borders (2), the explaining line (1), table header (2), help bar (1) and the timeline take the rest.
	tableHeight := m.height - 9 - campaignTimelineLines
	if tableHeight < 3 {
		tableHeight = 3
	}

	showFirst := m.width >= campaignFirstSeenMinWidth
	if showFirst != m.showFirst {
		m.showFirst = showFirst
		m.table.SetColumns(campaignTableColumns(showFirst))
		m.table.SetRows(m.campaignsToRows())
	}

	m.table.SetWidth(m.width - 2)
	m.table.SetHeight(tableHeight)
	m.ready = true
	return m
}

func (m CampaignsModel) handleCampaignsLoaded(msg CampaignsLoadedMsg) CampaignsModel {
	m.campaigns = msg.Campaigns
	m.failed = msg.Failed
	m.loading = false
	m.table.SetRows(m.campaignsToRows())
	return m
}

func (m CampaignsModel) handleKey(msg tea.KeyPressMsg) (CampaignsModel, tea.Cmd) {
	switch msg.String() {
	case "enter":
		return m.openCampaign()
	case "r":
		return m.reload()
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m CampaignsModel) openCampaign() (CampaignsModel, tea.Cmd) {
	row := m.table.Cursor()
	if row < 0 || row >= len(m.campaigns) {
		return m, nil
	}
	c := m.campaigns[row]
	label := fmt.Sprintf("campaign %d (%d names, %s, .%s)", c.ID, c.BaseDomainCount, textOrDash(c.Issuer), textOrDash(c.Suffix))
	return m, func() tea.Msg { return ShowCampaignMsg{ID: c.ID, Label: label} }
}

func (m CampaignsModel) reload() (CampaignsModel, tea.Cmd) {
	// Why: A read takes up to a second at a million hits, so a press while one runs would only queue another.
	if m.loading {
		return m, nil
	}
	m.loading = true
	m.failed = false
	return m, m.loadCampaignsCmd()
}

func (m CampaignsModel) View() string {
	if !m.ready {
		return "Initializing campaigns view..."
	}

	tabExtra := StyleHelpDesc.Render(m.countText()) + " " + StyleHelpDesc.Render(formatClock())
	tabBar := renderTabBar(viewCampaigns, m.width, tabExtra)

	explain := renderExplain("Bursts of similar names from one issuer. staged = none answers yet, live = one answers, dark = none answers now. Shape = what the names look like.", m.width)
	body := lipgloss.JoinVertical(lipgloss.Left, explain, m.table.View(), m.renderTimeline())
	switch {
	case m.failed:
		body = m.renderHint("Campaigns could not be read from the database. Press r to try again.")
	case len(m.campaigns) == 0 && m.loading:
		body = m.renderHint("Reading campaigns...")
	case len(m.campaigns) == 0:
		body = m.renderHint("No campaigns yet. A campaign forms when one issuer certifies a burst of similar names.")
	}

	return lipgloss.JoinVertical(
		lipgloss.Left,
		tabBar,
		renderTitledPanel(m.buildPanelTitle(), body, m.width),
		m.renderHelpBar(),
	)
}

func (m CampaignsModel) renderTimeline() string {
	line := ""
	if row := m.table.Cursor(); row >= 0 && row < len(m.campaigns) {
		line = campaignTimeline(m.campaigns[row])
	}
	return lipgloss.NewStyle().
		Width(max(1, m.width-4)).
		Height(campaignTimelineLines).
		MaxHeight(campaignTimelineLines).
		PaddingLeft(1).
		Render(StyleHelpDesc.Render(line))
}

// Does:  Builds the timeline line campaigns show prints, leaving out the parts that are not set.
func campaignTimeline(c domain.Campaign) string {
	parts := []string{"issued " + formatSeen(c.FirstSeen) + " to " + formatSeen(c.LastSeen)}
	if !c.LiveSince.IsZero() {
		live := "first seen live " + formatSeen(c.LiveSince)
		if d := c.TimeToLaunch(); d > 0 {
			live += " (" + formatLaunch(d) + " after first issuance)"
		}
		parts = append(parts, live)
	}
	// Why: The live mark is written just after the probe that earned it, so an earlier last-live time is that same probe.
	if c.LastLive.After(c.LiveSince) {
		parts = append(parts, "last seen live "+formatSeen(c.LastLive))
	}
	state := "state " + c.State()
	if c.State() == domain.CampaignDark {
		state += " (no member answered at its last check)"
	}
	parts = append(parts, state)
	return "timeline: " + strings.Join(parts, "; ")
}

func formatLaunch(d time.Duration) string {
	if d < time.Minute {
		return d.Round(time.Second).String()
	}
	return strings.TrimSuffix(d.Round(time.Minute).String(), "0s")
}

func (m CampaignsModel) buildPanelTitle() string {
	status := "names issued together"
	switch {
	case m.loading:
		status = "loading..."
	case m.failed:
		status = StyleHighSeverity.Render("error: store")
	}
	return fmt.Sprintf("Campaigns ── %s ── %s", status, m.countText())
}

func (m CampaignsModel) countText() string {
	if m.failed {
		return "campaigns not read"
	}
	return fmt.Sprintf("%d campaigns", len(m.campaigns))
}

func (m CampaignsModel) renderHint(msg string) string {
	return lipgloss.Place(
		m.table.Width(), m.table.Height(),
		lipgloss.Center, lipgloss.Center,
		StyleHelpDesc.Render(msg),
	)
}

func (m CampaignsModel) renderHelpBar() string {
	sep := StyleHelpDesc.Render("  ")
	kv := func(k, v string) string {
		return StyleHelpKey.Render(k) + StyleHelpDesc.Render(v)
	}
	help := kv("Enter", "=list the campaign's names") + sep +
		kv("↑/↓", "=move") + sep +
		kv("Tab", "=views") + sep +
		kv("r", "=reload") + sep +
		kv("?", "=help") + sep +
		kv("q", "=quit")
	return " " + help
}

// Holds: Columns are in campaignToRow's cell order, with First seen just before Last seen.
func campaignTableColumns(showFirst bool) []table.Column {
	// Why: The cells and their padding fill 78 columns narrow and 108 wide, the tables inside 80 and 110 column terminals.
	issuerWidth, lastWidth := 7, len(seenShortLayout)
	if showFirst {
		issuerWidth, lastWidth = 14, len(seenLayout)
	}
	cols := []table.Column{
		{Title: "ID", Width: 6},
		{Title: "Names", Width: 5},
		{Title: "Live", Width: 4},
		{Title: "State", Width: 6},
		{Title: "Score", Width: 5},
		{Title: "Issuer", Width: issuerWidth},
		{Title: "Suffix", Width: 7},
		{Title: "Shape", Width: 9},
	}
	if showFirst {
		cols = append(cols, table.Column{Title: "First seen", Width: len(seenLayout)})
	}
	return append(cols, table.Column{Title: "Last seen", Width: lastWidth})
}

func (m CampaignsModel) campaignsToRows() []table.Row {
	rows := make([]table.Row, 0, len(m.campaigns))
	for _, c := range m.campaigns {
		rows = append(rows, m.campaignToRow(c))
	}
	return rows
}

func (m CampaignsModel) campaignToRow(c domain.Campaign) table.Row {
	row := table.Row{
		strconv.FormatInt(c.ID, 10),
		strconv.Itoa(c.BaseDomainCount),
		strconv.Itoa(c.LiveCount),
		c.State(),
		strconv.Itoa(c.MaxScore),
		textOrDash(c.Issuer),
		textOrDash(c.Suffix),
		textOrDash(c.Shape),
	}
	if m.showFirst {
		return append(row, formatSeen(c.FirstSeen), formatSeen(c.LastSeen))
	}
	return append(row, formatSeenIn(c.LastSeen, seenShortLayout))
}

func textOrDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

const (
	seenLayout      = "2006-01-02 15:04"
	seenShortLayout = "01-02 15:04"
)

func formatSeen(t time.Time) string {
	return formatSeenIn(t, seenLayout)
}

func formatSeenIn(t time.Time, layout string) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format(layout)
}

func (m CampaignsModel) loadCampaignsCmd() tea.Cmd {
	if m.store == nil {
		return func() tea.Msg { return CampaignsLoadedMsg{} }
	}
	store := m.store
	return func() tea.Msg {
		campaigns, err := store.ListCampaigns(context.Background(), domain.CampaignFilter{})
		if err != nil {
			// Why: A storage error's text can quote stored values, so the view states the failure in its own words.
			return CampaignsLoadedMsg{Failed: true}
		}
		return CampaignsLoadedMsg{Campaigns: campaigns}
	}
}
