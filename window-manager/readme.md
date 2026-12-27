# clinux window manager

Our own, from scratch, straight to the graphics card. What it will do and in which order:
[docs/window-manager.md](../docs/window-manager.md).

Done: steps 1 to 5, our own shell, 6, ways to arrange windows, and 7, order and ways around. Four programs:

- `clinux-display` starts on a bare console, has the screens, the keyboard and the mouse,
  and draws everything, title bars included. It lets other consoles come to the front
  (Ctrl+Alt+F1 to F12) and gives the screen back when it ends (Ctrl+Alt+Backspace for now).
- `clinux-windows` decides where windows go and what shortcuts do. The display starts it,
  from its own folder or from PATH. If it ends, or does not answer for 3 seconds, it is
  started again and finds every window where it was. Apps do not notice. Keys and clicks
  meant for it during that time are lost.
- `clinux-shell` is the panel, the launcher, quick settings, notifications, what was copied,
  pictures of the screen, the tray, the list an app's screen sharing is chosen from, and
  the desktop portal (dark or light, file dialogs, pictures of the screen, sharing it,
  opening links and files) that apps reach on the session bus. The
  display starts it, and again if it ends. `clinux-shell state` says what it knows,
  `clinux-shell watch` says it again on every change, `clinux-shell open launcher` opens one of
  its cards, and `clinux-shell key Super+t` does what that shortcut does.
- `clinux-lock` asks for the password, on a locked screen and, as `clinux-display -login`, on
  the login screen that `clinux-login` starts. The display keeps the screen locked by itself: if
  `clinux-lock` crashes, nothing is shown until the next one asks.

The last two have a connection of their own to the display, and a line to it for what no
other app may do (`internal/talk`).

Step 6 arranges a workspace in one of four ways, chosen with Super+T: stacked as before;
tiled, one large window and the others beside it; a strip of windows side by side that goes
on past the edge of the screen; or stages, where one group of windows is in front and the
others wait as small pictures at the side. Every way keeps the windows' own places, so going
back to stacked puts them where they were. Besides that: zones, tabs, windows on every
workspace or above the others, and an overview of all windows.

Step 7: when a session begins, the apps of the one before start again and their windows
go where they were (`~/.local/state/clinux/windows-session.json`). A workspace can be
saved and put back. Rules in `~/.config/clinux/rules.json` say where the windows of an
app go, for example `[{"App": "pavucontrol", "Space": 4, "Float": true, "Size": [600, 400],
"Corner": "top-right"}]`; App, Title (a part of it), Space, Screen, Size, Corner, Float,
Above, Sticky, Maximized and Fullscreen. A video taken out of a web page stays small and
above, in a corner. A terminal drops down from the top, windows are found by typing in the
overview, changes are undone, every window can be moved with keys alone, the screen can be
made larger around the pointer, and the bottom corners show all windows or the desktop.

Step 8: a window can be kept private (Super+Alt+P, or `"Private": true` in a rule). When
the screen is shared or a picture of it is taken, a dark box saying "Private" is shown in
its place, and the panel shows the app's name, not the window's title. Effects are settings
of the display (`"effects": {"fade": true, "slide": true, "cube": false, "wobbly": false}`
through its settings socket; fade and slide are on at first): new windows fade in,
workspaces slide or turn as the sides of a cube (sideways, or up and down with
`"vertical": true`), and a dragged window wobbles. They are
set in Settings, on the Look page, which keeps them with the other settings of the
display (blinux's system-config).
`CLINUX_SLOW=10` shows them ten times slower. Scripts and add-ons work through
`clinux-shell key NAME` (does what a shortcut does, as if it was pressed: `clinux-shell key
Super+t`) and `clinux-shell watch` (the state as JSON, one line on each change); a program
in `~/.config/autostart` starts with the session. Super+Shift+W shows the windows of the
workspace one behind the other, the next one coming to the front with each Tab.

Step 4 brought sandboxed and X11 apps, clipboard, dragging between apps, several screens
with a scale each, languages, locking and sleep, and sharing a screen or one window. Tried in a virtual
machine only, never on a real graphics card yet.

Known, and not solved:

- **Sharing** asks nobody: any program may see the screens and the windows (the owner's
  choice, docs/design-choice-log.md 22), directly through the capture protocols or through
  the desktop portal (clinux-shell; clinux-display films into a PipeWire source of its own,
  internal/pipewire, PipeWire's protocol written in Go, since 2026-12-17), which gets the
  screen with the pointer, or the window in use where only a window is wanted. The desktop
  test reads it with libpipewire, as browsers do: a window, then the screen, in one
  session. The portal closes the PipeWire connections it gave an app when its session
  ends, or an app that is gone would keep its stream, and hold up the next sharing. Firefox and Chromium share from their
  sandboxes with it. The portal answers each request to the app that asked alone, as
  xdg-desktop-portal does: the sandbox's bus filter passes that, where an answer to all
  is held back.
- Pictures for sharing are painted again and copied by the processor, in red-green-blue
  order without a swap where the watcher takes it. Handing them over in the graphics
  card's memory waits on goframework (R855).
- Every graphics card with a screen is used, each painting its own screens; one that can
  draw is the main one, which apps draw for. Tried in a virtual machine with a 3D card
  and a plain one beside it. Where another card cannot read an app's picture from the
  main card's memory, the main card reads it back for it: written for two real cards of
  different makers, and not tried yet.
- The pointer is drawn into the picture instead of by the screen's own hardware.
- Touchpad gestures and drawing tablets were tried only with devices made in a virtual
  machine, never real ones. Pinches and holds go to the app under the pointer; a pen goes
  as a pen, with its pressure and tilt, to an app that knows tablets, and as the mouse
  to any other.
- clinux types in English only for now: its package leaves out Fcitx, the input method,
  and text in every language is still shown. With Fcitx installed, Chinese, Korean and
  Russian were proven; Japanese was not.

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
| Next language, previous one | Super+Space, with Shift back |
| Launcher | Super alone, or Super+D; Super+Space where there is one language only |
| Quick settings, what was copied, list of keys, leaving | Super+A, Super+V, Super+/, Super+Escape |
| Lock | Super+L |
| Picture of the screen, a part, the window | Print, with Shift, with Alt; they go to `Pictures/Screenshots` |
| Terminal, files, browser, settings | Super+Enter, Super+E, Super+F, Super+comma |
| Stacked, tiled, strip, stages | Super+T goes to the next |
| All windows side by side | Super+W; arrows, Enter or a click to choose, Escape to leave |
| When tiled or in a strip: the next window, changing places | Super+arrows, Super+Ctrl+arrows |
| When tiled: a larger share for the large one; in a strip: wider | Super+R, or drag the edge between them |
| When tiled: out of the tiles, and back | Super+Shift+T, or double click on the title bar |
| When tiled: beside, above or below another window, as the guide shows; in a strip: changing places | Drag a title bar onto another window, near the side it goes to |
| Into a third of the screen, or two thirds | Hold Ctrl while dragging; near where two thirds meet it takes both |
| A tab of the window used before, out of the tabs | Super+G, Super+Shift+G |
| The tab before or after | Super+[ and ], or a click on the tab; the middle button closes it |
| On every workspace, above the others | Super+P, Super+O |
| With stages: into the stage used before, a stage of its own | Super+J, Super+Shift+J; a click on a stage at the side brings it to the front |
| The terminal that drops down from the top | Super+` |
| Undo a change to the windows, and again | Super+Z, Super+Shift+Z |
| Move the window with keys, change its size | Super+Alt+arrows, with Shift |
| Larger around the pointer, smaller, as it is | Super+Alt+=, Super+Alt+minus, Super+Alt+0 |
| Save this workspace, put it back as saved | Super+Alt+S, Super+Alt+R |
| Find a window | Super+W, then type a part of its name |
| All windows, the desktop | Push the pointer into the bottom left or bottom right corner |
| The next or the last workspace; all windows, and back | Three fingers or more on the touchpad: sideways; up, down |
| Keep the window private when the screen is shared, and not | Super+Alt+P |
| The windows one behind the other; Tab or the arrows bring the next to the front | Super+Shift+W |

## Folders

| folder | what |
|---|---|
| `cmd/clinux-display` | the program that has the screens, the keyboard and the mouse |
| `cmd/clinux-windows` | the program that decides where windows go |
| `cmd/clinux-shell` | the panel and everything it opens |
| `cmd/clinux-lock` | the lock and the login screen |
| `cmd/clinux-login` | logs people in, in the place of greetd: starts the login screen, checks with PAM, opens the session as logind wants and starts it; it speaks greetd's protocol to the login screen |
| `internal/talk` | what the display, the shell and the lock screen tell each other |
| `internal/own` | how the two take their own connection to the display |
| `internal/entries` | the apps that are installed, and their icons |
| `internal/link` | what the two programs tell each other |
| `internal/layout` | the decisions themselves, without any screen, so they are tested on their own |
| `internal/wire` | the connection to each app: reads what it asks, sends what happened |
| `internal/apps` | surfaces, windows, title bars, menus, keyboard, pointer and clipboard, as apps see them |
| `internal/language` | the languages there are to type in |
| `internal/shared` | reads pictures that apps left in the graphics card's memory |
| `blinux/display/seat` | borrows devices from systemd-logind, so it needs no special rights (blinux's, shared with the Terminal Workspace's console) |
| `internal/input` | keyboard, mouse and touchpad, through libinput |
| `blinux/display/kms` | puts pictures on the screens, through the kernel (blinux's, shared the same way) |

It is Go only: the system's libraries are loaded while it runs. Build with

    python3 ~/go/src/goframework.io/tools/app-workspace.py window-manager
    CGO_ENABLED=0 GOPROXY=off go build -o ../build/ ./cmd/...
