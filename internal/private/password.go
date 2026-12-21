package private

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Password hashing parameters. They follow the OWASP-recommended Argon2id
// baseline (time=1, memory=64 MiB, threads=4, 32-byte key) and a 16-byte salt.
const (
	// MinPasswordLen is the shortest accepted password, counted in runes.
	MinPasswordLen = 6

	argonTime    = 1
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16

	// maxArgonMemory / maxArgonTime / maxArgonThreads / maxArgonKeyLen guard
	// VerifyPassword against absurd parameters in a tampered auth record that
	// would burn CPU or memory. A real record uses argonTime/argonThreads/
	// argonKeyLen and 64 MiB.
	maxArgonMemory  = 1024 * 1024 // KiB (1 GiB)
	maxArgonTime    = 10
	maxArgonThreads = 64
	maxArgonKeyLen  = 1024
)

var saltEncoding = base64.RawStdEncoding

// passwordHash is the JSON document stored (inside private.auth) for a
// password: {"algo":"argon2id","salt":"...","time":1,"memory":65536,
// "threads":4,"keyLen":32,"hash":"..."}.
type passwordHash struct {
	Algo    string `json:"algo"`
	Salt    string `json:"salt"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
	KeyLen  uint32 `json:"keyLen"`
	Hash    string `json:"hash"`
}

// HashPassword returns an Argon2id hash of pw encoded as a JSON document with
// its random salt and parameters. It never stores or returns the plaintext.
func HashPassword(pw string) (string, error) {
	if utf8.RuneCountInString(pw) < MinPasswordLen {
		return "", ErrWeakPassword
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("private: generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	raw, err := json.Marshal(passwordHash{
		Algo:    "argon2id",
		Salt:    saltEncoding.EncodeToString(salt),
		Time:    argonTime,
		Memory:  argonMemory,
		Threads: argonThreads,
		KeyLen:  argonKeyLen,
		Hash:    saltEncoding.EncodeToString(key),
	})
	if err != nil {
		return "", fmt.Errorf("private: encode password hash: %w", err)
	}
	return string(raw), nil
}

// VerifyPassword reports whether pw matches an encoded hash produced by
// HashPassword. An error is returned only when encoded is malformed or uses an
// unsupported algorithm/parameters.
func VerifyPassword(pw, encoded string) (bool, error) {
	var h passwordHash
	if err := json.Unmarshal([]byte(encoded), &h); err != nil {
		return false, fmt.Errorf("private: parse password hash: %w", err)
	}
	if h.Algo != "argon2id" {
		return false, fmt.Errorf("private: unsupported password hash algorithm %q", h.Algo)
	}
	if h.Time == 0 || h.Time > maxArgonTime ||
		h.Memory == 0 || h.Memory > maxArgonMemory ||
		h.Threads == 0 || h.Threads > maxArgonThreads ||
		h.KeyLen == 0 || h.KeyLen > maxArgonKeyLen {
		return false, errors.New("private: invalid password hash parameters")
	}
	salt, err := saltEncoding.DecodeString(h.Salt)
	if err != nil {
		return false, fmt.Errorf("private: decode password salt: %w", err)
	}
	want, err := saltEncoding.DecodeString(h.Hash)
	if err != nil {
		return false, fmt.Errorf("private: decode password hash: %w", err)
	}
	if len(want) != int(h.KeyLen) {
		return false, nil
	}
	got := argon2.IDKey([]byte(pw), salt, h.Time, h.Memory, h.Threads, h.KeyLen)
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
