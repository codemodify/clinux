package talk

import (
	"fmt"
	"os"
	"strings"
)

// The programs the desktop starts by their role, not by name: the session's variable of
// that name holds the command (/usr/lib/environment.d/50-clinux.conf, and
// ~/.config/environment.d to change it). An app that comes from App Katalog lives in a
// sandbox, so the command may be `baseline-sandbox open apps -- file-explorer`.
const (
	Terminal     = "$CLINUX_TERMINAL"
	FileExplorer = "$CLINUX_FILE_EXPLORER"
	Browser      = "$CLINUX_BROWSER"
	Settings     = "$CLINUX_SETTINGS"
)

// Expand gives the command to run: one that begins with a role starts what the role's
// variable holds, with the rest as its arguments. Any other command is as it is.
func Expand(command []string) ([]string, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("no command")
	}
	name, ok := strings.CutPrefix(command[0], "$")
	if !ok {
		return command, nil
	}
	program := strings.Fields(os.Getenv(name))
	if len(program) == 0 {
		return nil, fmt.Errorf("no program is set for %s: install one (App Katalog) or set %s", name, name)
	}
	return append(program, command[1:]...), nil
}
