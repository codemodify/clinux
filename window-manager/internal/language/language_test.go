package language

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func put(t *testing.T, folder, name, text string) string {
	path := filepath.Join(folder, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMachine(t *testing.T) {
	dir := t.TempDir()
	m := ReadMachine(put(t, dir, "a", "# by systemd-localed\nKEYMAP=de\nXKBLAYOUT=de,us\nXKBMODEL=pc105\nXKBVARIANT=nodeadkeys,\nXKBOPTIONS=terminate:ctrl_alt_bksp\n"))
	if !slices.Equal(m.Layouts, []string{"de:nodeadkeys", "us"}) || m.Model != "pc105" || m.Options != "terminate:ctrl_alt_bksp" {
		t.Error(m)
	}
	for _, text := range []string{"", "XKBLAYOUT=\n", "XKBLAYOUT=\"a b\"\n"} {
		if m := ReadMachine(put(t, dir, "b", text)); !slices.Equal(m.Layouts, []string{"us"}) {
			t.Error(text, m)
		}
	}
	if m := ReadMachine(filepath.Join(dir, "none")); m.String() != "us" {
		t.Error(m)
	}
}

func TestAll(t *testing.T) {
	dir := t.TempDir()
	rules, methods := Rules, Methods
	defer func() { Rules, Methods = rules, methods }()
	Rules = put(t, dir, "evdev.lst", "! model\n  pc86            Generic 86-key PC\n\n! layout\n  us              English (US)\n  custom          A user-defined custom Layout\n  ru              Russian\n\n! variant\n  phonetic        ru: Russian (phonetic)\n\n! option\n  grp                  Switching to another layout\n")
	Methods = []string{dir}
	put(t, dir, "pinyin.conf", "[InputMethod]\nName=Pinyin\nName[zh_CN]=拼音\nIcon=fcitx-pinyin\nLangCode=zh_CN\nAddon=pinyin\n")
	put(t, dir, "bad name.conf", "[InputMethod]\nName=Bad\n")
	want := []Language{{"method:pinyin", "Chinese (Pinyin)"}, {"us", "English (US)"}, {"ru", "Russian"}, {"ru:phonetic", "Russian (phonetic)"}}
	if got := All(); !slices.Equal(got, want) {
		t.Error(got)
	}
	if Method("method:pinyin") != "pinyin" || Method("us") != "" {
		t.Error("methods are not told apart")
	}
}

func TestProfile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fcitx5")
	if err := Profile(dir, []string{"pinyin", "anthy"}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(dir, "profile"))
	if s := string(text); !strings.Contains(s, "DefaultIM=pinyin\n") || !strings.Contains(s, "[Groups/0/Items/2]\nName=anthy\n") {
		t.Error(s)
	}
}
