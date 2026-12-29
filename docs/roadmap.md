# Roadmap

Approved by the owner on 2026-12-15: the phases go in this order, A to D. Inside each
phase the work goes on without stopping; the big choices are put to the owner as they
come.

Where it stands on that day: blinux installs, updates and goes back safely, with
encrypted disks, hibernation, sandboxed apps and system-config, all proven in virtual
machines. clinux has its own window manager, written from scratch (steps 1 to 8 of
`window-manager.md`), painting with the graphics card, with its own panel, lock screen,
Settings window and Commander. Screen capture is open to every program. Nothing has run
on a real machine, and nothing is pushed.

## A. A desktop complete for every day, in virtual machines

1. Screen sharing that never freezes and is light: the freeze after the first picture
   fixed, and pictures no longer copied by the processor. If the fault is in
   xdg-desktop-portal-wlr, our own small portal in Go takes its place.
   *Where it stands (2026-12-15):* no freeze in Firefox over 3 minutes; the stop was
   the sandbox, which kept apps from the portal (blinux b915289). Firefox and Chromium
   share from their sandboxes with no question asked. Pictures in the display's own
   colour order are copied without a swap (6c01a2c). Handing pictures over in the
   graphics card's memory waits on the framework: R855, and R854 for the blur, both
   after goframework v0.0.7. Since 2026-12-17 clinux-display films into a PipeWire source
   of its own (window-manager/internal/pipewire, PipeWire's protocol in Go), and
   xdg-desktop-portal-wlr is gone; the release test reads a window and then the screen
   through the portal with libpipewire. Firefox and Chromium share from their sandboxes
   with it (2026-12-17, tried in a virtual machine): the screen live in the page, and
   Chromium's "Stop sharing" ends it.
2. The everyday gaps of the window manager: touchpad gestures and drawing tablets,
   screens plugged in and out with mixed scales, drag and drop between apps, old X11
   apps, more than one graphics card.
   *Where it stands (2026-12-15):* touchpad gestures (63824f4), drawing tablets (7e59e23)
   and every graphics card with a screen (4408667) are in, tried with devices made in a
   virtual machine. Screens plugged in and out with their own scales, dragging between
   apps and X11 apps were done in step 4. Left for real machines: real touchpads, pens
   and two cards of different makers.
3. Our own apps as the default set: the goframework suite (mail, music, video, images,
   office, calculator, chat, secrets) packaged, sandboxed and installed by default.
   *Where it stands (2026-12-15):* twelve apps come installed: mail, team chat, LAN
   chat, music, videos, pictures, podcasts, documents, sheets, presentations, the
   calculator and secretvault, each built from a tested commit by its own build script,
   and packed from its App Katalog manifest (`packaging/suite`). Pictures, music, videos
   and office files open with them. The desktop test installs a machine and opens each
   one. Each runs confined (B7). App Katalog
   itself is not among them: its window needs the browser runtime (CEF), and its use is
   for installing more apps once there are published releases.
4. A graphical installer on goframework, on the engine of blinux's installer.
   *Where it stands (2026-12-15):* done. The installer image shows `clinux-install` alone
   on our display (`clinux-display -alone`); it asks blinux's questions from the
   package both installers share (blinux 52f8f44), and blinux's installer in text
   takes over if the display cannot start. Tried in a virtual machine: installed an
   encrypted clinux, unlocked the disk at the next start, logged in to the desktop.
   The installer itself stays on the image, not on the machine.

## B. From prototype to product

5. Clean defaults: no development passwords or workarounds for virtual machines.
   *Where it stands (2026-12-15):* done, with nothing to change. No passwords ship, and
   root cannot log in. The guest agent starts only inside virtual machines, where each
   update's own check needs it. The tracing switches are off unless set.
6. Our own package repository and release pipeline: signed, versioned builds, an
   update channel that machines follow, Secure Boot signing.
   *Where it stands (2026-12-16):* done.
   `scripts/release.gos` makes a release: the update channel (a signed repository), the
   installer image whose machines follow it, and signed checksums. Machines take
   updates from the channel and check every package against the key (blinux
   122cea2). Secure Boot uses keys of each machine's own, enrolled at installation
   with Microsoft's, and every system is a signed kernel image (blinux 6a4e213). Where
   the channel is published, and the release key that signs it (`ALINUX_SIGNING_HOME`),
   are chosen at phase D (the owner, 2026-12-16); until then the development key signs.
7. App confinement enforced in real launches, with permissions given at installation
   and shown in Settings.
   *Where it stands (2026-12-15):* done. blinux's sandbox now also confines apps
   that are part of the system (blinux fb5e61c): they run on the system's own files,
   read-only, with a home of their own and only the access their profile gives; their
   menu entries take the place of the package's. Each default app gets such a profile
   from its App Katalog manifest (network, the person's folders, notifications; sound for
   players and chats), and every user gets them at login. Settings lists them under Apps
   as part of the system, with that access. The desktop test opens each one from its menu
   entry and checks that it runs in its sandbox and cannot see the person's files.
8. Tests that run by themselves: the whole desktop test on a 3D card and a plain one,
   updates from the release before, encrypted and plain machines.
   *Where it stands (2026-12-16):* done. `scripts/test-matrix.gos` makes a release and
   runs the whole desktop test three times, each on a machine of its own: a 3D card
   with an encrypted disk; a plain card with a disk without encryption; and the release
   before, installed with Secure Boot, updated from its channel to the new one, then
   used. It passed all three. Since 2026-12-18 every build and test script of alinux,
   blinux and clinux is in Go Script (gos, at the commit alinux's `scripts/gos.sh`
   pins); bash is left only where Arch's tools ask for it.

## B+. A slim blinux, and nothing borrowed in clinux

Asked by the owner on 2026-12-16. blinux installs quickly and small, like an
advanced Arch Linux that anyone could put KDE on by hand. clinux ships nothing that
brings GTK or Qt; goframework is its only toolkit. GLib and D-Bus are accepted where
Arch's own base and systemd bring them, but our programs use neither library.

blinux:

B1. The package list holds only a minimal robust system. Python, man pages, git, vim
    and tmux go. Sound, Bluetooth, removable disks, battery and brightness move to
    clinux. iwd stays for Wi-Fi. logrotate stays, with a rule for the plain log files
    under /var/log. Only English is built (no glibc-locales).
B2. blinux's own tests check the installed machine without Python on it.
B3. No polkit: system-config decides itself who may change settings (the admin group,
    with the password checked through PAM).
B4. The standard folders (Documents, Downloads and the rest) and the file that names
    them come from system-config's account setup, without xdg-user-dirs.

clinux:

B5. Our own login service in place of greetd.
B6. Our own terminal, on goframework, in place of foot.
B7. Our own desktop portal (file dialogs, screenshots, screen sharing, dark mode,
    opening links) in place of xdg-desktop-portal and its wlr and GTK parts.
B8. Commander opens the folders other programs hand over, with its own thumbnails;
    Thunar, tumbler and gvfs go.
B9. Dropped: nwg-look (system-config writes the theme GTK programs read), wl-clipboard,
    libnotify, dconf and its schemas, playerctl and the play keys (the panel gets
    plugins later), libpulse (the panel watches PipeWire itself). PipeWire, its ALSA and
    JACK parts, and rtkit stay.
B10. A check that nothing in clinux brings GTK or Qt, then a sweep for what is left
    over or no longer agrees: files, settings, services, code and documents that name
    what is gone.

*Where it stands (2026-12-16):* B1 to B10 are done and committed locally; the
release test in virtual machines is to show them together. B7: clinux-shell is the portal,
and since 2026-12-17 clinux-display films for it into a PipeWire source of its own,
written in Go in clinux (the old goframework R876, withdrawn): xdg-desktop-portal-wlr
and xdg-desktop-portal are no longer installed. B8 is done another way (2026-12-17): File
Explorer (codemodify/file-explorer), a suite app of its own, opens the folders other
programs hand over and answers "Show in folder" (org.freedesktop.FileManager1); Thunar,
tumbler and gvfs are gone, and with them the last GTK in clinux. Commander stays the
two-pane file manager. B9: libpulse and dconf
are still installed, as Arch's pipewire-pulse needs them, which programs that play sound
the PulseAudio way (browsers) need; nothing of ours uses them.

The owner decided (2026-12-16): firmware for every vendor (linux-firmware, as now);
printing always installed (CUPS, started by the first print, as now); the Chinese,
Japanese and Korean letters kept (adobe-source-han-sans-otc-fonts, as now). "Show in folder"
(org.freedesktop.FileManager1) is not commander's: a separate app, File Explorer
(`file-explorer`, repository codemodify/file-explorer, GUI only, D-Bus activated), will
implement it; clinux ships it once it lands.

## B++. A clean, lean and simple system

Asked by the owner on 2026-12-19, after the list of what an installation holds (477
packages, 3.2 GiB). In this order, each tried in virtual machines. 12 to 16 are done
(2026-12-19, the matrix passed), and 17 too:

12. Only Terminal and File Explorer of the suite come with the system; every other app
    from App Katalog. Python leaves with the video player's mpv and ffmpeg.
13. A new system copy is checked by starting it in a container (systemd-nspawn) before
    the restart, and by the boot counter after it, in place of a virtual machine: QEMU
    and Perl leave blinux.
14. system-config opens and closes removable drives for the user at the screen, and
    hibernates a machine whose batteries run out, in place of udisks2 and upower.
    Encrypted USB drives are unlocked with their passphrase, and locked again when
    made safe to remove (2026-12-19).
15. Real-time priority for sound by a limits rule in place of rtkit, and Secure Boot
    signing in system-update in place of sbctl: polkit leaves. system-configd answers
    the services that ask polkit (logind) with its own rule: the person at the screen
    may switch consoles, hold off sleep, and sleep, restart or turn off.
16. brightnessctl, bluetoothctl and xdg-utils replaced by system-config and an xdg-open
    of ours that follows the desktop's roles.
17. system-config as the core for devices, as systemd is for starting the system and its
    services: device files matched by maker, model, kind or serial and applied when the
    device appears, one interface and one command, the windows as clients; and the
    hardware detection that says which drivers a machine needs (done: system-config
    drivers, its devices package and hardware.d rules). Device files are done
    (2026-12-19): /etc/system-config/devices/*.device, read when the kernel tells of a
    device; the first setting opens a drive for the person at the screen when it is
    plugged in. system-config devices lists every device and the files that fit it, and
    the window manager applies device files to mice, touchpads and keyboards (speed,
    left-handed, scrolling, tap), the person's own files after the machine's, and the person's settings service applies
    them to speakers and microphones (default, volume, mute). Devices in the
    settings writes the person's files for the mice, sound devices and drives there
    (2026-12-19): 17 is done.

## B+++. Every peripheral, and polish (2026-12-22)

The owner asked for a Settings that reports and sets every peripheral, the services doing
the work and the three windows only drawing it. Done, each with tests:

- Sliders for levels; pages with nothing to show are hidden; a notice when a device is
  plugged in or out.
- Screens drawn as boxes to drag, snapping beside each other; the main screen; Identify.
- Bluetooth looks for devices in place, and pairs them from a Nearby list.
- Num Lock on, off, or as it was; a language for each keyboard.
- A tablet pen's pressure and buttons; the battery of any input device that has one.
- Apps that ask for touch get every finger (wl_touch).
- Settings in a web browser (system-config-wui).

Left: level meters that move live (needs a quick feed from the services); pictures of
every Settings page in the desktop test; window frame looks from goframework (R985, being
built by the framework).

## B4. Settings and desktop from every direction (owner, 2026-12-23)

Two studies, [settings-study.md](settings-study.md) and [desktop-study.md](desktop-study.md),
compared ours with GNOME, macOS, Windows, openSUSE, Fedora, KDE, COSMIC, Omarchy and
others. The owner chose all of the following. The order is ours: what others rest on
first, then cheap wins, then the large pieces.

Settings (system-config and its three windows):

1. How settings are changed: the `system-config` command shown under each Apply; any
   setting tried for this session only, then kept or dropped; a lock mark on what needs a
   password, and how long an approval still lasts; links between related pages, and
   settings links any app or notice can open. **Done 2026-12-23.**
2. VPN (WireGuard, OpenVPN) and company Wi-Fi (802.1X). **Done 2026-12-23**, company cable
   networks too: our own 802.1X client in Go (the owner's choice), alinux's
   system-wired-auth: EAP-TLS, PEAPv0 with MSCHAPv2, EAP-TTLS with PAP or MSCHAPv2;
   Settings, Network, "Company sign-in" on each cable card. Tested against a TLS server
   playing the switch and RADIUS; a real company network waits for real hardware.
3. Keyboard shortcuts: every one in one place, clashes found. **Done 2026-12-23**:
   the Keyboard shortcuts page, your own shortcuts, and the shell's list (Super+/) says
   what was changed.
4. Accessibility: zoom, screen reader, sticky, slow and bounce keys, on-screen keyboard,
   colour filters, mono sound. **Done 2026-12-23**, but for the screen reader: sticky,
   slow and bounce keys in the display; colour filters by the card's colour matrix or as
   pictures are copied; mono sound by WirePlumber; a keyboard on the screen from quick
   settings; zoom was there (Super+Alt+= and -). The screen reader: none for now; a
   local language model will do it later (the owner, 2026-12-23).
5. Privacy by permission: camera, microphone, screen, files, location, and which apps
   have each. **Done 2026-12-23**: the Privacy page lists, for the microphone, the camera
   (now access of its own, off unless granted) and your folders, which apps may use
   each; the panel shows when an app uses the microphone or a camera. The screen is not
   gatekept (the owner's rule), and no app knows the location: there is no location
   service.
6. A health page first, and each service's logs. **Done 2026-12-23**: Health, after
   About, says what has failed, the room on the disk, errors since the start, the
   battery's wear and the warmth, each plainly, with the errors and the whole log a
   click away; every service has "Its log". Showing a log is an action that changes
   nothing: never recorded, and free to an administrator.
7. Region formats; firewall per network; Wi-Fi hotspot and paid connections; disk
   clean-up. **Done 2026-12-23**: formats of a country apart from the language, with an
   example; a Wi-Fi network is public (nothing gets in) or not, open ones public until
   said otherwise, the daemon following the networks joined; a network paid by the
   amount is marked in /run/system-config/metered (App Katalog is to heed it); a
   hotspot by iwd's access point, sharing the other connection; clean-up of downloaded
   packages, old logs, crash reports, the Trash and small pictures. Checked in tests
   only: the VMs have no Wi-Fi.
8. Firmware updates and device security; sign-in by fingerprint, PIN or automatically;
   backup of files and settings. **In part 2026-12-23**: Health shows the device's
   security (Secure Boot, the TPM, disk encryption, the firewall, signing in); Users
   names one person signed in by itself once after each start (clinux-login, its own
   pam.d service). A PIN for the lock screen only is **done 2026-12-23** (internal/pin,
   goframework's auth-password; the first login after a start still needs the password;
   after 5 wrong PINs only the password works). Backup is skipped for now (the owner,
   2026-12-23: not sure yet that it belongs in the desktop; alinux a64931e took out the
   system-backup built that day). Firmware updates are our own in Go (the owner, 2026-12-23;
   fwupd brought back polkit, udisks2 and duktape): **done 2026-12-23**, alinux
   system-firmware reads the firmware's table (ESRT), LVFS's signed metadata (checked
   under the LVFS CA with goframework's cryptography-cms), release requirements as fwupd
   reads them (hardware ids from SMBIOS, vendor, versions), and hands checked capsules
   to the firmware (archives by goframework's CAB reader); Settings, Firmware looks and
   installs. Not yet tried on real hardware. Fingerprint sign-in: alinux
   system-fingerprint, our own, **done 2026-12-23** but for drivers: readers found on
   USB (goframework's system-usb, R1001), each person's fingers kept by the service,
   the lock screen and Settings ask it on its socket; a virtual reader proves the whole
   way in the VM test. Synaptics match-on-chip readers (06cb, 34 products, the owner's
   06cb:0123 among them): our own driver, **proven 2026-12-23 on the owner's reader**
   passed into a test machine (qemu-desktop-test --only reader, READER_TOUCH=1 with
   someone to touch it): a finger enrolled in 8 touches unlocked the lock screen, then
   was forgotten. **Open:** other makers' readers when one is at hand.

Desktop (clinux-shell, clinux-display):

9. Add-ons: "applets describe, the shell draws". Each applet is its own sandboxed
   program that sends a description; the shell draws it in the look. Signed, from App
   Katalog, with permissions asked at install; placed and set in system-config. Our own
   clock, battery and network parts use it too. **Done in part 2026-12-23**:
   window-manager/internal/applet (an applet writes a JSON line for each look: a mark of
   the look's set by name, words, a tip, a menu; it reads a line for each click, wheel
   or menu line), applets installed by a file in clinux/applets, run in their sandbox
   with `system-sandbox run`, started again when they end; the shell draws them at the
   start, beside the clock or at the end; Settings has Panel add-ons; one of our own,
   clinux-applet-load. Only the add-ons clinux ships, for now: App Katalog does not
   install them (the owner, 2026-12-23). Left: our own parts moved onto the same model.
10. The bar as settings: on any edge, floating, hiding when covered; an edit mode, and
    every part on or off.
    **Done 2026-12-23**: the display keeps room at any edge (for the dock too); the
    panel goes on any edge, upright at the left and right, floats, and hides when a
    window covers it, coming back at the pointer; a right click on it is the edit menu
    (edge, parts, floating, hiding); Settings has Panel; cards and bubbles follow its
    edge. The parts at the end are dragged into another order, the clock among them
    or back to the middle (2026-12-23); Familiar has the clock at the end.
11. Smart app icons (pinned and open in one row, Super+1..9, previews, right-click
    actions, badges and progress, End task); status extras (privacy dots, media controls,
    a clock with a calendar, the tray folded, workspace styles).
    **Done 2026-12-23**: pinned apps and windows in one row, the app's own actions and
    pinning on a right click, End task (the display stops the program), Super+Alt+1..9
    (Super+1..0 stay the workspaces'), counts and progress (LauncherEntry), a window's
    picture when the pointer rests on it; what plays, with its controls (MPRIS); the
    tray folded behind one button; workspaces as numbers or dots. The privacy dots and
    the calendar were there already.
12. Quick settings that can be arranged; a small panel per topic by key; a searchable
    menu of system commands; emoji picker; screen recording; focus timer.
    **Done 2026-12-23**: quick settings' tiles arranged,
    taken away and brought back; small cards for sound, the network and power, from the
    panel or Super+Alt+V, N, B; the launcher finds the system's commands and Settings'
    pages; an emoji picker (Super+.) that pastes; a focus timer. Screen recording:
    Ctrl+Print (or the launcher) films the screen into Videos/Screen recordings as WebM
    (VP9) with goframework's video-encode (R995), in clinux-display beside screen
    sharing; the panel's camera shows it and stops it. No sound yet.
13. Experiences to pick from, each a set of settings: today's bar, Familiar (Windows),
    Studio (macOS, with a dock), Workbench (KDE and GNOME), Keyboard (Omarchy).
    **Done 2026-12-23**: Settings' Experience sets the panel (keeping the pinned apps),
    the frames (Fluent, macOS, Breeze 6 or our own), shortcuts (Familiar puts the
    panel's apps on Super+1..9 and workspaces on Super+Ctrl), and how windows are
    arranged at first (Keyboard tiles; the display has that setting now). Studio's dock
    comes with step 17.
14. Theme everything: one switch for the bar, window frames, terminal and our apps,
    with a live preview.
    **Done 2026-12-23**: Theme's "Look of everything" sets goframework's look.json
    (the panel, Settings, the terminal, our apps) and the frames at once, each going
    to its dark or light sibling with the style; Try is the live preview. Window frames
    alone had fallen off every page; it is on Theme again.
15. Widgets on the desktop, on a board, on the lock screen, and a side sheet.
    **Done 2026-12-23**: the board, a sheet at the side (Super+B), with the time, the
    calendar, focus, what plays and each applet's card (applets can give a larger card);
    the lock screen shows what plays, with its controls, and the battery. Widgets on the
    desktop (R991, a window's layer): the clock, the calendar, what plays and applets'
    cards, chosen in Settings, Widgets, "On the desktop", at the top right under every
    window, made again when what they show changes, gone while locked. An applet's
    card shows there while the applet is on the panel.
16. The menus of the app in use in the top bar.
    **Dropped 2026-12-23** by the owner: no app menus in the top bar, ever; apps keep
    their own. What was built (KDE's appmenu in the display, the panel's menus, the
    registrar) is taken out, and goframework's R992 is closed, not built.
17. A dock, from [dock-study.md](dock-study.md) (owner, 2026-12-23): the bar and the dock
    each on one edge, never the same one, so they never overlap; at first the bar on
    top and the dock on the left, the dock as DockX and Plank are (small, floating,
    hidden when a window covers it, a click shows the app's windows). All the study's
    features: apps and indicators, the window list on click, menus and dropping files,
    placement and hiding per screen; macOS's magnification, genie, stacks, recent apps
    and bin; panel mode; applets in the dock; its looks.
    **Most of it done 2026-12-23**: at first on the left, never on the panel's edge
    (on it, it goes across); the apps kept and open, one picture each, a dot per window,
    the one in front marked, counts and progress, apps that ask lit up; a click starts,
    brings forward or puts away, and lists several windows with their pictures and close
    buttons; middle click for a new window, the wheel goes through them; right click for
    the app's actions, its windows, keeping it, closing; dragged into place or off it;
    files dropped on an app open with it, held there bring its window; Super+Alt+1..9
    and Super+Alt+D (the arrows walk it); apps used lately; the Downloads stack and the
    trash; applets in it; names beside the pictures (panel mode); on each screen or the
    first; going when covered or keeping its room; magnification; a window put away goes
    into its picture, shrinking or as a genie (Effects). Settings has Dock, and each
    experience sets it (Studio's at the bottom, magnified; none in Familiar, Workbench and
    Keyboard). While the dock is there, the panel does not show the apps.
    **The rest done 2026-12-23**: peek (pointing at a window in the list shows it alone,
    the others faint); App Exposé ("Show all its windows", the overview of one app);
    "Move to" a workspace and "Opens on" (the window manager's rules: where the person
    is, every workspace, or one); the windows of this workspace only; what a click, a
    middle click, Shift with a click and the wheel do; sub-docks (apps put in a group,
    behind one picture that opens a small dock of them); and the looks (an open app
    glowing in its picture's colour, the pictures tinted in the accent or grey, mirrored
    on a dock at the bottom). Settings has each. A window put away goes into the dock on
    its own screen. 17 is done.

## C. Real machines, when the owner says it is close

9. The owner's Intel or AMD machine: the real graphics card with pictures shown
   directly, games, HDR and variable refresh, sleep and hibernation, battery,
   brightness, Wi-Fi, Bluetooth and sound.
10. The owner's machine of every day: steps 3 and 4 of blinux's order of work.

**The mini PC (an Intel N-series, installed 2026-12-23 over the NanoKVM).** 2026-12-24:
every editable setting in about 48 areas was set, read back and restored on it, and
every add and remove action was tried (own shortcut, typing language, own service,
firewall port, group, user, hotspot name, rebinding a built-in shortcut). Fixed from it:
fields that count only with a switch or a choice are greyed in Settings until they do,
and system-config refuses a change made only of them, instead of dropping it silently
(alinux 3b208a3, clinux 3617927); Sound cards, a profile per card, so a card turned off
can be turned on again (alinux 3b208a3); ScreenView's switch is not offered before the
server exists; every look linked into the panel, the lock screen, Settings and the
Terminal (clinux 1619378, 7bb76e1; about 12 MB more each, the owner's choice), so
Look of everything draws all of them. A window brought forward by another (R886) comes
forward on 0.1.402. Then, the same day: hibernation works there, with Secure Boot
enforced on the machine's own keys (turned on in Settings, the 16 GB file made, the
machine woken by its clock: the same boot, a process in /tmp carried on after 162 s,
the lock screen first, the windows, Wi-Fi and sound on HDMI and analog as before; the
kernel's "hda control stopped" lines come while it powers off, and are harmless).
Show in folder and Open folder from another program use File Explorer's tab already at
the folder (file-explorer 92091f5). The volume is kept per socket by PipeWire (a new
socket starts at 40; the 100 seen was the muted stand-in output while the card is off):
not a fault. 2026-12-25, the owner's choice: the installer image is signed with a
release key whose certificate machines add to their firmware's database (alinux
79ce715, 0eb8659; release.gos bdf1cb3). Checked on the mini PC: the update to 0.1.407
added it by an append signed with the machine's KEK ("The firmware now also starts
clinux's signed installer images"), the machine still starts, and the 0.1.407 image
started from the KVM's USB with Secure Boot enforced, up to the installer's first step
(4 min there: archiso copies its 2.2 GB to memory, slow over the KVM's USB). File
Explorer and the Terminal take the release as their package release, so a machine's
cache no longer holds an older file of the same name (68106dc).

## D. Public release

11. The repositories pushed, documentation, images to download, and a first release
    for other developers.

### Before clinux's first release

Each of these must be true first. Strike one out only once it is checked.

- **App Katalog with the tray fix is published** on appkatalog.net (goframework R949,
  desktop-ui-platform-freedesktop). The image downloads App Katalog from there at the
  first login; without the fix its tray icon never shows from the sandbox. Once it is
  published, make the desktop test's tray line a hard check (scripts/qemu-desktop-test.gos).
  Asked for by the owner, 2026-12-22.
- **The Secure Boot release key is the real one.** Until then the development key in
  alinux/.dev-key/secure-boot signs the image, and the machines tried so far (the mini
  PC) trust its certificate: clear their firmware's keys and enroll again, or rewrite db,
  once the release key exists (`ALINUX_SIGNING_HOME`/secure-boot). (2026-12-25)
- ~~**The Terminal pin is on its dev branch again.**~~ Done 2026-12-26: terminal ef454d5
  on dev (terminald's tabbed window; a first window opens a shell when the sessions came
  back ended after a reboot), checked by the desktop test on 0.1.409: the window closed
  and opened again on the same shell, terminald killed and started again by its user
  unit. Sessions end at logout: lingering is a switch per user in Settings, off unless
  asked for (alinux a01527a; the owner, 2026-12-26). Since 2026-12-26 terminald,
  terminal-tui and their unit are blinux's `terminald` package, and the commit is
  blinux's packaging/terminal.commit (4810b5c, now on the Terminal's dev); the `terminal` package here is the
  window only (b1368cc), checked by the plain desktop test on 0.1.416. 2026-12-29: the pin
  is 8543480 on the Terminal's dev (Find in the scrollback; terminald on goframework
  vt.Shared), checked by the desktop test on 0.1.421.
- **goframework v0.0.7 is published, with R886, R958 and R959** (the next public release, VERSION in goframework.io/tools/workspace.py; this line said v0.0.8 by mistake until 2026-12-29). clinux builds
  against the published framework, not the workspace. (Their branch pins are gone:
  R886, R958 and R959 are on goframework dev.)
