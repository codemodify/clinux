# What other desktops do best: bars, docks, widgets and add-ons

A study for clinux, 2026-12-23. The earlier window study (clinux/docs/window-manager-study.md) covered
how windows behave, and most of it is built. This one covers what sits around the windows:
bars, docks, menus, quick settings, widgets, and how add-ons are made. Window behaviour
appears only where something new turned up.

**How this was made.** Current facts on Omarchy, Windows 11, macOS Tahoe, GNOME, KDE Plasma
and COSMIC came from web searches and release notes, December 2026. The rest is general
knowledge and was not checked again. Nothing was run.

**Where we stand.** One 36 px bar at the top of each screen: workspace buttons, window
tiles, tray, status icons, clock in the middle. A launcher, notifications and quick
settings. Add-ons can only press shortcuts (`clinux-shell key`) and watch the state
(`clinux-shell watch`).

---

## 1. Omarchy: what's cool

Omarchy is DHH's ready-made Arch with Hyprland. Version 4 ("Quattro", August 2026) threw
out Waybar, Walker, Mako and the rest, and put the bar, launcher, menus, notifications,
lock screen and panels into one program (built on Quickshell). Highlights:

- **One key for everything.** Super+Space opens one menu that finds apps *and* system
  commands ("install", "theme", "update", "screen record"), with fuzzy and initials
  matching. Menus nest: Install, Remove, Setup, Update, Style. Users add entries in a file.
- **The whole machine is themed at once.** About 20 themes. One switch changes the desktop,
  terminal, editor, btop, notifications and lock screen, with a live preview. A key cycles
  the wallpaper. Themes are a folder with a colour file; anyone can share one by git link.
- **Small panels with their own keys.** Super+Ctrl+A sound, B Bluetooth, W network, D
  display, P power. Each is a focused panel, not a page of Settings. The network one even
  has a speed test, DNS choice and "share Wi-Fi as a QR code".
- **Bar you can drag** to any edge (it turns vertical on the sides), with a preview of where
  it lands. Double-click to make it see-through. Text turns white or black to stay readable.
- **Bar parts by number.** The panels on the right open with Super+Ctrl+1..9, counted from
  the left, and renumber themselves when parts move.
- **Status at a glance:** do not disturb, night light, stay awake, screen recording and
  dictation show as small toggles. An update icon appears by the clock when one is ready.
- **Notifications keep the last ten,** including the ones hidden by do not disturb.
- **Clipboard history that skips passwords,** and an emoji picker, built in.
- **Super+K shows every shortcut.** Defaults are memorable (Super+Return terminal,
  Super+W close, Super+C/X/V copy, cut, paste everywhere, terminals too).
- **Web apps as apps:** any site gets an icon and its own window.
- **Updates are safe:** one menu entry updates everything; a snapshot is taken first and
  the boot menu can start any earlier snapshot. "Reset computer" returns to install day.
- **First boot can be done by someone else:** the buyer picks keyboard, account and name.
- **Why it is loved:** it is opinionated and complete on day one, fast, keyboard-first,
  good-looking, and everything is one menu away. Nobody has to assemble it.
- **Weak spot:** plugins (from any git link) run unchecked inside the shell. The release
  notes themselves say "review the code first".

---

## 2. Catalogue of candidate features

S = a few days, M = one to two weeks, L = several weeks. "Have" means we have most of it.

### Bars and task bars

| Feature | What it does | Best seen in | Experience | Effort |
|---|---|---|---|---|
| Bar on any edge | Top, bottom, left or right; drag it there with a preview; vertical on the sides | Omarchy 4, KDE, Windows 11 (26H2) | any | M |
| Several bars | A top bar and a bottom bar, or different bars per screen | KDE, Cinnamon, waybar | KDE-like | M |
| Floating bar | Bar sits off the edge with rounded ends; turns solid when a window touches it | KDE 6, COSMIC | any | S |
| Hide when covered | Bar or dock hides only when a window overlaps it | Dash to Dock, KDE "dodge windows" | macOS-like | S |
| Bar edit mode | Drag parts around, add from a list, remove, set left/centre/right zones | KDE, Cinnamon, Xfce | any | M |
| Show or hide each part | A plain list of every shell part with on/off | Just Perfection | any | S |
| Start menu | Pinned grid, recent files, all apps; sections and size can be set | Windows 11 | Windows-like | M |
| Menu layouts | One menu, many looks: Windows, classic tree, full-screen grid | ArcMenu, KDE (Kickoff, Kicker) | any | M |
| Pinned and open apps in one row | One icon per app; a line under it when open; a pinned app starts on click | Windows, KDE icons-only, macOS Dock | Windows/macOS | M |
| Super+1..9 | Opens or switches to the app in place N on the bar | Windows, Omarchy | any | S |
| Previews on hover | Hovering a bar icon shows small live pictures of its windows; hover one to peek | Windows, KDE | Windows/KDE | M |
| App actions on right-click | "New private window", recent files, and the app's own actions | Windows jump lists, macOS Dock menus | any | S |
| Badges and progress | A count or a progress bar drawn on the app's icon (the standard launcher message that Firefox and Chromium already send) | macOS, Windows, Unity | any | S |
| End task | Right-click on the bar ends a stuck app | Windows 11 | Windows-like | S |
| Show desktop corner | A thin strip at the end of the bar hides all windows | Windows | Windows-like | S |
| Snap choices on the maximize button | Hover the button, pick a layout from small drawings | Windows 11 | Windows-like | S (zones exist) |
| Workspace styles | Dots, numbers, or numbers with the icons of the apps inside | GNOME, waybar | any | S |
| Active window title | The app in use is named in the bar | Omarchy, macOS | tiling/macOS | S |
| App menu in the top bar | The menus of the app in use live in the top bar | macOS, KDE global menu | macOS-like | L (our apps must send menus) |
| Tray tidy-up | Rarely used tray icons fold behind an arrow; user picks which show | macOS Tahoe, KDE, Omarchy | any | S |
| Privacy dots | A coloured dot while the microphone, camera or screen is in use; click shows which app | macOS, GNOME | any | S |
| Media controls | Play, pause, skip, artwork, seek, for whatever is playing | KDE, GNOME, Omarchy | any | S |
| Clock with calendar | Month view, events, world clocks, weather in one popup | GNOME, Windows | any | S |
| Command output part | Any script prints a line (or JSON) and it shows in the bar | waybar custom, Xfce genmon | tiling | S |
| See-through bar and readable text | Bar blurs or clears; text colour follows the wallpaper | Omarchy, Blur my Shell | any | S |

### Docks

| Feature | What it does | Best seen in | Experience | Effort |
|---|---|---|---|---|
| Dock | Separate row of app icons, bottom or side, apart from the top bar | macOS, COSMIC, Dash to Dock, nwg-dock | macOS-like | M |
| Magnify and bounce | Icons grow under the pointer; an app bounces when it wants you | macOS | macOS-like | S |
| Recent apps zone | Last three used apps kept at the end | macOS | macOS-like | S |
| Folder stacks | A folder in the dock fans out its newest files | macOS | macOS-like | M |
| Bin and trash | Drag to the bin in the dock | macOS | macOS-like | S |
| Applets in the dock too | The same parts can sit in bar or dock | COSMIC | any | S once the model exists |

### Quick settings and menus

| Feature | What it does | Best seen in | Experience | Effort |
|---|---|---|---|---|
| Arrange quick settings | Tiles can be moved, resized, added, put in the bar directly; apps can add tiles | macOS Tahoe Control Center | any | M |
| Small panels by key | Sound, Bluetooth, network, display, power each a panel with its own shortcut | Omarchy 4 | tiling | S |
| System command menu | One searchable, nested menu for system actions (install, theme, update, record) | Omarchy menu | tiling | M |
| Actions in the finder | Type "ar" to add a reminder; apps add actions; search the menus of the app in use | macOS Tahoe Spotlight, KRunner | any | M |
| Theme the whole machine | One switch restyles shell, terminal and all our apps; live preview; wallpaper key | Omarchy | any | M |
| Night light, stay awake, power mode | One-touch toggles | GNOME, KDE, Omarchy | any | S |
| Side sheet | A sheet from the right with notifications, calendar, media and widgets | Budgie Raven, Windows notification centre | any | M |
| Emoji picker | Super+. opens a searchable emoji grid | Windows, Omarchy | any | S |
| Focus timer | Do not disturb for 25 minutes, with a timer in the bar | Windows Focus | any | S |
| Screen record toggle | Start, see the red dot, stop from the bar | Omarchy, GNOME | any | S |

### Desktop widgets

| Feature | What it does | Best seen in | Experience | Effort |
|---|---|---|---|---|
| Widgets on the desktop | Clock, weather, calendar, notes, system load; fade back when a window covers them | macOS Sonoma+, KDE plasmoids, Cinnamon desklets | macOS/KDE | L |
| Widgets board | Super+W slides out a board of widgets, then hides | Windows widgets | Windows-like | M |
| Widgets on the lock screen | Weather and media on the lock screen (Windows cut it to weather alone in 2026, after complaints) | Windows, macOS | any | S once widgets exist |
| System monitor text | Plain text graphs on the wallpaper | conky, Rainmeter | tiling | S |
| Same widget, many places | One widget can live on the desktop, the bar, the side sheet or the lock screen | KDE, macOS | any | comes with the model |

### Window behaviour: only what is new

| Feature | What it does | Best seen in | Experience | Effort |
|---|---|---|---|---|
| Remembered widths per app | Each app returns to its last width on each workspace | Omarchy 4 | tiling | S |
| Fine and coarse resize keys | Two key sets: small steps and big steps | Omarchy 4 | tiling | S |
| Hide an app | Hide all of an app's windows at once (not minimize) | macOS Cmd+H | macOS-like | S |
| Dynamic workspaces | Always exactly one empty workspace at the end | GNOME | GNOME-like | have |
| Super alone opens the overview | Tap Super: overview, search and dash in one | GNOME Activities | GNOME-like | S (overview exists) |

---

## 3. Proposed experiences

Each is a preset: a set of values in system-config. Choosing one sets them; the user can
still change any part afterwards, and the preset is then shown as "custom". Settings shows
a small picture of each. Switching never loses windows or workspaces.

**1. Clinux (today's default)**
Top bar with workspaces, window tiles, tray, status icons, clock in the middle; launcher on
Super; quick settings; stacked windows with snapping. Adds: privacy dots, media controls,
tray tidy-up, clock with calendar, badges.

**2. Familiar (Windows-like)**
Bottom bar with a start menu; pinned and open apps in one row, centred or on the left;
previews on hover; Super+1..9; app actions and end task on right-click; quick settings and
notifications from the right end; show desktop corner; widgets board on Super+W; snap
choices on the maximize button; emoji picker on Super+.; stacked windows.

**3. Studio (macOS-like)**
Thin top bar with the app's name (and its menus, once our apps send them), status icons and
an arranged quick settings on the right; separate dock at the bottom with magnify, bounce,
dots, badges, recent apps and folder stacks; dock hides only when covered; full-screen app
grid; widgets on the desktop; finder with actions; Cmd+H style hide; screen corners on.

**4. Focus (GNOME-like)**
Slim top bar: an Activities button with workspace dots on the left, clock in the middle
opening notifications and calendar, one status group on the right for quick settings. No
window list. Tapping Super opens the overview with search and a dash of favourite apps.
Dynamic workspaces. Minimize hidden.

**5. Workbench (KDE-like)**
Bottom panel with a classic menu, icons-only task row, tray with fold-away arrow and a
clock; floating bar that goes solid when touched; edit mode to move everything; desktop
widgets on; several bars allowed; previews on hover; side sheet.

**6. Keyboard (tiling, Omarchy and Hyprland style)**
Thin top bar: numbered workspaces with app icons, active window title, command output
parts, small status toggles, update icon. Automatic tiling on, gaps, others dimmed. One
searchable system menu on Super+Space; apps-only launcher beside it; small panels on
Super+Ctrl+letter; theme and wallpaper keys; Super+K shortcut guide; remembered widths;
fine and coarse resize. No dock, no desktop widgets.

---

## 4. Suggested model for applets and widgets

### What others do, and what goes wrong

| Desktop | How add-ons run | What goes wrong |
|---|---|---|
| GNOME | JavaScript loaded *inside* the shell, free to change any part of it | Breaks with most GNOME releases (Dash to Dock again in GNOME 51); one bad one can end the session; no sandbox |
| KDE | QML widgets inside the Plasma shell; store with little review | A slow widget slows the whole bar; in 2024 a store theme deleted a user's files |
| Hyprland | C++ libraries loaded into the compositor, built by `hyprpm` for the exact version | Must be rebuilt for every update; a crash ends the session |
| Omarchy 4 | QML plugins from any git link, inside the shell | Not sandboxed, by its own notes |
| COSMIC | Each applet is its own program with its own window; the panel places it | Crash stays in the applet. Not sandboxed, but isolated. The best of the Linux ones |
| waybar, Xfce genmon | A script prints text or JSON; the bar shows it | Very simple and very loved; cannot do rich popups |
| macOS widgets | The app gives a *description* and a timeline of snapshots; the system draws them; sandboxed; taps run fixed actions | Limited, but never breaks the desktop and always looks native |
| Windows widgets | The app sends a card template (JSON) plus data; Windows draws it | Same strengths as macOS; looks uniform |

The lesson: code inside the shell is powerful but breaks the shell and breaks on updates.
Descriptions drawn by the shell are safe, last for years, and always match the theme.

### Our model: applets describe, the shell draws

This is the same rule as our apps: the daemon owns the state, the UI only draws what it is
told.

1. **Each applet is its own program**, started by the shell, talking over one socket. A
   crash leaves an empty slot with a small "restart" mark; the shell retries with growing
   pauses. A slow applet cannot slow the bar.
2. **It sends a description, not pixels.** A small fixed set of parts: icon, text, badge,
   progress, tooltip, menu, toggle, slider, list, small chart, button. The shell draws them
   in the current theme. Taps come back to the applet as named events.
3. **One description, many places.** The same applet can sit in a bar, a dock, quick
   settings, the side sheet, a desktop widget or the lock screen. Each place asks for the
   size it has (small, medium, large), as macOS does.
4. **Two levels.** *Simple:* any command; each line it prints (text, or a short JSON line)
   updates the part, like waybar. Good for scripts. *Full:* the socket protocol above, for
   Go programs, with a small helper package.
5. **A picture escape hatch,** only where needed (a live graph, album art): a shared image
   the shell shows, with a cap on how often it may change.
6. **Sandboxed like any app.** Applets run in the app sandbox. By default they get only the
   socket to the shell. Network, files, the list of windows (`watch`) or pressing shortcuts
   (`key`) are permissions, asked at install, the same way as for apps.
7. **Installed through App Katalog,** signed, with updates and removal like any app. No
   "add from a git link" without the same checks.
8. **Settings live in system-config.** Where each applet sits, and its options. The applet
   lists its options (name, kind, default); Settings draws the form. Presets in section 3
   are just stored layouts.
9. **The protocol carries a version and only grows.** Old applets keep working after our
   updates. This is the one thing GNOME and Hyprland get wrong.
10. **Our own parts use it too.** Clock, battery, network, sound and the tray become
    applets on the same protocol, built in. That proves it and keeps it honest.

**Framework question for later:** the description parts (icon, text, toggle, slider, list)
look like something any app with a tray icon or a quick-settings tile could use. Whether
that belongs in goframework needs the usual test: would another kind of app need it in the
same shape? Ask the owner before moving it.

---

## Sources

- Omarchy manual (v3): https://learn.omacom.io/2/the-omarchy-manual
- Omarchy 4.0 release notes: https://newreleases.io/project/github/omacom/omarchy/release/v4.0.0
- Omarchy Quattro overview: https://botmonster.com/self-hosting/omarchy-quattro-release/
- Phoronix on Omarchy 4.0: https://www.phoronix.com/news/Omarchy-4.0-Released
- Windows 11 26H2 taskbar and Start: https://www.ghacks.net/2026/07/27/windows-11-version-26h2-restores-movable-taskbar-and-adds-start-menu-section-toggles-and-search-controls/
- Windows lock screen widgets cut back: https://www.windowslatest.com/2026/09/17/microsoft-turned-windows-11s-lock-screen-into-msn-hell-now-its-undoing-most-of-it/
- macOS Tahoe Control Center: https://9to5mac.com/2025/09/11/macos-tahoe-has-big-control-center-upgrades-heres-everything-new/
- macOS Tahoe hidden features (Spotlight actions): https://www.macrumors.com/guide/macos-tahoe-hidden-features/
- COSMIC applets as processes: https://pop-os.github.io/libcosmic-book/panel-applets.html
- KDE Plasma 6.6: https://kde.org/announcements/plasma/6/6.6.0/
- GNOME extension breakage: https://gjs.guide/extensions/overview/updates-and-breakage.html and https://discussion.fedoraproject.org/t/extention-issue/202352
