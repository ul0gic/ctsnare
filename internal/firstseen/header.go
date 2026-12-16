// Does:  Encodes and decodes the set file's header and derives the arming state from its slot counters.
// Holds: A header is accepted only with our magic and version, a length that matches its block count, and counters that fit together.

package firstseen

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"
)

var ErrFormat = errors.New("not a first-seen set file of this version")

const (
	formatVersion = 1
	// Why: Block indexes are drawn from 32 bits of the hash, and 2^31 blocks already make a 128 GiB file.
	maxBlockExp = 31
	// Why: Bounding each slot keeps the sum over the window inside int64 for any header read.
	maxSlotCount = math.MaxInt64 / SlotCount
)

var magic = [8]byte{'C', 'T', 'S', 'N', 'S', 'E', 'E', 'N'}

// Why: Counters are uint64 on disk; values past maxSlotCount are refused, so int64 fields read every accepted value exactly.
type slot struct {
	Start    int64
	Observed int64
	New      int64
}

// Does:  The header's bytes in file order; encoding/binary packs it with no padding.
type header struct {
	Magic    [8]byte
	Version  uint32
	BlockExp uint32
	Salt     [16]byte
	Created  int64
	Resets   uint32
	BitsSet  uint64
	Span     int64
	Slots    [SlotCount]slot
}

func (h *header) blocks() int64 { return 1 << h.BlockExp }

func (h *header) totalBits() uint64 { return (uint64(1) << h.BlockExp) * BlockBytes * 8 }

func (h *header) fileSize() int64 { return HeaderBytes + h.blocks()*BlockBytes }

func (h *header) encode() ([]byte, error) {
	b := make([]byte, HeaderBytes)
	if _, err := binary.Encode(b, binary.LittleEndian, h); err != nil {
		return nil, err
	}
	return b, nil
}

// Does:  Parses a header read from a file of the given length, refusing anything this version did not write.
func decodeHeader(b []byte, length int64) (header, error) {
	var h header
	if _, err := binary.Decode(b, binary.LittleEndian, &h); err != nil {
		return h, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	if h.Magic != magic {
		return h, fmt.Errorf("%w: wrong magic", ErrFormat)
	}
	if h.Version != formatVersion {
		return h, fmt.Errorf("%w: version %d", ErrFormat, h.Version)
	}
	if h.BlockExp > maxBlockExp {
		return h, fmt.Errorf("%w: block count 2^%d", ErrFormat, h.BlockExp)
	}
	if length != h.fileSize() {
		return h, fmt.Errorf("%w: length %d, header says %d", ErrFormat, length, h.fileSize())
	}
	return h, h.checkCounters()
}

func (h *header) checkCounters() error {
	if h.BitsSet > h.totalBits() || h.Span < 1 {
		return fmt.Errorf("%w: counters out of range", ErrFormat)
	}
	for i, s := range h.Slots {
		if s.Observed < 0 || s.Observed > maxSlotCount || s.New < 0 || s.New > s.Observed {
			return fmt.Errorf("%w: slot %d counters", ErrFormat, i)
		}
	}
	return nil
}

// Does:  Reads and decodes the header of an open set file.
func readHeader(f *os.File) (header, error) {
	info, err := f.Stat()
	if err != nil {
		return header{}, err
	}
	if info.Size() < HeaderBytes {
		return header{}, fmt.Errorf("%w: truncated to %d bytes", ErrFormat, info.Size())
	}
	b := make([]byte, HeaderBytes)
	if _, err := f.ReadAt(b, 0); err != nil && !errors.Is(err, io.EOF) {
		return header{}, err
	}
	return decodeHeader(b, info.Size())
}

func slotStart(now time.Time, span int64) int64 {
	t := now.Unix()
	return t - ((t%span)+span)%span
}

// Does:  Computes the state from the counters: armed needs SlotsNeeded slots of the window holding observations and a new share under ArmBelow.
func (h *header) status(o Options, now time.Time) Status {
	cur := slotStart(now, h.Span)
	oldest := cur - (SlotCount-1)*h.Span
	var observed, fresh int64
	slots := 0
	for _, s := range h.Slots {
		if s.Observed == 0 || s.Start < oldest || s.Start > cur {
			continue
		}
		slots++
		observed += s.Observed
		fresh += s.New
	}
	st := Status{
		State:     stateCold,
		Observed:  observed,
		Slots:     slots,
		Fill:      float64(h.BitsSet) / float64(h.totalBits()),
		SizeMB:    int(h.blocks() * BlockBytes >> 20),
		CreatedAt: time.Unix(h.Created, 0).UTC(),
		Resets:    int(h.Resets),
	}
	if observed > 0 {
		st.NewShare = float64(fresh) / float64(observed)
	}
	if slots >= SlotsNeeded && st.NewShare < o.ArmBelow {
		st.State = stateArmed
	}
	return st
}

// Does:  Reads the state from a set file's header without opening it for writing, for a process that is not the writer.
func ReadStatus(path string, o Options, now time.Time) (Status, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return Status{}, err
	}
	st, err := readStatus(root, filepath.Base(path), o, now)
	return st, errors.Join(err, root.Close())
}

func readStatus(root *os.Root, name string, o Options, now time.Time) (Status, error) {
	f, err := root.Open(name)
	if err != nil {
		return Status{}, err
	}
	defer f.Close()
	h, err := readHeader(f)
	if err != nil {
		return Status{}, err
	}
	return h.status(o, now), nil
}
