package pin

import (
	"os"
	"testing"
)

func TestPIN(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if Usable() || Check([]byte("1234")) {
		t.Fatal("a PIN with none set")
	}
	for _, bad := range []string{"123", "12a4", "1234567890123", ""} {
		if Set(bad) == nil {
			t.Error("kept", bad)
		}
	}
	if err := Set("2468"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(File()); st.Mode().Perm() != 0o600 {
		t.Error("readable by others", st.Mode())
	}
	if data, _ := os.ReadFile(File()); len(data) == 0 || string(data) == "2468" {
		t.Error("the PIN itself kept")
	}
	if !Check([]byte("2468")) {
		t.Fatal("the right PIN refused")
	}
	for range MaxWrong - 1 {
		if Check([]byte("0000")) {
			t.Fatal("a wrong PIN let in")
		}
	}
	if !Check([]byte("2468")) {
		t.Fatal("refused before the last try")
	}
	for range MaxWrong {
		Check([]byte("0000"))
	}
	if Usable() || Check([]byte("2468")) {
		t.Fatal("still works after too many wrong")
	}
	Forgive()
	if !Usable() || !Check([]byte("2468")) {
		t.Fatal("the password did not let the PIN work again")
	}
	if err := Remove(); err != nil || Usable() {
		t.Fatal(err)
	}
}
