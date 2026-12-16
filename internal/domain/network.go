// Does:  Defines the cluster of flagged names that resolve to one shared IP, as the network view lists it.
// Holds: A cluster is never a CDN edge IP, so a HostingProvider in it names a host the names share by choice.

package domain

import "time"

type NetworkCluster struct {
	IP string

	DomainCount int

	LiveCount int

	HostingProvider string

	MaxScore int

	FirstSeen time.Time

	LastSeen time.Time

	// Does:  Holds a bounded preview of the names, highest score first, never the whole membership.
	SampleDomains []string

	// Does:  Names the category most of the cluster's sites carry, ties going to the first by name.
	Category string
}
