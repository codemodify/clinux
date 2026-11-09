package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const usage = `Usage: coda-sandbox [--store DIR] [--yes] COMMAND ...
  new NAME                     Create a minimal Arch environment
  list                         List environments
  install NAME PACKAGE...      Reviewed install plus coherent full upgrade
  update NAME | update --all   Reviewed full upgrade
  remove NAME PACKAGE...       Reviewed removal and dependency cleanup
  del NAME                     Confirm deletion of software and internal data
  clone NAME COPY               Copy software, configuration, credentials, data
  run [--background] NAME COMMAND [ARG...]
  shell NAME                   Restricted Bash shell
  status NAME                  Show permissions and supervised processes
  logs NAME [--follow]          Show managed background logs
  stop NAME                    Graceful stop (no SIGKILL)
  permissions NAME             Show persistent permissions
  grant NAME folder SOURCE /mnt/NAME [--write]
  grant NAME wayland|audio|gpu|notifications
  revoke NAME folder /mnt/NAME | revoke NAME wayland|audio|gpu|notifications
  network NAME offline|internet[,local][,host]

Global --yes explicitly approves displayed mutation/stop plans. Clone additionally
requires --copy-grants or --no-copy-grants in non-interactive mode (before clone).
Each environment is one trust boundary; its programs share granted access.
Default: offline, private data, read-only software, no host-session bus.
Audio includes recording. Wayland/GPU access does not grant portals.
Legacy ~/.coda/sandbox trees are not loaded or automatically migrated.
`

func Main(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Print(usage)
		return nil
	}
	if len(args) > 0 && args[0] == "__engine" {
		return engineMain()
	}
	if len(args) == 2 && args[0] == "__runtime" {
		return runtimeMain(args[1])
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	m := Manager{Store: filepath.Join(home, ".coda", "sandboxes-v2"), In: os.Stdin, Out: os.Stdout}
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		switch args[0] {
		case "--help":
			fmt.Print(usage)
			return nil
		case "--yes":
			m.Yes = true
			args = args[1:]
		case "--store":
			if len(args) < 2 {
				return errors.New("--store requires a directory")
			}
			m.Store = args[1]
			args = args[2:]
		case "--copy-grants":
			v := true
			m.CopyGrants = &v
			args = args[1:]
		case "--no-copy-grants":
			v := false
			m.CopyGrants = &v
			args = args[1:]
		default:
			return fmt.Errorf("unknown global option %s", args[0])
		}
	}
	if len(args) == 0 || args[0] == "help" {
		fmt.Print(usage)
		return nil
	}
	m.Store, err = filepath.Abs(m.Store)
	if err != nil {
		return err
	}
	if err = m.init(); err != nil {
		return err
	}
	command := args[0]
	args = args[1:]
	require := func(n int) error {
		if len(args) != n {
			return fmt.Errorf("%s: expected %d arguments (see help)", command, n)
		}
		return nil
	}
	switch command {
	case "new":
		if err = require(1); err != nil {
			return err
		}
		return m.packageOperation(args[0], "new", nil)
	case "list":
		if err = require(0); err != nil {
			return err
		}
		names, err := m.names()
		if err != nil {
			return err
		}
		for _, n := range names {
			meta, e := m.read(n)
			if e != nil {
				fmt.Fprintln(m.Out, n, "INVALID", e)
				continue
			}
			fmt.Fprintln(m.Out, n, meta.Generation)
		}
		return nil
	case "install", "remove":
		if len(args) < 2 {
			return fmt.Errorf("%s requires NAME and packages", command)
		}
		return m.packageOperation(args[0], command, args[1:])
	case "update":
		if err = require(1); err != nil {
			return err
		}
		if args[0] != "--all" {
			return m.packageOperation(args[0], "update", nil)
		}
		names, err := m.names()
		if err != nil {
			return err
		}
		failed := 0
		for _, n := range names {
			if err = m.packageOperation(n, "update", nil); err != nil {
				fmt.Fprintln(m.Out, n, "FAILED:", err)
				failed++
			} else {
				fmt.Fprintln(m.Out, n, "OK")
			}
		}
		if failed > 0 {
			return fmt.Errorf("%d of %d updates failed; successful sandboxes remain updated", failed, len(names))
		}
		return nil
	case "del":
		if err = require(1); err != nil {
			return err
		}
		return m.delete(args[0])
	case "clone":
		if err = require(2); err != nil {
			return err
		}
		return m.clone(args[0], args[1])
	case "shell":
		if err = require(1); err != nil {
			return err
		}
		return m.run(args[0], []string{"/bin/bash", "-l"}, false)
	case "run":
		background := false
		if len(args) > 0 && args[0] == "--background" {
			background = true
			args = args[1:]
		}
		if len(args) < 2 {
			return errors.New("run requires NAME and COMMAND")
		}
		return m.run(args[0], args[1:], background)
	case "status", "permissions":
		if err = require(1); err != nil {
			return err
		}
		meta, err := m.read(args[0])
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(meta, "", "  ")
		fmt.Fprintln(m.Out, string(b))
		if command == "status" {
			units, err := m.units(args[0])
			if err != nil {
				return err
			}
			for _, u := range units {
				fmt.Fprintln(m.Out, u)
			}
			if len(units) == 0 {
				fmt.Fprintln(m.Out, "No running managed processes.")
			}
		}
		return nil
	case "stop":
		if err = require(1); err != nil {
			return err
		}
		lock, err := m.lock(args[0])
		if err != nil {
			return err
		}
		defer unlock(lock)
		units, err := m.units(args[0])
		if err != nil {
			return err
		}
		return stopUnits(units)
	case "logs":
		if len(args) < 1 || len(args) > 2 || (len(args) == 2 && args[1] != "--follow") {
			return errors.New("logs requires NAME [--follow]")
		}
		return m.logs(args[0], len(args) == 2)

	case "grant", "revoke", "network":
		if len(args) < 2 {
			return fmt.Errorf("%s requires NAME and permission", command)
		}
		return m.permission(args[0], command, args[1:])
	default:
		return fmt.Errorf("unknown command %q; see help", command)
	}
}
func (m *Manager) names() ([]string, error) {
	dirs, err := os.ReadDir(m.Store)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, d := range dirs {
		if !strings.HasPrefix(d.Name(), ".") && d.IsDir() {
			names = append(names, d.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}
func (m *Manager) delete(name string) error {
	lock, err := m.lock(name)
	if err != nil {
		return err
	}
	defer unlock(lock)
	if _, err = m.read(name); err != nil {
		return err
	}
	fmt.Fprintf(m.Out, "Delete %s: ALL software, internal files, settings and credentials under %s will be lost. External folders remain untouched.\n", name, m.dir(name))
	if err = m.confirm("Permanently delete this sandbox and internal data?"); err != nil {
		return err
	}
	if err = m.ensureIdle(name); err != nil {
		return err
	}
	trash := filepath.Join(m.Store, ".work", "deleted-"+name+"-"+token())
	if err = os.Rename(m.dir(name), trash); err != nil {
		return err
	}
	if err = syncDirectory(m.Store); err != nil {
		return err
	}
	return removeTree(trash)
}
func (m *Manager) clone(src, dst string) error {
	if src == dst {
		return errors.New("source and destination must differ")
	}
	names := []string{src, dst}
	sort.Strings(names)
	a, err := m.lock(names[0])
	if err != nil {
		return err
	}
	defer unlock(a)
	b, err := m.lock(names[1])
	if err != nil {
		return err
	}
	defer unlock(b)
	meta, err := m.read(src)
	if err != nil {
		return err
	}
	if exists(m.dir(dst)) {
		return errors.New("clone destination exists")
	}
	grants, _ := json.MarshalIndent(meta.Permissions, "", "  ")
	fmt.Fprintln(m.Out, "Source external-access permissions:", string(grants))
	copyGrants := false
	if m.CopyGrants != nil {
		copyGrants = *m.CopyGrants
	} else {
		if m.Yes {
			return errors.New("clone requires explicit --copy-grants or --no-copy-grants with --yes")
		}
		fmt.Fprint(m.Out, "Copy external grants? Shared host folders are not duplicated. [y/N] ")
		var answer string
		if _, err = fmt.Fscanln(m.In, &answer); err != nil && err.Error() != "unexpected newline" {
			return errors.New("clone requires an explicit grant-copy choice")
		}
		copyGrants = strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
	}
	if err = m.ensureIdle(src); err != nil {
		return err
	}
	work := filepath.Join(m.Store, ".work", "clone-"+token())
	if err = os.Mkdir(work, 0700); err != nil {
		return err
	}
	defer removeTree(work)
	gen := token()
	if err = copyTree(m.root(meta), filepath.Join(work, "generations", gen, "root")); err != nil {
		return err
	}
	if err = copyTree(filepath.Join(m.dir(src), "data"), filepath.Join(work, "data")); err != nil {
		return err
	}
	if err = os.Mkdir(filepath.Join(work, "logs"), 0700); err != nil {
		return err
	}
	meta.Name = dst
	meta.Created = time.Now().UTC()
	meta.Generation = gen
	meta.Previous = ""
	if !copyGrants {
		meta.Permissions = freshPermissions()
	}
	if err = writeJSON(filepath.Join(work, "metadata.json"), meta); err != nil {
		return err
	}
	if err = syncFilesystem(work); err != nil {
		return err
	}
	if err = os.Rename(work, m.dir(dst)); err != nil {
		return err
	}
	if err = syncDirectory(m.Store); err != nil {
		return err
	}
	fmt.Fprintln(m.Out, "Independently cloned software, configuration, credentials and data:", dst)
	return nil
}
func within(path, base string) bool {
	return path == base || strings.HasPrefix(path, base+string(os.PathSeparator))
}
func (m *Manager) permission(name, op string, args []string) error {
	lock, err := m.lock(name)
	if err != nil {
		return err
	}
	defer unlock(lock)
	meta, err := m.read(name)
	if err != nil {
		return err
	}
	if op == "network" {
		if len(args) != 1 {
			return errors.New("network requires offline or a comma-separated internet,local,host permission set")
		}
		if _, err := networkPolicy(args[0]); err != nil {
			return err
		}
		meta.Permissions.Network = args[0]
	} else {
		grant := op == "grant"
		if args[0] != "folder" && len(args) != 1 {
			return errors.New("unexpected permission arguments")
		}
		switch args[0] {
		case "notifications":
			meta.Permissions.Notifications = grant
		case "wayland":
			meta.Permissions.Wayland = grant
		case "audio":
			meta.Permissions.Audio = grant
			if grant {
				fmt.Fprintln(m.Out, "Audio includes microphone/recording access.")
			}
		case "gpu":
			meta.Permissions.GPU = grant
		case "folder":
			if grant {
				if len(args) < 3 || len(args) > 4 {
					return errors.New("grant NAME folder SOURCE /mnt/NAME [--write]")
				}
				g := Grant{Source: args[1], Target: args[2]}
				if len(args) == 4 {
					if args[3] != "--write" {
						return errors.New("unknown folder option")
					}
					g.Write = true
				}
				if err = validateGrant(g); err != nil {
					return err
				}
				if within(g.Source, m.Store) || within(m.Store, g.Source) {
					return errors.New("folder grant cannot expose managed store/trust material")
				}
				for _, danger := range []string{"/proc", "/sys", "/dev", "/run", "/etc/pacman.d"} {
					if within(g.Source, danger) || within(danger, g.Source) {
						return fmt.Errorf("folder grant cannot expose %s", danger)
					}
				}
				for _, old := range meta.Permissions.Folders {
					if old.Target == g.Target {
						return errors.New("destination already granted; revoke first")
					}
				}
				meta.Permissions.Folders = append(meta.Permissions.Folders, g)
			} else {
				if len(args) != 2 {
					return errors.New("revoke NAME folder /mnt/NAME")
				}
				var kept []Grant
				for _, g := range meta.Permissions.Folders {
					if g.Target != args[1] {
						kept = append(kept, g)
					}
				}
				meta.Permissions.Folders = kept
			}
		default:
			return errors.New("unknown permission")
		}
	}
	if err = m.ensureIdle(name); err != nil {
		return err
	}
	if err = m.save(meta); err != nil {
		return err
	}
	fmt.Fprintln(m.Out, "Permission saved; no managed process retains the previous policy.")
	return nil
}
