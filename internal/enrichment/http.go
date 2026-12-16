// Does:  Probes whether a web server answers for a name, over HTTPS first and then HTTP.
// Holds: Only HEAD requests go out, on the caller's client, and any response, 4xx or 5xx included, counts as live.

package enrichment

import (
	"context"
	"fmt"
	"net/http"
)

const userAgent = "ctsnare/1.0 (domain-liveness-check)"

var probeSchemes = [...]string{"https", "http"}

func probeLiveness(ctx context.Context, httpClient *http.Client, domainName string) (rootURL string, statusCode int, isLive bool, err error) {
	for _, scheme := range probeSchemes {
		rootURL = scheme + "://" + domainName + "/"
		statusCode, err = doHEAD(ctx, httpClient, rootURL)
		if err == nil {
			return rootURL, statusCode, true, nil
		}
	}
	return "", 0, false, fmt.Errorf("both HTTPS and HTTP probes failed for %s: %w", domainName, err)
}

func doHEAD(ctx context.Context, client *http.Client, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return 0, fmt.Errorf("creating HEAD request for %s: %w", url, err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()

	return resp.StatusCode, nil
}
