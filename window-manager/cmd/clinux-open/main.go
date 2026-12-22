// clinux-open is the desktop's xdg-open and xdg-mime, in place of xdg-utils: it
// opens a link, a folder or a file in the app the person has for it. Web links go to
// the browser role, folders to the file explorer role (CLINUX_BROWSER,
// CLINUX_FILE_EXPLORER), anything else to the app mimeapps.list names for its type.
//
//	xdg-open FILE|URL
//	xdg-mime query filetype FILE
//	xdg-mime query default TYPE
//	xdg-mime query apps TYPE (each app that opens it: ID.desktop, a tab, its name)
//	xdg-mime default APP.desktop TYPE...
package main

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/codemodify/clinux/window-manager/internal/entries"
	"github.com/codemodify/clinux/window-manager/internal/talk"
)

// What xdg-utils' programs end with.
const (
	syntax   = 1
	missing  = 2
	noApp    = 3
	failedTo = 4
)

func main() {
	name := filepath.Base(os.Args[0])
	args := os.Args[1:]
	if name == "clinux-open" && len(args) > 0 && (args[0] == "open" || args[0] == "mime") {
		name, args = "xdg-"+args[0], args[1:]
	}
	var code int
	if name == "xdg-mime" {
		code = mime(args)
	} else {
		code = open(args)
	}
	os.Exit(code)
}

func fail(code int, format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "xdg-open: "+format+"\n", a...)
	return code
}

var scheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

func open(args []string) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "--version") {
		fmt.Println("xdg-open FILE|URL: opens it in the app the person has for it (clinux)")
		return 0
	}
	if len(args) != 1 || args[0] == "" {
		return fail(syntax, "give one file or link")
	}
	what := args[0]
	t, target := "", what
	switch {
	case strings.HasPrefix(what, "file:"):
		u, err := url.Parse(what)
		if err != nil || u.Path == "" {
			return fail(syntax, "%q is not a file's address", what)
		}
		target = u.Path
	case scheme.MatchString(what) && !exists(what):
		kind := strings.ToLower(what[:strings.Index(what, ":")])
		t = "x-scheme-handler/" + kind
		if _, chosen := entries.Chosen(t); !chosen && (kind == "http" || kind == "https") && os.Getenv("CLINUX_BROWSER") != "" {
			return start([]string{talk.Browser, what})
		}
	}
	if t == "" {
		abs, err := filepath.Abs(target)
		if err != nil || !exists(abs) {
			return fail(missing, "%s: no such file or folder", target)
		}
		target = abs
		t = entries.Type(target)
		if _, chosen := entries.Chosen(t); !chosen && t == entries.Folder && os.Getenv("CLINUX_FILE_EXPLORER") != "" {
			return start([]string{talk.FileExplorer, target})
		}
	}
	o, ok := entries.Default(t)
	if !ok {
		return fail(noApp, "no app opens %s (%s): install one with App Katalog", target, t)
	}
	command, err := o.Command(target)
	if err != nil {
		return fail(noApp, "%v", err)
	}
	return start(command)
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// start starts the command on its own, and does not wait for it.
func start(command []string) int {
	command, err := talk.Expand(command)
	if err != nil {
		return fail(noApp, "%v", err)
	}
	c := exec.Command(command[0], command[1:]...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err = c.Start(); err != nil {
		return fail(failedTo, "%v", err)
	}
	_ = c.Process.Release()
	return 0
}

func mime(args []string) int {
	switch {
	case len(args) == 3 && args[0] == "query" && args[1] == "filetype":
		if !exists(args[2]) {
			return fail(missing, "%s: no such file or folder", args[2])
		}
		fmt.Println(entries.Type(args[2]))
	case len(args) == 3 && args[0] == "query" && args[1] == "default":
		if o, ok := entries.Default(args[2]); ok {
			fmt.Println(o.ID + ".desktop")
		}
	case len(args) == 3 && args[0] == "query" && args[1] == "apps": // clinux's own: for Settings
		for _, a := range entries.Openers(args[2]) {
			fmt.Printf("%s.desktop\t%s\n", a.ID, a.Name)
		}
	case len(args) >= 3 && args[0] == "default":
		if err := entries.SetDefault(strings.TrimSuffix(args[1], ".desktop"), args[2:]...); err != nil {
			return fail(failedTo, "%v", err)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: xdg-mime query filetype FILE | query default TYPE | query apps TYPE | default APP.desktop TYPE...")
		return syntax
	}
	return 0
}
