// Does:  Lists shared-IP clusters of flagged domains and opens the explorer on the cluster under the cursor.
// Holds: Rows are built for the columns shown, so every row has exactly one cell per column.

package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ul0gic/ctsnare/internal/domain"
)

const networkSampleMinWidth = 100

type NetworkModel struct {
	table    table.Model
	clusters []domain.NetworkCluster
	loading  bool
	store    domain.Store
	width    int
	height   int
	ready    bool
	showSamp bool
}

func NewNetworkModel(store domain.Store) NetworkModel {
	t := table.New(
		table.WithColumns(networkTableColumns(false)),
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

	return NetworkModel{
		table:    t,
		clusters: make([]domain.NetworkCluster, 0),
		store:    store,
	}
}

func (m NetworkModel) Init() tea.Cmd {
	return m.loadClustersCmd()
}

func (m NetworkModel) Update(msg tea.Msg) (NetworkModel, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resize(msg), nil

	case ClustersLoadedMsg:
		return m.handleClustersLoaded(msg), nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m NetworkModel) resize(msg tea.WindowSizeMsg) NetworkModel {
	m.width = msg.Width
	m.height = msg.Height
	// Why: Tab bar (3), panel borders (2), the explaining line (1), table header (2) and help bar (1) take 9 rows.
	tableHeight := m.height - 9
	if tableHeight < 3 {
		tableHeight = 3
	}

	showSamp := m.width >= networkSampleMinWidth
	if showSamp != m.showSamp {
		m.showSamp = showSamp
		m.table.SetColumns(networkTableColumns(showSamp))
		m.table.SetRows(m.clustersToRows())
	}

	m.table.SetWidth(m.width - 2)
	m.table.SetHeight(tableHeight)
	m.ready = true
	return m
}

func (m NetworkModel) handleClustersLoaded(msg ClustersLoadedMsg) NetworkModel {
	m.clusters = msg.Clusters
	m.loading = false
	m.table.SetRows(m.clustersToRows())
	return m
}

func (m NetworkModel) handleKey(msg tea.KeyPressMsg) (NetworkModel, tea.Cmd) {
	switch msg.String() {
	case "enter":
		return m.drillIntoCluster()
	case "r":
		m.loading = true
		return m, m.loadClustersCmd()
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m NetworkModel) drillIntoCluster() (NetworkModel, tea.Cmd) {
	row := m.table.Cursor()
	if row < 0 || row >= len(m.clusters) {
		return m, nil
	}
	ip := m.clusters[row].IP
	return m, func() tea.Msg { return ShowClusterMsg{IP: ip, Label: "sites on " + ip} }
}

func (m NetworkModel) reload() (NetworkModel, tea.Cmd) {
	m.loading = true
	return m, m.loadClustersCmd()
}

func (m NetworkModel) View() string {
	if !m.ready {
		return "Initializing network view..."
	}

	tabExtra := StyleHelpDesc.Render(fmt.Sprintf("%d clusters", len(m.clusters))) + " " + StyleHelpDesc.Render(formatClock())
	tabBar := renderTabBar(viewNetwork, m.width, tabExtra)

	title := m.buildPanelTitle()

	tableView := m.table.View()
	if !m.loading && len(m.clusters) == 0 {
		tableView = m.renderEmptyState()
	}
	explain := renderExplain("IP addresses that two or more stored sites resolve to. Live = how many answered a probe. Enter lists the sites on an address.", m.width)
	contentPanel := renderTitledPanel(title, lipgloss.JoinVertical(lipgloss.Left, explain, tableView), m.width)

	return lipgloss.JoinVertical(
		lipgloss.Left,
		tabBar,
		contentPanel,
		m.renderHelpBar(),
	)
}

func (m NetworkModel) buildPanelTitle() string {
	status := "shared-IP clusters (≥2 domains, CDN edges excluded)"
	if m.loading {
		status = "loading..."
	}
	return fmt.Sprintf("Infrastructure ── %s ── %d clusters", status, len(m.clusters))
}

func (m NetworkModel) renderEmptyState() string {
	msg := "No infrastructure clusters yet. Clusters appear once enrichment resolves" +
		" two or more flagged domains to the same dedicated IP."
	hint := StyleHelpDesc.Render(msg)
	return lipgloss.Place(
		m.table.Width(), m.table.Height(),
		lipgloss.Center, lipgloss.Center,
		hint,
	)
}

func (m NetworkModel) renderHelpBar() string {
	sep := StyleHelpDesc.Render("  ")
	kv := func(k, v string) string {
		return StyleHelpKey.Render(k) + StyleHelpDesc.Render(v)
	}
	help := kv("Enter", "=list the sites on this address") + sep +
		kv("↑/↓", "=move") + sep +
		kv("Tab", "=views") + sep +
		kv("r", "=reload") + sep +
		kv("?", "=help") + sep +
		kv("q", "=quit")
	return " " + help
}

// Holds: Columns are in clusterToRow's cell order.
func networkTableColumns(showSamp bool) []table.Column {
	cols := []table.Column{
		{Title: "IP", Width: 17},
		{Title: "Domains", Width: 8},
		{Title: "Live", Width: 6},
		{Title: "Provider", Width: 14},
		{Title: "Score", Width: 6},
	}
	if showSamp {
		cols = append(cols, table.Column{Title: "Sample Domains", Width: 40})
	}
	return cols
}

func (m NetworkModel) clustersToRows() []table.Row {
	rows := make([]table.Row, 0, len(m.clusters))
	for _, c := range m.clusters {
		rows = append(rows, m.clusterToRow(c))
	}
	return rows
}

func (m NetworkModel) clusterToRow(c domain.NetworkCluster) table.Row {
	provider := c.HostingProvider
	if provider == "" {
		provider = "-"
	}
	row := table.Row{
		c.IP,
		strconv.Itoa(c.DomainCount),
		fmt.Sprintf("%d/%d", c.LiveCount, c.DomainCount),
		truncate(provider, 14),
		strconv.Itoa(c.MaxScore),
	}
	if m.showSamp {
		row = append(row, truncate(strings.Join(c.SampleDomains, ", "), 40))
	}
	return row
}

func (m NetworkModel) loadClustersCmd() tea.Cmd {
	if m.store == nil {
		return func() tea.Msg { return ClustersLoadedMsg{Clusters: nil} }
	}
	store := m.store
	return func() tea.Msg {
		clusters, err := store.NetworkClusters(context.Background())
		if err != nil {
			return ClustersLoadedMsg{Clusters: nil}
		}
		return ClustersLoadedMsg{Clusters: clusters}
	}
}
