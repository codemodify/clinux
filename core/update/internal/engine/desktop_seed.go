package engine

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// seedDesktop imports only the known authored prototype from a Coda live image,
// and only when its native dependency versions match the resolved Arch closure.
// It does not guess that arbitrary /usr/local software survives an ABI change.
func seedDesktop(coreRoot, work string) (string, error) {
	if !exists("/run/archiso") || !exists("/usr/local/bin/coda-ags") {
		return "", errors.New("managed prototype desktop seeding requires the authored Coda live image")
	}
	core, err := packageInventory(coreRoot)
	if err != nil {
		return "", err
	}
	source, err := packageInventory("/")
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(work, 0700); err != nil {
		return "", err
	}
	archives, err := acquire(work, true)
	if err != nil {
		return "", err
	}
	for _, name := range []string{"passwd", "shadow", "group", "gshadow"} {
		if err = copyFile(filepath.Join(coreRoot, "etc", name), filepath.Join(work, "accounts", name)); err != nil {
			return "", err
		}
	}
	stage := filepath.Join(work, "candidate")
	if err = assemble(stage, work, archives, true); err != nil {
		return "", err
	}
	packages, err := packageInventory(stage)
	if err != nil {
		return "", err
	}
	for name, version := range core {
		if packages[name] != version {
			return "", fmt.Errorf("desktop seed core dependency mismatch: %s", name)
		}
	}
	native := map[string]string{}
	for _, name := range []string{"hyprland", "hyprutils", "hyprgraphics", "hyprlang", "aquamarine", "glib2", "glibc", "gcc-libs", "gjs", "gtk3", "gtk4", "gtk4-layer-shell", "libadwaita", "json-glib", "gobject-introspection-runtime"} {
		if source[name] == "" {
			continue
		}
		if packages[name] != source[name] {
			return "", fmt.Errorf("native desktop seed %s was built with %s; resolved %s requires rebuilding the authored component", name, source[name], packages[name])
		}
		native[name] = source[name]
	}
	destination := filepath.Join(work, "payload")
	if err = os.MkdirAll(destination, 0755); err != nil {
		return "", err
	}
	paths, err := desktopPaths(stage, core)
	if err != nil {
		return "", err
	}
	c := exec.Command("rsync", "-aHAX", "--numeric-ids", "--no-recursive", "--files-from=-", stage+"/", destination+"/")
	c.Stdin = strings.NewReader(strings.Join(paths, "\n") + "\n")
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err = c.Run(); err != nil {
		return "", err
	}
	patterns := []string{"/usr/local/bin/coda-hypr*", "/usr/local/bin/coda-ags", "/usr/local/bin/coda-wallpaper", "/usr/local/bin/ags", "/usr/local/bin/astal*", "/usr/local/lib/libastal*", "/usr/local/lib/hyprland", "/usr/local/lib/girepository-1.0", "/usr/local/share/codalinux/ags", "/usr/local/share/ags", "/usr/local/share/glib-2.0", "/etc/xdg/hypr", "/etc/greetd", "/etc/ld.so.conf.d/codalinux-usr-local.conf", "/usr/share/backgrounds/codalinux"}
	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return "", err
		}
		for _, sourcePath := range matches {
			info, err := os.Stat(sourcePath)
			if err != nil {
				return "", err
			}
			dest := filepath.Join(destination, sourcePath)
			if info.IsDir() {
				err = copyTree(sourcePath, dest)
			} else {
				err = copyFile(sourcePath, dest)
			}
			if err != nil {
				return "", err
			}
		}
	}
	for _, p := range []string{"usr/local/bin/coda-hyprland", "usr/local/bin/coda-ags", "usr/local/bin/ags", "etc/xdg/hypr/hyprland.lua"} {
		info, err := os.Stat(filepath.Join(destination, p))
		if err != nil || info.Size() == 0 {
			return "", fmt.Errorf("authored desktop seed is incomplete: %s", p)
		}
	}
	if err = durableWrite(filepath.Join(destination, "etc/greetd/config.toml"), []byte(installedGreetdConfig), 0644); err != nil {
		return "", err
	}
	for _, name := range []string{"passwd", "shadow", "group", "gshadow"} {
		if err = copyFile(filepath.Join(stage, "etc", name), filepath.Join(coreRoot, "etc", name)); err != nil {
			return "", err
		}
	}
	manifest := Desktop{Schema: Schema, Packages: packages, CorePackages: core, Managed: true, NativeDependencies: native}
	if err = writeJSON(filepath.Join(work, "desktop-build.json"), manifest); err != nil {
		return "", err
	}
	return destination, nil
}
