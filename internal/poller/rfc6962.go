// Does:  Reads one RFC 6962 CT log: its tree size from get-sth and framed certificates from get-entries.
// Holds: Entries moves next past from only over entries a response delivered, and never past the size it is given.

package poller

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/fetch"
)

type sthResponse struct {
	TreeSize int64 `json:"tree_size"`
}

type entriesResponse struct {
	Entries []struct {
		LeafInput string `json:"leaf_input"`
	} `json:"entries"`
}

type rfc6962Source struct {
	client *fetch.Client
	url    string
	batch  int64
}

func newRFC6962Source(desc domain.LogDescriptor, client *fetch.Client, batchSize int) domain.LogSource {
	return &rfc6962Source{client: client, url: desc.URL, batch: int64(batchSize)}
}

func (s *rfc6962Source) Head(ctx context.Context) (int64, error) {
	body, err := s.client.Get(ctx, s.url+"/ct/v1/get-sth", domain.MaxEntriesBytes)
	if err != nil {
		return 0, err
	}
	var sth sthResponse
	if err := json.Unmarshal(body, &sth); err != nil || sth.TreeSize < 0 {
		return 0, fmt.Errorf("%w: get-sth", domain.ErrMalformedHead)
	}
	return sth.TreeSize, nil
}

func (s *rfc6962Source) Entries(ctx context.Context, from, size int64) ([]domain.RawCert, int64, error) {
	if from >= size {
		return nil, from, nil
	}
	end := min(from+s.batch, size)
	url := fmt.Sprintf("%s/ct/v1/get-entries?start=%d&end=%d", s.url, from, end-1)
	body, err := s.client.Get(ctx, url, domain.MaxEntriesBytes)
	if err != nil {
		return nil, from, err
	}
	var resp entriesResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, from, fmt.Errorf("%w: get-entries", domain.ErrMalformedEntries)
	}

	// Why: A log may answer with fewer entries than asked (RFC 6962 section 4.6); more than asked are cut, so next never passes size.
	n := min(int64(len(resp.Entries)), end-from)
	certs := make([]domain.RawCert, 0, n)
	for i := range n {
		leaf, err := base64.StdEncoding.DecodeString(resp.Entries[i].LeafInput)
		if err != nil {
			continue
		}
		der, err := extractCertFromLeaf(leaf)
		if err != nil || len(der) > domain.MaxCertDERBytes {
			continue
		}
		certs = append(certs, domain.RawCert{Index: from + i, DER: der, LoggedAt: leafTime(leaf)})
	}
	return certs, from + n, nil
}

// Does:  Reads the log's own timestamp of a leaf that extractCertFromLeaf framed; zero when it does not fit a time.
func leafTime(leaf []byte) time.Time {
	// Why: An RFC 6962 section 3.4 leaf opens with version (1 byte) and leaf type (1), then the 8-byte millisecond timestamp.
	ms := binary.BigEndian.Uint64(leaf[2:10])
	if ms > math.MaxInt64 {
		return time.Time{}
	}
	return time.UnixMilli(int64(ms))
}
