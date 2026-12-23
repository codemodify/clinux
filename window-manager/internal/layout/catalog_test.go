package layout

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/codemodify/clinux/window-manager/internal/link"
	"github.com/codemodify/clinux/window-manager/internal/talk"
)

// Every shortcut is in the catalog, and the catalog has no other.
func TestCatalogIsWhole(t *testing.T) {
	var have []string
	for k := range programs {
		have = append(have, k)
	}
	for k := range shell {
		have = append(have, k)
	}
	for k := range actions {
		have = append(have, k)
	}
	for i := range spaces {
		have = append(have, "Super+"+strconv.Itoa(i), "Super+Shift+"+strconv.Itoa(i))
	}
	var listed []string
	for _, b := range Catalog(nil) {
		listed = append(listed, b.Name)
		if n, ok := Normalize(b.Name); !ok || n != b.Name {
			t.Errorf("%s is written as %q", b.Name, n)
		}
		if b.Title == "" || b.Group == "" {
			t.Errorf("%s says nothing", b.Name)
		}
	}
	slices.Sort(have)
	slices.Sort(listed)
	if !slices.Equal(have, listed) {
		t.Fatalf("the shortcuts:\n%q\nthe catalog:\n%q", have, listed)
	}
	if _, _, err := Bound(nil); err != nil {
		t.Fatal("the desktop's own shortcuts clash:", err)
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"win + E": "Super+e", "Ctrl+Alt+T": "Ctrl+Alt+t", "shift+super+left": "Super+Shift+Left", "Super": "Super",
		"Super+PageUp": "Super+Prior", "super+f11": "Super+F11", "Super+,": "Super+comma", "Alt+Shift+Tab": "Alt+Shift+Tab",
		"XF86AudioMute": "XF86AudioMute", "Super+Enter": "Super+Return",
	} {
		if got, ok := Normalize(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "Super+", "Ctrl+Shift", "Super+e+f", "Super+nonsense", "Ctrl++"} {
		if got, ok := Normalize(bad); ok {
			t.Errorf("%q is read as %q", bad, got)
		}
	}
}

func TestChangedShortcuts(t *testing.T) {
	if _, _, err := Bound(&link.Keys{Changed: map[string]string{"Super+e": "Super+Return"}}); err == nil || !strings.Contains(err.Error(), "Super+Return is Terminal already") {
		t.Fatal("a clash:", err)
	}
	if _, _, err := Bound(&link.Keys{Changed: map[string]string{"Super+e": "Super+e+e"}}); err == nil {
		t.Fatal("keys that are not a shortcut")
	}
	if _, _, err := Bound(&link.Keys{Own: []link.OwnKey{{Title: "Notes", Keys: "Super+l", Command: []string{"notes"}}}}); err == nil || !strings.Contains(err.Error(), "Lock already") {
		t.Fatal("an own shortcut on the lock's keys:", err)
	}

	l := withStore(memory{})
	l.app(1, "clinux-terminal")
	l.Handle(link.Report{Keys: &link.Keys{Changed: map[string]string{"Super+e": "Super+x, Ctrl+Alt+f", "Super+q": ""},
		Own: []link.OwnKey{{Title: "Notes", Keys: "Super+Shift+n", Command: []string{"notes", "--new"}}}}})
	check(t, "files on other keys", l.Handle(link.Report{Key: "Super+x"}).Run, [][]string{{talk.FileExplorer}})
	check(t, "and on more", l.Handle(link.Report{Key: "Ctrl+Alt+f"}).Run, [][]string{{talk.FileExplorer}})
	check(t, "not on its old ones", len(l.Handle(link.Report{Key: "Super+e"}).Run), 0)
	check(t, "close is off", len(l.Handle(link.Report{Key: "Super+q"}).Close), 0)
	check(t, "one's own", l.Handle(link.Report{Key: "Super+Shift+n"}).Run, [][]string{{"notes", "--new"}})
	a := l.Handle(link.Report{Keys: &link.Keys{}})
	check(t, "the desktop's own again", slices.Contains(a.Shortcuts, "Super+e") && !slices.Contains(a.Shortcuts, "Super+x"), true)
}
