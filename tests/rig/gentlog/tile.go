// Does:  Encodes log entries into data tiles, builds the level-0 hash tiles and the signed checkpoint, and writes them under a log directory.
// Holds: Every file is written by temporary file and rename, so a server reading the directory never sees a half-written tile.

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const tileWidth = 256

func tileIndexPath(n uint64) string {
	if n == 0 {
		return "000"
	}
	var groups []string
	for n > 0 {
		groups = append([]string{fmt.Sprintf("%03d", n%1000)}, groups...)
		n /= 1000
	}
	for i := 0; i < len(groups)-1; i++ {
		groups[i] = "x" + groups[i]
	}
	return strings.Join(groups, "/")
}

func dataPath(dir string, n uint64, width int) string {
	p := filepath.Join(dir, "tile", "data", filepath.FromSlash(tileIndexPath(n)))
	if width > 0 && width < tileWidth {
		p += ".p/" + strconv.Itoa(width)
	}
	return p
}

func hashPath(dir string, n uint64, width int) string {
	p := filepath.Join(dir, "tile", "0", filepath.FromSlash(tileIndexPath(n)))
	if width > 0 && width < tileWidth {
		p += ".p/" + strconv.Itoa(width)
	}
	return p
}

func put3(b []byte, n int) []byte { return append(b, byte(n>>16&0xff), byte(n>>8&0xff), byte(n&0xff)) }
func put2(b []byte, n int) []byte { return append(b, byte(n>>8&0xff), byte(n&0xff)) }

type encoded struct {
	leaf   []byte
	hashed []byte
}

func encodeLeaf(loggedMS uint64, index uint64, precert bool, b built, chain [][32]byte) encoded {
	var out []byte
	out = binary.BigEndian.AppendUint64(out, loggedMS)
	if precert {
		out = binary.BigEndian.AppendUint16(out, 1)
		out = append(out, b.issuer.keyHash[:]...)
		out = put3(out, len(b.tbs))
		out = append(out, b.tbs...)
	} else {
		out = binary.BigEndian.AppendUint16(out, 0)
		out = put3(out, len(b.der))
		out = append(out, b.der...)
	}
	out = put2(out, 8)
	out = append(out, 0x00, 0x00, 0x05, byte(index>>32&0xff), byte(index>>24&0xff), byte(index>>16&0xff), byte(index>>8&0xff), byte(index&0xff))
	hashed := append([]byte{}, out...)
	if precert {
		out = put3(out, len(b.pre))
		out = append(out, b.pre...)
	}
	out = put2(out, 32*len(chain))
	for _, f := range chain {
		out = append(out, f[:]...)
	}
	return encoded{leaf: out, hashed: hashed}
}

func leafHash(hashed []byte) [32]byte {
	return sha256.Sum256(append([]byte{0, 0, 0}, hashed...))
}

func merkleRoot(leaves [][32]byte) [32]byte {
	if len(leaves) == 0 {
		return sha256.Sum256(nil)
	}
	if len(leaves) == 1 {
		return leaves[0]
	}
	k := 1
	for k*2 < len(leaves) {
		k *= 2
	}
	l, r := merkleRoot(leaves[:k]), merkleRoot(leaves[k:])
	return sha256.Sum256(append(append([]byte{1}, l[:]...), r[:]...))
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	if err := tmp.Close(); err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return os.Rename(tmp.Name(), path)
}

func joinHashes(h [][32]byte) []byte {
	out := make([]byte, 0, 32*len(h))
	for _, x := range h {
		out = append(out, x[:]...)
	}
	return out
}

func splitHashes(b []byte) [][32]byte {
	var out [][32]byte
	for i := 0; i+32 <= len(b); i += 32 {
		var h [32]byte
		copy(h[:], b[i:i+32])
		out = append(out, h)
	}
	return out
}

func checkpointSize(dir string) (uint64, error) {
	b, err := os.ReadFile(filepath.Join(dir, "checkpoint")) //nolint:gosec // dir is the log directory the operator named with -dir, not untrusted input
	if err != nil {
		return 0, err
	}
	lines := strings.Split(string(b), "\n")
	if len(lines) < 3 {
		return 0, fmt.Errorf("checkpoint has %d lines", len(lines))
	}
	return strconv.ParseUint(lines[1], 10, 64)
}

func readIfExists(path string) []byte {
	b, err := os.ReadFile(path) //nolint:gosec // path is under the log directory the operator named with -dir, not untrusted input
	if err != nil {
		return nil
	}
	return b
}

func loadHashes(dir string, size uint64) ([][32]byte, error) {
	var all [][32]byte
	for i := uint64(0); i < size/tileWidth; i++ {
		b, err := os.ReadFile(hashPath(dir, i, 0))
		if err != nil {
			return nil, err
		}
		all = append(all, splitHashes(b)...)
	}
	if w := int(size % tileWidth); w > 0 {
		b, err := os.ReadFile(hashPath(dir, size/tileWidth, w))
		if err != nil {
			return nil, err
		}
		all = append(all, splitHashes(b)...)
	}
	return all, nil
}

type logKey struct {
	key   *ecdsa.PrivateKey
	logID [32]byte
	spki  []byte
}

func newLogKey(der []byte) (*logKey, error) {
	k, err := x509.ParseECPrivateKey(der)
	if err != nil {
		return nil, err
	}
	spki, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		return nil, err
	}
	return &logKey{key: k, logID: sha256.Sum256(spki), spki: spki}, nil
}

func checkpointBytes(origin string, size uint64, root [32]byte, lk *logKey, at time.Time) ([]byte, error) {
	text := fmt.Sprintf("%s\n%d\n%s\n", origin, size, base64.StdEncoding.EncodeToString(root[:]))
	ms := uint64(at.UnixMilli())
	signed := []byte{0, 1}
	signed = binary.BigEndian.AppendUint64(signed, ms)
	signed = binary.BigEndian.AppendUint64(signed, size)
	signed = append(signed, root[:]...)
	digest := sha256.Sum256(signed)
	sig, err := ecdsa.SignASN1(rand.Reader, lk.key, digest[:])
	if err != nil {
		return nil, err
	}
	id := sha256.Sum256(append(append([]byte(origin), 0x0a, 0x05), lk.logID[:]...))
	body := append([]byte{}, id[:4]...)
	body = binary.BigEndian.AppendUint64(body, ms)
	body = append(body, 0x04, 0x03)
	body = put2(body, len(sig))
	body = append(body, sig...)
	grease := bytes.Repeat([]byte{0x5a}, 16)
	line := func(name string, b []byte) string {
		return "— " + name + " " + base64.StdEncoding.EncodeToString(b) + "\n"
	}
	return []byte(text + "\n" + line(origin, body) + line("grease.invalid", grease)), nil
}

type logState struct {
	dir          string
	origin       string
	key          *logKey
	auth         *authority
	keepPartials bool
}

func (s *logState) append(specs []entrySpec, now time.Time) error {
	size, hashes, tail, err := s.load()
	if err != nil {
		return err
	}
	tileNo := size / tileWidth
	count := int(size % tileWidth)
	for _, sp := range specs {
		enc, err := s.encodeEntry(sp, size, now)
		if err != nil {
			return err
		}
		tail = append(tail, enc.leaf...)
		hashes = append(hashes, leafHash(enc.hashed))
		size++
		count++
		if count == tileWidth {
			if err := s.flushTile(tileNo, tail, hashes[uint64(len(hashes))-tileWidth:], tileWidth); err != nil {
				return err
			}
			tileNo++
			tail, count = nil, 0
		}
	}
	if count > 0 {
		if err := s.flushTile(tileNo, tail, hashes[uint64(len(hashes))-uint64(count):], count); err != nil {
			return err
		}
	}
	if err := s.writeIssuers(); err != nil {
		return err
	}
	return s.writeCheckpoint(size, merkleRoot(hashes), now)
}

// Does:  Reads the log's size, its leaf hashes and the entries of its partial tile; a log with no checkpoint yet is empty.
func (s *logState) load() (size uint64, hashes [][32]byte, tail []byte, err error) {
	size, err = checkpointSize(s.dir)
	if err != nil && !os.IsNotExist(err) {
		return 0, nil, nil, err
	}
	hashes, err = loadHashes(s.dir, size)
	if err != nil {
		return 0, nil, nil, err
	}
	if size%tileWidth != 0 {
		tail = readIfExists(dataPath(s.dir, size/tileWidth, int(size%tileWidth)))
	}
	return size, hashes, tail, nil
}

func (s *logState) encodeEntry(sp entrySpec, index uint64, now time.Time) (encoded, error) {
	b, err := s.auth.build(sp, index, now)
	if err != nil {
		return encoded{}, fmt.Errorf("entry %d: %w", index, err)
	}
	logged, err := sp.loggedMS(now)
	if err != nil {
		return encoded{}, fmt.Errorf("logged: %w", err)
	}
	chain := [][32]byte{b.issuer.fingerprint, s.auth.root.fingerprint}
	return encodeLeaf(logged, index, sp.precert(), b, chain), nil
}

func (s *logState) writeIssuers() error {
	for _, is := range append([]*issuer{s.auth.root}, issuersOf(s.auth)...) {
		if err := writeAtomic(filepath.Join(s.dir, "issuer", fmt.Sprintf("%x", is.fingerprint)), is.der); err != nil {
			return err
		}
	}
	return nil
}

func issuersOf(a *authority) []*issuer {
	out := make([]*issuer, 0, len(a.issuers))
	for _, is := range a.issuers {
		out = append(out, is)
	}
	return out
}

func (s *logState) flushTile(n uint64, data []byte, hashes [][32]byte, width int) error {
	if err := writeAtomic(dataPath(s.dir, n, width), data); err != nil {
		return err
	}
	if err := writeAtomic(hashPath(s.dir, n, width), joinHashes(hashes)); err != nil {
		return err
	}
	if width == tileWidth && !s.keepPartials {
		return s.dropPartials(n)
	}
	return nil
}

func (s *logState) dropPartials(n uint64) error {
	for _, p := range []string{dataPath(s.dir, n, 0), hashPath(s.dir, n, 0)} {
		if err := os.RemoveAll(p + ".p"); err != nil {
			return err
		}
	}
	return nil
}

func (s *logState) writeCheckpoint(size uint64, root [32]byte, at time.Time) error {
	cp, err := checkpointBytes(s.origin, size, root, s.key, at)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.dir, "checkpoint"), cp)
}
