// Does:  Command gentlog builds and grows a static certificate transparency log on disk for the verification rig.
// Holds: Entry bytes follow the tile leaf layout of the static CT API byte for byte; nothing here reads product code or the network.

package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type entrySpec struct {
	Type       string   `json:"type"`
	CN         string   `json:"cn"`
	SANs       []string `json:"sans"`
	IssuerOrg  string   `json:"issuer_org"`
	IssuerCN   string   `json:"issuer_cn"`
	NotBefore  string   `json:"not_before"`
	NotAfter   string   `json:"not_after"`
	Logged     string   `json:"logged"`
	LoggedMS   *uint64  `json:"logged_ms"`
	PadToBytes int      `json:"pad_to_bytes"`
	SubjectKey string   `json:"subject_key"`
	// Does:  Issues the entry from a CA whose name holds only issuer_cn, since an empty issuer_org means the default one.
	NoIssuerOrg bool `json:"no_issuer_org"`
}

func (e entrySpec) precert() bool { return e.Type == "precert" }

func (e entrySpec) loggedMS(now time.Time) (uint64, error) {
	if e.LoggedMS != nil {
		return *e.LoggedMS, nil
	}
	t, err := parseTime(e.Logged, now)
	return uint64(t.UnixMilli()), err
}

func parseTime(s string, now time.Time) (time.Time, error) {
	if s == "" || s == "now" {
		return now, nil
	}
	if strings.HasPrefix(s, "now") {
		d, err := time.ParseDuration(strings.TrimPrefix(s, "now"))
		if err != nil {
			return time.Time{}, err
		}
		return now.Add(d), nil
	}
	return time.Parse(time.RFC3339, s)
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "gentlog: "+format+"\n", args...)
	os.Exit(1)
}

type stateFile struct {
	Seed   string `json:"seed"`
	Origin string `json:"origin"`
	Key    string `json:"log_key"`
}

func openLog(dir, origin, seed string, keep bool) (*logState, error) {
	st, err := loadState(filepath.Join(dir, ".gentlog.json"), origin, seed)
	if err != nil {
		return nil, err
	}
	der, err := hex.DecodeString(st.Key)
	if err != nil {
		return nil, err
	}
	lk, err := newLogKey(der)
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256([]byte(st.Seed))
	auth, err := newAuthority(h[:])
	if err != nil {
		return nil, err
	}
	return &logState{dir: dir, origin: st.Origin, key: lk, auth: auth, keepPartials: keep}, nil
}

// Does:  Reads the log's state file, or writes a new one with a fresh log key when there is none to read.
func loadState(path, origin, seed string) (stateFile, error) {
	var st stateFile
	if b, err := os.ReadFile(path); err == nil { //nolint:gosec // path is under the log directory the operator named with -dir, not untrusted input
		if err := json.Unmarshal(b, &st); err != nil {
			return stateFile{}, err
		}
		return st, nil
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return stateFile{}, err
	}
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return stateFile{}, err
	}
	st = stateFile{Seed: seed, Origin: origin, Key: hex.EncodeToString(der)}
	b, err := json.Marshal(st)
	if err != nil {
		return stateFile{}, err
	}
	return st, writeAtomic(path, b)
}

// Does:  Fills the spec's default type and issuer, refusing an entry that asks for no issuer organisation and names one.
func (e *entrySpec) fill() error {
	if e.Type == "" {
		e.Type = "x509"
	}
	if e.NoIssuerOrg && e.IssuerOrg != "" {
		return errors.New("no_issuer_org and issuer_org are both set")
	}
	if e.IssuerOrg == "" && !e.NoIssuerOrg {
		e.IssuerOrg = "Fixture CA"
	}
	if e.IssuerCN == "" {
		e.IssuerCN = "Fixture CA R1"
	}
	return nil
}

func readSpecs(path string) ([]entrySpec, error) {
	var r io.Reader = os.Stdin
	if path != "" && path != "-" {
		f, err := os.Open(path) //nolint:gosec // path is the spec file the operator named with -spec, not untrusted input
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	}
	var out []entrySpec
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e entrySpec
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, fmt.Errorf("spec line %q: %w", line, err)
		}
		if err := e.fill(); err != nil {
			return nil, fmt.Errorf("spec line %q: %w", line, err)
		}
		out = append(out, e)
	}
	return out, sc.Err()
}

func commonFlags(fs *flag.FlagSet) (dir, origin, seed, nowFlag *string, keep *bool) {
	dir = fs.String("dir", "", "log directory (the monitoring prefix)")
	origin = fs.String("origin", "log.fixture.test/2026h2", "checkpoint origin line, used when the log is created")
	seed = fs.String("seed", "fixture", "seed for every key, used when the log is created")
	nowFlag = fs.String("now", "", "RFC 3339 time standing for now (default: the clock)")
	keep = fs.Bool("keep-partials", false, "keep partial tiles once the full tile exists")
	return
}

func nowFrom(s string) time.Time {
	if s == "" {
		return time.Now().UTC().Truncate(time.Second)
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		fatal("-now: %v", err)
	}
	return t
}

func cmdAdd(args []string) {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	dir, origin, seed, nowFlag, keep := commonFlags(fs)
	spec := fs.String("spec", "-", "JSON lines of entry specs, or - for stdin")
	if err := fs.Parse(args); err != nil {
		fatal("%v", err)
	}
	if *dir == "" {
		fatal("add: -dir is required")
	}
	specs, err := readSpecs(*spec)
	if err != nil {
		fatal("%v", err)
	}
	st, err := openLog(*dir, *origin, *seed, *keep)
	if err != nil {
		fatal("%v", err)
	}
	if err = st.append(specs, nowFrom(*nowFlag)); err != nil {
		fatal("%v", err)
	}
	size, err := checkpointSize(*dir)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s size %d\n", *dir, size)
}

func cmdBurst(args []string) {
	fs := flag.NewFlagSet("burst", flag.ExitOnError)
	n := fs.Int("n", 8, "entries")
	template := fs.String("template", "burst-{n}.test", "name with {n} replaced by the zero-padded entry number")
	pad := fs.Int("pad", 2, "digits of {n}")
	first := fs.Int("first", 1, "first {n}")
	org := fs.String("issuer-org", "Fixture CA", "issuer organization")
	cn := fs.String("issuer-cn", "Fixture CA R1", "issuer CN")
	start := fs.String("start", "now", "notBefore of the first entry")
	step := fs.Duration("step", 10*time.Second, "notBefore step between entries")
	lag := fs.Duration("lag", 5*time.Second, "logged time minus notBefore")
	typ := fs.String("type", "x509", "x509 or precert")
	loggedMS := fs.String("logged-ms", "", "raw 64-bit entry time in milliseconds for every entry, overriding the logged time")
	daystamp := fs.Bool("daystamp", false, "stamp every notBefore at 00:00:00 UTC of the start day; entries are logged -step apart from the start")
	nowFlag := fs.String("now", "", "RFC 3339 time standing for now")
	if err := fs.Parse(args); err != nil {
		fatal("%v", err)
	}
	now := nowFrom(*nowFlag)
	t0, err := parseTime(*start, now)
	if err != nil {
		fatal("-start: %v", err)
	}
	enc := json.NewEncoder(os.Stdout)
	for i := 0; i < *n; i++ {
		name := strings.ReplaceAll(*template, "{n}", fmt.Sprintf("%0*d", *pad, *first+i))
		nb := t0.Add(time.Duration(i) * *step)
		logged := nb.Add(*lag)
		if *daystamp {
			logged = t0.Add(time.Duration(i) * *step)
			nb = time.Date(t0.Year(), t0.Month(), t0.Day(), 0, 0, 0, 0, time.UTC)
		}
		spec := entrySpec{
			Type: *typ, CN: name, SANs: []string{name}, IssuerOrg: *org, IssuerCN: *cn,
			NotBefore: nb.Format(time.RFC3339), Logged: logged.Format(time.RFC3339),
		}
		if *loggedMS != "" {
			v, err := strconv.ParseUint(*loggedMS, 10, 64)
			if err != nil {
				fatal("-logged-ms: %v", err)
			}
			spec.LoggedMS = &v
		}
		if err := enc.Encode(spec); err != nil {
			fatal("%v", err)
		}
	}
}

func cmdInfo(args []string) {
	fs := flag.NewFlagSet("info", flag.ExitOnError)
	dir := fs.String("dir", "", "log directory")
	if err := fs.Parse(args); err != nil {
		fatal("%v", err)
	}
	st, err := openLog(*dir, "", "", false)
	if err != nil {
		fatal("%v", err)
	}
	size, err := checkpointSize(*dir)
	if err != nil && !os.IsNotExist(err) {
		fatal("%v", err)
	}
	err = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"origin": st.origin, "size": size,
		"log_id": base64.StdEncoding.EncodeToString(st.key.logID[:]),
		"key":    base64.StdEncoding.EncodeToString(st.key.spki),
	})
	if err != nil {
		fatal("%v", err)
	}
}

func main() {
	if len(os.Args) < 2 {
		fatal("usage: gentlog add|burst|refuse|info [flags]")
	}
	switch os.Args[1] {
	case "add":
		cmdAdd(os.Args[2:])
	case "burst":
		cmdBurst(os.Args[2:])
	case "refuse":
		cmdRefuse(os.Args[2:])
	case "info":
		cmdInfo(os.Args[2:])
	default:
		fatal("unknown command %q", os.Args[1])
	}
}
