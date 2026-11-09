package sandbox

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const schema = 2

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
var packagePattern = regexp.MustCompile(`^[a-zA-Z0-9@_+][a-zA-Z0-9@._+:-]*$`)
var essential = []string{"filesystem", "bash", "coreutils", "findutils", "grep", "sed", "gawk", "less", "tar", "gzip", "util-linux", "procps-ng", "ca-certificates"}

type Grant struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Write  bool   `json:"write"`
}
type Permissions struct {
	Network       string  `json:"network"`
	Folders       []Grant `json:"folders,omitempty"`
	Wayland       bool    `json:"wayland,omitempty"`
	Audio         bool    `json:"audio,omitempty"`
	GPU           bool    `json:"gpu,omitempty"`
	Notifications bool    `json:"notifications,omitempty"`
}
type Metadata struct {
	Schema      int         `json:"schema"`
	Name        string      `json:"name"`
	Created     time.Time   `json:"created"`
	Generation  string      `json:"generation"`
	Previous    string      `json:"previous,omitempty"`
	Permissions Permissions `json:"permissions"`
}
type Manager struct {
	Store      string
	Yes        bool
	CopyGrants *bool
	In         io.Reader
	Out        io.Writer
}

func freshPermissions() Permissions { return Permissions{Network: "offline"} }
func token() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func validName(s string) error {
	if !namePattern.MatchString(s) {
		return fmt.Errorf("invalid sandbox name %q", s)
	}
	return nil
}
func (m *Manager) dir(name string) string { return filepath.Join(m.Store, name) }
func (m *Manager) root(meta Metadata) string {
	return filepath.Join(m.dir(meta.Name), "generations", meta.Generation, "root")
}
func (m *Manager) metaPath(name string) string { return filepath.Join(m.dir(name), "metadata.json") }

func secureDirectory(path string, create bool) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return fmt.Errorf("store must be a clean absolute path: %q", path)
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	current := "/"
	for i, p := range parts {
		current = filepath.Join(current, p)
		st, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) && create {
			if err = os.Mkdir(current, 0700); err != nil {
				return err
			}
			st, err = os.Lstat(current)
		}
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing non-directory/symlink %s", current)
		}
		if i == len(parts)-1 {
			sys, ok := st.Sys().(*syscall.Stat_t)
			if !ok || int(sys.Uid) != os.Getuid() {
				return fmt.Errorf("%s must be owned by the current user", path)
			}
			if st.Mode().Perm()&0077 != 0 {
				return fmt.Errorf("%s must have mode 0700", path)
			}
		}
	}
	return nil
}

func (m *Manager) init() error {
	if os.Geteuid() == 0 {
		return errors.New("run as a regular user; sudo/root execution is not supported")
	}
	if err := secureDirectory(m.Store, true); err != nil {
		return err
	}
	for _, d := range []string{".locks", ".work", ".trust", ".cache"} {
		if err := secureDirectory(filepath.Join(m.Store, d), true); err != nil {
			return err
		}
	}
	return nil
}
func (m *Manager) lock(name string) (*os.File, error) {
	if err := validName(name); err != nil {
		return nil, err
	}
	p := filepath.Join(m.Store, ".locks", name)
	fd, err := syscall.Open(p, syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), p)
	if err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("sandbox %s is busy with another operation", name)
	}
	return f, nil
}
func unlock(f *os.File) {
	if f != nil {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}
}
func (m *Manager) read(name string) (Metadata, error) {
	var v Metadata
	if err := validName(name); err != nil {
		return v, err
	}
	if err := secureDirectory(m.dir(name), false); err != nil {
		return v, fmt.Errorf("sandbox %s: %w", name, err)
	}
	fd, err := syscall.Open(m.metaPath(name), syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return v, err
	}
	f := os.NewFile(uintptr(fd), "metadata")
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 1<<20))
	d.DisallowUnknownFields()
	if err = d.Decode(&v); err != nil {
		return v, err
	}
	if v.Schema != schema || v.Name != name || !namePattern.MatchString(v.Generation) {
		return v, errors.New("invalid or legacy sandbox metadata; automatic migration is unsupported")
	}
	if _, networkErr := networkPolicy(v.Permissions.Network); networkErr != nil {
		return v, errors.New("unsupported network policy; refusing a weaker launch")
	}
	return v, nil
}
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.OpenFile(path+".tmp-"+token(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
func (m *Manager) save(v Metadata) error { return writeJSON(m.metaPath(v.Name), v) }
func exists(path string) bool            { _, err := os.Lstat(path); return err == nil }

func namespaceCommand(args ...string) *exec.Cmd {
	return exec.Command("unshare", append([]string{"--user", "--map-root-user", "--map-auto", "--mount", "--pid", "--fork", "--"}, args...)...)
}
func copyTree(src, dst string) error {
	if err := os.MkdirAll(dst, 0700); err != nil {
		return err
	}
	c := namespaceCommand("cp", "-a", "--reflink=auto", "--", src+"/.", dst+"/")
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("copy: %w: %s", err, out)
	}
	return nil
}
func removeTree(path string) error {
	if !filepath.IsAbs(path) || path == "/" {
		return errors.New("refusing invalid removal path")
	}
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return errors.New("refusing symlink removal root")
	}
	c := namespaceCommand("rm", "-rf", "--one-file-system", "--", path)
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("remove: %w: %s", err, out)
	}
	return nil
}

func (m *Manager) confirm(message string) error {
	if m.Yes {
		fmt.Fprintln(m.Out, message, "[explicit --yes]")
		return nil
	}
	fmt.Fprint(m.Out, message, " [y/N] ")
	var answer string
	if _, err := fmt.Fscanln(m.In, &answer); err != nil {
		return errors.New("confirmation required; operation not applied (use --yes for an explicit non-interactive approval)")
	}
	if strings.ToLower(strings.TrimSpace(answer)) != "y" && strings.ToLower(strings.TrimSpace(answer)) != "yes" {
		return errors.New("cancelled; operation not applied")
	}
	return nil
}

func syncFilesystem(path string) error {
	c := exec.Command("sync", "-f", "--", path)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("flush candidate before publication: %w: %s", err, out)
	}
	return nil
}
func syncDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (m *Manager) collectGenerations(meta Metadata) error {
	dir := filepath.Join(m.dir(meta.Name), "generations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == meta.Generation || name == meta.Previous {
			continue
		}
		if len(name) != 24 || !namePattern.MatchString(name) || !entry.IsDir() {
			return errors.New("unexpected generation entry; refusing cleanup")
		}
		if err = removeTree(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return syncDirectory(dir)
}
