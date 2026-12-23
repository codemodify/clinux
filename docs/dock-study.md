# A dock for clinux: what the best docks do, and the best of all for us

A study for clinux, 2026-12-23. It goes deeper than the short "Docks" part of
`docs/desktop-study.md`.

**How this was made.** Web searches in December 2026 checked the current state of
DockbarX/DockX, Plank Reloaded, Latte Dock, COSMIC, nwg-dock-hyprland, macOS Tahoe and
the Windows 11 26H2 taskbar, and the Wayland preview problem. The rest is general
knowledge, not checked again. Nothing was run.

---

## 1. The docks, one by one

**DockX (DockbarX), with AWN before it.** DockbarX is a taskbar from the Ubuntu
GNOME 2 days. DockX is the same thing as a dock you can run on its own. Its best idea is
the **window list on click**. Click an app with several windows and you get a popup of
live previews with titles. Then you pick one, close one, or scroll through them. People
loved its fine control: what a click, middle-click, scroll or Shift-click does, each
set on its own. They hated the menus of settings and the X11-only code. The last release
was in 2019, and it does not run on Wayland. AWN (Avant Window Navigator) came before it,
with applets and animated icons. It is long dead.

**Docky.** Simple and pretty. It had "docklets" (weather, CPU, trash, a clock that is the
icon) and good-looking 3D shelf themes. It died when Mono went out of fashion.

**Cairo-Dock.** It does everything: dozens of applets, 3D shelves, reflections, many
animations, sub-docks (a folder icon that opens a small dock of its own). Fans love that
nothing is off-limits. Everyone else finds it heavy, busy and buggy. Its Wayland
support was never finished.

**Plank, and Plank Reloaded.** Plank is the "just a dock" dock: small, fast, few
settings, and it looks right out of the box. Its intelligent hide is the best known:
the dock hides only when a window touches it. Plank Reloaded (2025) is a live fork for
Cinnamon. It adds zoom up to 400 %, a gap from the screen edge, and pinning items to the
start or end. It is still X11 only. People love that it stays out of the way. They miss
previews.

**Latte Dock (KDE).** It was the most powerful Linux dock. It could be a dock or a full
panel, hold any Plasma widget, and use parabolic zoom. It had per-screen layouts, and
"activities" that each had their own dock. It also had colours that followed the window
below it. People adored it. Then its only maintainer left in 2023. It broke on Plasma 6,
and Ubuntu, Debian and Solus dropped it. A Plasma 6 port is "nowhere near ready".

**nwg-dock (and nwg-dock-hyprland).** A plain Wayland dock in Go, styled with CSS. It has
pinned and running apps, a workspace switcher, and a launcher button that opens an app
grid. It can hide and show from a hot spot at the screen edge. Tiling users like that
it is small and works on sway and Hyprland. It has no previews, because the compositor
does not give it the window pictures. "hyprdock" and "hypr-dock" are similar small
projects.

**Dash to Dock / Ubuntu Dock.** GNOME's overview dash made into a dock that is always
there. It has dots for running windows, scroll to cycle windows, click to show all of an
app's windows, and Unity-style counts and progress bars. Its intellihide is good. It
breaks with each GNOME release for a few weeks. Ubuntu ships it as its default dock.

**COSMIC dock (System76, Epoch 1 out December 2025).** A second panel built from the same
applets as the top bar. You can put any applet in either one. It floats or reaches the
edges, it can hide on its own, and it can be turned off. It is clean and simple, but
still young: there are bug reports of autohide leaving apps you cannot click. It is the
closest to our "applets describe, the shell draws" plan.

**Budgie and Deepin.** Budgie's icon task list has good grouping and a menu of an app's
windows, inside its panel. Deepin's dock has two modes: a macOS-like "fashion" dock and
a Windows-like "efficient" panel, switched with one click. That idea is worth copying.

**Windows docks: RocketDock, ObjectDock, Winstep Nexus.** RocketDock (2000s) brought a
smooth Mac-style zoom to Windows, with skins and minimise into the dock. ObjectDock
added tabbed docks and docklets. Winstep Nexus is still alive and the richest of them:
many docks at once, sub-docks, live previews, ambient icon colour and many effects.
People love the eye candy. They hate the nagging upgrades and how heavy they feel.

**The Windows taskbar.** It is not a dock, but it is the most used one. Its best parts:
- **Jump lists.** Right-click shows the app's recent files and actions ("New
  private window").
- **Live previews** on hover. You can close a window from its preview, and hovering
  "peeks" at it full size.
- **Progress** drawn in the icon (downloads, copies), with **badges** on top.
- **Win+1..9** opens or switches to the app in that place.
- **Combine** options: always, when full, or never (with labels).
In 2026 (26H2) it got back moving to any edge and a smaller size.

**The macOS Dock (Sequoia, Tahoe).** The model everyone copies:
- **Magnification**, and the **genie** or **scale** minimise effect into the icon or
  the app's icon.
- **Bounce** when an app wants you, and red **badges** with counts.
- **Stacks**: a folder shown as a fan, a grid or a list. Downloads is the classic one.
- A **recent apps** area, and the **trash** at the end.
- **Dock menus**: right-click shows the app's windows and its own actions, and
  Options gives "assign to this desktop" or "all desktops".
- Drag a file onto an app to open it there.
- Mission Control and App Exposé: swipe down on an icon to see only that app's windows.
Tahoe (2025) made it Liquid Glass, with clear or tinted icons. 26.1 added a switch back
to the solid look after many complaints, and macOS 27 adds an opacity slider. People love
how calm it is. They hate that it has no previews and no window list. Minimised windows
also pile up at the end.

**Launchers in the dock (Raycast, Alfred, Spotlight).** None of these is a dock. They
show that a search box is quicker than any icon. The good docks bring that in: a search
icon or a key opens the launcher next to the dock.

---

## 2. Catalogue of dock features

Effort: S = days, M = a week or two, L = more. Our compositor is ours, so effort
is lower than it was for others.

| Feature | What it does | Best seen in | Effort |
|---|---|---|---|
| **Placement and behaviour** | | | |
| Any edge | Bottom, left, right or top (top beside the bar) | Windows 26H2, Plank, macOS | S |
| Floating or edge-to-edge | Rounded island with a gap, or full-width panel | COSMIC, Plank Reloaded | S |
| Panel mode | Turn the dock into a Windows-style taskbar with labels | Latte, Deepin efficient mode | M |
| Always visible | Windows maximise up to the dock, not under it | macOS, Windows | S |
| Autohide | Hides; shows when the pointer touches the edge | All | S |
| Intellihide | Hides only when a window covers it | Plank, Dash to Dock | S |
| Hide for full screen only | Shown except for full-screen apps and games | Windows, Dash to Dock | S |
| Show by key | A key shows the dock and focuses it | nwg-dock, Dash to Dock | S |
| Pressure to reveal | Pushing hard against the edge shows it; brushing does not | Dash to Dock, GNOME | S |
| **Icons and windows** | | | |
| Pinned and running apps | Pinned stay; running ones are added | All | S |
| Grouping | One icon per app; or one per window | Windows, DockX | S |
| Window list on click | Click an app with several windows: a popup of previews | DockX, Dash to Dock | M |
| Hover previews | Live thumbnails of the app's windows on hover | Windows, Winstep | M |
| Peek | Hover a preview: that window shows full size, others fade | Windows, DockX | S |
| Close from preview | An x on each preview | Windows, DockX | S |
| Minimise into icon | Window shrinks into its app icon (genie, scale) | macOS, RocketDock | M |
| Minimised windows shown | Small window pictures in the dock, or a mark on the app | macOS | S |
| App Exposé | Gesture or key shows only this app's windows, spread out | macOS, GNOME | M |
| **Indicators** | | | |
| Running dots | Dot under a running app; one dot per window, up to 3 or 4 | Dash to Dock, Plank | S |
| Focused mark | The app in front is marked | Windows, Latte | S |
| Count badges | A number on the icon (unread mail) | macOS, Unity | S |
| Progress | A bar or ring on the icon for a long task | Windows, Unity | S |
| Attention | Bounce once or keep bouncing; or a glow | macOS, Windows flash | S |
| Launch feedback | Icon pulses until the window opens | macOS, Plank | S |
| **Interaction** | | | |
| Click to focus or minimise | Click the active app to minimise it | Windows, Dash to Dock | S |
| Scroll to cycle | Wheel over an icon walks through its windows | DockX, Dash to Dock | S |
| Middle-click new window | Opens a new window of the app | Windows, DockX | S |
| Drag files onto icons | Opens the file in that app; hold to raise its window | macOS, Windows | M |
| Drag to rearrange, drag off to remove | Move icons by dragging; drag out to unpin | macOS, Plank | S |
| Jump lists and actions | Right-click: recent files, app actions, windows | Windows, macOS menus | M |
| Super+1..9 | Opens or switches to the app at that place | Windows, Dash to Dock | S |
| Keyboard walk | A key focuses the dock; arrows and Enter | macOS (Ctrl+F3), Windows | S |
| Per-button choices | Choose what click, middle, scroll and Shift do | DockX | S |
| **Content** | | | |
| Stacks and folders | A folder as fan, grid or list, newest first | macOS | M |
| Sub-docks | An icon that opens a small dock of grouped apps | Cairo-Dock, Winstep | M |
| Recent apps | Last few apps kept in their own zone | macOS | S |
| Trash | Bin at the end; drop to delete; shows full or empty | macOS, Plank | S |
| Separators and spacers | Group the icons | macOS, Latte | S |
| Applets in the dock | Clock, weather, sound, workspaces, as icons | COSMIC, Docky, Latte | S once the model exists |
| Launch search | A dock icon or key opens the search launcher | nwg-dock, COSMIC | S |
| Workspace switcher | Small workspace buttons in the dock | COSMIC, nwg-dock | S |
| **Looks** | | | |
| Magnification | Icons grow in a smooth wave under the pointer | macOS, Plank, Latte | S |
| Zoom on hover only | Just the icon under the pointer grows | Plank Reloaded, Windows | S |
| Themes | Takes the desktop look; shapes, shelf, glass | Plank, macOS Tahoe | S with goframework looks |
| Blur and see-through | Blurred background with an opacity slider | macOS 27, KDE | M |
| Reflections, 3D shelf | Icons mirrored on a shelf | Cairo-Dock, old macOS | S |
| Per-icon colours | Glow or dot in the icon's main colour | Winstep, Latte | S |
| Tinted icons | All icons in one tint, or clear glass | macOS Tahoe | M |
| Colour follows window | Dock takes the colour of the window under it | Latte | S |
| Animations | Open, close, bounce, minimise; one "reduce motion" switch | macOS | M |
| **Many workspaces and screens** | | | |
| Dock per screen | On every screen, on the main one, or chosen screens | Latte, Windows | S |
| Windows per screen | Each dock shows only its screen's windows | Windows, Dash to Dock | S |
| Windows per workspace | Show only this workspace's windows, or all | Dash to Dock, COSMIC | S |
| Click goes to window's workspace | Switch there, or bring the window here | macOS (setting), DockX | S |
| Assign app to a workspace | Menu: "open on workspace 2" or "on all" | macOS Options menu | S |
| Dock follows pointer | On a many-screen setup it moves to the screen in use | macOS (bottom dock) | S |

---

## 3. The "best of all" dock for us

**Shape.** One dock program, apart from the top bar, drawn by the shell. Every item is
an applet that sends a description, so the app icons, trash, stacks, clock and
workspaces all use the same model as the bar. Any applet can sit in the bar or the dock
(COSMIC's idea). Settings live in system-config under Desktop > Dock. Its look comes
from the goframework look in use.

**Must-haves**
1. Pinned plus running apps, drag to rearrange, drag off to unpin.
2. Running dots (one per window, up to four) and a mark on the focused app.
3. Count badges, progress, attention bounce. Apps send these to the shell (a small
   message on our bus). The dock never asks the app.
4. **Window list on click** with live previews, close buttons and peek. This is the
   DockX idea, which macOS lacks and Linux users miss most.
5. Scroll to cycle windows; middle-click for a new window; click the active app to
   minimise it.
6. Right-click menu: windows, the app's own actions (from its .desktop file), recent
   files, pin, "open on workspace…", quit.
7. Drag a file onto an icon to open it; hover while dragging to raise the app's window.
8. Super+1..9 and a key to focus the dock for arrow keys.
9. Trash, separators, and a search button that opens our launcher.
10. Smart hide (intellihide) and full-screen hide; any edge; floating or full width.
11. A per-screen choice; each dock shows its own screen's windows.
12. One "reduce motion" switch that turns off all dock animation.

**Optional settings**
- Magnification (on or off, and size), or hover zoom only.
- Minimise effect: genie, scale, or none. Minimise into the app icon or to its own
  place.
- Stacks for any folder (Downloads by default): fan, grid or list.
- Recent apps zone (0 to 5).
- Grouping: one icon per app, or one per window with labels (panel mode).
- Windows shown: this workspace only, or all.
- Per-button actions (DockX style), for those who want them.
- Blur and opacity; per-icon colour glow; "colour follows window".
- Sub-docks (a group of apps behind one icon).
- Applets: clock, sound, battery, workspaces, now playing.

**Three ready-made presets** (one choice in system-config, as Deepin does):

| Setting | macOS-like | DockX/Plank-like | Windows-like |
|---|---|---|---|
| Place | Bottom, floating island | Bottom, floating, small | Bottom, full width, panel mode |
| Hide | Always visible | Intellihide | Always visible |
| Click on running app | Bring all its windows forward | Window list with previews | Focus; click again to minimise |
| Hover | Magnification | Small zoom, no previews | Live previews with peek |
| Grouping | One icon per app | One icon per app | One per app, labels optional |
| Minimise | Genie into the app's icon | Scale into the app's icon | Scale into the icon |
| Extras | Stacks, recent apps, trash, bounce | Scroll cycles windows, middle-click new | Jump lists, progress, Super+1..9 |
| Indicators | One small dot | One dot per window | Line under the app, wider if focused |

The default for clinux should be the **DockX/Plank** preset with jump lists and
badges added. It stays out of the way like Plank and shows windows like DockX. With
our top bar it feels close to macOS without its weak spots.

---

## 4. Pitfalls others hit, and how we avoid them

**One maintainer, one toolkit (Latte, DockbarX, Docky, AWN).** Latte died because one
person carried it on top of Plasma's moving parts, and Plasma 6 broke it. DockbarX
and Docky died with GTK 2 and Mono. *Us:* the dock is part of the shell and is built
on goframework, which we also own. There is no outside toolkit to break under it, and it
is tested with the rest of the desktop in our VMs.

**Plugins that crash the dock (Plank docklets, Cairo-Dock applets).** A broken
applet took down the whole dock. *Us:* each applet is its own sandboxed program that
only sends a description. If one crashes, its icon shows a gap or a restart, and the
dock keeps running.

**Wayland gives a dock no window pictures.** On Wayland a dock is just another
program, and it cannot see other windows. That is why nwg-dock, Plank-on-Wayland and Latte
on Wayland had no previews, and why KDE needed its own private protocol. *Us:* the
compositor draws the previews. The dock describes a "preview strip for app X", and
the compositor fills it from the windows it already holds, with no copy to another
program. Peek, App Exposé and genie minimise are compositor effects too.

**Wayland gives a dock no say in placement.** Layer-shell can stick a bar to an edge,
but popups (window lists, menus, stacks) are hard to place next to an icon. Docks
also cannot learn where a window will minimise to, or move windows between screens.
Latte reported its task list showing no windows at all under layer-shell. *Us:* the
dock's area, its popups and each icon's place are known to the window manager.
Minimise targets the real icon. Maximise leaves room for the dock, and intellihide
knows when a window covers it without asking.

**Autohide bugs (COSMIC, Dash to Dock).** Docks that hide wrongly, or leave a dead
strip where clicks do nothing. *Us:* the window manager owns input. A hidden dock
takes no clicks except its thin edge, and this is tested in the VMs on every screen
layout.

**Breaking with each desktop release (Dash to Dock).** Extensions that patch the shell
break when it moves. *Us:* the dock is not a patch. It uses the same applet contract as
the bar, which we keep stable.

**Too many settings (Cairo-Dock, Winstep, DockX).** People get lost. *Us:* three
presets up front. The fine choices sit behind "More" in system-config.

**Unloved looks (Tahoe Liquid Glass).** Apple had to add a way back to solid. *Us:* the
look comes from the goframework look in use, with an opacity slider and "reduce
transparency" from day one.

**Apps that don't tell us things.** Badges and progress need apps to report them.
*Us:* our own suite apps use a goframework call to send badges, progress and
attention. For other apps we read the Unity launcher messages where they exist and the
urgent flag on windows.
