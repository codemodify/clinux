# What other window managers do best

A study for CodaLinux's own window manager, 2026-12-14. It is written from scratch: our
own program draws the screen on the graphics card, reads keyboard and mouse, and decides
how windows behave. No other window manager is underneath. `worldr` is the example for
reaching the graphics card directly.

**How this was made.** The project pages of 69 managers and tools were searched for their
features; many of those pages say little. The rest comes from general knowledge and was
not checked, so treat details about the older ones as likely, not proven. "Best seen in"
names where a feature works well, not who was first. None of them was run for this study.

## The managers looked at

| Kind | Names |
|---|---|
| Full desktops | KWin, Mutter, COSMIC, Muffin, Marco, Metacity, Xfwm, Enlightenment, Moksha, Compiz, Gala, Deepin, Budgie |
| Wayland | Hyprland, niri, Sway, SwayFX, River, Wayfire, labwc, mango, dwl, Pinnacle, MagmaWM, Jay, miracle-wm, hikari, Qtile, newm, Cage, Cagebreak, kiwmi, velox, Weston, gamescope, phoc, japokwm, Vivarium, Way Cooler |
| Tiling, older | i3, bspwm, herbstluftwm, xmonad, awesome, dwm, LeftWM, Penrose, StumpWM, ratpoison, sdorfehs, EXWM, spectrwm, Ion, Notion, wmii, Wingo, Musca, echinus, subtle, dewm, katriawm, larswm, 2bwm |
| Stacking, older | twm, tvtwm, CTWM, mwm, FVWM, AfterStep, Window Maker, Blackbox, Fluxbox, Openbox, PekWM, IceWM, JWM, Sawfish, E16, cwm, evilwm, 9wm, wmx, berry, sowm, progman, FLWM, Matchbox |
| Added to a desktop | PaperWM, Forge, Pop Shell, Tiling Assistant, gTile, Karousel, Krohnkite, Bismuth |
| Outside Linux | Windows Snap, PowerToys FancyZones, komorebi, GlazeWM, FancyWM, macOS Mission Control and Stage Manager, Rectangle, yabai, AeroSpace, Amethyst, Hammerspoon, ChromeOS, Haiku, Plan 9 rio |

## Always included

Without these it does not replace today's desktop.

- Stacked windows: move, resize, minimize, maximize, full screen, always on top
- Our title bars, drawn by us; switching with Alt+Tab, in order of last use, with previews
- Workspaces per screen; snapping to edges and corners with a preview of the result
- Several screens with their own scale, rotation and refresh rate; workspaces return to
  their screen when it is plugged in again
- Blur, shadows, rounded corners, see-through windows, smooth movement
- Shortcuts, focus by click or by pointer, touchpad gestures, all input languages
- Older X11 apps; screen sharing and screenshots through the portal; lock screen
- Sandboxed apps cannot see the screen, the clipboard history or other apps' windows
- Every setting through `system-config`, taking effect at once
- A crash of the window logic does not close apps
- Chosen by the owner: **overview of all windows, remembered positions, window groups and tabs**

## To choose from

### How windows are arranged

| Feature | What it does | Best seen in |
|---|---|---|
| Automatic tiling | Windows share the screen by themselves: main and side, grid, spiral, one at a time | dwm, xmonad, awesome |
| Scrolling strip | Windows stand side by side on an endless strip. A new one never shrinks the others | niri, PaperWM |
| Split by hand | You decide where each split goes, and nest them | i3, Sway, bspwm |
| Snap zones | You draw the zones once; a window dropped on one fills it | FancyZones, KWin |
| Fill the rest | After snapping one window, pick others for the remaining space | Windows, Tiling Assistant |
| Windows that stick | Put two edges together, and they move and resize as one | Haiku |
| Fixed frames | Empty places stay, apps always go to their own | Notion, herbstluftwm |

### Keeping order

| Feature | What it does | Best seen in |
|---|---|---|
| Drop-down windows | A key brings a terminal, notes or music over everything, and hides it again | i3, Hyprland, mango |
| Save and restore a set | "Work" opens these apps, in these places | i3, KDE activities |
| Back after restart | The session returns as it was, after an update too | KWin, macOS |
| Stages | The current task in the middle, others as small piles at the side | macOS Stage Manager |
| Window in several places | One window shown on more than one workspace | dwm, mango |
| Rules per app | This app always here, this size, this see-through | Hyprland, KWin, FVWM |
| A picture on top | A video floats small above everything, on every workspace | KWin, Hyprland |
| A new window takes the terminal's place | Open a picture from a terminal, and it uses that spot until closed | dwm, Hyprland |

### Getting around

| Feature | What it does | Best seen in |
|---|---|---|
| Find by typing | Type part of a title and go there | cwm, StumpWM |
| Letters to jump | In the overview each window shows a letter | mango |
| Marks | Name a window and return to it with one key | i3 |
| Undo for windows | Takes back the last move, resize or close of a layout | StumpWM, ratpoison |
| Shortcut guide | Hold Super, and all shortcuts appear | awesome, Windows PowerToys |
| Screen corners | Push the pointer into a corner for an action | KWin, macOS |
| Everything without a mouse | The keyboard can do all of it, the pointer included | ratpoison, Cagebreak |
| Zoom | Enlarge the screen around the pointer | KWin, Compiz, miracle-wm |

### Look and play

| Feature | What it does | Best seen in |
|---|---|---|
| Own effects | Open, close and move effects as small programs for the graphics card | niri, Hyprland |
| Wobbly windows, cube | The famous ones | Compiz, Wayfire |
| Windows in depth | Windows can be pushed back, turned and thrown | worldr |
| Dim the others | The window in use stands out | Hyprland, sdorfehs |

### Screens, games, privacy

| Feature | What it does | Best seen in |
|---|---|---|
| Games first | Variable refresh, lowest delay, scaling up, limit of pictures per second | gamescope, KWin |
| HDR and exact colours | For screens that can show them | KWin |
| Hide from sharing | Chosen windows are black for others while you share | niri |
| Switch what is shared | Change the shared window during a call | niri |

### Making it one's own

| Feature | What it does | Best seen in |
|---|---|---|
| Commands from outside | Programs can ask about windows and move them | i3, bspwm, Hyprland |
| Own layouts and add-ons | Small programs in their own process; one that crashes harms nothing | awesome, Qtile, KWin |

## Left out

| Feature | Why |
|---|---|
| A desktop larger than the screen that moves with the pointer | The scrolling strip and the overview do this better |
| Settings as source code to compile | Settings belong to `system-config` |
| Rolling a window up into its title bar | Minimizing and groups cover it |
| Add-ons inside the window manager | One bad add-on takes everything down; hence the separate process |

## What from scratch means

Our program must do what a ready-made base would have brought: choosing screen modes,
timing each picture, reading input devices, some 30 Wayland protocols, X11 apps and
sharing pictures with apps without copying them. `worldr` already shows several of these
working in Go with Vulkan, on one Intel machine. Real graphics cards and several screens
cannot be proven in a virtual machine, so that part stays unproven until the trial on
real machines.

The display part and the window logic are kept apart, so that restarting the second
never closes an app.
