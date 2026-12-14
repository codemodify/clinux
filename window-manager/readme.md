# CodaLinux window manager

Our own, from scratch, straight to the graphics card. What it will do and in which order:
[docs/window-manager.md](../docs/window-manager.md).

Done: steps 1 to 3. Two programs:

- `coda-display` starts on a bare console, has the screens, the keyboard and the mouse,
  and draws everything, title bars included. It lets other consoles come to the front
  (Ctrl+Alt+F1 to F12) and gives the screen back when it ends (Ctrl+Alt+Backspace for now).
- `coda-windows` decides where windows go and what shortcuts do. The display starts it,
  from its own folder or from PATH. If it ends, or does not answer for 3 seconds, it is
  started again and finds every window where it was. Apps do not notice. Keys and clicks
  meant for it during that time are lost.

Step 4 has begun: apps can leave pictures in the graphics card's memory, where there is a
card (not tried on a real one yet). Not there yet: dragging between apps, scaling and more
than one screen for windows.

## Using it

| Do | How |
|---|---|
| Move, resize | Drag the title bar, an edge or a corner; or anywhere in the window with Super and the left or right button |
| Half, quarter or full screen size | Drag to an edge, a corner or the top; or Super+arrows |
| Maximize and back | Double click on the title bar |
| Full screen | Super+F11 |
| Close | Super+Q, Alt+F4 |
| Next window | Alt+Tab, Super+Tab (with Shift: back) |
| Workspace 1 to 10 | Super+1 to 0; with Shift the window goes along |
| Neighbouring workspace, first empty one, away from an empty one | Super+Page Up or Down, Super+N, Super+minus |
| Terminal, files, browser, settings | Super+Enter, Super+E, Super+F, Super+comma |

## Folders

| folder | what |
|---|---|
| `cmd/coda-display` | the program that has the screens, the keyboard and the mouse |
| `cmd/coda-windows` | the program that decides where windows go |
| `internal/link` | what the two programs tell each other |
| `internal/layout` | the decisions themselves, without any screen, so they are tested on their own |
| `internal/wire` | the connection to each app: reads what it asks, sends what happened |
| `internal/apps` | surfaces, windows, title bars, menus, keyboard, pointer and clipboard, as apps see them |
| `internal/shared` | reads pictures that apps left in the graphics card's memory |
| `internal/seat` | borrows devices from systemd-logind, so it needs no special rights |
| `internal/input` | keyboard, mouse and touchpad, through libinput |
| `internal/kms` | puts pictures on the screens, through the kernel |

It is Go only: the system's libraries are loaded while it runs. Build with

    python3 ~/go/src/goframework.io/tools/app-workspace.py window-manager
    CGO_ENABLED=0 GOPROXY=off go build -o ../build/ ./cmd/...
