// Does:  Keeps the salted, fixed-size bit set of registrable domains in one file and answers whether a domain is first seen while armed.
// Holds: Every failure (a kill, a reset, an I/O error, a foreign file) leaves the set forgetting or off, never answering first seen for a domain it holds.

package firstseen

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const (
	Hold        = time.Hour
	HoldMax     = 100000
	SlotCount   = 12
	SlotsNeeded = 10
	ResetFill   = 0.5
	BitsPerName = 4
	BlockBytes  = 64
	HeaderBytes = 4096
)

const (
	stateCold   = "cold"
	stateArmed  = "armed"
	stateFailed = "failed"
	// Why: One megabyte holds 2^20 / BlockBytes = 2^14 blocks.
	blocksPerMBExp = 14
)

type Options struct {
	SizeMB    int
	ArmBelow  float64
	ArmWindow time.Duration
}

type Status struct {
	State     string
	NewShare  float64
	Observed  int64
	Slots     int
	Fill      float64
	SizeMB    int
	CreatedAt time.Time
	Resets    int
	Failure   string
}

type holdEntry struct {
	domain string
	at     time.Time
}

type Set struct {
	mu   sync.Mutex
	root *os.Root
	name string
	opts Options
	f    *os.File
	h    header
	// Does:  Start of the slot now being counted; a later slot start closes it.
	cur int64
	// Does:  The word for the error that failed the set; empty while the set is healthy.
	failure string
	hold    map[string]time.Time
	order   []holdEntry
	buf     []byte
	block   [BlockBytes]byte
}

func blockExpFor(sizeMB int) (uint32, error) {
	exp := uint32(blocksPerMBExp)
	for n := sizeMB; n > 1 && n%2 == 0; n /= 2 {
		exp++
	}
	if sizeMB < 1 || 1<<(exp-blocksPerMBExp) != sizeMB {
		return 0, fmt.Errorf("first-seen size %d MB is not a power of two", sizeMB)
	}
	if exp > maxBlockExp {
		return 0, fmt.Errorf("first-seen size %d MB is too large", sizeMB)
	}
	return exp, nil
}

func spanFor(window time.Duration) (int64, error) {
	span := int64(window / SlotCount / time.Second)
	if span < 1 {
		return 0, fmt.Errorf("first-seen arm window %s is shorter than %d seconds", window, SlotCount)
	}
	return span, nil
}

func Open(path string, o Options, now time.Time) (*Set, error) {
	span, err := spanFor(o.ArmWindow)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	s, err := open(root, filepath.Base(path), o, span, now)
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	return s, nil
}

func open(root *os.Root, name string, o Options, span int64, now time.Time) (*Set, error) {
	if err := root.Remove(leftover(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f, err := root.OpenFile(name, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		f, err = create(root, name, o, span, now)
	}
	if err != nil {
		return nil, err
	}
	h, err := readHeader(f)
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	// Why: Slots counted at another span cover a different window, so they are dropped and the set measures afresh, cold.
	if h.Span != span {
		h.Span = span
		h.Slots = [SlotCount]slot{}
	}
	s := &Set{root: root, name: name, opts: o, f: f, h: h, hold: map[string]time.Time{}}
	for _, sl := range h.Slots {
		s.cur = max(s.cur, sl.Start)
	}
	return s, nil
}

func create(root *os.Root, name string, o Options, span int64, now time.Time) (*os.File, error) {
	exp, err := blockExpFor(o.SizeMB)
	if err != nil {
		return nil, err
	}
	h := header{BlockExp: exp, Salt: newSalt(), Created: now.Unix(), Span: span}
	if err := build(root, name, &h); err != nil {
		return nil, err
	}
	return root.OpenFile(name, os.O_RDWR, 0)
}

func leftover(name string) string { return "." + name + ".new" }

func newSalt() [16]byte {
	var salt [16]byte
	// Why: crypto/rand.Read never returns an error; it fills the slice or ends the program.
	_, _ = rand.Read(salt[:])
	return salt
}

// Does:  Writes a whole set file for h beside name and renames it over name, so name holds either its old file or this one.
func build(root *os.Root, name string, h *header) error {
	h.Magic, h.Version = magic, formatVersion
	b, err := h.encode()
	if err != nil {
		return err
	}
	tmp := leftover(name)
	f, err := root.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := f.Truncate(h.fileSize()); err != nil {
		return errors.Join(err, f.Close())
	}
	if _, err := f.WriteAt(b, 0); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := f.Close(); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

func (s *Set) Observe(baseDomain string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != "" || s.f == nil {
		return false
	}
	if err := s.advance(now); err != nil {
		s.failure = failureWord(err)
		return false
	}
	isNew, err := s.record(baseDomain)
	if err != nil {
		s.failure = failureWord(err)
		return false
	}
	sl := &s.h.Slots[(s.cur/s.h.Span)%SlotCount]
	sl.Observed++
	if isNew {
		sl.New++
	}
	if float64(s.h.BitsSet)/float64(s.h.totalBits()) >= ResetFill {
		if err := s.reset(); err != nil {
			s.failure = failureWord(err)
		}
		return false
	}
	return s.answer(baseDomain, isNew, now)
}

// Does:  Closes the current slot when now falls in a later one, starting the new slot and rewriting the header.
func (s *Set) advance(now time.Time) error {
	start := slotStart(now, s.h.Span)
	if start <= s.cur {
		return nil
	}
	s.h.Slots[(start/s.h.Span)%SlotCount] = slot{Start: start}
	s.cur = start
	// Why: Every bit counted in this header is already in the file, so a reader or a reopen is never ahead of the blocks.
	return s.writeHeader()
}

func (s *Set) writeHeader() error {
	b, err := s.h.encode()
	if err != nil {
		return err
	}
	_, err = s.f.WriteAt(b, 0)
	return err
}

// Does:  Sets the domain's bits in its block and reports whether any was clear, with one read and at most one write.
func (s *Set) record(baseDomain string) (bool, error) {
	s.buf = append(append(s.buf[:0], s.h.Salt[:]...), baseDomain...)
	sum := sha256.Sum256(s.buf)
	le := binary.LittleEndian
	off := HeaderBytes + (int64(le.Uint32(sum[:4]))&(s.h.blocks()-1))*BlockBytes
	if _, err := s.f.ReadAt(s.block[:], off); err != nil {
		return false, err
	}
	var added uint64
	for i := range BitsPerName {
		bit := le.Uint16(sum[4+2*i:]) % (BlockBytes * 8)
		mask := byte(1) << (bit % 8)
		if s.block[bit/8]&mask == 0 {
			s.block[bit/8] |= mask
			added++
		}
	}
	if added == 0 {
		return false, nil
	}
	if _, err := s.f.WriteAt(s.block[:], off); err != nil {
		return false, err
	}
	s.h.BitsSet += added
	return true, nil
}

// Does:  Answers first seen: only while armed, for a domain new now or first seen within Hold; the hold is dropped whenever the set is not armed.
func (s *Set) answer(baseDomain string, isNew bool, now time.Time) bool {
	if s.h.status(s.opts, now).State != stateArmed {
		s.clearHold()
		return false
	}
	if isNew {
		s.addHold(baseDomain, now)
		return true
	}
	at, ok := s.hold[baseDomain]
	return ok && now.Sub(at) < Hold
}

// Does:  Replaces the file with an empty one under a new salt and one more reset, leaving the set cold.
func (s *Set) reset() error {
	exp, err := blockExpFor(s.opts.SizeMB)
	if err != nil {
		return err
	}
	h := header{BlockExp: exp, Salt: newSalt(), Created: s.h.Created, Resets: s.h.Resets + 1, Span: s.h.Span}
	s.clearHold()
	// Why: Windows refuses to rename over a file that is open, so the old handle is closed before the rename.
	err = s.f.Close()
	s.f = nil
	if err != nil {
		return err
	}
	if err = build(s.root, s.name, &h); err != nil {
		return err
	}
	f, err := s.root.OpenFile(s.name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	s.f, s.h, s.cur = f, h, 0
	return nil
}

func (s *Set) addHold(domain string, now time.Time) {
	for len(s.order) > 0 && now.Sub(s.order[0].at) >= Hold {
		e := s.order[0]
		if s.hold[e.domain].Equal(e.at) {
			delete(s.hold, e.domain)
		}
		s.order = s.order[1:]
	}
	if len(s.hold) >= HoldMax {
		return
	}
	s.hold[domain] = now
	s.order = append(s.order, holdEntry{domain: domain, at: now})
}

func (s *Set) clearHold() {
	clear(s.hold)
	s.order = nil
}

func (s *Set) Status(now time.Time) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.h.status(s.opts, now)
	if s.failure != "" {
		st.State, st.Failure = stateFailed, s.failure
	}
	return st
}

func (s *Set) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return nil
	}
	var err error
	if s.f != nil && s.failure == "" {
		err = s.writeHeader()
	}
	if s.f != nil {
		err = errors.Join(err, s.f.Close())
		s.f = nil
	}
	err = errors.Join(err, s.root.Close())
	s.root = nil
	return err
}

func failureWord(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, syscall.ENOSPC):
		return "no space left"
	default:
		return "i/o error"
	}
}
