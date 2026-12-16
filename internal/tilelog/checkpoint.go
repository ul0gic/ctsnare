// Does:  Reads a static log's tree size from its checkpoint, a signed note whose signatures are not checked.
// Holds: A size is returned only from a second line of ASCII digits that fits int64, between a non-empty origin and root line.

package tilelog

import (
	"bytes"
	"strconv"

	"github.com/ul0gic/ctsnare/internal/domain"
)

// Why: The note text opens with origin, tree size and root hash, each ended by a newline (C2SP tlog-checkpoint).
func parseCheckpoint(body []byte) (int64, error) {
	lines := bytes.SplitN(body, []byte{'\n'}, 4)
	if len(lines) < 4 || len(lines[0]) == 0 || len(lines[2]) == 0 {
		return 0, domain.ErrMalformedHead
	}
	for _, c := range lines[1] {
		if c < '0' || c > '9' {
			return 0, domain.ErrMalformedHead
		}
	}
	size, err := strconv.ParseInt(string(lines[1]), 10, 64)
	if err != nil {
		return 0, domain.ErrMalformedHead
	}
	return size, nil
}
