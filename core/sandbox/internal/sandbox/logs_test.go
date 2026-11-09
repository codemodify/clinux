package sandbox

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestBackgroundOutputIsBoundedWithoutFailingTheApplication(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "log")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := &boundedLog{file: f}
	block := bytes.Repeat([]byte("a"), logLimit)
	for i := 0; i < 3; i++ {
		n, err := w.Write(block)
		if err != nil || n != len(block) {
			t.Fatalf("application write interrupted: %d %v", n, err)
		}
	}
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() > logLimit+200 {
		t.Fatalf("unbounded log: %d", st.Size())
	}
	f.Seek(0, io.SeekStart)
	b, _ := io.ReadAll(f)
	if bytes.Count(b, []byte("output limit reached")) != 1 {
		t.Fatal("missing/duplicated truncation notice")
	}
}
func TestLogsPrivateWithoutJournal(t *testing.T) {
	m := testManager(t)
	if err := os.Mkdir(m.dir("demo"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.save(Metadata{Schema: schema, Name: "demo", Generation: "generation", Permissions: freshPermissions()}); err != nil {
		t.Fatal(err)
	}
	path, err := m.prepareLog("demo", "first")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("private output\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != filepath.Join(m.dir("demo"), "logs") {
		t.Fatal("unexpected log location")
	}
	var out bytes.Buffer
	m.Out = &out
	if err = m.logs("demo", false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out.Bytes(), []byte("private output")) {
		t.Fatal("missing output")
	}
}
