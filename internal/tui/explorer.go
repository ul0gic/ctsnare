// Does:  Lists stored hits in a sortable, filterable table under a scam-type bar, with selection, bookmarks and confirmed deletes.
// Holds: A delete reaches the store only after its confirmation prompt is answered y.

package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/profile"
)

// Why: The built-in profile list ends with the combined profile all, which the type bar's first entry stands for.
const allTypesName = "all"

// Does:  Holds one type bar entry: a category, empty for all, and its hit count under the filter's other fields.
type typeEntry struct {
	name  string
	count int
}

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
	store         Store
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
	more       bool
	// Does:  Names what a drill-down listed here, such as one campaign; empty when the list is the user's own filter.
	place string
	// Does:  Names the places behind this list, oldest first.
	trail []string
	// Does:  Holds the row to put the cursor on when the next load arrives; -1 when none is waiting.
	restoreCursor int
	// Does:  Names the built-in profiles in order, which lead the type bar after its all entry.
	scamTypes []string
	// Does:  Holds the last load's hit count per category, under every filter field but the category.
	typeCounts []domain.NameCount
	barFocus   bool
}

func NewExplorerModel(store Store) ExplorerModel {
	t := table.New(
		table.WithColumns(fitColumns(explorerColumnSet, domainColumn, 0)),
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
		scamTypes:     profile.BuiltinNames(),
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
		// Why: Each step through the type bar starts a load, and a slower earlier one must not replace the list now chosen.
		if msg.Category != m.filter.Category {
			return m, nil
		}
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

	m.table.SetColumns(fitColumns(explorerColumnSet, domainColumn, m.width-2))
	// Why: Rows carry palette colours, and a palette change reaches every view as a resize.
	m.table.SetRows(m.hitsToRows())

	m.table.SetWidth(m.width - 2)
	m.ready = true
	return m.fitTable()
}

// Does:  Gives the table every row the tab bar, panel, type bar, filter line, explaining line and help bar leave.
func (m ExplorerModel) fitTable() ExplorerModel {
	// Why: Tab bar (3), panel borders (2), the filter line (1), the explaining line (1), table header (2) and help bar (1) take 10 rows.
	m.table.SetHeight(max(3, m.height-10-len(m.typeBarLines())))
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
	m = m.applyTypeCounts(msg)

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
	return m.fitTable().placeCursor()
}

func (m ExplorerModel) applyTypeCounts(msg HitsLoadedMsg) ExplorerModel {
	if msg.CountsErr != nil {
		m.statusText = fmt.Sprintf("Type counts failed: %v", msg.CountsErr)
		return m
	}
	m.typeCounts = msg.TypeCounts
	return m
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

	if handled, model, cmd := m.handleTypeKey(msg); handled {
		return model, cmd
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

// Does:  Handles the number keys anywhere, ↑ from the table's top row into the type bar, and the bar's own keys while it has focus.
func (m ExplorerModel) handleTypeKey(msg tea.KeyPressMsg) (handled bool, model ExplorerModel, cmd tea.Cmd) {
	if i := slices.Index(m.keys.TypePick.Keys(), msg.String()); i >= 0 {
		model, cmd = m.pickType(i)
		return true, model, cmd
	}
	if !m.barFocus {
		if key.Matches(msg, m.keys.Up) && m.table.Cursor() == 0 {
			m.barFocus = true
			return true, m, nil
		}
		return false, m, nil
	}

	entries := m.typeEntries()
	switch {
	case key.Matches(msg, m.keys.TypePrev):
		model, cmd = m.pickType(wrapIndex(m.typeIndex(entries), -1, len(entries)))
	case key.Matches(msg, m.keys.TypeNext):
		model, cmd = m.pickType(wrapIndex(m.typeIndex(entries), 1, len(entries)))
	case key.Matches(msg, m.keys.Down), key.Matches(msg, m.keys.Enter):
		m.barFocus = false
		model = m
	case key.Matches(msg, m.keys.Up):
		model = m
	default:
		return false, m, nil
	}
	return true, model, cmd
}

// Does:  Lists the type bar: all, the built-in scam types in profile order, then every other stored category by count.
// Holds: The filter's category is always an entry, so the bar shows what the list is filtered by even at a count of zero.
func (m ExplorerModel) typeEntries() []typeEntry {
	byName := make(map[string]int, len(m.typeCounts))
	total := 0
	for _, c := range m.typeCounts {
		byName[c.Name] += c.Count
		total += c.Count
	}

	entries := []typeEntry{{count: total}}
	seen := map[string]bool{"": true, allTypesName: true}
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			entries = append(entries, typeEntry{name: name, count: byName[name]})
		}
	}
	for _, name := range m.scamTypes {
		add(name)
	}
	for _, c := range m.typeCounts {
		add(c.Name)
	}
	add(m.filter.Category)
	return entries
}

func (m ExplorerModel) typeIndex(entries []typeEntry) int {
	for i, t := range entries {
		if t.name == m.filter.Category {
			return i
		}
	}
	return 0
}

// Does:  Lists the categories the filter overlay cycles through, in the type bar's order, empty first for all.
func (m ExplorerModel) typeNames() []string {
	entries := m.typeEntries()
	names := make([]string, len(entries))
	for i, t := range entries {
		names[i] = t.name
	}
	return names
}

func (m ExplorerModel) pickType(i int) (ExplorerModel, tea.Cmd) {
	entries := m.typeEntries()
	if i >= len(entries) || entries[i].name == m.filter.Category {
		return m, nil
	}
	f := m.filter
	f.Category = entries[i].name
	cmd := m.SetFilter(f)
	return m, cmd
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
	body := make([]string, 0, 8)
	for _, line := range m.typeBarLines() {
		body = append(body, " "+line)
	}
	body = append(body, m.renderFilterLine(), explain, tableView)
	contentPanel := renderTitledPanel(panelTitle, lipgloss.JoinVertical(lipgloss.Left, body...), m.width)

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

	here := m.place
	if here == "" {
		here = "Hits"
	}
	where := renderTrail(m.trail, here, max(20, m.width-50))
	title := fmt.Sprintf("%s ── %s ── %s", where, sortLabel, hitCount)

	if len(m.selected) > 0 {
		title += fmt.Sprintf(" ── %d selected", len(m.selected))
	}

	if m.statusText != "" {
		title += " ── " + m.statusText
	}

	return title
}

// Does:  Names every filter field the explorer can set, in short form, in the order the filter line shows them.
func (m ExplorerModel) filterParts() []string {
	f := m.filter
	fields := []struct {
		on   bool
		text string
	}{
		{f.Category != "", "type " + f.Category},
		{f.Keyword != "", "keyword " + f.Keyword},
		{f.ScoreMin > 0, "score≥" + strconv.Itoa(f.ScoreMin)},
		{f.Severity != "", f.Severity},
		{f.Since > 0, formatTimeRange(f.Since)},
		{f.TLD != "", "tld " + f.TLD},
		{f.Session != "", "session " + f.Session},
		{f.LiveOnly, "live only"},
		{f.Bookmarked != nil && *f.Bookmarked, "bookmarked"},
		{f.Bookmarked != nil && !*f.Bookmarked, "not bookmarked"},
		{f.SharedIP != "", "ip " + f.SharedIP},
		{f.BaseDomain != "", "base " + f.BaseDomain},
		{f.CampaignID != 0, "campaign " + strconv.FormatInt(f.CampaignID, 10)},
		{f.FactKind != "", "fact " + f.FactKind + ":" + truncate(f.FactValue, 19)},
	}
	var parts []string
	for _, field := range fields {
		if field.on {
			parts = append(parts, field.text)
		}
	}
	return parts
}

// Does:  Names what the list holds: the drill-down's own name, the user's filters, or all hits.
func (m ExplorerModel) placeLabel() string {
	if m.place != "" {
		return m.place
	}
	if parts := m.filterParts(); len(parts) > 0 {
		return "Hits where " + strings.Join(parts, " · ")
	}
	return "All hits"
}

// Does:  Draws the line under the type bar that lists every active filter, with the keys that edit and clear it at the right.
func (m ExplorerModel) renderFilterLine() string {
	text := "no filters"
	if parts := m.filterParts(); len(parts) > 0 {
		text = strings.Join(parts, " · ")
	}
	hint := "f edit"
	switch {
	case len(m.trail) > 0:
		hint += "   esc back"
	case m.hasFilter():
		hint += "   esc clear"
	}
	innerWidth := max(1, m.width-2)
	left := " " + truncate(text, max(1, innerWidth-len(hint)-4))
	gap := strings.Repeat(" ", max(1, innerWidth-lipgloss.Width(left)-lipgloss.Width(hint)-1))
	return left + gap + StyleHelpDesc.Render(hint)
}

// Does:  Lays the type bar's entries out in lines that fit the panel, numbering the entries the pick keys reach.
func (m ExplorerModel) typeBarLines() []string {
	entries := m.typeEntries()
	selected := m.typeIndex(entries)
	// Why: Each line starts with a space inside the panel's two border columns.
	width := max(1, m.width-3)
	const gap = "  "

	var lines []string
	line := ""
	for i, t := range entries {
		cell := m.typeCell(i, t, i == selected)
		if line != "" && lipgloss.Width(line)+len(gap)+lipgloss.Width(cell) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += gap
		}
		line += cell
	}
	return append(lines, line)
}

func (m ExplorerModel) typeCell(i int, t typeEntry, selected bool) string {
	name := t.name
	if name == "" {
		name = allTypesName
	}
	text := name + " " + strconv.Itoa(t.count)
	if keys := m.keys.TypePick.Keys(); i < len(keys) {
		text = keys[i] + " " + text
	}
	switch {
	case selected && m.barFocus:
		return StyleRowChosen.Render("◄" + text + "►")
	case selected:
		return StyleTabActive.Padding(0).Render("[" + text + "]")
	default:
		return " " + text + " "
	}
}

func (m ExplorerModel) hasFilter() bool {
	return len(m.filterParts()) > 0
}

// Does:  Drops every filter but the sort without loading, for a view that is about to be left.
func (m *ExplorerModel) clearFilter() {
	m.filter = domain.QueryFilter{Limit: 50, SortBy: m.filter.SortBy, SortDir: m.filter.SortDir}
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
	if m.barFocus {
		return " " + kv("←/→", "=type") + sep +
			kv("↓/Enter", "=to the table") + sep +
			kv("1-9", "=type") + sep +
			kv("f", "=filter") + sep +
			kv("Tab", "=views") + sep +
			kv("?", "=help") + sep +
			kv("q", "=quit")
	}
	esc := ""
	switch {
	case len(m.trail) > 0:
		esc = kv("Esc", backHint(m.trail)) + sep
	case m.hasFilter():
		esc = kv("Esc", "=clear filter") + sep
	}
	help := esc + kv("1-9", "=type") + sep +
		kv("↑ at top", "=type bar") + sep +
		kv("Enter", "=open") + sep +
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

// Why: The rows are built in this order by hitToRow, so a column is hidden by its width and never removed.
var explorerColumnSet = []fitColumn{
	{" ", 4, 0},
	{"Severity", 8, 0},
	{"Score", 6, 0},
	{"Type", 12, 0},
	{"Domain", 38, 0},
	{"Keywords", 23, 0},
	{"IP", 17, 2},
	{"Issuer", 18, 3},
	{"Session", 12, 4},
	{"Timestamp", 19, 1},
}

const domainColumn = 4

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
	dom := formatDomainCell(hit, m.table.Columns()[domainColumn].Width)
	issuer := truncate(hit.IssuerCN, 18)
	ts := hit.CreatedAt.Format("2006-01-02 15:04:05")

	sevStyle := SeverityStyle(string(hit.Severity))
	sevText := sevStyle.Render(string(hit.Severity))
	scoreText := sevStyle.Render(strconv.Itoa(hit.Score))

	domText := sevStyle.Render(dom)
	if hit.IsLive {
		domText = StyleLiveDomain.Render(dom)
	}

	return table.Row{
		checkbox, sevText, scoreText, truncate(hit.Category, 12), domText, kw,
		truncate(primaryIP(hit), 17), issuer, hit.Session, ts,
	}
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

// Does:  Fits a hit's domain and its bookmark and live markers into the Domain column, cutting the name before a marker.
func formatDomainCell(hit domain.Hit, width int) string {
	dom := hit.Domain
	maxDom := width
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
	category := m.filter.Category
	if m.store == nil {
		return func() tea.Msg {
			return HitsLoadedMsg{Hits: nil, Category: category}
		}
	}
	countFilter := m.filter
	filter := m.filter
	limit := filter.Limit
	// Why: One row past the limit tells a cut list from one that holds exactly the limit.
	if limit > 0 {
		filter.Limit = limit + 1
	}
	store := m.store
	return func() tea.Msg {
		ctx := context.Background()
		msg := HitsLoadedMsg{Category: category}
		msg.TypeCounts, msg.CountsErr = store.CategoryCounts(ctx, countFilter)
		hits, err := store.QueryHits(ctx, filter)
		if err != nil {
			return msg
		}
		msg.Hits = hits
		if limit > 0 && len(hits) > limit {
			msg.Hits, msg.More = hits[:limit], true
		}
		return msg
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
