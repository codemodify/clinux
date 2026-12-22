package entries

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func openWorld(t *testing.T) (home, system, config string) {
	home, system, config = t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_DATA_DIRS", system)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(system, "xdg"))
	write(t, system+"/mime/globs2", "# made by a tool\n50:text/plain:*.txt\n50:image/png:*.png\n60:application/x-compressed-tar:*.tar.gz\n50:application/gzip:*.gz\n50:text/x-makefile:Makefile:cs\n")
	return
}

func TestType(t *testing.T) {
	_, _, _ = openWorld(t)
	dir := t.TempDir()
	write(t, dir+"/a.TXT", "x")
	write(t, dir+"/b.tar.gz", "x")
	write(t, dir+"/notes", "plain words\n")
	write(t, dir+"/blob", "\x00\x01\x02")
	write(t, dir+"/makefile", "\x00")
	for name, want := range map[string]string{"a.TXT": "text/plain", "b.tar.gz": "application/x-compressed-tar", "notes": "text/plain",
		"blob": "application/octet-stream", "makefile": "application/octet-stream", "": Folder} {
		if got := Type(filepath.Join(dir, name)); got != want {
			t.Errorf("%s: %s, not %s", name, got, want)
		}
	}
}

func TestDefault(t *testing.T) {
	home, system, config := openWorld(t)
	apps := filepath.Join(system, "applications")
	write(t, apps+"/viewer.desktop", "[Desktop Entry]\nType=Application\nName=Viewer\nExec=viewer --one %f\nMimeType=image/png;\n")
	write(t, apps+"/painter.desktop", "[Desktop Entry]\nType=Application\nName=Painter\nExec=painter %F --x\nMimeType=image/png;\n")
	write(t, apps+"/plain.desktop", "[Desktop Entry]\nType=Application\nName=Plain\nExec=plain\nNoDisplay=true\nMimeType=text/plain;\n")
	write(t, filepath.Join(home, "applications/vendor/web.desktop"), "[Desktop Entry]\nType=Application\nName=Web\nExec=web %u\n")
	// Any app that opens the type, when no list names one.
	if o, ok := Default("text/plain"); !ok || o.ID != "plain" {
		t.Fatal(o, ok)
	}
	if _, ok := Default("video/mp4"); ok {
		t.Fatal("an app for a type nobody opens")
	}
	// The system's default, the desktop's own over the common one, the person's over both.
	write(t, apps+"/mimeapps.list", "[Default Applications]\nimage/png=gone.desktop;viewer.desktop;\nx-scheme-handler/https=vendor-web.desktop\n")
	if o, _ := Default("image/png"); o.ID != "viewer" {
		t.Fatal(o)
	}
	write(t, apps+"/clinux-mimeapps.list", "[Default Applications]\nimage/png=painter.desktop\n")
	if o, _ := Default("image/png"); o.ID != "painter" {
		t.Fatal(o)
	}
	write(t, config+"/mimeapps.list", "[Removed Associations]\nimage/png=painter.desktop;\n")
	if o, _ := Default("image/png"); o.ID != "viewer" {
		t.Fatal("a removed app is the default:", o)
	}
	o, ok := Default("x-scheme-handler/https")
	if !ok || o.ID != "vendor-web" {
		t.Fatal(o, ok)
	}
	if c, err := o.Command("https://example.org/a b"); err != nil || !slices.Equal(c, []string{"web", "https://example.org/a b"}) {
		t.Fatal(c, err)
	}
	painter, _ := Default("image/png")
	painter.ID, painter.Path = "painter", apps+"/painter.desktop"
	if c, _ := painter.Command("/p/a.png"); !slices.Equal(c, []string{"painter", "/p/a.png", "--x"}) {
		t.Fatal(c)
	}
	plain, _ := Default("text/plain")
	if c, _ := plain.Command("/p/a.txt"); !slices.Equal(c, []string{"plain", "/p/a.txt"}) {
		t.Fatal("what to open is added when the app does not say where:", c)
	}
}

func TestSetDefault(t *testing.T) {
	_, system, config := openWorld(t)
	write(t, system+"/applications/viewer.desktop", "[Desktop Entry]\nType=Application\nName=Viewer\nExec=viewer\n")
	write(t, system+"/applications/painter.desktop", "[Desktop Entry]\nType=Application\nName=Painter\nExec=painter\n")
	write(t, config+"/mimeapps.list", "[Added Associations]\nimage/png=viewer.desktop;\n[Default Applications]\nimage/png=viewer.desktop;\ntext/plain=viewer.desktop;\n")
	if err := SetDefault("painter", "image/png", "image/jpeg"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(config + "/mimeapps.list")
	text := string(b)
	if strings.Count(text, "[Default Applications]") != 1 || !strings.Contains(text, "image/png=painter.desktop;") ||
		!strings.Contains(text, "image/jpeg=painter.desktop;") || !strings.Contains(text, "text/plain=viewer.desktop;") ||
		!strings.Contains(text, "[Added Associations]\nimage/png=viewer.desktop;") {
		t.Fatal(text)
	}
	if o, _ := Default("image/png"); o.ID != "painter" {
		t.Fatal(o)
	}
	os.Remove(config + "/mimeapps.list")
	if err := SetDefault("viewer", "inode/directory"); err != nil {
		t.Fatal(err)
	}
	if b, _ = os.ReadFile(config + "/mimeapps.list"); string(b) != "[Default Applications]\ninode/directory=viewer.desktop;\n" {
		t.Fatalf("%q", b)
	}
}

func TestOpenersAndChosen(t *testing.T) {
	_, system, _ := openWorld(t)
	apps := filepath.Join(system, "applications")
	write(t, apps+"/viewer.desktop", "[Desktop Entry]\nType=Application\nName=Viewer\nExec=viewer\nMimeType=image/png;\n")
	write(t, apps+"/painter.desktop", "[Desktop Entry]\nType=Application\nName=Art\nExec=painter\nMimeType=image/png;\n")
	write(t, apps+"/quiet.desktop", "[Desktop Entry]\nType=Application\nName=Quiet\nExec=quiet\nNoDisplay=true\nMimeType=image/png;\n")
	write(t, apps+"/files.desktop", "[Desktop Entry]\nType=Application\nName=Files\nExec=files\n")
	write(t, apps+"/mimeapps.list", "[Added Associations]\nimage/png=files.desktop;\n[Default Applications]\nimage/png=viewer.desktop\n")
	got := Openers("image/png")
	if len(got) != 3 || got[0] != (Named{"painter", "Art"}) || got[1].ID != "files" || got[2].ID != "viewer" {
		t.Fatal(got)
	}
	if _, ok := Chosen("image/png"); ok {
		t.Fatal("the system's default is not the person's choice")
	}
	if err := SetDefault("painter", "image/png"); err != nil {
		t.Fatal(err)
	}
	if o, ok := Chosen("image/png"); !ok || o.ID != "painter" {
		t.Fatal(o, ok)
	}
}
