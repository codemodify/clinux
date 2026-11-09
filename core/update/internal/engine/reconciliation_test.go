package engine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

// These tests exercise actual durable JSON files while firmware writes remain
// injected. They model each cross-device commit boundary; they do not claim to
// simulate firmware or filesystem power-loss guarantees.
type recordedBoot struct {
	defaultID, oneShot string
	calls              []string
	failAt             int
}

func (b *recordedBoot) write(kind, id string) error {
	b.calls = append(b.calls, kind+":"+id)
	if b.failAt != 0 && len(b.calls) == b.failAt {
		return errors.New("injected firmware write failure")
	}
	if kind == "default" {
		b.defaultID = id
	} else {
		b.oneShot = id
	}
	return nil
}
func (b *recordedBoot) setOneShot(id string) error { return b.write("one-shot", id) }
func (b *recordedBoot) setDefault(id string) error { return b.write("default", id) }

func reconciliationFixture(t *testing.T) (Store, State, Deployment, Deployment, Deployment) {
	t.Helper()
	s, st, confirmed := testStore(t)
	previous := confirmed
	previous.ID, previous.Desktop = "earlier-desktop", "desktop-next"
	previous.Verified, previous.PhysicalHealthy = true, false
	target := Deployment{Schema: Schema, ID: "candidate", Core: "core-b", Slot: "b", PartUUID: "uuid-b", Verified: true}
	for _, d := range []Deployment{previous, target} {
		if err := s.put(d); err != nil {
			t.Fatal(err)
		}
	}
	return s, st, confirmed, previous, target
}

func mustJSON(t *testing.T, path string, value any) {
	t.Helper()
	if err := writeJSON(path, value); err != nil {
		t.Fatal(err)
	}
}
func mustSave(t *testing.T, s Store, st State) {
	t.Helper()
	if err := s.save(st); err != nil {
		t.Fatal(err)
	}
}
func requireState(t *testing.T, s Store, memory State, confirmed, pending, fallback, phase string) {
	t.Helper()
	onDisk, err := s.state()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(memory, onDisk) {
		t.Fatalf("memory/durable state differ: memory=%+v disk=%+v", memory, onDisk)
	}
	if onDisk.Confirmed != confirmed || onDisk.Pending != pending || onDisk.Fallback != fallback {
		t.Fatalf("unsafe selection: %+v; want confirmed=%s pending=%s fallback=%s", onDisk, confirmed, pending, fallback)
	}
	if phase != "" && (onDisk.Operation == nil || onDisk.Operation.Phase != phase) {
		t.Fatalf("operation=%+v, want phase %s", onDisk.Operation, phase)
	}
}
func requirePresence(t *testing.T, path string, want bool) {
	t.Helper()
	_, err := os.Stat(path)
	if want && err != nil {
		t.Fatalf("required recovery record %s: %v", path, err)
	}
	if !want && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale recovery record remains: %s (%v)", path, err)
	}
}
func requireTrial(t *testing.T, s Store, target, bootID string) {
	t.Helper()
	var trial trialRecord
	if err := readJSON(trialPath(s), &trial); err != nil {
		t.Fatal(err)
	}
	if trial.Target != target || trial.PreparedBootID != bootID {
		t.Fatalf("wrong trial boundary: %+v", trial)
	}
}

func TestParseLoaderDefaultRejectsMissingOrAmbiguousSelection(t *testing.T) {
	for _, test := range []struct {
		name string
		text string
		want string
		bad  bool
	}{
		{"normal", "default coda-generation.conf\ntimeout 3\neditor no\n", "coda-generation.conf", false},
		{"comment", "# generated\ndefault coda-generation.conf # retained\n", "coda-generation.conf", false},
		{"missing", "timeout 3\n", "", true},
		{"duplicate", "default one.conf\ndefault two.conf\n", "", true},
		{"extra-field", "default one.conf extra\n", "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseLoaderDefault([]byte(test.text))
			if test.bad && err == nil {
				t.Fatalf("accepted invalid loader config: %q", test.text)
			}
			if !test.bad && (err != nil || got != test.want) {
				t.Fatalf("default=%q err=%v, want %q", got, err, test.want)
			}
		})
	}
}

func TestPublishingCrashRestoresEarlierPendingDesktop(t *testing.T) {
	for _, scenario := range []struct{ name, running, bootID string }{
		{"same-boot-before-state-commit", "deployment-a", "prepare-boot"},
		{"reboot-returned-to-confirmed", "deployment-a", "later-boot"},
		{"earlier-one-shot-was-booted", "earlier-desktop", "earlier-trial-boot"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, st, confirmed, previous, target := reconciliationFixture(t)
			st.Pending, st.Fallback = previous.ID, confirmed.ID
			st.Operation = &Operation{ID: target.ID, Intent: "core", Phase: "publishing"}
			mustSave(t, s, st)
			mustJSON(t, journalPath(s), bootJournal{Kind: "publishing", Target: target.ID, Confirmed: confirmed.ID,
				PreviousPending: previous.ID, PreviousFallback: confirmed.ID, BootID: "prepare-boot"})
			mustJSON(t, trialPath(s), trialRecord{target.ID, "prepare-boot"})
			boot := &recordedBoot{defaultID: confirmed.ID, oneShot: target.ID}
			if err := reconcileSelection(s, &st, bootObservation{scenario.running, scenario.bootID, entryID(target.ID)}, boot); err != nil {
				t.Fatal(err)
			}
			requireState(t, s, st, confirmed.ID, previous.ID, confirmed.ID, "failed")
			requirePresence(t, journalPath(s), false)
			requireTrial(t, s, previous.ID, scenario.bootID)
			if boot.defaultID != confirmed.ID || boot.oneShot != previous.ID || !reflect.DeepEqual(boot.calls, []string{"one-shot:" + previous.ID}) {
				t.Fatalf("previous selection not restored: %+v", boot)
			}
			before := append([]string(nil), boot.calls...)
			if err := reconcileSelection(s, &st, bootObservation{scenario.running, scenario.bootID, entryID(previous.ID)}, boot); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, boot.calls) {
				t.Fatal("recovery is not idempotent")
			}
		})
	}
}

func TestPublishingCrashWithNoPreviousPendingClearsOneShot(t *testing.T) {
	s, st, confirmed, _, target := reconciliationFixture(t)
	st.Operation = &Operation{Phase: "publishing"}
	mustSave(t, s, st)
	mustJSON(t, journalPath(s), bootJournal{Kind: "publishing", Target: target.ID, Confirmed: confirmed.ID, BootID: "before"})
	mustJSON(t, trialPath(s), trialRecord{target.ID, "before"})
	boot := &recordedBoot{defaultID: confirmed.ID, oneShot: target.ID}
	if err := reconcileSelection(s, &st, bootObservation{confirmed.ID, "before", entryID(target.ID)}, boot); err != nil {
		t.Fatal(err)
	}
	requireState(t, s, st, confirmed.ID, "", "", "failed")
	requirePresence(t, trialPath(s), false)
	requirePresence(t, journalPath(s), false)
	if boot.defaultID != confirmed.ID || boot.oneShot != "" {
		t.Fatalf("unexpected firmware: %+v", boot)
	}
}

func TestPublishingCrashAdoptsAlreadyBootedVerifiedTargetForHealth(t *testing.T) {
	s, st, confirmed, previous, target := reconciliationFixture(t)
	st.Pending, st.Fallback = previous.ID, confirmed.ID
	st.Operation = &Operation{ID: target.ID, Phase: "publishing"}
	mustSave(t, s, st)
	mustJSON(t, journalPath(s), bootJournal{Kind: "publishing", Target: target.ID, Confirmed: confirmed.ID,
		PreviousPending: previous.ID, PreviousFallback: confirmed.ID, BootID: "prepare-boot"})
	boot := &recordedBoot{defaultID: confirmed.ID}
	if err := reconcileSelection(s, &st, bootObservation{target.ID, "trial-boot", ""}, boot); err != nil {
		t.Fatal(err)
	}
	requireState(t, s, st, confirmed.ID, target.ID, confirmed.ID, "scheduled")
	requireTrial(t, s, target.ID, "prepare-boot")
	requirePresence(t, journalPath(s), false)
	if len(boot.calls) != 0 {
		t.Fatal("unassessed trial was made the persistent default")
	}
	d, err := s.deployment(target.ID)
	if err != nil || d.PhysicalHealthy {
		t.Fatalf("recovery invented physical health: %+v %v", d, err)
	}
}

func TestScheduledCommitWithLeftoverPublishingJournal(t *testing.T) {
	s, st, confirmed, previous, target := reconciliationFixture(t)
	st.Pending, st.Fallback = target.ID, confirmed.ID
	st.Operation = &Operation{ID: target.ID, Phase: "scheduled"}
	mustSave(t, s, st)
	mustJSON(t, journalPath(s), bootJournal{Kind: "publishing", Target: target.ID, Confirmed: confirmed.ID,
		PreviousPending: previous.ID, PreviousFallback: confirmed.ID, BootID: "same-boot"})
	mustJSON(t, trialPath(s), trialRecord{target.ID, "same-boot"})
	boot := &recordedBoot{defaultID: confirmed.ID, oneShot: target.ID}
	if err := reconcileSelection(s, &st, bootObservation{confirmed.ID, "same-boot", entryID(target.ID)}, boot); err != nil {
		t.Fatal(err)
	}
	requireState(t, s, st, confirmed.ID, target.ID, confirmed.ID, "scheduled")
	requirePresence(t, journalPath(s), false)
	requireTrial(t, s, target.ID, "same-boot")
	if len(boot.calls) != 0 {
		t.Fatalf("committed selection was overwritten: %+v", boot)
	}
}

func TestConfirmingCrashBeforeAndAfterStateCommit(t *testing.T) {
	for _, scenario := range []struct {
		name                          string
		committed, returnedToFallback bool
	}{
		{"uncommitted-target-must-be-reassessed", false, false},
		{"uncommitted-fallback-retained", false, true},
		{"committed-target-restores-default-and-cleans-records", true, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, st, confirmed, _, target := reconciliationFixture(t)
			st.Pending, st.Fallback = target.ID, confirmed.ID
			st.Operation = &Operation{Phase: "confirming"}
			if scenario.committed {
				st.Confirmed, st.Pending, st.Operation.Phase = target.ID, "", "confirmed"
				target.PhysicalHealthy = true
				if err := s.put(target); err != nil {
					t.Fatal(err)
				}
			}
			mustSave(t, s, st)
			mustJSON(t, journalPath(s), bootJournal{Kind: "confirming", Target: target.ID, Confirmed: confirmed.ID,
				PreviousPending: target.ID, PreviousFallback: confirmed.ID, BootID: "first-trial"})
			mustJSON(t, trialPath(s), trialRecord{target.ID, "prepared"})
			boot := &recordedBoot{defaultID: target.ID}
			running := target.ID
			if scenario.returnedToFallback {
				running = confirmed.ID
			}
			if err := reconcileSelection(s, &st, bootObservation{running, "after-crash", ""}, boot); err != nil {
				t.Fatal(err)
			}
			switch {
			case scenario.committed:
				requireState(t, s, st, target.ID, "", confirmed.ID, "confirmed")
				requirePresence(t, journalPath(s), false)
				requirePresence(t, trialPath(s), false)
				if !reflect.DeepEqual(boot.calls, []string{"default:" + target.ID}) {
					t.Fatalf("committed recovery: %+v", boot)
				}
			case scenario.returnedToFallback:
				requireState(t, s, st, confirmed.ID, "", "", "failed")
				requirePresence(t, journalPath(s), false)
				requirePresence(t, trialPath(s), false)
				if !reflect.DeepEqual(boot.calls, []string{"default:" + confirmed.ID, "one-shot:"}) {
					t.Fatalf("fallback recovery: %+v", boot)
				}
			default:
				requireState(t, s, st, confirmed.ID, target.ID, confirmed.ID, "confirming")
				requirePresence(t, journalPath(s), true)
				requireTrial(t, s, target.ID, "prepared")
				if len(boot.calls) != 0 {
					t.Fatal("reconciliation promoted a target before reassessing health")
				}
			}
		})
	}
}

func TestPendingTrialConsumedVersusSameBootOrStillSelected(t *testing.T) {
	for _, scenario := range []struct {
		name, bootID, oneShot string
		consumed              bool
	}{
		{"same-boot-before-reboot", "prepared", entryID("candidate"), false},
		{"same-boot-selection-cleared-externally", "prepared", "", false},
		{"later-boot-still-has-trial-one-shot", "later", entryID("candidate"), false},
		{"later-boot-consumed-one-shot", "later", "", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, st, confirmed, _, target := reconciliationFixture(t)
			st.Pending, st.Fallback = target.ID, confirmed.ID
			st.Operation = &Operation{Phase: "scheduled"}
			mustSave(t, s, st)
			mustJSON(t, trialPath(s), trialRecord{target.ID, "prepared"})
			boot := &recordedBoot{defaultID: confirmed.ID}
			if err := reconcileSelection(s, &st, bootObservation{confirmed.ID, scenario.bootID, scenario.oneShot}, boot); err != nil {
				t.Fatal(err)
			}
			if scenario.consumed {
				requireState(t, s, st, confirmed.ID, "", "", "failed")
				requirePresence(t, trialPath(s), false)
			} else {
				requireState(t, s, st, confirmed.ID, target.ID, confirmed.ID, "scheduled")
				requireTrial(t, s, target.ID, "prepared")
			}
			if len(boot.calls) != 0 {
				t.Fatal("ordinary boot observation unexpectedly changed firmware")
			}
		})
	}
}

func TestUnverifiedOrMalformedJournalFailsWithoutMutation(t *testing.T) {
	for _, scenario := range []string{"unverified-target", "unknown-kind", "invalid-target-id", "missing-confirmed-id", "missing-boot-id"} {
		t.Run(scenario, func(t *testing.T) {
			s, st, confirmed, _, target := reconciliationFixture(t)
			j := bootJournal{Kind: "publishing", Target: target.ID, Confirmed: confirmed.ID, BootID: "prepared"}
			switch scenario {
			case "unverified-target":
				target.Verified = false
				if err := s.put(target); err != nil {
					t.Fatal(err)
				}
			case "unknown-kind":
				j.Kind = "guess-and-promote"
			case "invalid-target-id":
				j.Target = "../../escape"
			case "missing-confirmed-id":
				j.Confirmed = ""
			case "missing-boot-id":
				j.BootID = ""
			}
			mustJSON(t, journalPath(s), j)
			before, _ := os.ReadFile(filepath.Join(s.Root, "state.json"))
			boot := &recordedBoot{defaultID: confirmed.ID}
			if err := reconcileSelection(s, &st, bootObservation{target.ID, "trial", ""}, boot); err == nil {
				t.Fatal("unsafe journal accepted")
			}
			after, _ := os.ReadFile(filepath.Join(s.Root, "state.json"))
			if !bytes.Equal(before, after) || len(boot.calls) != 0 {
				t.Fatal("unsafe journal changed durable state/firmware")
			}
			requireState(t, s, st, confirmed.ID, "", "", "")
			requirePresence(t, journalPath(s), true)
		})
	}
}

func TestFirmwareFailureRetainsJournalAndCanBeRetried(t *testing.T) {
	for _, scenario := range []struct {
		name, kind string
		committed  bool
		failAt     int
	}{
		{"restore-earlier-one-shot", "publishing", false, 1},
		{"restore-confirmed-default", "confirming", false, 1},
		{"clear-one-shot-after-restoring-default", "confirming", false, 2},
		{"finish-committed-default", "confirming", true, 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, st, confirmed, previous, target := reconciliationFixture(t)
			st.Pending, st.Fallback = target.ID, confirmed.ID
			st.Operation = &Operation{Phase: scenario.kind}
			if scenario.kind == "publishing" {
				st.Pending = previous.ID
			}
			if scenario.committed {
				st.Confirmed, st.Pending, st.Operation.Phase = target.ID, "", "confirmed"
				target.PhysicalHealthy = true
				if err := s.put(target); err != nil {
					t.Fatal(err)
				}
			}
			mustSave(t, s, st)
			mustJSON(t, journalPath(s), bootJournal{Kind: scenario.kind, Target: target.ID, Confirmed: confirmed.ID,
				PreviousPending: previous.ID, PreviousFallback: confirmed.ID, BootID: "prepared"})
			mustJSON(t, trialPath(s), trialRecord{target.ID, "prepared"})
			before, _ := os.ReadFile(filepath.Join(s.Root, "state.json"))
			boot := &recordedBoot{defaultID: target.ID, oneShot: target.ID, failAt: scenario.failAt}
			o := bootObservation{confirmed.ID, "recovery", ""}
			if scenario.committed {
				o.Running = target.ID
			}
			if err := reconcileSelection(s, &st, o, boot); err == nil || !strings.Contains(err.Error(), "injected firmware") {
				t.Fatalf("expected firmware failure, got %v", err)
			}
			after, _ := os.ReadFile(filepath.Join(s.Root, "state.json"))
			if !bytes.Equal(before, after) {
				t.Fatal("failed firmware write committed state")
			}
			requirePresence(t, journalPath(s), true)
			requireTrial(t, s, target.ID, "prepared")
			boot.failAt = 0
			if err := reconcileSelection(s, &st, o, boot); err != nil {
				t.Fatal(err)
			}
			requirePresence(t, journalPath(s), false)
		})
	}
}

func TestCommittedStateCleansStaleTrialAfterJournalRemovalCrash(t *testing.T) {
	s, st, confirmed, _, target := reconciliationFixture(t)
	st.Confirmed, st.Fallback = target.ID, confirmed.ID
	st.Operation = &Operation{Phase: "confirmed"}
	mustSave(t, s, st)
	mustJSON(t, trialPath(s), trialRecord{target.ID, "previous-boot"})
	boot := &recordedBoot{defaultID: target.ID}
	if err := reconcileSelection(s, &st, bootObservation{target.ID, "current-boot", ""}, boot); err != nil {
		t.Fatal(err)
	}
	requireState(t, s, st, target.ID, "", confirmed.ID, "confirmed")
	requirePresence(t, trialPath(s), false)
	if len(boot.calls) != 0 {
		t.Fatal("stale marker cleanup changed committed firmware")
	}
}

func TestPendingRecordMismatchFailsClosed(t *testing.T) {
	for _, record := range []trialRecord{{"wrong-candidate", "prepared"}, {"candidate", ""}} {
		s, st, confirmed, _, target := reconciliationFixture(t)
		st.Pending, st.Fallback = target.ID, confirmed.ID
		mustSave(t, s, st)
		mustJSON(t, trialPath(s), record)
		boot := &recordedBoot{defaultID: confirmed.ID}
		if err := reconcileSelection(s, &st, bootObservation{confirmed.ID, "later", ""}, boot); err == nil {
			t.Fatal("mismatched trial record accepted")
		}
		requireState(t, s, st, confirmed.ID, target.ID, confirmed.ID, "")
		if len(boot.calls) != 0 {
			t.Fatal("corrupt trial record changed firmware")
		}
	}
}

func TestDecodeEFILoaderStringRejectsMalformedValues(t *testing.T) {
	encode := func(value string) []byte {
		out := []byte{7, 0, 0, 0} // efivarfs attributes precede the UTF-16 value.
		for _, word := range append(utf16.Encode([]rune(value)), 0) {
			out = binary.LittleEndian.AppendUint16(out, word)
		}
		return out
	}
	for _, value := range []string{"", "coda-candidate.conf", "unicode-🚀.conf"} {
		got, err := decodeEFILoaderString(encode(value))
		if err != nil || got != value {
			t.Fatalf("decode %q = %q, %v", value, got, err)
		}
	}
	for _, data := range [][]byte{nil, {7, 0, 0, 0}, {7, 0, 0, 0, 0}, {7, 0, 0, 0, 'x', 0}, make([]byte, 4098)} {
		if _, err := decodeEFILoaderString(data); err == nil {
			t.Fatalf("malformed EFI bytes accepted (length %d)", len(data))
		}
	}
}
