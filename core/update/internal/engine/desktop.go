package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// desktopHealth distinguishes production login readiness from a disposable VM
// session. A user who has not logged in must not be classified as a failed boot.
func desktopHealth(_ Deployment, verifying bool) error {
	for _, name := range []string{"/usr/bin/foot", "/usr/local/bin/coda-hyprland", "/usr/local/bin/coda-ags", "/usr/local/bin/ags"} {
		info, err := os.Stat(name)
		if err != nil || info.Size() == 0 || info.Mode()&0111 == 0 {
			return fmt.Errorf("desktop executable missing or invalid: %s", name)
		}
	}
	if _, err := output("systemctl", "is-active", "--quiet", "greetd.service"); err != nil {
		return errors.New("desktop greeter is not ready")
	}
	if !verifying {
		if _, err := output("pgrep", "-x", "regreet"); err == nil {
			return nil
		}
		if _, err := output("pgrep", "-x", "Hyprland"); err == nil {
			return nil
		}
		return errors.New("graphical login and desktop compositor are both unavailable")
	}
	if _, err := output("pgrep", "-f", "gjs.*ags|ags.*run"); err != nil {
		return errors.New("Coda shell did not start in the verification session")
	}
	entries, err := filepath.Glob("/run/user/*/hypr/*")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		info, err := os.Stat(entry)
		if err != nil || !info.IsDir() {
			continue
		}
		runtime := filepath.Dir(filepath.Dir(entry))
		uid, err := strconv.Atoi(filepath.Base(runtime))
		if err != nil {
			continue
		}
		passwd, err := output("getent", "passwd", strconv.Itoa(uid))
		if err != nil {
			continue
		}
		name := strings.SplitN(passwd, ":", 2)[0]
		text, err := output("runuser", "-u", name, "--", "env", "XDG_RUNTIME_DIR="+runtime, "HYPRLAND_INSTANCE_SIGNATURE="+filepath.Base(entry), "hyprctl", "-j", "monitors")
		if err != nil {
			continue
		}
		var monitors []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		if json.Unmarshal([]byte(text), &monitors) != nil {
			continue
		}
		for _, monitor := range monitors {
			if monitor.Width > 0 && monitor.Height > 0 {
				return nil
			}
		}
	}
	return errors.New("verification desktop has no responsive compositor/output")
}
