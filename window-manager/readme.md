# CodaLinux window manager

Our own, from scratch, straight to the graphics card. What it will do and in which order:
[docs/window-manager.md](../docs/window-manager.md).

Done: steps 1 and 2. `coda-display` starts on a bare console, draws the wallpaper, a
pointer and the windows of apps, lets other consoles come to the front (Ctrl+Alt+F1 to
F12), and gives the screen back when it ends (Ctrl+Alt+Backspace for now). The terminal and
Commander run in it, with menus, full size, and copy and paste.

Not there yet: moving and resizing windows by hand (step 3), pictures an app leaves in the
graphics card's memory, dragging between apps, scaling and more than one screen for windows
(step 4).

| folder | what |
|---|---|
| `cmd/coda-display` | the program that has the screens, the keyboard and the mouse |
| `internal/wire` | the connection to each app: reads what it asks, sends what happened |
| `internal/apps` | surfaces, windows, menus, keyboard, pointer and clipboard, as apps see them |
| `internal/seat` | borrows devices from systemd-logind, so it needs no special rights |
| `internal/input` | keyboard, mouse and touchpad, through libinput |
| `internal/kms` | puts pictures on the screens, through the kernel |

It is Go only: the system's libraries are loaded while it runs. Build with

    python3 ~/go/src/goframework.io/tools/app-workspace.py window-manager
    CGO_ENABLED=0 GOPROXY=off go build ./cmd/coda-display
