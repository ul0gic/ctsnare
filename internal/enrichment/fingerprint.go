// Does:  Reads the SHA-256 of a live site's /favicon.ico.
// Holds: At most MaxFaviconBytes plus one byte of a favicon are read, and an empty or oversized one gives no hash.

package enrichment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"

	"github.com/ul0gic/ctsnare/internal/domain"
)

func faviconSHA256(ctx context.Context, client *http.Client, rootURL string) (string, error) {
	resp, err := doGET(ctx, client, rootURL+"favicon.ico")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", nil
	}
	hash := sha256.New()
	// Why: One byte past the cap tells a favicon at the cap from a larger one, whose partial hash would match nothing.
	n, err := io.Copy(hash, io.LimitReader(resp.Body, domain.MaxFaviconBytes+1))
	if err != nil {
		return "", err
	}
	// Why: Every empty favicon has the same hash, which would tie unrelated sites into one fingerprint.
	if n == 0 || n > domain.MaxFaviconBytes {
		return "", nil
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func doGET(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	return client.Do(req)
}
