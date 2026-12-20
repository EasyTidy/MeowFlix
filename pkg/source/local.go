package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Local struct{ Root string }

func (l *Local) Type() string { return "local" }

func (l *Local) resolve(p string) (string, error) {
	clean, err := CleanPath(p)
	if err != nil {
		return "", err
	}
	rel := strings.TrimPrefix(clean, "/")
	full := filepath.Join(l.Root, filepath.FromSlash(rel))
	rootClean := filepath.Clean(l.Root)
	if full != rootClean && !strings.HasPrefix(full, rootClean+string(os.PathSeparator)) {
		return "", errors.New("source: path escapes root")
	}
	return full, nil
}

func (l *Local) Test(ctx context.Context) error {
	st, err := os.Stat(l.Root)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("local source root is not a directory: %s", l.Root)
	}
	return nil
}

func (l *Local) Stat(ctx context.Context, path string) (Entry, error) {
	full, err := l.resolve(path)
	if err != nil {
		return Entry{}, err
	}
	st, err := os.Stat(full)
	if err != nil {
		return Entry{}, err
	}
	clean, _ := CleanPath(path)
	return Entry{Path: clean, Name: st.Name(), IsDir: st.IsDir(), Size: st.Size(), ModTime: formatTime(st.ModTime())}, nil
}

func (l *Local) ReadDir(ctx context.Context, path string) ([]Entry, error) {
	full, err := l.resolve(path)
	if err != nil {
		return nil, err
	}
	des, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	base, _ := CleanPath(path)
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		info, err := de.Info()
		if err != nil {
			continue
		}
		out = append(out, Entry{
			Path: filepath.ToSlash(filepath.Join(base, de.Name())), Name: de.Name(),
			IsDir: de.IsDir(), Size: info.Size(), ModTime: formatTime(info.ModTime()),
		})
	}
	return out, nil
}

func (l *Local) OpenRange(ctx context.Context, path string, offset, length int64) (io.ReadCloser, int64, error) {
	full, err := l.resolve(path)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	if offset < 0 {
		offset = 0
	}
	if offset > st.Size() {
		f.Close()
		return nil, 0, io.EOF
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		f.Close()
		return nil, 0, err
	}
	if length <= 0 || offset+length > st.Size() {
		length = st.Size() - offset
	}
	return readCloser{Reader: io.LimitReader(f, length), Closer: f}, length, nil
}

func (l *Local) ReadFile(ctx context.Context, path string, maxBytes int64) ([]byte, error) {
	full, err := l.resolve(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxBytes))
}

type readCloser struct {
	io.Reader
	io.Closer
}
