# The desktop

| Folder | Contents |
|---|---|
| `hypr/` | Settings of Hyprland, the window manager, and its lock, idle and wallpaper tools |
| `ags/` | The panel, launcher, notifications and quick settings, written with AGS and Astal |
| `share/` | The list of keys shown by the panel |

`packaging/codalinux-desktop` builds all of it into one package.

Hyprland stands in until CodaLinux has its own window manager. People change settings with
`system-config` or the settings window. What those write for screens and the mouse is
loaded at the end of `hypr/hyprland.lua`, so it wins over what is set there.

## Good to know

- **A new Hyprland version** needs a new title bar plugin. Take its commit from
  `commit_pins` in the plugin repository's `hyprpm.toml` and put it in the PKGBUILD, which
  refuses to build with the wrong one. Without the plugin only the title bars are missing.
- **The keyboard layout** is the machine's, from `/etc/vconsole.conf`. A change reaches a
  running desktop through `coda-keyboard.path`.
- **"Stack"** (Super+T) lets the windows of a workspace overlap. It does not use
  Hyprland's groups.
- **Locking** always goes through `loginctl lock-session`, except Super+L, which starts
  `coda-hyprlock` directly. When to lock by itself is set in `system-config`; `coda-idle`
  hands those rules to hypridle. The screen also locks before the machine sleeps.
- **In a virtual machine** `coda-session` sets `CODA_VM`: blur is off, and the screen is 1920×1080, as
  virtual screens prefer a much smaller size.
