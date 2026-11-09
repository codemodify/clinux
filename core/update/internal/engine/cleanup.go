package engine

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
)

type operationWorkspace struct {
	Schema    int       `json:"schema"`
	Operation Operation `json:"operation"`
}

// Record ownership before constructing anything inside a new operation directory.
// This record survives failure; package plans, manifests and logs are retained.
func recordOperationWorkspace(work string, op Operation) error {
	if err := idOK(op.ID); err != nil {
		return err
	}
	if !filepath.IsAbs(work) || filepath.Base(work) != op.ID {
		return errors.New("operation workspace must be an absolute directory named for its operation")
	}
	if err := cleanupPath(work); err != nil {
		return err
	}
	info, err := os.Lstat(work)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("operation workspace is not a directory")
	}
	return writeJSON(filepath.Join(work, "operation.json"), operationWorkspace{Schema, op})
}

type cleanupMount struct {
	device, root, point string
	overlay             []string
}
type cleanupMounts struct {
	mounts  []cleanupMount
	backing []string
}

func cleanupUnescape(s string) (string, error) {
	var b strings.Builder
	for n := 0; n < len(s); n++ {
		if s[n] != '\\' {
			b.WriteByte(s[n])
			continue
		}
		if n+3 >= len(s) {
			return "", errors.New("incomplete mount path escape")
		}
		v, err := strconv.ParseUint(s[n+1:n+4], 8, 8)
		if err != nil || v == 0 {
			return "", errors.New("invalid mount path escape")
		}
		b.WriteByte(byte(v))
		n += 3
	}
	return b.String(), nil
}

func cleanupParseMounts(data []byte) (cleanupMounts, error) {
	var result cleanupMounts
	scan := bufio.NewScanner(strings.NewReader(string(data)))
	scan.Buffer(make([]byte, 4096), 1<<20)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		separator := -1
		for n, field := range fields {
			if field == "-" {
				separator = n
				break
			}
		}
		if separator < 6 || len(fields) < separator+4 {
			return result, errors.New("invalid mountinfo record")
		}
		root, err := cleanupUnescape(fields[3])
		if err != nil {
			return result, err
		}
		point, err := cleanupUnescape(fields[4])
		if err != nil {
			return result, err
		}
		if !filepath.IsAbs(root) || !filepath.IsAbs(point) {
			return result, errors.New("nonabsolute mount path")
		}
		m := cleanupMount{device: fields[2], root: filepath.Clean(root), point: filepath.Clean(point)}
		if fields[separator+1] == "overlay" {
			for _, option := range strings.Split(fields[separator+3], ",") {
				key, value, ok := strings.Cut(option, "=")
				if !ok || (key != "lowerdir" && key != "upperdir" && key != "workdir") {
					continue
				}
				paths := []string{value}
				if key == "lowerdir" {
					paths = strings.Split(value, ":")
				}
				for _, path := range paths {
					if path == "" {
						continue
					}
					path, err = cleanupUnescape(path)
					if err != nil {
						return result, err
					}
					if !filepath.IsAbs(path) {
						return result, errors.New("cannot resolve relative overlay backing path")
					}
					m.overlay = append(m.overlay, filepath.Clean(path))
				}
			}
		}
		result.mounts = append(result.mounts, m)
	}
	if err := scan.Err(); err != nil {
		return result, err
	}
	if len(result.mounts) == 0 {
		return result, errors.New("mount inventory is empty")
	}
	return result, nil
}

func cleanupReadMounts() (cleanupMounts, error) {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return cleanupMounts{}, err
	}
	m, err := cleanupParseMounts(b)
	if err != nil {
		return m, err
	}
	paths, err := filepath.Glob("/sys/block/loop*/loop/backing_file")
	if err != nil {
		return m, err
	}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return m, fmt.Errorf("cannot inspect loop backing file: %w", err)
		}
		backing, err := cleanupUnescape(strings.TrimSuffix(string(b), "\n"))
		if err != nil {
			return m, err
		}
		if backing == "" {
			continue
		}
		if !filepath.IsAbs(backing) {
			backing = "/" + backing
		}
		m.backing = append(m.backing, filepath.Clean(backing))
	}
	return m, nil
}

func cleanupWithin(path, directory string) bool {
	rel, err := filepath.Rel(directory, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func (m cleanupMounts) check(path string) error {
	var filesystem *cleanupMount
	for n := range m.mounts {
		mount := &m.mounts[n]
		if cleanupWithin(mount.point, path) {
			return fmt.Errorf("refusing cleanup of mounted tree %s (%s)", path, mount.point)
		}
		if cleanupWithin(path, mount.point) && (filesystem == nil || len(mount.point) > len(filesystem.point)) {
			filesystem = mount
		}
		for _, source := range mount.overlay {
			if cleanupWithin(source, path) || cleanupWithin(path, source) {
				return fmt.Errorf("refusing cleanup of overlay backing tree %s", path)
			}
		}
	}
	if filesystem == nil {
		return fmt.Errorf("cannot establish filesystem for cleanup path %s", path)
	}
	rel, _ := filepath.Rel(filesystem.point, path)
	fsPath := filepath.Join(filesystem.root, rel)
	for _, mount := range m.mounts {
		if mount.device == filesystem.device && cleanupWithin(mount.root, fsPath) {
			return fmt.Errorf("refusing cleanup of bind-mounted source %s (%s)", path, mount.point)
		}
	}
	for _, backing := range m.backing {
		if cleanupWithin(backing, path) {
			return fmt.Errorf("refusing cleanup of attached loop backing file %s", backing)
		}
	}
	return nil
}

// Reject symlinks in every path component, including managed artifact roots.
// RemoveAll does not follow symlinks contained within a validated owned tree.
func cleanupPath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return fmt.Errorf("unclean cleanup path %q", path)
	}
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in cleanup path %s", current)
		}
		if current == "/" {
			break
		}
	}
	return nil
}

// The caller MUST hold Store.lock and have completed boot reconciliation.
// Run before storage preflight/new operation creation. An interrupted construction
// must first be marked failed; an unresolved active operation is never guessed.
func cleanupObsoleteArtifacts(s Store, st State, runningID string) error {
	mounts, err := cleanupReadMounts()
	if err != nil {
		return err
	}
	return cleanupArtifactsAt(s, st, runningID, Data, "/boot", mounts)
}

func cleanupArtifactsAt(s Store, st State, runningID, dataRoot, bootRoot string, mounts cleanupMounts) error {
	fail := func(err error) error {
		return fmt.Errorf("managed artifact cleanup refused; inspect update metadata/mounts before retrying: %w", err)
	}
	for _, path := range []string{s.Root, dataRoot, bootRoot, filepath.Join(s.Root, "state.json")} {
		if err := cleanupPath(path); err != nil {
			return fail(err)
		}
	}
	durable, err := s.state()
	if err != nil {
		return fail(err)
	}
	if !reflect.DeepEqual(st, durable) {
		return fail(errors.New("provided state differs from durable selection"))
	}
	if err := idOK(runningID); err != nil {
		return fail(err)
	}
	if _, err := os.Lstat(journalPath(s)); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return fail(err)
		}
		return fail(errors.New("boot journal still requires reconciliation"))
	}
	deployments := map[string]Deployment{}
	knownCore, knownState, knownOp := map[string]bool{}, map[string]bool{}, map[string]bool{}
	protected, keepCore, keepState, keepDesktop := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, id := range []string{runningID, st.Confirmed, st.Pending, st.Fallback} {
		if id != "" {
			protected[id] = true
		}
	}
	if st.Operation != nil && st.Operation.ID != "" {
		if err := idOK(st.Operation.ID); err != nil {
			return fail(err)
		}
		knownOp[st.Operation.ID] = true
		if st.Operation.Phase != "failed" && st.Operation.Phase != "confirmed" {
			protected[st.Operation.ID] = true
		}
	}
	dir := filepath.Join(s.Root, "deployments")
	if err := cleanupPath(dir); err != nil {
		return fail(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fail(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if err := cleanupPath(path); err != nil {
			return fail(err)
		}
		d, err := s.deployment(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			return fail(err)
		}
		deployments[d.ID] = d
		knownCore[d.Core] = true
		knownState[d.StateOrCore()] = true
		knownOp[d.ID] = true
	}
	for id := range protected {
		d, ok := deployments[id]
		if !ok {
			return fail(fmt.Errorf("protected deployment %s has no valid manifest; reconcile/close interrupted operation first", id))
		}
		keepCore[d.Core] = true
		keepState[d.StateOrCore()] = true
		if d.Desktop != "" {
			keepDesktop[d.Desktop] = true
		}
	}
	// Durable workspace ownership distinguishes a failed build from an unknown folder.
	opRoot := filepath.Join(s.Root, "operations")
	if err := cleanupPath(opRoot); err != nil {
		return fail(err)
	}
	ops, err := os.ReadDir(opRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	for _, op := range ops {
		if idOK(op.Name()) != nil {
			continue
		}
		record := filepath.Join(opRoot, op.Name(), "operation.json")
		if _, err := os.Lstat(record); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return fail(err)
		}
		if err := cleanupPath(record); err != nil {
			return fail(err)
		}
		var w operationWorkspace
		if err := readJSON(record, &w); err != nil {
			return fail(err)
		}
		if w.Schema != Schema || w.Operation.ID != op.Name() || w.Operation.Intent != "system" {
			return fail(fmt.Errorf("invalid operation record %s", record))
		}
		knownOp[op.Name()] = true
	}
	for id := range knownOp {
		knownCore[id] = true
		knownState[id] = true
	}
	desktops := map[string]Desktop{}
	desktopRoot := filepath.Join(dataRoot, "desktop-generations")
	if err := cleanupPath(desktopRoot); err != nil {
		return fail(err)
	}
	entries, err = os.ReadDir(desktopRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	for _, entry := range entries {
		if idOK(entry.Name()) != nil {
			continue
		}
		manifest := filepath.Join(desktopRoot, entry.Name(), "manifest.json")
		if _, err := os.Lstat(manifest); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return fail(err)
		}
		if err := cleanupPath(manifest); err != nil {
			return fail(err)
		}
		var d Desktop
		if err := readJSON(manifest, &d); err != nil {
			return fail(err)
		}
		if d.Schema != Schema || d.ID != entry.Name() {
			return fail(fmt.Errorf("invalid desktop manifest %s", manifest))
		}
		desktops[d.ID] = d
	}
	for _, d := range deployments {
		if d.Desktop != "" {
			if _, ok := desktops[d.Desktop]; !ok {
				return fail(fmt.Errorf("deployment %s references missing desktop manifest %s", d.ID, d.Desktop))
			}
		}
	}
	var plan []string
	add := func(path string) error {
		if err := cleanupPath(path); err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("refusing non-file artifact %s", path)
		}
		if err := mounts.check(path); err != nil {
			return err
		}
		plan = append(plan, path)
		return nil
	}
	for id := range knownCore {
		if !keepCore[id] {
			if err := add(filepath.Join(bootRoot, "coda", id)); err != nil {
				return fail(err)
			}
		}
	}
	for id := range knownState {
		if !keepState[id] {
			if err := add(filepath.Join(dataRoot, "state/cores", id)); err != nil {
				return fail(err)
			}
		}
	}
	for id, d := range desktops {
		if d.Managed && !keepDesktop[id] {
			for _, part := range []string{"root", "accounts"} {
				if err := add(filepath.Join(desktopRoot, id, part)); err != nil {
					return fail(err)
				}
			}
		}
	}
	for id := range deployments {
		if !protected[id] {
			if err := add(filepath.Join(bootRoot, "loader/entries", entryID(id))); err != nil {
				return fail(err)
			}
		}
	}
	for id := range knownOp {
		if !protected[id] {
			for _, part := range []string{"candidate", "desktop/candidate", "boot", "verify/disk.raw", "verify/data.img", "verify/esp.img", "verify/data", "verify/esp"} {
				if err := add(filepath.Join(opRoot, id, part)); err != nil {
					return fail(err)
				}
			}
		}
	}
	// All metadata, references, paths and mount exclusions were checked before the
	// first deletion. The updater lock and root-owned parents prevent other Coda
	// operations from replacing these managed paths while cleanup runs.
	for _, path := range plan {
		if err := cleanupPath(path); err != nil {
			return fail(err)
		}
		if err := os.RemoveAll(path); err != nil {
			return fmt.Errorf("remove obsolete managed artifact %s: %w", path, err)
		}
		parent, err := os.Open(filepath.Dir(path))
		if err != nil {
			return err
		}
		err = parent.Sync()
		closeErr := parent.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
