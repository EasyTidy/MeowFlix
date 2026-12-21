package private

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	authVersion  = 1
	authFileName = "private.auth"
)

// authRecord is the on-disk content of private.auth. Password holds the
// encoded Argon2id hash (see HashPassword), never a plaintext password.
// On Windows the whole record is encrypted with DPAPI (CurrentUser) before it
// is written; see authfile_windows.go.
type authRecord struct {
	Version      int    `json:"version"`
	Password     string `json:"password,omitempty"`
	HelloEnabled bool   `json:"hello_enabled,omitempty"`
}

// authPath is the credential file inside the config directory.
func authPath(dir string) string { return filepath.Join(dir, authFileName) }

// loadAuth reads the credential record in dir. A missing or empty file is a
// valid empty record (no password, hello off); any other read/decrypt/parse
// failure is an error so a damaged file is not silently treated as "no lock".
func loadAuth(dir string) (*authRecord, error) {
	if dir == "" {
		return nil, errors.New("private: empty auth directory")
	}
	path := authPath(dir)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &authRecord{Version: authVersion}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("private: read auth file %q: %w", path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return &authRecord{Version: authVersion}, nil
	}
	plain, err := unprotectAuth(raw)
	if err != nil {
		return nil, fmt.Errorf("private: decrypt auth file %q: %w", path, err)
	}
	rec := &authRecord{}
	if err := json.Unmarshal(plain, rec); err != nil {
		return nil, fmt.Errorf("private: parse auth file %q: %w", path, err)
	}
	if rec.Version == 0 {
		rec.Version = authVersion
	}
	return rec, nil
}

// saveAuth encrypts and atomically writes rec to <dir>/private.auth via a
// temporary file in the same directory, so a crash never truncates it.
func saveAuth(dir string, rec *authRecord) error {
	if dir == "" {
		return errors.New("private: empty auth directory")
	}
	if rec.Version == 0 {
		rec.Version = authVersion
	}
	plain, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("private: encode auth record: %w", err)
	}
	data, err := protectAuth(plain)
	if err != nil {
		return fmt.Errorf("private: encrypt auth record: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("private: create auth dir %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "private.auth-*.tmp")
	if err != nil {
		return fmt.Errorf("private: create auth temp file: %w", err)
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		return fail(fmt.Errorf("private: chmod auth temp file: %w", err))
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(fmt.Errorf("private: write auth file: %w", err))
	}
	if err := tmp.Sync(); err != nil {
		return fail(fmt.Errorf("private: sync auth file: %w", err))
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("private: close auth file: %w", err)
	}
	if err := os.Rename(tmpName, authPath(dir)); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("private: replace auth file: %w", err)
	}
	return nil
}
