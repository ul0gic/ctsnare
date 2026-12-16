// Does:  Lists stored hits in a sortable, filterable table with selection, bookmarks and confirmed deletes.
// Holds: A delete reaches the store only after its confirmation prompt is answered y.

package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ul0gic/ctsnare/internal/domain"
)

const ipColumnMinWidth = 110

var explorerColumns = []string{
	"Severity", "Score", "Domain", "Keywords", "IP", "Issuer", "Session", "Timestamp",
}

// Why: resolved_ips sorts as JSON text, which clusters shared addresses but not in numeric order.
var sortColumns = []string{
	"severity", "score", "domain", "keywords", "resolved_ips", "issuer", "session", "created_at",
}

type deleteStatusMsg struct {
	Success bool
	Count   int
	Err     error
}

type ExplorerModel struct {
	table         table.Model
	hits          []domain.Hit
	filter        domain.QueryFilter
	sortCol       int
	sortDir       string
	loading       bool
	store         domain.Store
	keys          KeyMap
	width         int
	height        int
	ready         bool
	selected      map[int]bool
	keepSelection bool
	confirmAction string
	confirmDomain string
	// Why: A poller re-insert in flight could bring back a just-deleted row before the next reload.
	deletedSet map[string]bool
	statusText string
	showIP     bool
	more       bool
	// Does:  Names what a drill-down listed here, such as one campaign; empty when the list is the user's own filter.
	place string
	// Does:  Names the places behind this list, oldest first.
	trail []string
	// Does:  Holds the row to put the cursor on when the next load arrives; -1 when none is waiting.
	restoreCursor int
}

func NewExplorerModel(store domain.Store) ExplorerModel {
	t := table.New(
		table.WithColumns(explorerTableColumns(false)),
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

	return ExplorerModel{
		table:         t,
		hits:          make([]domain.Hit, 0),
		selected:      make(map[int]bool),
		deletedSet:    make(map[string]bool),
		sortCol:       1,
		sortDir:       "DESC",
		store:         store,
		restoreCursor: -1,
		keys:          DefaultKeyMap(),
		filter: domain.QueryFilter{
			Limit:   50,
			SortBy:  "score",
			SortDir: "DESC",
		},
	}
}

func (m ExplorerModel) Init() tea.Cmd {
	return m.loadHitsCmd()
}

func (m ExplorerModel) Update(msg tea.Msg) (ExplorerModel, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resize(msg), nil

	case HitsLoadedMsg:
		return m.handleHitsLoaded(msg), nil

	case DeleteHitsMsg:
		m.selected = make(map[int]bool)
		m.loading = true
		return m, m.loadHitsCmd()

	case deleteStatusMsg:
		return m.applyDeleteStatus(msg), nil

	case BookmarkToggleMsg:
		return m.applyBookmarkToggle(msg), nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m ExplorerModel) resize(msg tea.WindowSizeMsg) ExplorerModel {
	m.width = msg.Width
	m.height = msg.Height
	// Why: Tab bar (3), panel borders (2), the explaining line (1), table header (2) and help bar (1) take 9 rows.
	tableHeight := m.height - 9
	if tableHeight < 3 {
		tableHeight = 3
	}

	showIP := m.width >= ipColumnMinWidth
	if showIP != m.showIP {
		m.showIP = showIP
		m.table.SetColumns(explorerTableColumns(showIP))
	}
	// Why: Rows carry palette colours, and a palette change reaches every view as a resize.
	m.table.SetRows(m.hitsToRows())

	m.table.SetWidth(m.width - 2)
	m.table.SetHeight(tableHeight)
	m.ready = true
	return m
}

func (m ExplorerModel) applyDeleteStatus(msg deleteStatusMsg) ExplorerModel {
	if msg.Success {
		m.statusText = fmt.Sprintf("Deleted %d hit(s)", msg.Count)
	} else {
		m.statusText = fmt.Sprintf("Delete failed: %v", msg.Err)
	}
	return m
}

func (m ExplorerModel) applyBookmarkToggle(msg BookmarkToggleMsg) ExplorerModel {
	for i := range m.hits {
		if m.hits[i].Domain == msg.Domain {
			m.hits[i].Bookmarked = msg.Bookmarked
			break
		}
	}
	m.table.SetRows(m.hitsToRows())
	return m
}

func (m ExplorerModel) handleHitsLoaded(msg HitsLoadedMsg) ExplorerModel {
	filtered := make([]domain.Hit, 0, len(msg.Hits))
	for _, h := range msg.Hits {
		if !m.deletedSet[h.Domain] {
			filtered = append(filtered, h)
		}
	}

	if m.keepSelection {
		oldDomains := make(map[string]bool, len(m.selected))
		for idx := range m.selected {
			if idx < len(m.hits) {
				oldDomains[m.hits[idx].Domain] = true
			}
		}
		m.hits = filtered
		m.selected = make(map[int]bool)
		for i, h := range m.hits {
			if oldDomains[h.Domain] {
				m.selected[i] = true
			}
		}
		m.keepSelection = false
	} else {
		m.hits = filtered
		m.selected = make(map[int]bool)
	}
	m.more = msg.More
	m.loading = false
	m.table.SetRows(m.hitsToRows())
	return m.placeCursor()
}

func (m ExplorerModel) placeCursor() ExplorerModel {
	if m.restoreCursor >= 0 {
		m.table.SetCursor(max(0, min(m.restoreCursor, len(m.hits)-1)))
		m.restoreCursor = -1
	}
	return m
}

func (m ExplorerModel) handleKey(msg tea.KeyPressMsg) (ExplorerModel, tea.Cmd) {
	if m.confirmAction != "" {
		return m.handleConfirm(msg)
	}

	m.statusText = ""

	// Why: C goes through the keymap so the help overlay and this handler share its binding.
	if key.Matches(msg, m.keys.Clear) {
		return m.handleDeleteKey("C"), nil
	}

	if handled, model, cmd := m.handleActionKey(msg.String()); handled {
		return model, cmd
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m ExplorerModel) handleActionKey(key string) (handled bool, model ExplorerModel, cmd tea.Cmd) {
	switch key {
	case "s":
		// Why: m still holds the previous sort, so the reload must come from the cycled model.
		model = m.cycleSort()
		return true, model, model.loadHitsCmd()

	case "enter":
		model, cmd = m.showDetailCmd()
		return true, model, cmd

	case "r":
		model, cmd = m.reload()
		return true, model, cmd

	case "space", "a", "A":
		model, cmd = m.handleSelectionKey(key)
		return true, model, cmd

	case "d", "D":
		return true, m.handleDeleteKey(key), nil

	case "b":
		model, cmd = m.bookmarkCurrent()
		return true, model, cmd
	}
	return false, m, nil
}

func (m ExplorerModel) showDetailCmd() (ExplorerModel, tea.Cmd) {
	if row, ok := m.currentRow(); ok {
		hit := m.hits[row]
		return m, func() tea.Msg { return ShowDetailMsg{Hit: hit} }
	}
	return m, nil
}

func (m ExplorerModel) reload() (ExplorerModel, tea.Cmd) {
	m.deletedSet = make(map[string]bool)
	m.statusText = ""
	m.loading = true
	return m, m.loadHitsCmd()
}

func (m ExplorerModel) bookmarkCurrent() (ExplorerModel, tea.Cmd) {
	if row, ok := m.currentRow(); ok {
		return m, m.bookmarkToggleCmd(row)
	}
	return m, nil
}

func (m ExplorerModel) handleSelectionKey(key string) (ExplorerModel, tea.Cmd) {
	switch key {
	case "space":
		return m.toggleSelect()
	case "a":
		for i := range m.hits {
			m.selected[i] = true
		}
	case "A":
		m.selected = make(map[int]bool)
	}
	m.table.SetRows(m.hitsToRows())
	return m, nil
}

func (m ExplorerModel) handleDeleteKey(key string) ExplorerModel {
	switch key {
	case "d":
		if row, ok := m.currentRow(); ok {
			m.confirmAction = "delete-single"
			m.confirmDomain = m.hits[row].Domain
		}
	case "D":
		if len(m.selected) > 0 {
			m.confirmAction = "delete-batch"
		}
	case "C":
		m.confirmAction = "clear-all"
	}
	return m
}

func (m ExplorerModel) currentRow() (int, bool) {
	row := m.table.Cursor()
	return row, row >= 0 && row < len(m.hits)
}

func (m ExplorerModel) cycleSort() ExplorerModel {
	m.sortCol = (m.sortCol + 1) % len(sortColumns)
	m.filter.SortBy = sortColumns[m.sortCol]
	if m.sortDir == "DESC" {
		m.sortDir = "ASC"
	} else {
		m.sortDir = "DESC"
	}
	m.filter.SortDir = m.sortDir
	m.loading = true
	m.keepSelection = true
	m.deletedSet = make(map[string]bool)
	return m
}

func (m ExplorerModel) toggleSelect() (ExplorerModel, tea.Cmd) {
	row, ok := m.currentRow()
	if !ok {
		return m, nil
	}
	if m.selected[row] {
		delete(m.selected, row)
	} else {
		m.selected[row] = true
	}
	m.table.SetRows(m.hitsToRows())
	var cmd tea.Cmd
	m.table, cmd = m.table.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	return m, cmd
}

func (m ExplorerModel) handleConfirm(msg tea.KeyPressMsg) (ExplorerModel, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		action := m.confirmAction
		domainName := m.confirmDomain
		m.confirmAction = ""
		m.confirmDomain = ""

		switch action {
		case "delete-single":
			m.deletedSet[domainName] = true
			return m, m.deleteSingleCmd(domainName)
		case "delete-batch":
			for idx := range m.selected {
				if idx < len(m.hits) {
					m.deletedSet[m.hits[idx].Domain] = true
				}
			}
			return m, m.deleteBatchCmd()
		case "clear-all":
			m.deletedSet = make(map[string]bool)
			return m, m.clearAllCmd()
		}

	case "n", "N", "esc":
		m.confirmAction = ""
		m.confirmDomain = ""
	}

	return m, nil
}

func (m ExplorerModel) View() string {
	if !m.ready {
		return "Initializing explorer..."
	}

	tabCount := fmt.Sprintf("%d hits", len(m.hits))
	if m.more {
		tabCount = fmt.Sprintf("%d+ hits", len(m.hits))
	}
	tabExtra := StyleHelpDesc.Render(tabCount) + " " + StyleHelpDesc.Render(formatClock())
	tabBar := renderTabBar(viewExplorer, m.width, tabExtra)

	panelTitle := m.buildPanelTitle()

	tableView := m.table.View()
	if !m.loading && len(m.hits) == 0 {
		tableView = m.renderEmptyState()
	}

	explain := renderExplain("Stored hits. [L] = the site answered a probe. ~word = looks like the word. Enter opens a hit.", m.width)
	contentPanel := renderTitledPanel(panelTitle, lipgloss.JoinVertical(lipgloss.Left, explain, tableView), m.width)

	var bottomBar string
	if m.confirmAction != "" {
		bottomBar = m.renderConfirmPrompt()
	} else {
		bottomBar = m.renderHelpBar()
	}

	return lipgloss.JoinVertical(
		lipgloss.Left,
		tabBar,
		contentPanel,
		bottomBar,
	)
}

func (m ExplorerModel) buildPanelTitle() string {
	sortLabel := fmt.Sprintf("sort:%s %s", explorerColumns[m.sortCol], m.sortDir)
	hitCount := fmt.Sprintf("%d hits", len(m.hits))
	if m.more {
		hitCount = fmt.Sprintf("first %d hits, more not shown", len(m.hits))
	}
	if m.loading {
		hitCount = "loading..."
	}

	where := renderTrail(m.trail, m.placeLabel(), max(20, m.width-50))
	title := fmt.Sprintf("%s ── %s ── %s", where, sortLabel, hitCount)

	if len(m.selected) > 0 {
		title += fmt.Sprintf(" ── %d selected", len(m.selected))
	}

	if m.statusText != "" {
		title += " ── " + m.statusText
	}

	return title
}

func (m ExplorerModel) filterParts() []string {
	var parts []string
	if m.filter.Keyword != "" {
		parts = append(parts, "keyword:"+m.filter.Keyword)
	}
	if m.filter.ScoreMin > 0 {
		parts = append(parts, fmt.Sprintf("score>=%d", m.filter.ScoreMin))
	}
	if m.filter.Severity != "" {
		parts = append(parts, "severity:"+m.filter.Severity)
	}
	if m.filter.TLD != "" {
		parts = append(parts, "tld:"+m.filter.TLD)
	}
	if m.filter.Session != "" {
		parts = append(parts, "session:"+m.filter.Session)
	}
	if m.filter.LiveOnly {
		parts = append(parts, "live:yes")
	}
	if part := bookmarkedPart(m.filter.Bookmarked); part != "" {
		parts = append(parts, part)
	}
	return append(parts, m.drillParts()...)
}

// Does:  Names what the list holds: the drill-down's own name, the user's filters, or all hits.
func (m ExplorerModel) placeLabel() string {
	if m.place != "" {
		return m.place
	}
	if parts := m.filterParts(); len(parts) > 0 {
		return "Hits where " + strings.Join(parts, " | ")
	}
	return "All hits"
}

func (m ExplorerModel) hasFilter() bool {
	return len(m.filterParts()) > 0
}

// Does:  Drops every filter but the sort without loading, for a view that is about to be left.
func (m *ExplorerModel) clearFilter() {
	m.filter = domain.QueryFilter{Limit: 50, SortBy: m.filter.SortBy, SortDir: m.filter.SortDir}
}

// Does:  Names the filters a drill-down from another view sets.
func (m ExplorerModel) drillParts() []string {
	var parts []string
	if m.filter.SharedIP != "" {
		parts = append(parts, "ip:"+m.filter.SharedIP)
	}
	if m.filter.BaseDomain != "" {
		parts = append(parts, "base:"+m.filter.BaseDomain)
	}
	if m.filter.CampaignID != 0 {
		parts = append(parts, fmt.Sprintf("campaign:%d", m.filter.CampaignID))
	}
	if m.filter.FactKind != "" {
		parts = append(parts, "fact:"+m.filter.FactKind+":"+truncate(m.filter.FactValue, 19))
	}
	return parts
}

func bookmarkedPart(bookmarked *bool) string {
	switch {
	case bookmarked == nil:
		return ""
	case *bookmarked:
		return "bookmarked:yes"
	default:
		return "bookmarked:no"
	}
}

func (m *ExplorerModel) SetFilter(f domain.QueryFilter) tea.Cmd {
	f.SortBy = m.filter.SortBy
	f.SortDir = m.filter.SortDir
	if f.Limit == 0 {
		f.Limit = 50
	}
	m.filter = f
	m.loading = true
	m.deletedSet = make(map[string]bool)
	// Why: A new list starts at its first row unless a return already named the row to restore.
	if m.restoreCursor < 0 {
		m.restoreCursor = 0
	}
	return m.loadHitsCmd()
}

func (m ExplorerModel) renderConfirmPrompt() string {
	var prompt string
	switch m.confirmAction {
	case "delete-single":
		prompt = fmt.Sprintf("Delete hit for %s? (y/n)", m.confirmDomain)
	case "delete-batch":
		prompt = fmt.Sprintf("Delete %d selected hits? (y/n)", len(m.selected))
	case "clear-all":
		prompt = "Clear ALL hits? This cannot be undone. (y/n)"
	}
	return StyleConfirmOverlay.Width(m.width - 2).Render(" " + prompt)
}

func (m ExplorerModel) renderEmptyState() string {
	var msg string
	if len(m.filterParts()) > 0 {
		msg = "Nothing here. Press Esc to go back or clear the filter, or f to change it."
	} else {
		msg = "No hits found. Start watching to populate (ctsnare watch)."
	}

	hint := StyleHelpDesc.Render(msg)
	body := lipgloss.Place(
		m.table.Width(), m.table.Height(),
		lipgloss.Center, lipgloss.Center,
		hint,
	)
	return body
}

func (m ExplorerModel) renderHelpBar() string {
	sep := StyleHelpDesc.Render("  ")
	kv := func(k, v string) string {
		return StyleHelpKey.Render(k) + StyleHelpDesc.Render(v)
	}
	esc := ""
	switch {
	case len(m.trail) > 0:
		esc = kv("Esc", backHint(m.trail)) + sep
	case m.hasFilter():
		esc = kv("Esc", "=clear filter") + sep
	}
	help := esc + kv("Enter", "=open") + sep +
		kv("↑/↓", "=move") + sep +
		kv("Tab", "=views") + sep +
		kv("s", "=sort") + sep +
		kv("f", "=filter") + sep +
		kv("/", "=search") + sep +
		kv("Space", "=select") + sep +
		kv("b", "=mark") + sep +
		kv("d", "=del") + sep +
		kv("D", "=del-sel") + sep +
		StyleHighSeverity.Render("C") + StyleHelpDesc.Render("=clear-all") + sep +
		kv("r", "=reload") + sep +
		kv("?", "=help") + sep +
		kv("q", "=quit")
	return " " + help
}

// Holds: Columns are in hitToRow's cell order, with IP between Keywords and Issuer.
func explorerTableColumns(showIP bool) []table.Column {
	cols := []table.Column{
		{Title: " ", Width: 4},
		{Title: "Severity", Width: 8},
		{Title: "Score", Width: 6},
		{Title: "Domain", Width: 38},
		{Title: "Keywords", Width: 23},
	}
	if showIP {
		cols = append(cols, table.Column{Title: "IP", Width: 17})
	}
	cols = append(cols,
		table.Column{Title: "Issuer", Width: 18},
		table.Column{Title: "Session", Width: 12},
		table.Column{Title: "Timestamp", Width: 19},
	)
	return cols
}

func primaryIP(hit domain.Hit) string {
	if len(hit.ResolvedIPs) == 0 {
		return "-"
	}
	return hit.ResolvedIPs[0]
}

func (m ExplorerModel) hitsToRows() []table.Row {
	rows := make([]table.Row, 0, len(m.hits))
	for i, hit := range m.hits {
		rows = append(rows, m.hitToRow(i, hit))
	}
	return rows
}

func (m ExplorerModel) hitToRow(i int, hit domain.Hit) table.Row {
	checkbox := "[ ]"
	if m.selected[i] {
		checkbox = "[x]"
	}

	kw := truncate(strings.Join(hit.Keywords, ", "), 23)
	dom := formatDomainCell(hit)
	issuer := truncate(hit.IssuerCN, 18)
	ts := hit.CreatedAt.Format("2006-01-02 15:04:05")

	sevStyle := SeverityStyle(string(hit.Severity))
	sevText := sevStyle.Render(string(hit.Severity))
	scoreText := sevStyle.Render(strconv.Itoa(hit.Score))

	domText := sevStyle.Render(dom)
	if hit.IsLive {
		domText = StyleLiveDomain.Render(dom)
	}

	row := table.Row{checkbox, sevText, scoreText, domText, kw}
	if m.showIP {
		row = append(row, truncate(primaryIP(hit), 17))
	}
	return append(row, issuer, hit.Session, ts)
}

func truncate(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return string(r[:maxLen])
	}
	return string(r[:maxLen-3]) + "..."
}

func formatDomainCell(hit domain.Hit) string {
	dom := hit.Domain
	maxDom := 34
	if hit.Bookmarked {
		maxDom -= 2
	}
	if hit.IsLive {
		maxDom -= 4
	}
	dom = truncate(dom, maxDom)
	if hit.Bookmarked {
		dom = "* " + dom
	}
	if hit.IsLive {
		dom += " [L]"
	}
	return dom
}

func (m ExplorerModel) loadHitsCmd() tea.Cmd {
	if m.store == nil {
		return func() tea.Msg {
			return HitsLoadedMsg{Hits: nil}
		}
	}
	filter := m.filter
	limit := filter.Limit
	// Why: One row past the limit tells a cut list from one that holds exactly the limit.
	if limit > 0 {
		filter.Limit = limit + 1
	}
	store := m.store
	return func() tea.Msg {
		hits, err := store.QueryHits(context.Background(), filter)
		if err != nil {
			return HitsLoadedMsg{Hits: nil}
		}
		if limit > 0 && len(hits) > limit {
			return HitsLoadedMsg{Hits: hits[:limit], More: true}
		}
		return HitsLoadedMsg{Hits: hits}
	}
}

func (m ExplorerModel) deleteSingleCmd(domainName string) tea.Cmd {
	if m.store == nil {
		return nil
	}
	store := m.store
	return func() tea.Msg {
		if err := store.DeleteHit(context.Background(), domainName); err != nil {
			return deleteStatusMsg{Success: false, Count: 0, Err: err}
		}
		return DeleteHitsMsg{Domains: []string{domainName}}
	}
}

func (m ExplorerModel) deleteBatchCmd() tea.Cmd {
	if m.store == nil {
		return nil
	}
	domains := make([]string, 0, len(m.selected))
	for idx := range m.selected {
		if idx < len(m.hits) {
			domains = append(domains, m.hits[idx].Domain)
		}
	}
	if len(domains) == 0 {
		return nil
	}
	store := m.store
	return func() tea.Msg {
		if err := store.DeleteHits(context.Background(), domains); err != nil {
			return deleteStatusMsg{Success: false, Count: 0, Err: err}
		}
		return DeleteHitsMsg{Domains: domains}
	}
}

func (m ExplorerModel) bookmarkToggleCmd(rowIdx int) tea.Cmd {
	if m.store == nil || rowIdx >= len(m.hits) {
		return nil
	}
	hit := m.hits[rowIdx]
	newState := !hit.Bookmarked
	store := m.store
	domainName := hit.Domain
	return func() tea.Msg {
		if err := store.SetBookmark(context.Background(), domainName, newState); err != nil {
			return nil
		}
		return BookmarkToggleMsg{Domain: domainName, Bookmarked: newState}
	}
}

func (m ExplorerModel) clearAllCmd() tea.Cmd {
	if m.store == nil {
		return nil
	}
	store := m.store
	return func() tea.Msg {
		if err := store.ClearAll(context.Background()); err != nil {
			return nil
		}
		return DeleteHitsMsg{Domains: nil}
	}
}
