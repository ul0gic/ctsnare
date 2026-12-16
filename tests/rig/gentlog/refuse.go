// Does:  Writes the log shapes a reader must refuse: a tile that decodes to 1 GiB, a length prefix past the end, an oversize certificate and an inflated checkpoint.
// Holds: Each shape lives in its own new log directory; the honest entries around the bad one stay valid, so a refusal is the only difference.

package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxCertBytes = 1 << 19

func cmdRefuse(args []string) {
	fs := flag.NewFlagSet("refuse", flag.ExitOnError)
	dir, origin, seed, nowFlag, keep := commonFlags(fs)
	shape := fs.String("shape", "", "bomb, overrun, bigcert, badcert or inflated")
	name := fs.String("name", "fixture-ok.test", "name of the honest entries")
	claim := fs.Uint64("claim", 1_000_000_000, "tree size the inflated checkpoint claims")
	if err := fs.Parse(args); err != nil {
		fatal("%v", err)
	}
	if *dir == "" || *shape == "" {
		fatal("refuse: -dir and -shape are required")
	}
	if _, err := os.Stat(filepath.Join(*dir, "checkpoint")); err == nil {
		fatal("refuse: %s already holds a log", *dir)
	}
	now := nowFrom(*nowFlag)
	st, err := openLog(*dir, *origin, *seed, *keep)
	if err != nil {
		fatal("%v", err)
	}
	if err = writeShape(st, *shape, *name, *claim, now); err != nil {
		fatal("%v", err)
	}
	size, err := checkpointSize(*dir)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s shape %s, checkpoint size %d\n", *dir, *shape, size)
}

func writeShape(st *logState, shape, name string, claim uint64, now time.Time) error {
	good := entrySpec{Type: "x509", CN: name, IssuerOrg: "Fixture CA", IssuerCN: "Fixture CA R1", NotBefore: "now", Logged: "now"}
	switch shape {
	case "bomb":
		return shapeBomb(st, now)
	case "overrun":
		return shapeOverrun(st, good, now)
	case "bigcert":
		return shapeBigCert(st, good, now)
	case "badcert":
		return shapeBadCert(st, good, now)
	case "inflated":
		return shapeInflated(st, name, claim, now)
	}
	return fmt.Errorf("unknown shape %q", shape)
}

func shapeBomb(st *logState, now time.Time) error {
	path := dataPath(st.dir, 0, 0)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.Create(path) //nolint:gosec // path is under the log directory the operator named with -dir, not untrusted input
	if err != nil {
		return err
	}
	zw, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return err
	}
	zeros := make([]byte, 1<<20)
	for i := 0; i < 1024; i++ {
		if _, err := zw.Write(zeros); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return st.writeCheckpoint(tileWidth, sha256.Sum256(nil), now)
}

func oneEntry(st *logState, sp entrySpec, index uint64, now time.Time) (encoded, error) {
	b, err := st.auth.build(sp, index, now)
	if err != nil {
		return encoded{}, err
	}
	logged, err := sp.loggedMS(now)
	if err != nil {
		return encoded{}, err
	}
	return encodeLeaf(logged, index, sp.precert(), b, [][32]byte{b.issuer.fingerprint}), nil
}

func writePartial(st *logState, leaves []byte, hashed [][32]byte, now time.Time) error {
	if err := writeAtomic(dataPath(st.dir, 0, len(hashed)), leaves); err != nil {
		return err
	}
	return st.writeCheckpoint(uint64(len(hashed)), merkleRoot(hashed), now)
}

func shapeOverrun(st *logState, good entrySpec, now time.Time) error {
	e0, err := oneEntry(st, good, 0, now)
	if err != nil {
		return err
	}
	var bad []byte
	bad = binary.BigEndian.AppendUint64(bad, uint64(now.UnixMilli()))
	bad = binary.BigEndian.AppendUint16(bad, 0)
	bad = put3(bad, 0x0fffff)
	bad = append(bad, make([]byte, 64)...)
	return writePartial(st, append(e0.leaf, bad...), [][32]byte{leafHash(e0.hashed), sha256.Sum256(bad)}, now)
}

func shapeBigCert(st *logState, good entrySpec, now time.Time) error {
	big := good
	big.CN = "big-" + good.CN
	big.PadToBytes = maxCertBytes + 1
	e0, err := oneEntry(st, big, 0, now)
	if err != nil {
		return err
	}
	e1, err := oneEntry(st, good, 1, now)
	if err != nil {
		return err
	}
	return writePartial(st, append(e0.leaf, e1.leaf...), [][32]byte{leafHash(e0.hashed), leafHash(e1.hashed)}, now)
}

func shapeBadCert(st *logState, good entrySpec, now time.Time) error {
	e0, err := oneEntry(st, good, 0, now)
	if err != nil {
		return err
	}
	junk := append([]byte{0x30, 0x82, 0x00, 0x20}, make([]byte, 32)...)
	is, err := st.auth.issuerFor(good.IssuerOrg, good.IssuerCN)
	if err != nil {
		return err
	}
	e1 := encodeLeaf(uint64(now.UnixMilli()), 1, false, built{der: junk, issuer: is}, nil)
	return writePartial(st, append(e0.leaf, e1.leaf...), [][32]byte{leafHash(e0.hashed), leafHash(e1.hashed)}, now)
}

func shapeInflated(st *logState, name string, claim uint64, now time.Time) error {
	var specs []entrySpec
	for i := 0; i < tileWidth; i++ {
		specs = append(specs, entrySpec{
			Type: "x509", CN: strings.Replace(name, ".test", fmt.Sprintf("-%03d.test", i), 1),
			IssuerOrg: "Fixture CA", IssuerCN: "Fixture CA R1", NotBefore: "now", Logged: "now",
		})
	}
	if err := st.append(specs, now); err != nil {
		return err
	}
	hashes, err := loadHashes(st.dir, tileWidth)
	if err != nil {
		return err
	}
	return st.writeCheckpoint(claim, merkleRoot(hashes), now)
}
