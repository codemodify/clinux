// Package pin is a person's PIN for the lock screen (the owner, 2026-12-23): a few digits
// that unlock the screen while the session runs. The first login after a start still
// needs the password, which also opens the keyring. After MaxWrong wrong PINs in a row,
// only the password unlocks, and it lets the PIN work again.
//
// Settings (system-config's signin.go) sets and removes it; clinux-lock checks it. The
// file keeps a slow hash of it, never the PIN.
package pin

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// MaxWrong are the wrong PINs after which only the password unlocks.
const MaxWrong = 5

// rounds make each guess slow (about a fifth of a second).
const rounds = 600_000

// Kept is what the file holds.
type Kept struct {
	Salt   []byte `json:"salt"`
	Hash   []byte `json:"hash"`
	Rounds int    `json:"rounds"`
	Wrong  int    `json:"wrong,omitempty"`
}

// File is where it is kept: in the person's state folder, theirs alone.
func File() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(dir) {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "clinux", "pin")
}

// Valid says whether it can be a PIN: 4 to 12 digits.
func Valid(p string) bool {
	if len(p) < 4 || len(p) > 12 {
		return false
	}
	for _, c := range p {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// ErrNotValid is a PIN of other than 4 to 12 digits.
var ErrNotValid = errors.New("a PIN is 4 to 12 digits")

func hash(p, salt []byte, n int) ([]byte, error) {
	return pbkdf2.Key(sha256.New, string(p), salt, n, 32)
}

// Set keeps a new PIN.
func Set(p string) error {
	if !Valid(p) {
		return ErrNotValid
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	h, err := hash([]byte(p), salt, rounds)
	if err != nil {
		return err
	}
	return write(Kept{Salt: salt, Hash: h, Rounds: rounds})
}

// Remove takes it away.
func Remove() error {
	err := os.Remove(File())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Read is what is kept; ok is false with no PIN.
func Read() (k Kept, ok bool) {
	data, err := os.ReadFile(File())
	if err != nil || json.Unmarshal(data, &k) != nil || len(k.Hash) == 0 || len(k.Salt) == 0 || k.Rounds <= 0 {
		return Kept{}, false
	}
	return k, true
}

// Usable says whether a PIN can unlock now: there is one, and not too many were wrong.
func Usable() bool {
	k, ok := Read()
	return ok && k.Wrong < MaxWrong
}

// Check says whether it is the PIN. A wrong one counts; the right one clears the count.
// With no PIN, or after too many wrong, nothing matches.
func Check(p []byte) bool {
	k, ok := Read()
	if !ok || k.Wrong >= MaxWrong {
		return false
	}
	h, err := hash(p, k.Salt, k.Rounds)
	if err == nil && hmac.Equal(h, k.Hash) {
		if k.Wrong != 0 {
			k.Wrong = 0
			write(k)
		}
		return true
	}
	k.Wrong++
	write(k)
	return false
}

// Forgive clears the count of wrong PINs: the password was given.
func Forgive() {
	if k, ok := Read(); ok && k.Wrong != 0 {
		k.Wrong = 0
		write(k)
	}
}

func write(k Kept) error {
	data, err := json.Marshal(k)
	if err != nil {
		return err
	}
	name := File()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	tmp := name + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}
