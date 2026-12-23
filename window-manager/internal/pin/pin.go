// Package pin is a person's PIN for the lock screen (the owner, 2026-12-23): a few digits
// that unlock the screen while the session runs. The first login after a start still
// needs the password, which also opens the keyring. After MaxWrong wrong PINs in a row,
// only the password unlocks, and it lets the PIN work again.
//
// Settings (system-config's signin.go) sets and removes it; clinux-lock checks it. The
// file keeps goframework's password hash of it (Argon2id, a PHC string), never the PIN.
package pin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	password "goframework.io/auth-password"
)

// MaxWrong are the wrong PINs after which only the password unlocks.
const MaxWrong = 5

// Kept is what the file holds.
type Kept struct {
	Hash  string `json:"hash"` // a PHC string
	Wrong int    `json:"wrong,omitempty"`
}

// hasher is the framework's at its default policy: Argon2id, 64 MiB, 3 passes.
func hasher() (*password.Hasher, error) { return password.New(password.Policy{}) }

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

// Set keeps a new PIN.
func Set(p string) error {
	if !Valid(p) {
		return ErrNotValid
	}
	h, err := hasher()
	if err != nil {
		return err
	}
	hash, err := h.Hash(context.Background(), p)
	if err != nil {
		return err
	}
	return write(Kept{Hash: hash})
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
	if err != nil || json.Unmarshal(data, &k) != nil || k.Hash == "" {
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
	h, err := hasher()
	if err != nil {
		return false
	}
	if ok, _, err := h.Verify(context.Background(), string(p), k.Hash); err == nil && ok {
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
