//go:build !windows

package private

// Without DPAPI the credential record is written as a plain JSON file that
// only holds the Argon2id hash and the hello toggle, with 0600 permissions
// (see saveAuth). It contains no plaintext password.
func protectAuth(plain []byte) ([]byte, error) { return plain, nil }

func unprotectAuth(data []byte) ([]byte, error) { return data, nil }
