// Does:  Routes each message to the view that owns it, keeps the trail of places drilled through, and draws the active view.
// Holds: Every drill-down pushes the place it left, and Esc pops exactly one, restoring that place as it was.

package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/enrichment"
	"github.com/ul0gic/ctsnare/internal/link"
)

const (
	viewFeed      = 0
	viewExplorer  = 1
	viewNetwork   = 2
	viewDetail    = 3
	viewFilter    = 4
	viewHelp      = 5
	viewCampaigns = 6
)

type Store interface {
	domain.Store
	domain.CampaignStore
	domain.CategoryCounter
	domain.CampaignTraitReader
	link.Store
}

// Does:  Records one place the user drilled out of, with what is needed to show it again.
type navFrame struct {
	view  int
	label string
	// Does:  Hold the explorer under a detail view, which a link's drill-down replaces: its filter, name and row.
	filter domain.QueryFilter
	place  string
	cursor int
	hit    domain.Hit
}

type AppModel struct {
	activeView  int
	prevView    int
	back        []navFrame
	feed        FeedModel
	explorer    ExplorerModel
	network     NetworkModel
	campaigns   CampaignsModel
	detail      *DetailModel
	filter      *FilterModel
	keys        KeyMap
	store       Store
	width       int
	height      int
	hitChan     <-chan domain.Hit
	statsChan   <-chan PollStats
	enrichChan  <-chan enrichment.EnrichResult
	discardChan <-chan string
}

func NewApp(
	store Store,
	hitChan <-chan domain.Hit,
	statsChan <-chan PollStats,
	enrichChan <-chan enrichment.EnrichResult,
	discardChan <-chan string,
	profile string,
) AppModel {
	return AppModel{
		activeView:  viewFeed,
		feed:        NewFeedModel(profile),
		explorer:    NewExplorerModel(store),
		network:     NewNetworkModel(store),
		campaigns:   NewCampaignsModel(store),
		keys:        DefaultKeyMap(),
		store:       store,
		hitChan:     hitChan,
		statsChan:   statsChan,
		enrichChan:  enrichChan,
		discardChan: discardChan,
	}
}

func (m AppModel) Init() tea.Cmd {
	cmds := []tea.Cmd{
		tea.RequestBackgroundColor,
		m.explorer.Init(),
		m.network.Init(),
	}
	if m.hitChan != nil {
		cmds = append(cmds, waitForHit(m.hitChan))
	}
	if m.statsChan != nil {
		cmds = append(cmds, waitForStats(m.statsChan))
	}
	if m.enrichChan != nil {
		cmds = append(cmds, waitForEnrichment(m.enrichChan))
	}
	if m.discardChan != nil {
		cmds = append(cmds, waitForDiscard(m.discardChan))
	}
	return tea.Batch(cmds...)
}

func (m AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg, tea.BackgroundColorMsg:
		return m.handleTerminalMsg(msg), nil

	case tea.KeyPressMsg:
		if handled, model, cmd := m.handleGlobalKey(msg); handled {
			return model, cmd
		}

	case HitMsg, EnrichmentMsg, DiscardedDomainMsg, discardTickMsg, StatsMsg:
		return m.handleStreamMsg(msg)

	case HitsLoadedMsg, DeleteHitsMsg, deleteStatusMsg, BookmarkToggleMsg, ClustersLoadedMsg, CampaignsLoadedMsg:
		return m.handleDataMsg(msg)

	case ShowDetailMsg:
		return m.showDetail(msg)

	case SubdomainCountMsg, FactsLoadedMsg:
		if m.detail != nil {
			*m.detail, _ = m.detail.Update(msg)
		}
		return m, nil

	case ShowSubdomainsMsg, ShowClusterMsg, ShowCampaignMsg, ShowFactMsg, SwitchViewMsg, FilterAppliedMsg, FilterCancelledMsg:
		return m.handleNavMsg(msg)
	}

	return m.delegateToView(msg)
}

func (m AppModel) handleDataMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg.(type) {
	case ClustersLoadedMsg:
		m.network, cmd = m.network.Update(msg)
	case CampaignsLoadedMsg:
		m.campaigns, cmd = m.campaigns.Update(msg)
	default:
		m.explorer, cmd = m.explorer.Update(msg)
	}
	return m, cmd
}

func (m AppModel) handleStreamMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case HitMsg:
		return m.forwardToFeed(msg, rearm(m.hitChan, waitForHit))
	case EnrichmentMsg:
		m.applyEnrichment(msg)
		return m, rearm(m.enrichChan, waitForEnrichment)
	case DiscardedDomainMsg:
		return m.forwardToFeed(msg, rearm(m.discardChan, waitForDiscard))
	case StatsMsg:
		return m.forwardToFeed(msg, rearm(m.statsChan, waitForStats))
	case discardTickMsg:
		var cmd tea.Cmd
		m.feed, cmd = m.feed.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m AppModel) handleNavMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case ShowSubdomainsMsg:
		return m.drill(msg.Label, domain.QueryFilter{BaseDomain: msg.BaseDomain, Limit: 500})

	case ShowClusterMsg:
		return m.drill(msg.Label, domain.QueryFilter{SharedIP: msg.IP, Limit: 500})

	case ShowCampaignMsg:
		return m.drill(msg.Label, domain.QueryFilter{CampaignID: msg.ID, Limit: 500})

	case ShowFactMsg:
		return m.drill(msg.Label, domain.QueryFilter{FactKind: msg.Kind, FactValue: msg.Value, Limit: 500})

	case SwitchViewMsg:
		m.activeView = msg.View
		if msg.View != viewDetail {
			m.detail = nil
		}
		if msg.View != viewFilter {
			m.filter = nil
		}
		return m, nil

	case FilterAppliedMsg:
		m.activeView = viewExplorer
		m.filter = nil
		m.explorer.place = ""
		return m, m.explorer.SetFilter(msg.Filter)

	case FilterCancelledMsg:
		m.activeView = viewExplorer
		m.filter = nil
		return m, nil
	}
	return m, nil
}

func (m AppModel) showDetail(msg ShowDetailMsg) (tea.Model, tea.Cmd) {
	m.back = append(m.back, m.frame())
	return m.openDetail(msg.Hit)
}

func (m AppModel) openDetail(hit domain.Hit) (tea.Model, tea.Cmd) {
	d := NewDetailModel(hit, m.store)
	d.width = m.width
	d.height = m.height
	m.detail = &d
	m.activeView = viewDetail
	*m.detail, _ = m.detail.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
	m.syncTrail()
	return m, m.detail.Init()
}

// Does:  Describes the active view as a place Esc can return to.
func (m AppModel) frame() navFrame {
	f := navFrame{view: m.activeView}
	switch m.activeView {
	case viewExplorer:
		f.label = m.explorer.placeLabel()
	case viewNetwork:
		f.label = "Network"
	case viewCampaigns:
		f.label = "Campaigns"
	case viewDetail:
		if m.detail != nil {
			f.label = m.detail.hit.Domain
			f.hit = m.detail.hit
		}
		f.filter = m.explorer.filter
		f.place = m.explorer.place
		f.cursor = m.explorer.table.Cursor()
	default:
		f.label = "Feed"
	}
	return f
}

// Does:  Leaves the active view for the explorer listing one thing's hits, remembering the view left.
func (m AppModel) drill(label string, f domain.QueryFilter) (tea.Model, tea.Cmd) {
	m.back = append(m.back, m.frame())
	m.activeView = viewExplorer
	m.detail = nil
	m.explorer.barFocus = false
	m.explorer.place = label
	cmd := m.explorer.SetFilter(f)
	m.syncTrail()
	return m, cmd
}

// Does:  Returns to the place last drilled out of; with none left, clears the explorer's filter.
func (m AppModel) goBack() (tea.Model, tea.Cmd) {
	if len(m.back) == 0 {
		if m.activeView != viewExplorer || !m.explorer.hasFilter() {
			return m, nil
		}
		m.explorer.place = ""
		return m, m.explorer.SetFilter(domain.QueryFilter{})
	}

	f := m.back[len(m.back)-1]
	m.back = m.back[:len(m.back)-1]

	if f.view == viewDetail {
		m.explorer.place = f.place
		m.explorer.restoreCursor = f.cursor
		reload := m.explorer.SetFilter(f.filter)
		model, open := m.openDetail(f.hit)
		return model, tea.Batch(reload, open)
	}

	var cmd tea.Cmd
	// Why: A list drilled into from another tab is that tab's detail, so leaving it returns the explorer to all hits.
	if m.activeView == viewExplorer && f.view != viewExplorer {
		m.explorer.place = ""
		cmd = m.explorer.SetFilter(domain.QueryFilter{})
	}
	m.detail = nil
	m.activeView = f.view
	m.syncTrail()
	return m, cmd
}

// Does:  Hands the views the names of the places behind them, for the breadcrumb and the Esc hint.
func (m *AppModel) syncTrail() {
	trail := make([]string, 0, len(m.back))
	for _, f := range m.back {
		trail = append(trail, f.label)
	}
	m.explorer.trail = trail
	if m.detail != nil {
		m.detail.trail = trail
		m.detail.refresh()
	}
}

func (m AppModel) delegateToView(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch m.activeView {
	case viewFeed:
		m.feed, cmd = m.feed.Update(msg)
	case viewExplorer:
		m.explorer, cmd = m.explorer.Update(msg)
	case viewNetwork:
		m.network, cmd = m.network.Update(msg)
	case viewCampaigns:
		m.campaigns, cmd = m.campaigns.Update(msg)
	case viewDetail:
		if m.detail != nil {
			*m.detail, cmd = m.detail.Update(msg)
		}
	case viewFilter:
		if m.filter != nil {
			*m.filter, cmd = m.filter.Update(msg)
		}
	}
	return m, cmd
}

func rearm[T any](ch <-chan T, wait func(<-chan T) tea.Cmd) tea.Cmd {
	if ch == nil {
		return nil
	}
	return wait(ch)
}

func (m AppModel) handleTerminalMsg(msg tea.Msg) AppModel {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resizeAll(msg)
	case tea.BackgroundColorMsg:
		hasDarkBackground = msg.IsDark()
		if m.width > 0 {
			return m.resizeAll(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		}
	}
	return m
}

func (m AppModel) resizeAll(msg tea.WindowSizeMsg) AppModel {
	m.width = msg.Width
	m.height = msg.Height
	m.feed, _ = m.feed.Update(msg)
	m.explorer, _ = m.explorer.Update(msg)
	m.network, _ = m.network.Update(msg)
	m.campaigns, _ = m.campaigns.Update(msg)
	if m.detail != nil {
		*m.detail, _ = m.detail.Update(msg)
	}
	if m.filter != nil {
		*m.filter, _ = m.filter.Update(msg)
	}
	return m
}

func (m AppModel) forwardToFeed(msg tea.Msg, rearm tea.Cmd) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.feed, cmd = m.feed.Update(msg)
	if rearm == nil {
		return m, cmd
	}
	return m, tea.Batch(cmd, rearm)
}

func (m AppModel) handleGlobalKey(msg tea.KeyPressMsg) (handled bool, model tea.Model, cmd tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return true, m, tea.Quit
	}

	if m.activeView == viewHelp {
		return m.handleHelpKey(msg)
	}

	// Why: q is typeable in the filter overlay, so it quits only outside it.
	if key.Matches(msg, m.keys.Quit) && m.activeView != viewFilter {
		return true, m, tea.Quit
	}

	if handled, model, cmd := m.handleOverlayKey(msg); handled {
		return true, model, cmd
	}

	if key.Matches(msg, m.keys.Tab) && m.activeView != viewFilter && m.activeView != viewDetail {
		return m.handleTab()
	}

	return false, m, nil
}

// Why: The filter overlay and the explorer's confirm prompt each use Esc to cancel themselves.
func (m AppModel) escGoesBack() bool {
	switch m.activeView {
	case viewFilter:
		return false
	case viewExplorer:
		return m.explorer.confirmAction == ""
	}
	return true
}

func (m AppModel) handleOverlayKey(msg tea.KeyPressMsg) (handled bool, model tea.Model, cmd tea.Cmd) {
	if key.Matches(msg, m.keys.Escape) && m.escGoesBack() {
		model, cmd := m.goBack()
		return true, model, cmd
	}

	// Why: ? is typeable in the filter overlay, so it opens help only outside it.
	if key.Matches(msg, m.keys.Help) && m.activeView != viewFilter {
		m.prevView = m.activeView
		m.activeView = viewHelp
		return true, m, nil
	}

	if m.activeView == viewExplorer &&
		(key.Matches(msg, m.keys.Search) || key.Matches(msg, m.keys.Filter)) {
		opened := m.openFilterOverlay()
		return true, opened, opened.filter.Init()
	}

	return false, m, nil
}

func (m AppModel) handleHelpKey(msg tea.KeyPressMsg) (handled bool, model tea.Model, cmd tea.Cmd) {
	if key.Matches(msg, m.keys.Help) || key.Matches(msg, m.keys.Escape) || key.Matches(msg, m.keys.Quit) {
		m.activeView = m.prevView
	}
	return true, m, nil
}

func (m AppModel) openFilterOverlay() AppModel {
	f := NewFilterModel(m.explorer.typeNames(), m.explorer.filter.Category)
	f.width = m.width
	f.height = m.height
	m.filter = &f
	m.activeView = viewFilter
	return m
}

func (m AppModel) handleTab() (handled bool, model tea.Model, cmd tea.Cmd) {
	// Why: Tab leaves a drill-down for the top level, so nothing drilled stays behind as a hidden filter.
	if len(m.back) > 0 {
		m.back = nil
		m.explorer.place = ""
		m.explorer.clearFilter()
		m.syncTrail()
	}
	switch m.activeView {
	case viewFeed:
		m.activeView = viewExplorer
		m.explorer.barFocus = false
		// Why: A fresh load already reflects committed deletions, so the deleted-row guard starts empty.
		m.explorer.loading = true
		m.explorer.deletedSet = make(map[string]bool)
		return true, m, m.explorer.loadHitsCmd()
	case viewExplorer:
		m.activeView = viewNetwork
		var c tea.Cmd
		m.network, c = m.network.reload()
		return true, m, c
	case viewNetwork:
		m.activeView = viewCampaigns
		var c tea.Cmd
		m.campaigns, c = m.campaigns.reload()
		return true, m, c
	default:
		m.activeView = viewFeed
		return true, m, nil
	}
}

func (m AppModel) applyEnrichment(msg EnrichmentMsg) {
	apply := func(h *domain.Hit) {
		h.IsLive = msg.IsLive
		h.ResolvedIPs = msg.ResolvedIPs
		h.HostingProvider = msg.HostingProvider
		h.HTTPStatus = msg.HTTPStatus
	}

	for i := range m.feed.hits {
		if m.feed.hits[i].Domain == msg.Domain {
			apply(&m.feed.hits[i])
			break
		}
	}
	for i := range m.explorer.hits {
		if m.explorer.hits[i].Domain == msg.Domain {
			apply(&m.explorer.hits[i])
			break
		}
	}
	if m.detail != nil && m.detail.hit.Domain == msg.Domain {
		apply(&m.detail.hit)
	}
}

func (m AppModel) View() tea.View {
	v := tea.NewView(m.viewContent())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	return v
}

func (m AppModel) viewContent() string {
	if m.activeView == viewHelp {
		return renderHelpOverlay(m.keys, m.width, m.height)
	}
	if m.activeView == viewFilter && m.filter != nil {
		return m.filter.View()
	}
	if m.activeView == viewDetail && m.detail != nil {
		return m.detail.View()
	}
	if m.activeView == viewExplorer {
		return m.explorer.View()
	}
	if m.activeView == viewNetwork {
		return m.network.View()
	}
	if m.activeView == viewCampaigns {
		return m.campaigns.View()
	}
	return m.feed.View()
}

func renderHelpOverlay(keys KeyMap, width, height int) string {
	title := StyleTitle.Render("Keyboard Shortcuts")

	var b strings.Builder
	for _, group := range keys.FullHelp() {
		for _, binding := range group {
			h := binding.Help()
			if h.Key == "" {
				continue
			}
			b.WriteString(StyleHelpKey.Render(fmt.Sprintf("%-10s", h.Key)))
			b.WriteString(StyleHelpDesc.Render(h.Desc))
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	b.WriteString(StyleTitle.Render("What the views show") + "\n\n")
	for _, line := range helpLegend {
		b.WriteString(StyleHelpKey.Render(fmt.Sprintf("%-10s", line[0])))
		b.WriteString(StyleHelpDesc.Render(line[1]))
		b.WriteByte('\n')
	}

	footer := StyleHelpKey.Render("?/esc/q") + StyleHelpDesc.Render(" close")
	content := lipgloss.JoinVertical(lipgloss.Left, title, "", strings.TrimRight(b.String(), "\n"), "", footer)

	panelWidth := 86
	if width > 0 && width < panelWidth+4 {
		panelWidth = width - 4
	}

	return lipgloss.Place(
		width, height,
		lipgloss.Center, lipgloss.Center,
		StyleBorder.Width(panelWidth+2).Padding(1, 2).Render(content),
	)
}

var helpLegend = [][2]string{
	{"Feed", "every certificate name that scored, as it is issued"},
	{"Explorer", "the stored hits; Enter opens one, Esc goes back"},
	{"Network", "IP addresses that two or more hits resolve to"},
	{"Campaigns", "bursts of similar names issued together by one issuer"},
	{"[L]", "the site answered when it was probed"},
	{"~word", "the name looks like the word without spelling it exactly"},
	{"Shape", "what a campaign's names look like: alnum:5 is 5 letters and digits"},
	{"State", "staged: none answers yet; live: one answers; dark: none answers now"},
	{"Links", "other stored sites that share a key, page, kit or host with a hit"},
}

// Does:  Joins the places behind a view and the view itself into a breadcrumb, dropping the oldest when it is too wide.
func renderTrail(trail []string, here string, maxWidth int) string {
	parts := append(append([]string{}, trail...), here)
	for len(parts) > 1 && lipgloss.Width(strings.Join(parts, " › ")) > maxWidth {
		parts = parts[1:]
		parts[0] = "… › " + strings.TrimPrefix(parts[0], "… › ")
	}
	return strings.Join(parts, " › ")
}

// Does:  Draws the one dim line under a panel's title that says what the view lists.
func renderExplain(text string, width int) string {
	return " " + StyleHelpDesc.Render(truncate(text, max(1, width-4)))
}

func backHint(trail []string) string {
	if len(trail) == 0 {
		return ""
	}
	return "=back to " + truncate(trail[len(trail)-1], 24)
}

func renderTabBar(activeView, width int, extra string) string {
	appName := StyleAppName.Render("ctsnare")

	tabs := []struct {
		label string
		view  int
	}{
		{"Feed", viewFeed},
		{"Explorer", viewExplorer},
		{"Network", viewNetwork},
		{"Campaigns", viewCampaigns},
	}
	if activeView == viewDetail {
		tabs = append(tabs, struct {
			label string
			view  int
		}{"Detail", viewDetail})
	}

	var tabParts []string
	for _, t := range tabs {
		if t.view == activeView {
			tabParts = append(tabParts, StyleTabActive.Render(t.label))
		} else {
			tabParts = append(tabParts, StyleTabInactive.Render(t.label))
		}
	}

	left := " " + appName + "  " + strings.Join(tabParts, " ")
	right := ""
	if extra != "" {
		right = StyleHelpDesc.Render(extra) + " "
	}

	innerWidth := width - 2
	if innerWidth < 1 {
		innerWidth = 1
	}
	gap := strings.Repeat(" ", max(0, innerWidth-lipgloss.Width(left)-lipgloss.Width(right)))
	content := left + gap + right

	return StylePanel.Width(width).Render(content)
}

func renderTitledPanel(title, content string, width int) string {
	border := lipgloss.RoundedBorder()
	innerWidth := width - 2
	if innerWidth < 1 {
		innerWidth = 1
	}

	titleRendered := " " + title + " "
	titleLen := lipgloss.Width(titleRendered)
	remaining := innerWidth - 1 - titleLen
	if remaining < 0 {
		remaining = 0
	}
	topBorder := border.TopLeft + border.Top + titleRendered + strings.Repeat(border.Top, remaining) + border.TopRight
	topBorder = lipgloss.NewStyle().Foreground(colorSubtle).Render(topBorder)

	bottomBorder := border.BottomLeft + strings.Repeat(border.Bottom, innerWidth) + border.BottomRight
	bottomBorder = lipgloss.NewStyle().Foreground(colorSubtle).Render(bottomBorder)

	borderStyle := lipgloss.NewStyle().Foreground(colorSubtle)
	leftBorder := borderStyle.Render(border.Left)
	rightBorder := borderStyle.Render(border.Right)

	lines := strings.Split(content, "\n")
	var body strings.Builder
	for _, line := range lines {
		lineWidth := lipgloss.Width(line)
		pad := strings.Repeat(" ", max(0, innerWidth-lineWidth))
		body.WriteString(leftBorder + line + pad + rightBorder + "\n")
	}

	return topBorder + "\n" + body.String() + bottomBorder
}

func formatClock() string {
	return time.Now().Format("15:04")
}

func formatNumber(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var result strings.Builder
	remainder := len(s) % 3
	if remainder > 0 {
		result.WriteString(s[:remainder])
	}
	for i := remainder; i < len(s); i += 3 {
		if result.Len() > 0 {
			result.WriteByte(',')
		}
		result.WriteString(s[i : i+3])
	}
	return result.String()
}

func waitForHit(ch <-chan domain.Hit) tea.Cmd {
	return func() tea.Msg {
		hit, ok := <-ch
		if !ok {
			return nil
		}
		return HitMsg{Hit: hit}
	}
}

func waitForStats(ch <-chan PollStats) tea.Cmd {
	return func() tea.Msg {
		stats, ok := <-ch
		if !ok {
			return nil
		}
		return StatsMsg{Stats: stats}
	}
}

func waitForEnrichment(ch <-chan enrichment.EnrichResult) tea.Cmd {
	return func() tea.Msg {
		result, ok := <-ch
		if !ok {
			return nil
		}
		return EnrichmentMsg{
			Domain:          result.Domain,
			IsLive:          result.IsLive,
			ResolvedIPs:     result.ResolvedIPs,
			HostingProvider: result.HostingProvider,
			HTTPStatus:      result.HTTPStatus,
		}
	}
}

func waitForDiscard(ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		domain, ok := <-ch
		if !ok {
			return nil
		}
		return DiscardedDomainMsg{Domain: domain}
	}
}
