// Does:  Reads the installed network table from a directory and replaces it with new bytes that parse.
// Holds: Every name is opened through a root on the directory, the file read is the regular file examined, and the table changes only by rename after Parse accepts the bytes.

package netmap

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"runtime"
)

const tempName = FileName + ".tmp"

func Open(dir string) (*Table, error) {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotInstalled
	}
	if err != nil {
		return nil, err
	}
	gz, err := readTable(root)
	closeErr := root.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return Parse(gz)
}

func readTable(root *os.Root) ([]byte, error) {
	info, err := root.Lstat(FileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotInstalled
	}
	if err != nil {
		return nil, err
	}
	if !safeFile(info) {
		return nil, ErrUnsafeFile
	}
	return readExamined(root, info)
}

// Why: Whoever can replace the file decides which network the tool names, and Windows mode bits carry no write permission for others.
func safeFile(info fs.FileInfo) bool {
	return info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0o022 == 0)
}

// Does:  Reads at most MaxTableBytes of the table, refusing a file that is no longer the one Lstat examined.
func readExamined(root *os.Root, examined fs.FileInfo) ([]byte, error) {
	f, err := root.Open(FileName)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	held, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(examined, held) {
		return nil, ErrUnsafeFile
	}
	gz, err := io.ReadAll(io.LimitReader(f, MaxTableBytes+1))
	if err != nil {
		return nil, err
	}
	if len(gz) > MaxTableBytes {
		return nil, ErrTooLarge
	}
	return gz, nil
}

func Install(dir string, gz []byte) (int, error) {
	t, err := Parse(gz)
	if err != nil {
		return 0, err
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	err = replaceTable(root, gz)
	closeErr := root.Close()
	if err != nil {
		return 0, err
	}
	if closeErr != nil {
		return 0, closeErr
	}
	return t.Rows(), nil
}

// Does:  Writes data to the one temporary name, synced, then renames it over the table, removing it on any error.
func replaceTable(root *os.Root, data []byte) error {
	// Why: A kill between write and rename leaves this one name behind, and an exclusive create would refuse it forever.
	if err := root.Remove(tempName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = writeSynced(f, data)
	if err == nil {
		err = root.Rename(tempName, FileName)
	}
	if err != nil {
		return errors.Join(err, root.Remove(tempName))
	}
	return nil
}

func writeSynced(f *os.File, data []byte) error {
	_, err := f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}
