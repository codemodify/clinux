# The window manager

Written from scratch, in Go, straight to the graphics card (the owner, 2026-12-14). No
other window manager or compositor library is underneath. `worldr` is the example for
that part, not a base. What it offers comes from the [study](window-manager-study.md);
the owner chose everything offered there.

## Shape

Two programs, so that a mistake in how windows behave never closes an app:

| Program | Does | If it stops |
|---|---|---|
| Display | Screens, graphics card, keyboard, mouse, the connection to apps, drawing | The session ends, so it stays small and changes rarely |
| Windows | Where windows go, title bars, shortcuts, workspaces, tiling, overview, rules | It is started again and finds every window where it was |

Panel, launcher, notifications, login and lock screen are programs of their own. Add-ons
are too. They reach the window logic through the same commands as every other program,
and only with the user's permission. Sandboxed apps get no access.

- **Settings** are read from and changed through `system-config`.
- **goframework** does the drawing, the keyboard layouts, the messages to the system and
  the windows of our own tools. Whatever a different kind of app would also need goes
  there; what only a window manager needs stays here.
- **No C code of our own.** The graphics driver's libraries are loaded when the program
  starts, as goframework already does.
- **The graphics card is used through OpenGL ES**, which goframework already draws with
  on Intel and AMD. Vulkan, as in `worldr`, only if measuring shows that it is needed.

## Order

| Step | Done when, in a virtual machine |
|---|---|
| 1. A picture (done 2026-12-14, in a VM) | Our program starts on a bare console, draws the wallpaper and a pointer that moves, and gives the screen back |
| 2. A first app (done 2026-12-14, in a VM) | A terminal and Commander open, can be typed in and clicked, and close |
| 3. Windows (done 2026-12-14, in a VM) | Stacked windows, title bars, blur and shadows, snapping, workspaces, Alt+Tab. The window logic is killed, and no app closes |
| 4. Every app (done 2026-12-14, in a VM; sharing has a known fault, see the [readme](../window-manager/readme.md)) | Sandboxed apps, X11 apps, clipboard, dragging between apps, input languages, scaling, several screens, lock, screen sharing |
| 5. Our shell | Panel, launcher, notifications, login and lock screen. It has replaced Hyprland |
| 6. Arranging (done 2026-12-15, in a VM) | Tiling, scrolling strip, zones, windows that stick, tabs, overview, stages |
| 7. Order and ways around (done 2026-12-15, in a VM) | Drop-down windows, saved sets, restored session, rules, finding by typing, undo, shortcut guide, corners, keyboard only, zoom |
| 8. Extras (done 2026-12-15, in a VM, but for windows in depth; games and HDR wait for real machines) | Commands and add-ons, private windows while sharing, own effects, wobbly windows and the cube, windows in depth, games and HDR |

Hyprland was the desktop until step 5; `scripts/qemu-desktop-test.py` now tests ours.

## Not provable in a virtual machine

Smoothness, real graphics cards, several real screens, touchpads, variable refresh and
HDR. They wait for the trial on real machines, when the rest is nearly done.
