// Does:  Resolves a name's addresses, names its hosting provider from known ranges or reverse DNS, and asks its registrable domain's nameservers.
// Holds: The address lookup and any reverse lookups share one dnsTimeout deadline, and the nameserver question has its own.

package enrichment

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const dnsTimeout = 3 * time.Second

// Why: A sample of each provider's ranges is enough to name common CDN and cloud hosts; misses fall back to reverse DNS.
var knownCIDRs = map[string][]string{
	"cloudflare": {
		"104.16.0.0/12",
		"172.64.0.0/13",
		"131.0.72.0/22",
		"2606:4700::/32",
	},
	"fastly": {
		"151.101.0.0/16",
		"199.232.0.0/16",
	},
	"akamai": {
		"23.0.0.0/12",
		"104.64.0.0/10",
	},
	"digitalocean": {
		"167.172.0.0/16",
		"164.90.0.0/16",
		"143.198.0.0/16",
		"137.184.0.0/16",
	},
}

var parsedCIDRs map[string][]*net.IPNet

func init() {
	parsedCIDRs = make(map[string][]*net.IPNet, len(knownCIDRs))
	for provider, cidrs := range knownCIDRs {
		nets := make([]*net.IPNet, 0, len(cidrs))
		for _, cidr := range cidrs {
			_, ipNet, err := net.ParseCIDR(cidr)
			if err != nil {
				panic("invalid CIDR in knownCIDRs: " + cidr + ": " + err.Error())
			}
			nets = append(nets, ipNet)
		}
		parsedCIDRs[provider] = nets
	}
}

var reverseDNSPatterns = map[string]string{
	"cloudflare":        "cloudflare",
	"amazonaws.com":     "aws",
	"googleusercontent": "gcp",
	"1e100.net":         "gcp",
	"azure.com":         "azure",
	"msedge.net":        "azure",
	"fastly":            "fastly",
	"akamai":            "akamai",
	"digitalocean.com":  "digitalocean",
}

func ResolveDomain(ctx context.Context, domainName string) (ips []string, provider string, err error) {
	ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()

	addrs, err := net.DefaultResolver.LookupHost(ctx, domainName)
	if err != nil {
		return nil, "unknown", err
	}

	ips = addrs

	// Why: A range match needs no extra lookup and, unlike a PTR name, is not chosen by whoever runs the address.
	if p := matchCIDR(addrs); p != "" {
		return ips, p, nil
	}

	if p := matchReverseDNS(ctx, addrs); p != "" {
		return ips, p, nil
	}

	return ips, "unknown", nil
}

func matchCIDR(addrs []string) string {
	for _, addr := range addrs {
		ip := net.ParseIP(addr)
		if ip == nil {
			continue
		}
		for provider, nets := range parsedCIDRs {
			for _, ipNet := range nets {
				if ipNet.Contains(ip) {
					return provider
				}
			}
		}
	}
	return ""
}

func matchReverseDNS(ctx context.Context, addrs []string) string {
	for _, addr := range addrs {
		names, err := net.DefaultResolver.LookupAddr(ctx, addr)
		if err != nil || len(names) == 0 {
			continue
		}
		for _, name := range names {
			lower := strings.ToLower(name)
			for pattern, provider := range reverseDNSPatterns {
				if strings.Contains(lower, pattern) {
					return provider
				}
			}
		}
		// Why: The first address with PTR names decides, so later addresses of a many-address host cost no reverse lookup.
		break
	}
	return ""
}

// Does:  Asks one NS question for the name's registrable domain and keeps each answer only as a normalized host name; a failure gives none.
func lookupNameservers(ctx context.Context, domainName string) []string {
	ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	records, err := net.DefaultResolver.LookupNS(ctx, domainutil.BaseDomain(domainName))
	if err != nil {
		return nil
	}
	hosts := make([]string, 0, len(records))
	for _, r := range records {
		host, ok := domainutil.NormalizeHostname(r.Host)
		if ok && !strings.HasPrefix(host, "*.") {
			hosts = append(hosts, host)
		}
	}
	return hosts
}
