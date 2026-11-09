package sandbox

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// A noisy application may not exhaust the host disk through supervised logging.
// Each launch keeps at most 4 MiB; the manager retains the most recent 32 logs.
const logLimit = 4 << 20

type boundedLog struct {
	mu        sync.Mutex
	file      *os.File
	size      int64
	truncated bool
}

func (w *boundedLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	length := len(p)
	if w.size < logLimit {
		n := len(p)
		if int64(n) > logLimit-w.size {
			n = int(logLimit - w.size)
		}
		count, err := w.file.Write(p[:n])
		w.size += int64(count)
		if err != nil {
			return 0, err
		}
	}
	if w.size >= logLimit && !w.truncated {
		_, err := w.file.WriteString("\n[coda-sandbox: output limit reached; additional output is discarded]\n")
		if err != nil {
			return 0, err
		}
		w.truncated = true
	}
	return length, nil
}
func (m *Manager) prepareLog(name, id string) (string, error) {
	dir := filepath.Join(m.dir(name), "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if err := secureDirectory(dir, false); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	type entry struct {
		name string
		at   time.Time
	}
	var old []entry
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".log") {
			st, err := e.Info()
			if err != nil {
				return "", err
			}
			old = append(old, entry{e.Name(), st.ModTime()})
		}
	}
	sort.Slice(old, func(i, j int) bool { return old[i].at.Before(old[j].at) })
	for len(old) >= 32 {
		if err = os.Remove(filepath.Join(dir, old[0].name)); err != nil {
			return "", err
		}
		old = old[1:]
	}
	path := filepath.Join(dir, id+".log")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	return path, f.Close()
}
func (m *Manager) logs(name string, follow bool) error {
	if _, err := m.read(name); err != nil {
		return err
	}
	dir := filepath.Join(m.dir(name), "logs")
	offsets := map[string]int64{}
	for {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		for _, entry := range entries {
			if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".log") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			f, err := os.Open(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			offset, seen := offsets[path]
			if !seen {
				fmt.Fprintf(m.Out, "== %s ==\n", entry.Name())
			}
			if _, err = f.Seek(offset, io.SeekStart); err != nil {
				f.Close()
				return err
			}
			n, err := io.Copy(m.Out, f)
			f.Close()
			if err != nil {
				return err
			}
			offsets[path] = offset + n
		}
		if !follow {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
}
