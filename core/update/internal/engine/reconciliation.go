package engine

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// Firmware variables and data are separate durability domains. This journal is
// written before changing firmware, and retained until state.json is durable.
// A publishing crash either adopts the exact verified candidate already booted,
// or restores the selection which preceded that operation.
type bootJournal struct {
	Kind             string `json:"kind"`
	Target           string `json:"target"`
	Confirmed        string `json:"confirmed"`
	PreviousPending  string `json:"previous_pending,omitempty"`
	PreviousFallback string `json:"previous_fallback,omitempty"`
	BootID           string `json:"boot_id"`
}

type trialRecord struct {
	Target         string `json:"target"`
	PreparedBootID string `json:"prepared_boot_id"`
}

type bootObservation struct{ Running, BootID, OneShot string }
type bootSelection interface {
	setOneShot(string) error
	setDefault(string) error
}
type firmwareSelection struct{}

func entryID(id string) string {
	if id == "" {
		return ""
	}
	return "coda-" + id + ".conf"
}
func (firmwareSelection) setOneShot(id string) error {
	return run("bootctl", "--esp-path=/boot", "set-oneshot", entryID(id))
}
func (firmwareSelection) setDefault(id string) error {
	if err := idOK(id); err != nil {
		return err
	}
	if err := run("bootctl", "--esp-path=/boot", "set-default", entryID(id)); err != nil {
		return err
	}
	if err := durableWrite("/boot/loader/loader.conf", []byte("default "+entryID(id)+"\ntimeout 3\neditor no\n"), 0644); err != nil {
		return err
	}
	return run("sync", "-f", "/boot")
}

// efivarfs prefixes the UTF-16 Boot Loader Interface value with four attribute
// bytes. See https://systemd.io/BOOT_LOADER_INTERFACE/.
func decodeEFILoaderString(data []byte) (string, error) {
	if len(data) < 6 || len(data)%2 != 0 || len(data) > 4096 {
		return "", errors.New("invalid loader variable encoding")
	}
	var words []uint16
	for offset := 4; offset < len(data); offset += 2 {
		word := binary.LittleEndian.Uint16(data[offset : offset+2])
		if word == 0 {
			return string(utf16.Decode(words)), nil
		}
		words = append(words, word)
	}
	return "", errors.New("unterminated loader variable")
}

func readLoaderEntryVariable(name string) (string, error) {
	path := "/sys/firmware/efi/efivars/LoaderEntry" + name + "-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f"
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return decodeEFILoaderString(data)
}

func parseLoaderDefault(data []byte) (string, error) {
	if len(data) > 4096 {
		return "", errors.New("loader.conf is unexpectedly large")
	}
	var selected string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if fields[0] != "default" {
			continue
		}
		if len(fields) != 2 || selected != "" {
			return "", errors.New("loader.conf has an ambiguous default selection")
		}
		selected = fields[1]
	}
	if selected == "" {
		return "", errors.New("loader.conf has no default selection")
	}
	return selected, nil
}

func checkDefaultSelection(expected string) error {
	data, err := os.ReadFile("/boot/loader/loader.conf")
	if err != nil {
		return err
	}
	configured, err := parseLoaderDefault(data)
	if err != nil {
		return err
	}
	if configured != expected {
		return errors.New("loader.conf default differs from Coda's confirmed deployment")
	}
	firmware, err := readLoaderEntryVariable("Default")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if firmware != expected {
		return errors.New("firmware default differs from Coda's confirmed deployment")
	}
	return nil
}

func observeBoot() (bootObservation, error) {
	var o bootObservation
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return o, err
	}
	o.BootID = strings.TrimSpace(string(b))
	o.Running = cmdline()["coda.deployment"]
	if o.BootID == "" || o.Running == "" {
		return o, errors.New("Coda boot identity is unavailable")
	}
	o.OneShot, err = readLoaderEntryVariable("OneShot")
	if errors.Is(err, os.ErrNotExist) {
		return o, nil
	}
	if err != nil {
		return o, err
	}
	return o, nil
}

func removeDurable(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func journalPath(s Store) string { return filepath.Join(s.Root, "boot-transaction.json") }
func trialPath(s Store) string   { return filepath.Join(s.Root, "trial.json") }

func setOperationResult(st *State, phase, reason string) {
	if st.Operation == nil {
		st.Operation = &Operation{Intent: "boot"}
	}
	st.Operation.Phase, st.Operation.Error = phase, reason
}

func reconcileBoot(s Store, st *State) error {
	o, err := observeBoot()
	if err != nil {
		return err
	}
	if err := reconcileSelection(s, st, o, firmwareSelection{}); err != nil {
		return err
	}
	// A crash after the state commit may leave a trial marker in the entry.
	// Remove it only for a durably confirmed, physically assessed generation.
	if st.Pending == "" {
		d, err := s.deployment(st.Confirmed)
		if err != nil {
			return err
		}
		if d.PhysicalHealthy {
			path := filepath.Join("/boot/loader/entries", entryID(d.ID))
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if string(text) != entryText(d) {
				if err := writeBootEntry("/boot", d); err != nil {
					return err
				}
				return run("sync", "-f", "/boot")
			}
		}
	}
	return nil
}

// The caller holds the updater lock. In tests, bootSelection records firmware
// writes without touching the host; store writes use real fsync/rename paths.
func reconcileSelection(s Store, st *State, o bootObservation, boot bootSelection) error {
	var j bootJournal
	err := readJSON(journalPath(s), &j)
	if err == nil {
		for _, id := range []string{j.Target, j.Confirmed, j.PreviousPending, j.PreviousFallback} {
			if id != "" {
				if err := idOK(id); err != nil {
					return err
				}
			}
		}
		if j.Target == "" || j.Confirmed == "" || j.BootID == "" {
			return errors.New("incomplete boot transition journal")
		}
		d, err := s.deployment(j.Target)
		if err != nil {
			return err
		}
		if !d.Verified {
			return errors.New("boot journal references an unverified deployment")
		}
		switch j.Kind {
		case "publishing":
			if st.Pending == j.Target && st.Operation != nil && st.Operation.Phase == "scheduled" {
				// State reached its commit point before journal removal.
			} else if o.Running == j.Target {
				if st.Confirmed != j.Confirmed {
					return errors.New("confirmed deployment changed during publication")
				}
				st.Pending, st.Fallback = j.Target, j.Confirmed
				setOperationResult(st, "scheduled", "")
				if err := writeJSON(trialPath(s), trialRecord{j.Target, j.BootID}); err != nil {
					return err
				}
				if err := s.save(*st); err != nil {
					return err
				}
			} else {
				if st.Confirmed != j.Confirmed || (o.Running != j.Confirmed && o.Running != j.PreviousPending) {
					return errors.New("unexpected boot while recovering publication")
				}
				if err := boot.setOneShot(j.PreviousPending); err != nil {
					return err
				}
				st.Pending, st.Fallback = j.PreviousPending, j.PreviousFallback
				setOperationResult(st, "failed", "interrupted publication; restored previous boot selection")
				if st.Pending != "" {
					if err := writeJSON(trialPath(s), trialRecord{st.Pending, o.BootID}); err != nil {
						return err
					}
				} else if err := removeDurable(trialPath(s)); err != nil {
					return err
				}
				if err := s.save(*st); err != nil {
					return err
				}
			}
		case "confirming":
			if st.Confirmed == j.Target && st.Pending == "" {
				if err := boot.setDefault(j.Target); err != nil {
					return err
				}
				if err := removeDurable(trialPath(s)); err != nil {
					return err
				}
			} else if o.Running == j.Target && st.Pending == j.Target && st.Confirmed == j.Confirmed {
				// The health service must assess this boot before finishing. Keep
				// the journal, so another crash remains recoverable.
				return nil
			} else if o.Running == j.Confirmed && st.Confirmed == j.Confirmed {
				if err := boot.setDefault(j.Confirmed); err != nil {
					return err
				}
				if err := boot.setOneShot(""); err != nil {
					return err
				}
				st.Pending = ""
				if st.Fallback == st.Confirmed {
					st.Fallback = ""
				}
				setOperationResult(st, "failed", "confirmation interrupted; retained the running known-good system")
				if err := s.save(*st); err != nil {
					return err
				}
			} else {
				return errors.New("unexpected boot while recovering confirmation")
			}
		default:
			return errors.New("unknown boot transition journal")
		}
		if err := removeDurable(journalPath(s)); err != nil {
			return err
		}
		return reconcileSelection(s, st, o, boot)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if st.Operation != nil && st.Operation.Phase == "publishing" {
		setOperationResult(st, "failed", "interrupted before changing firmware boot selection")
		if err := s.save(*st); err != nil {
			return err
		}
	}
	if st.Pending == "" {
		return removeDurable(trialPath(s))
	}
	if o.Running == st.Pending {
		return nil
	}
	var trial trialRecord
	if err := readJSON(trialPath(s), &trial); err != nil {
		return fmt.Errorf("pending trial record: %w", err)
	}
	if trial.Target != st.Pending || trial.PreparedBootID == "" {
		return errors.New("pending trial identity does not match durable state")
	}
	if o.Running == st.Confirmed && o.BootID != trial.PreparedBootID && o.OneShot != entryID(st.Pending) {
		// One-shot was consumed but this boot returned to the confirmed system.
		// Do not keep retrying a failed candidate or block future updates forever.
		st.Pending = ""
		if st.Fallback == st.Confirmed {
			st.Fallback = ""
		}
		setOperationResult(st, "failed", "trial did not confirm; booted the previous known-good system")
		if err := s.save(*st); err != nil {
			return err
		}
		return removeDurable(trialPath(s))
	}
	return nil
}
