package entries

import (
	"github.com/codemodify/clinux/window-manager/internal/talk"

	"os"
	"path/filepath"
	"slices"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestApps(t *testing.T) {
	home, system := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_DATA_DIRS", system)
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	apps := filepath.Join(system, "applications")
	write(t, apps+"/org.example.Text.desktop", "[Desktop Entry]\nType=Application\nName=Text Editor\nName[de]=Schreiber\nGenericName=Editor\nKeywords=write;note;\nIcon=text\nExec=sh -c \"echo \\\\\"a b\\\\\" %% \" %U --name %c\n[Desktop Action new]\nName=No\nExec=no\n")
	write(t, apps+"/hidden.desktop", "[Desktop Entry]\nType=Application\nName=Hidden\nExec=x\nNoDisplay=true\n")
	write(t, apps+"/gnome.desktop", "[Desktop Entry]\nType=Application\nName=Other\nExec=x\nOnlyShowIn=GNOME;\n")
	write(t, apps+"/kde/top.desktop", "[Desktop Entry]\nType=Application\nName=Top\nExec=top\nTerminal=true\nPath=/tmp\n")
	write(t, apps+"/mine.desktop", "[Desktop Entry]\nType=Application\nName=Theirs\nExec=x\n")
	write(t, apps+"/cups.desktop", "[Desktop Entry]\nType=Application\nName=Manage Printing\nExec=xdg-open http://localhost:631/\n")
	write(t, filepath.Join(system, "clinux/hidden-apps"), "# done in Settings\ncups.desktop\n")
	write(t, filepath.Join(home, "applications/mine.desktop"), "[Desktop Entry]\nType=Application\nName=Mine\nExec=x\n")
	all := Apps()
	var names []string
	for _, a := range all {
		names = append(names, a.ID+"="+a.Name)
	}
	if want := []string{"mine=Mine", "org.example.Text=Schreiber", "kde-top=Top"}; !slices.Equal(names, want) {
		t.Fatalf("apps %v, want %v", names, want)
	}
	if want := []string{"sh", "-c", `echo "a b" % `, "--name", "Schreiber"}; !slices.Equal(all[1].Command(), want) {
		t.Errorf("command %q, want %q", all[1].Command(), want)
	}
	if want := all[1].Command(); !slices.Equal(all[1].NewWindowCommand(), want) {
		t.Errorf("new window %q, want %q", all[1].NewWindowCommand(), want)
	}
	if want := []string{talk.Terminal, "--title", "Top", "env", "-C", "/tmp", "top"}; !slices.Equal(all[2].Command(), want) {
		t.Errorf("command %q, want %q", all[2].Command(), want)
	}
	for window, want := range map[string]string{"org.example.text": "org.example.Text", "Text": "org.example.Text", "kde-top": "kde-top", "none": ""} {
		got := ""
		if a := Of(all, window); a != nil {
			got = a.ID
		}
		if got != want {
			t.Errorf("window %q is of %q, want %q", window, got, want)
		}
	}
	for typed, want := range map[string]string{"schr": "org.example.Text", "note": "org.example.Text", "edi": "org.example.Text", "t": "kde-top", "zz": ""} {
		got := ""
		if found := Find(all, typed, nil); len(found) > 0 {
			got = found[0].ID
		}
		if got != want {
			t.Errorf("typed %q: %q, want %q", typed, got, want)
		}
	}
	if found := Find(all, "", map[string]int{"kde-top": 3}); len(found) != 3 || found[0].ID != "kde-top" {
		t.Errorf("the app used most is not first: %v", found)
	}
}

func TestIcons(t *testing.T) {
	home, system := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_DATA_DIRS", system)
	for _, f := range []string{"icons/hicolor/48x48/apps/a.png", "icons/hicolor/256x256/apps/a.png", "icons/hicolor/512x512/apps/a.png",
		"icons/hicolor/64x64/apps/b.png", "icons/hicolor/scalable/apps/b.svg", "icons/Adwaita/scalable/apps/b.svg",
		"icons/Adwaita/symbolic/status/sound-high-symbolic.svg", "pixmaps/c.png", "pixmaps/a.png"} {
		write(t, filepath.Join(system, f), "x")
	}
	i := FindIcons()
	for name, want := range map[string]string{"a": "icons/hicolor/256x256/apps/a.png", "b": "icons/hicolor/scalable/apps/b.svg", "c": "pixmaps/c.png",
		"c.png": "pixmaps/c.png", "sound-high": "icons/Adwaita/symbolic/status/sound-high-symbolic.svg", "b-more": "icons/hicolor/scalable/apps/b.svg", "/nowhere/c.png": "pixmaps/c.png", "none": ""} {
		if want != "" {
			want = filepath.Join(system, want)
		}
		if got := i.File(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
}

func TestNewWindow(t *testing.T) {
	system := t.TempDir()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_DATA_DIRS", system)
	write(t, filepath.Join(system, "applications/files.desktop"), "[Desktop Entry]\nType=Application\nName=Files\nExec=files %F\nActions=new-window;home;\n[Desktop Action new-window]\nName=New Window\nExec=files --new-window\n[Desktop Action home]\nName=Home folder\nExec=files ~\n")
	apps := Apps()
	if len(apps) != 1 {
		t.Fatalf("apps %v", apps)
	}
	if want := []string{"files", "--new-window"}; !slices.Equal(apps[0].NewWindowCommand(), want) {
		t.Errorf("new window %q, want %q", apps[0].NewWindowCommand(), want)
	}
	if a := apps[0].Actions; len(a) != 1 || a[0].Name != "Home folder" || !slices.Equal(apps[0].ActionCommand(a[0]), []string{"files", "~"}) {
		t.Errorf("actions %+v", a)
	}
	if want := []string{"files"}; !slices.Equal(apps[0].Command(), want) {
		t.Errorf("command %q, want %q", apps[0].Command(), want)
	}
}

func TestOfAStoresApp(t *testing.T) {
	apps := []App{{ID: "system-sandbox.apps.appkatalog-codemodify.net-office-calculator", Class: "appkatalog-codemodify.net-office-calculator", Name: "Calculator", Exec: []string{"system-sandbox"}}}
	if a := Of(apps, "office-calculator"); a == nil || a.Name != "Calculator" {
		t.Errorf("the calculator's window is of %v", a)
	}
	if a := Of(apps, "calculator"); a == nil {
		t.Errorf("a window named for the last word is of no app")
	}
	if a := Of(apps, "lator"); a != nil {
		t.Errorf("part of a word found %v", a)
	}
}

// Files open with an app where its command says, or at its end.
func TestOpenCommand(t *testing.T) {
	a := App{Name: "Painter", line: "painter %F --x", file: "/p.desktop"}
	if got := a.OpenCommand([]string{"/a.png", "/b.png"}); !slices.Equal(got, []string{"painter", "/a.png", "/b.png", "--x"}) {
		t.Error(got)
	}
	a = App{Name: "Plain", line: "plain --go"}
	if got := a.OpenCommand([]string{"/a"}); !slices.Equal(got, []string{"plain", "--go", "/a"}) {
		t.Error(got)
	}
}
