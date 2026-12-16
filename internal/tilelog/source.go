// Does:  Reads one static CT log: its tree size from the checkpoint and its entries from full data tiles, or a partial one when stalled.
// Holds: Entries moves next past from only over a tile it fetched and framed, or a tile given up, and never past the size it is given.

package tilelog

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/fetch"
)

// Why: How long a partial data tile may wait is client policy in C2SP static-ct-api; a trickling log is then read once a minute.
const partialWait = 60 * time.Second

const maxFrameFailures = 5

type source struct {
	client *fetch.Client
	url    string

	// Does:  Holds the tree size of the last checkpoint read, the only size that may name a partial tile's width.
	head int64

	// Does:  Holds when an Entries call last moved past its from; zero until one has, which counts as having waited.
	advanced time.Time

	// Does:  Holds the end of a tile whose partial answered 404, so the next read takes it full; zero when none.
	fullEnd int64

	failedStart int64
	failures    int
}

func NewSource(desc domain.LogDescriptor, client *fetch.Client) domain.LogSource {
	return &source{client: client, url: desc.URL}
}

func (s *source) Head(ctx context.Context) (int64, error) {
	body, err := s.client.Get(ctx, s.url+"/checkpoint", domain.MaxCheckpointBytes)
	if err != nil {
		return 0, err
	}
	size, err := parseCheckpoint(body)
	if err != nil {
		return 0, err
	}
	s.head = size
	return size, nil
}

func (s *source) Entries(ctx context.Context, from, size int64) ([]domain.RawCert, int64, error) {
	if from >= size {
		return nil, from, nil
	}
	start := from - from%domain.TileWidth
	width := s.width(start, from, size)
	if width == 0 {
		return nil, from, nil
	}
	if width == domain.TileWidth {
		s.fullEnd = 0
	}

	body, err := s.client.Get(ctx, s.url+"/"+tilePath(start/domain.TileWidth, width), domain.MaxTileBytes)
	var statusErr *fetch.StatusError
	if width < domain.TileWidth && errors.As(err, &statusErr) && statusErr.Code == http.StatusNotFound {
		// Why: A log may drop a partial tile once the full one exists (C2SP static-ct-api), so the next read asks for it full.
		s.fullEnd = start + domain.TileWidth
		return nil, from, nil
	}
	if err != nil {
		return nil, from, err
	}

	end := min(start+width, size)
	certs, err := frameTile(body, start, width)
	if err != nil {
		return s.frameFailed(start, from, end, err)
	}
	s.failures = 0
	s.advanced = time.Now()
	certs = slices.DeleteFunc(certs, func(c domain.RawCert) bool { return c.Index < from || c.Index >= end })
	return certs, end, nil
}

// Does:  Chooses the width to read at start: a full tile the log holds, else once stalled the partial the last checkpoint names, else 0.
func (s *source) width(start, from, size int64) int64 {
	end := start + domain.TileWidth
	switch {
	case end <= size || end == s.fullEnd:
		return domain.TileWidth
	case time.Since(s.advanced) < partialWait:
		return 0
	case s.head > from && s.head < end:
		return s.head - start
	default:
		return 0
	}
}

// Holds: Only a tile that was fetched and failed to frame is counted, so a fetch error never leads to a skip.
func (s *source) frameFailed(start, from, end int64, err error) ([]domain.RawCert, int64, error) {
	if start != s.failedStart {
		s.failedStart, s.failures = start, 0
	}
	s.failures++
	if s.failures < maxFrameFailures {
		return nil, from, err
	}
	s.failures = 0
	s.advanced = time.Now()
	return nil, end, &domain.SkippedError{From: from, To: end, Cause: err}
}
