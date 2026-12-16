// Does:  Decides the log set of a run: the configured logs, or the newest log list held among the cache, the embedded snapshot and the network.
// Holds: A fetched or cached list is used only when its signature verifies under the embedded key and it is not older than the list held.

package loglist

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/fetch"
)

//go:embed embedded/log_list.json
var embeddedList []byte

//go:embed embedded/log_list_pubkey.pem
var embeddedKey []byte

const (
	sourceNetwork  = "network"
	sourceCache    = "cache"
	sourceEmbedded = "embedded"
	sourceConfig   = "config"

	cacheListFile = "log_list.json"
	cacheSigFile  = "log_list.sig"

	reasonSignature = "log list signature invalid"

	// Why: Chrome's CT log lists are updated daily (googlechrome.github.io/CertificateTransparency/log_lists.html).
	refreshAge = 24 * time.Hour
)

var sourceWords = map[string]string{
	sourceNetwork:  "fetched",
	sourceCache:    "cached",
	sourceEmbedded: "embedded",
}

var (
	errSignature    = errors.New("signature invalid")
	errTooLarge     = errors.New("file over limit")
	errCacheDamaged = errors.New("cached list without its signature")
)

type Result struct {
	Logs []domain.LogDescriptor

	// Does:  Counts the logs the selection rule passes before [logs] operators narrows them.
	Available int

	Source string

	ListTimestamp time.Time

	Warning string
}

type heldList struct {
	list   logList
	source string
}

func Load(ctx context.Context, cfg *config.Config, client *fetch.Client, cacheDir string, refresh bool) (Result, error) {
	if len(cfg.CTLogs) > 0 {
		logs := fromConfig(cfg.CTLogs)
		return Result{Logs: logs, Available: len(logs), Source: sourceConfig}, nil
	}
	key, err := parseKey(embeddedKey)
	if err != nil {
		return Result{}, fmt.Errorf("embedded log list key: %w", err)
	}
	snapshot, err := decodeList(embeddedList)
	if err != nil {
		return Result{}, fmt.Errorf("embedded log list: %w", err)
	}

	now := time.Now()
	held, reasons := cachedOrEmbedded(snapshot, key, cacheDir)
	if refresh || now.Sub(held.list.Timestamp) > refreshAge {
		next, reason := refreshed(ctx, client, cfg.Logs.ListURL, key, cacheDir, held)
		// Why: A fetched list has replaced the cache, so a fault of the cache no longer explains the list in use.
		if next.source == sourceNetwork {
			reasons = nil
		}
		if reason != "" {
			reasons = append(reasons, reason)
		}
		held = next
	}
	return selectLogs(held, reasons, cfg.Logs.Operators, now)
}

func cachedOrEmbedded(snapshot logList, key *rsa.PublicKey, dir string) (heldList, []string) {
	embedded := heldList{list: snapshot, source: sourceEmbedded}
	cached, err := readCache(dir, key)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return embedded, nil
	case errors.Is(err, errSignature):
		return embedded, []string{reasonSignature}
	case err != nil:
		return embedded, []string{"log list cache unreadable"}
	case cached.Timestamp.Before(snapshot.Timestamp):
		return embedded, nil
	default:
		return heldList{list: cached, source: sourceCache}, nil
	}
}

// Does:  Fetches the pair once and takes it when it verifies and is not older than the held list; a reason says why not, or that the cache was not saved.
func refreshed(ctx context.Context, client *fetch.Client, listURL string, key *rsa.PublicKey, cacheDir string, held heldList) (heldList, string) {
	data, sig, err := fetchPair(ctx, client, listURL)
	if err != nil {
		return held, "log list fetch failed: " + fetch.Classify(err)
	}
	fetched, err := verifiedList(key, data, sig)
	switch {
	case errors.Is(err, errSignature):
		return held, reasonSignature
	case err != nil:
		return held, "log list unreadable"
	case fetched.Timestamp.Before(held.list.Timestamp):
		return held, "log list older than the one held"
	}
	held = heldList{list: fetched, source: sourceNetwork}
	if err := writeCache(cacheDir, data, sig); err != nil {
		return held, "log list cache not saved"
	}
	return held, ""
}

func fetchPair(ctx context.Context, client *fetch.Client, listURL string) (data, sig []byte, err error) {
	data, err = client.Get(ctx, listURL, domain.MaxLogListBytes)
	if err != nil {
		return nil, nil, err
	}
	sig, err = client.Get(ctx, strings.TrimSuffix(listURL, ".json")+".sig", domain.MaxSignatureBytes)
	if err != nil {
		return nil, nil, err
	}
	return data, sig, nil
}

func selectLogs(held heldList, reasons, operators []string, now time.Time) (Result, error) {
	avail := available(held.list, now)
	logs := byOperator(avail, operators)
	days := max(int(now.Sub(held.list.Timestamp)/(24*time.Hour)), 0)
	list := fmt.Sprintf("%s list of %s (%d days old)", sourceWords[held.source], held.list.Timestamp.UTC().Format(time.DateOnly), days)
	why := strings.Join(reasons, ", ")
	if len(logs) == 0 {
		msg := "no log matches [logs] operators; the list has: " + operatorNames(avail)
		if len(avail) == 0 {
			msg = "the " + list + " has no log in service"
		}
		if why != "" {
			msg += "; " + why
		}
		return Result{}, errors.New(msg)
	}
	res := Result{Logs: logs, Available: len(avail), Source: held.source, ListTimestamp: held.list.Timestamp}
	if why != "" {
		res.Warning = why + "; using " + list
	}
	return res, nil
}

func parseKey(pemBytes []byte) (*rsa.PublicKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("no PEM block")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("not an RSA key")
	}
	return key, nil
}

func verifiedList(key *rsa.PublicKey, data, sig []byte) (logList, error) {
	digest := sha256.Sum256(data)
	// Why: Chrome names no padding scheme; the published signature verifies as RSA PKCS #1 v1.5 over SHA-256.
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return logList{}, errSignature
	}
	return decodeList(data)
}

func readCache(dir string, key *rsa.PublicKey) (logList, error) {
	data, err := readCapped(filepath.Join(dir, cacheListFile), domain.MaxLogListBytes)
	if err != nil {
		return logList{}, err
	}
	sig, err := readCapped(filepath.Join(dir, cacheSigFile), domain.MaxSignatureBytes)
	if err != nil {
		return logList{}, errCacheDamaged
	}
	return verifiedList(key, data, sig)
}

func readCapped(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // path is the operator's database directory joined with a fixed cache file name
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errTooLarge
	}
	return data, nil
}

func writeCache(dir string, data, sig []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Why: The list file is renamed last, so a cache that holds it also holds a signature file.
	if err := replaceFile(dir, cacheSigFile, sig); err != nil {
		return err
	}
	return replaceFile(dir, cacheListFile, data)
}

func replaceFile(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	if err := writeSynced(tmp, data); err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

func writeSynced(f *os.File, data []byte) error {
	_, err := f.Write(data)
	// Why: Synced before the rename, so a crash cannot leave a renamed empty file that reads as a forged list.
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}
