// Command system-config is the terminal settings and administration client.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/codemodify/codalinux/core/system-config/internal/client"
	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"github.com/codemodify/codalinux/core/system-config/internal/sockpath"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "system-config:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Printf(`Usage: system-config <get|set|refresh|apply|watch> [path] [json]

Reads settings through system-configd. Machine changes require administrator
authentication; session changes run as your own user.

Paths:
  %s

Set/apply: display network audio bluetooth input datetime locale session power
Observe-only: devices.summary devices.pci devices.usb hardware.dmi

  system-config get network
  system-config wifi connect wlan0 'SSID'    # protected password prompt
  system-config wifi connect wlan0 'SSID' --open
  system-config set network -               # read JSON from stdin, including secrets
  system-config apply network
  system-config set audio '{"volume":0.5,"mute":false}'
  system-config set bluetooth '{"powered":true,"connect":["AA:BB:CC:DD:EE:FF"]}'
  system-config set input '{"kb_layout":"us","natural_scroll":true}'
  system-config set datetime '{"timezone":"America/Denver","ntp":true}'
  system-config set locale '{"lang":"en_US.UTF-8","keymap":"us"}'
  system-config refresh display
  system-config watch display
  system-config watch display --follow

watch (default): one snapshot; the connection stays request/response.
watch --follow: snapshot plus further JSON lines when report pushes observed
(udev/netlink + slow poll) or another client sets desired. Identical
re-pushes are not emitted. Empty path watches every KnownPath.

Socket: $CODA_SYSTEM_CONFIG_SOCKET or $XDG_RUNTIME_DIR/coda/system-configd.sock
`, strings.Join(protocol.KnownPaths, " "))
		return nil
	}
	sock := sockpath.Daemon()
	c, err := client.Dial(sock)
	if err != nil {
		return err
	}
	defer c.Close()
	if args[0] == "wifi" {
		return wifi(c, args[1:])
	}

	op := args[0]
	path, follow := parsePathFollow(args[1:])
	var resp any
	var callErr error
	switch op {
	case "get":
		resp, callErr = c.Get(path)
	case "set":
		if len(args) < 3 {
			return fmt.Errorf("usage: system-config set <path> <json>")
		}
		payload := args[2]
		if payload == "-" {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
			if err != nil {
				return err
			}
			payload = string(b)
		} else if containsSecret([]byte(payload)) {
			return fmt.Errorf("do not pass credentials in command arguments; use wifi connect or set <path> - with JSON on stdin")
		}
		if !json.Valid([]byte(payload)) {
			return fmt.Errorf("set data is not JSON")
		}
		resp, callErr = c.Set(args[1], json.RawMessage(payload))
	case "refresh":
		resp, callErr = c.Refresh(path)
	case "apply":
		resp, callErr = c.Apply(path)
	case "watch":
		if follow {
			return watchFollow(c, path)
		}
		resp, callErr = c.Watch(path)
	default:
		return fmt.Errorf("unknown command %s (try help)", op)
	}
	if callErr != nil {
		return callErr
	}
	if r, ok := resp.(protocol.Response); ok && !r.OK {
		return fmt.Errorf("%s", r.Error)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(resp)
}

func containsSecret(b []byte) bool {
	var value any
	if json.Unmarshal(b, &value) != nil {
		return false
	}
	var has func(any) bool
	has = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				switch strings.ToLower(k) {
				case "psk", "pin", "password", "passphrase":
					if s, ok := child.(string); ok && s != "" {
						return true
					}
				}
				if has(child) {
					return true
				}
			}
		case []any:
			for _, child := range x {
				if has(child) {
					return true
				}
			}
		}
		return false
	}
	return has(value)
}

func wifi(c *client.Client, args []string) error {
	if len(args) < 3 || args[0] != "connect" {
		return fmt.Errorf("usage: system-config wifi connect INTERFACE SSID [--open] [--hidden]")
	}
	w := protocol.WiFiState{Device: args[1], Connect: args[2]}
	open := false
	for _, arg := range args[3:] {
		switch arg {
		case "--open":
			open = true
		case "--hidden":
			w.Hidden = true
		default:
			return fmt.Errorf("unknown wifi option")
		}
	}
	if !open {
		cmd := exec.Command("/usr/bin/systemd-ask-password", "--timeout=0", "Wi-Fi passphrase:")
		cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
		secret, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("password prompt cancelled or unavailable")
		}
		w.PSK = strings.TrimSuffix(string(secret), "\n")
	}
	data, _ := json.Marshal(protocol.NetworkModel{WiFi: w})
	r, err := c.Set(protocol.PathNetwork, data)
	if err != nil {
		return err
	}
	if !r.OK {
		return fmt.Errorf("%s", r.Error)
	}
	r, err = c.Apply(protocol.PathNetwork)
	if err != nil {
		return err
	}
	if !r.OK {
		return fmt.Errorf("%s", r.Error)
	}
	fmt.Println("Wi-Fi connection request applied.")
	return nil
}

func parsePathFollow(args []string) (path string, follow bool) {
	for _, a := range args {
		if a == "-f" || a == "--follow" || a == "follow" {
			follow = true
			continue
		}
		if path == "" {
			path = a
		}
	}
	return path, follow
}

func watchFollow(c *client.Client, path string) error {
	resp, err := c.WatchFollow(path)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(resp); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	for {
		ev, err := c.Next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if err := enc.Encode(ev); err != nil {
			return err
		}
	}
}
