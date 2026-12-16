// Does:  Declares the messages that carry hits, stats, store results and navigation between the views.
// Holds: A message carries only data, never a store, channel or callback.

package tui

import (
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/link"
)

type HitMsg struct {
	Hit domain.Hit
}

type StatsMsg struct {
	Stats PollStats
}

type HitsLoadedMsg struct {
	Hits []domain.Hit
	// Does:  Reports that the store held more hits than the filter's limit, so Hits is a cut list.
	More bool
}

type SwitchViewMsg struct {
	View int
}

type ShowDetailMsg struct {
	Hit domain.Hit
}

type PollStats struct {
	CertsScanned int64

	HitsFound int64

	CertsPerSec float64

	ActiveLogs int

	HitsPerMin float64
}

type EnrichmentMsg struct {
	Domain          string
	IsLive          bool
	ResolvedIPs     []string
	HostingProvider string
	HTTPStatus      int
}

type BookmarkToggleMsg struct {
	Domain     string
	Bookmarked bool
}

type DeleteHitsMsg struct {
	Domains []string
}

type DiscardedDomainMsg struct {
	Domain string
}

type SubdomainCountMsg struct {
	BaseDomain string
	Count      int
}

type ShowSubdomainsMsg struct {
	BaseDomain string
	FromDomain string
	Label      string
}

type ClustersLoadedMsg struct {
	Clusters []domain.NetworkCluster
}

type ShowClusterMsg struct {
	IP    string
	Label string
}

type CampaignsLoadedMsg struct {
	Campaigns []domain.Campaign
	Failed    bool
}

type ShowCampaignMsg struct {
	ID    int64
	Label string
}

type FactsLoadedMsg struct {
	Domain string
	Facts  []link.Count
	// Does:  Says in the view's own words why the facts could not be read; empty when they were.
	Failed string
}

type ShowFactMsg struct {
	Kind  string
	Value string
	Label string
}
