// Does:  Keeps read page bodies as gzip files named by their SHA-256 in one capped folder, and reads them back.
// Holds: Every file operation goes through a handle on the folder, and no read returns bytes past MaxPageBytes or off their hash.

package pagestore

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	MaxPageBytes         = 1 << 20
	DefaultMaxStoreBytes = 2 << 30
	MaxStoreFiles        = 200000
	DirName              = "pages"
)

const (
	hashLen    = 64
	pageSuffix = ".txt.gz"
	tempSuffix = ".tmp"
	// Why: A younger temporary file may be another process's write still in progress.
	staleTemp = time.Hour
)

var (
	ErrUnsafeDir = errors.New("page store folder is a link, not a directory, or writable by group or others")
	ErrBadName   = errors.New("page name is not 64 lower-case hex characters")
	ErrNotOnDisk = errors.New("page not on disk")
	ErrAltered   = errors.New("page file altered since it was saved")
	ErrTooLarge  = errors.New("page body over the page limit")

	errNotRegular = errors.New("page path holds something other than a folder and a regular file")
)

type Stats struct {
	Files    int
	Bytes    int64
	MaxBytes int64
}

type Store struct {
	dir      string
	root     *os.Root
	maxBytes int64

	mu     sync.Mutex
	walked bool
	files  int
	bytes  int64
}

// Does:  Creates or checks the folder and holds a handle on it; reads no file and walks nothing.
func Open(dir string, maxBytes int64) (*Store, error) {
	root, err := openDir(dir)
	if err != nil {
		return nil, err
	}
	return &Store{dir: dir, root: root, maxBytes: maxBytes}, nil
}

// Does:  Walks the folder once, at the first use of the totals: counts page files and removes stale temporary files.
// Holds: The totals are set only by a walk that finished; a failed walk leaves them unset, so the next call walks again.
func (s *Store) loadTotals() error {
	if s.walked {
		return nil
	}
	var files int
	var bytes int64
	staleBefore := time.Now().Add(-staleTemp)
	err := s.walk(func(name string, page bool, info fs.FileInfo) error {
		if page {
			files++
			bytes += info.Size()
			return nil
		}
		if info.ModTime().Before(staleBefore) {
			return s.dropStale(name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.walked, s.files, s.bytes = true, files, bytes
	return nil
}

// Does:  Creates and examines dir through a handle on its parent, then opens a handle on dir itself from that one.
func openDir(dir string) (*os.Root, error) {
	dir = filepath.Clean(dir)
	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return nil, err
	}
	root, err := openChild(parent, filepath.Base(dir))
	cerr := parent.Close()
	if err == nil && cerr != nil {
		return nil, errors.Join(cerr, root.Close())
	}
	return root, errors.Join(err, cerr)
}

// Does:  Opens the folder name under parent, creating it 0700 when missing, refusing a link, a non-directory or one others can write.
// Holds: The folder returned is the folder Lstat examined, or nothing is returned.
func openChild(parent *os.Root, name string) (*os.Root, error) {
	if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrUnsafeDir
	}
	// Why: On Windows the mode comes only from the read-only attribute and says nothing about other users.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o022 != 0 {
		return nil, ErrUnsafeDir
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	held, err := root.Stat(".")
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	// Why: OpenRoot follows a link, so a folder swapped in after Lstat is refused here.
	if !os.SameFile(info, held) {
		return nil, errors.Join(ErrUnsafeDir, root.Close())
	}
	return root, nil
}

// Does:  Saves body under its hash unless the file exists (then its time is set to now) or a cap would be passed.
// Holds: A file at a page name is whole or absent: it appears only by rename after its bytes are synced.
func (s *Store) Put(body []byte) (hash string, saved bool, err error) {
	sum := sha256.Sum256(body)
	hash = hex.EncodeToString(sum[:])
	if len(body) > MaxPageBytes {
		return hash, false, ErrTooLarge
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err = s.loadTotals(); err != nil {
		return hash, false, err
	}
	exists, err := s.touch(hash)
	if err != nil || exists {
		return hash, exists, err
	}
	if s.files >= MaxStoreFiles {
		return hash, false, nil
	}
	data, err := compress(body)
	if err != nil {
		return hash, false, err
	}
	if s.bytes+int64(len(data)) > s.maxBytes {
		return hash, false, nil
	}
	if err = s.writeNew(hash, data); err != nil {
		return hash, false, err
	}
	s.files++
	s.bytes += int64(len(data))
	return hash, true, nil
}

// Does:  Returns the body stored under hash after decoding at most MaxPageBytes plus one byte and checking its hash.
func (s *Store) Get(hash string) ([]byte, error) {
	if !isHash(hash) {
		return nil, ErrBadName
	}
	f, err := s.openPage(hash)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, decodeError(err)
	}
	body, err := io.ReadAll(io.LimitReader(zr, MaxPageBytes+1))
	if err != nil {
		return nil, decodeError(err)
	}
	if len(body) > MaxPageBytes {
		return nil, ErrAltered
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != hash {
		return nil, ErrAltered
	}
	return body, nil
}

// Does:  Opens the page file for reading, refusing unread anything at its name that is not a plain folder and file.
func (s *Store) openPage(hash string) (*os.File, error) {
	info, err := s.lookPage(hash)
	if errors.Is(err, errNotRegular) {
		return nil, ErrAltered
	}
	if err != nil {
		return nil, err
	}
	f, err := s.root.Open(pageName(hash))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotOnDisk
	}
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	// Why: The name could be swapped for a link between Lstat and Open; the file read must be the one Lstat saw.
	if !os.SameFile(info, opened) {
		return nil, errors.Join(ErrAltered, f.Close())
	}
	return f, nil
}

func (s *Store) Has(hash string) bool {
	if !isHash(hash) {
		return false
	}
	_, err := s.lookPage(hash)
	return err == nil
}

// Does:  Returns where the page with this hash is or would be, or an empty string when hash is not a page name.
func (s *Store) Path(hash string) string {
	if !isHash(hash) {
		return ""
	}
	return filepath.Join(s.dir, pageName(hash))
}

func (s *Store) Stats() (Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadTotals(); err != nil {
		return Stats{}, err
	}
	return Stats{Files: s.files, Bytes: s.bytes, MaxBytes: s.maxBytes}, nil
}

// Does:  Reports whether the next page may be refused: the file cap is reached or less than MaxPageBytes of room is left.
func (st Stats) Full() bool {
	return st.Files >= MaxStoreFiles || st.MaxBytes-st.Bytes < MaxPageBytes
}

func (s *Store) Close() error {
	return s.root.Close()
}

func (s *Store) Prune(before time.Time) (files int, bytes int64, err error) {
	return s.remove(func(info fs.FileInfo) bool { return info.ModTime().Before(before) })
}

func (s *Store) RemoveAll() error {
	_, _, err := s.remove(func(fs.FileInfo) bool { return true })
	return err
}

// Does:  Deletes the page files match accepts and lowers the totals by what was deleted.
func (s *Store) remove(match func(fs.FileInfo) bool) (files int, bytes int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.walk(func(name string, page bool, info fs.FileInfo) error {
		if !page || !match(info) {
			return nil
		}
		if rerr := s.removeIfPresent(name); rerr != nil {
			return rerr
		}
		files++
		bytes += info.Size()
		return nil
	})
	// Why: Another process may add files after the walk, so a removal can exceed the total.
	s.files = max(s.files-files, 0)
	s.bytes = max(s.bytes-bytes, 0)
	return files, bytes, err
}

// Does:  Calls fn for each regular file this store names (a page or a temporary file) in its two-hex subfolders.
// Holds: Only entries named by this store reach fn; links, other names and deeper folders are never visited.
func (s *Store) walk(fn func(name string, page bool, info fs.FileInfo) error) error {
	top, err := s.readDir(".")
	if err != nil {
		return err
	}
	for _, shard := range top {
		if !shard.IsDir() || !isShard(shard.Name()) {
			continue
		}
		if err := s.walkShard(shard.Name(), fn); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) walkShard(shard string, fn func(name string, page bool, info fs.FileInfo) error) error {
	entries, err := s.readDir(shard)
	if err != nil {
		return err
	}
	for _, e := range entries {
		page := isPageName(shard, e.Name())
		if !e.Type().IsRegular() || (!page && !isTempName(shard, e.Name())) {
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := fn(filepath.Join(shard, e.Name()), page, info); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) readDir(name string) ([]fs.DirEntry, error) {
	f, err := s.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// Does:  Returns the page file's own information: ErrNotOnDisk when absent, errNotRegular when its folder or it is not plain.
func (s *Store) lookPage(hash string) (fs.FileInfo, error) {
	shard, err := s.lstat(hash[:2])
	if err != nil {
		return nil, err
	}
	if !shard.IsDir() {
		return nil, errNotRegular
	}
	info, err := s.lstat(pageName(hash))
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	return info, nil
}

func (s *Store) lstat(name string) (fs.FileInfo, error) {
	info, err := s.root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotOnDisk
	}
	return info, err
}

// Does:  Sets the modification time of an existing page file to now; reports false when no file is there.
func (s *Store) touch(hash string) (bool, error) {
	_, err := s.lookPage(hash)
	if errors.Is(err, ErrNotOnDisk) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := time.Now()
	if err := s.root.Chtimes(pageName(hash), now, now); err != nil {
		return false, err
	}
	return true, nil
}

// Does:  Writes data to a new temporary file beside the page name, syncs it and renames it into place; removes it on failure.
func (s *Store) writeNew(hash string, data []byte) error {
	if err := s.root.Mkdir(hash[:2], 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	tmp := filepath.Join(hash[:2], hash+"."+rand.Text()+tempSuffix)
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.root.Rename(tmp, pageName(hash))
	}
	if err != nil {
		if rerr := s.removeIfPresent(tmp); rerr != nil {
			return errors.Join(err, rerr)
		}
	}
	return err
}

// Does:  Removes a stale temporary file; one the folder does not let it remove is left for the next Open.
func (s *Store) dropStale(name string) error {
	err := s.root.Remove(name)
	// Why: A store on read-only media or in a read-only folder still opens for reading.
	if err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
		return nil
	}
	return err
}

func (s *Store) removeIfPresent(name string) error {
	if err := s.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Holds: The gzip header carries no file name and no time, since the writer's header is left zero.
func compress(body []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(body); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Does:  Maps a decoding failure to ErrAltered and passes any other read error through unchanged.
func decodeError(err error) error {
	var corrupt flate.CorruptInputError
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, gzip.ErrHeader) || errors.Is(err, gzip.ErrChecksum) || errors.As(err, &corrupt) {
		return ErrAltered
	}
	return err
}

func pageName(hash string) string {
	return filepath.Join(hash[:2], hash+pageSuffix)
}

func isHash(s string) bool {
	return len(s) == hashLen && isLowerHex(s)
}

func isShard(name string) bool {
	return len(name) == 2 && isLowerHex(name)
}

func isLowerHex(s string) bool {
	for i := range len(s) {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func isPageName(shard, name string) bool {
	hash, ok := strings.CutSuffix(name, pageSuffix)
	return ok && isHash(hash) && hash[:2] == shard
}

// Does:  Reports whether name is this store's temporary form, <hash>.<base32 text>.tmp, for a hash under shard.
func isTempName(shard, name string) bool {
	rest, ok := strings.CutSuffix(name, tempSuffix)
	if !ok || len(rest) < hashLen+2 || rest[hashLen] != '.' || !isHash(rest[:hashLen]) || rest[:2] != shard {
		return false
	}
	return isBase32(rest[hashLen+1:])
}

func isBase32(s string) bool {
	for i := range len(s) {
		c := s[i]
		if (c < 'A' || c > 'Z') && (c < '2' || c > '7') {
			return false
		}
	}
	return true
}
