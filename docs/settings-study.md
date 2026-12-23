# Settings study: what others have that we lack

Compared: GNOME Settings 47/48, macOS System Settings (Sequoia/Tahoe), Windows 11 Settings (24H2/25H2), openSUSE (YaST, and now Agama, Cockpit and Myrlyn), and Fedora (GNOME Settings plus Cockpit, firewall-config and GNOME Software). KDE Plasma 6 is our reference already. Where a detail could not be checked, it says "likely".

## 1. How each one is organised and edited

**GNOME Settings.** One window with a sidebar of about 20 panels. Since GNOME 46 a "System" panel holds the rarer things (About, Date and Time, Region and Language, Users, Remote Login, Secure Shell). Most settings are switches that take effect at once. There is no Apply button and no undo, except for Displays, which asks you to keep the new layout or reverts after a countdown. Bigger tasks (adding a user, joining a VPN, adding a printer) open small dialogs. Admin actions use a padlock-style "Unlock" or a polkit password prompt. Search in the sidebar finds panels and many settings by keyword. Panels for absent hardware (Wacom, Thunderbolt, mobile network) are hidden. GNOME 48 added Digital Wellbeing, a battery charge limit (80%, where the hardware allows it), HDR for screens that support it, and stacked notifications.

**macOS System Settings.** A sidebar like iOS. Changes are instant, with no Apply and no undo. Pages go one level deep, and details open in sheets (small panels over the page) with a "Done" button. Admin changes ask for a password or Touch ID at the moment you change them. The old padlock has been gone since Ventura. Search is strong and highlights the matching row. Devices get their own sidebar row when connected (AirPods, for example). Privacy and Security lists each permission (camera, microphone, files, screen recording, location) with the apps that hold it. Tahoe adds a Menu Bar page, more looks (clear, tinted icons) and a Control Center layout editor.

**Windows 11 Settings.** A sidebar of about 10 categories, each a long list of cards that drill down. It starts on a Home page with suggestions and quick cards (Bluetooth devices, cloud storage, "recommended settings"). Almost everything is instant. Admin-only settings carry a shield icon and raise a UAC prompt. Each page ends with "Related settings" links. Search is broad, and on Copilot+ machines an on-device AI agent lets you type "make the mouse pointer bigger": it suggests the setting and can change it after you agree. It shipped on 24H2 (KB5062660); 25H2 mostly widened it, and it is English-only so far (likely). There is still a split between Settings and the old Control Panel for some topics.

**openSUSE.** YaST was a control centre of many separate modules. Each was a small wizard with Next, Back and a final "OK" that wrote everything at once. It ran in a desktop window and in a text terminal from the same code. AutoYaST could clone a machine's setup into a file and replay it on install. For Leap 16 (2025) most of YaST is gone. The Agama installer (web-based, driven by a JSON profile, so it can run unattended) replaced it for installing. Cockpit replaced it for running the machine, and Myrlyn for packages. Snapper takes file-system snapshots before and after each change, so you can roll back.

**Fedora.** The desktop is plain GNOME Settings. Extra tools fill the gaps. firewall-config edits firewall "zones" (Home, Work, Public) and has two modes, "runtime" (now) and "permanent" (after restart), so you can try a rule and then make it stay. GNOME Software handles updates (downloaded, then installed at restart), firmware updates and a single "third-party repositories" switch. Cockpit (on Server, and an easy install on Workstation) is a web page. It has an Overview health card, logs, services, storage, networking, accounts, updates, SELinux and performance graphs, and it can manage several machines. A banner at the top switches between "limited" and "administrative" access. Some pages (SELinux, kdump) offer "View automation script", which shows the change as a shell script or Ansible.

## 2. Topics we lack or only partly have

| Topic | Who has it | What it does | Ours | Priority |
|---|---|---|---|---|
| VPN | GNOME, macOS, Windows, Cockpit | Add and connect WireGuard and OpenVPN connections, on demand | missing | high |
| Company Wi-Fi (802.1X) | all | Wi-Fi with a user name and certificate | missing | high |
| Accessibility: zoom, screen reader, sticky/slow/bounce keys, on-screen keyboard, colour filters, mono audio, captions | all three desktops | Make the machine usable with poor sight, hearing or movement | partial (high contrast, less motion) | high |
| Privacy by permission | macOS, Windows, GNOME | Lists per permission (camera, mic, location, screen, files) and which apps have each | partial (sandbox access, apps recording) | high |
| Keyboard shortcuts | all | See and change every shortcut, find clashes | missing | high |
| Firmware updates and device security | GNOME (fwupd, "Device Security"), GNOME Software, Windows | Update the firmware of the machine and its devices; report Secure Boot and similar | missing | high |
| Recovery and reset | Windows (Reset this PC, fix with Windows Update), macOS (Erase All Content) | Bring the system back to new, keeping or wiping files | partial (go back to a previous system) | medium |
| Backup | macOS (Time Machine), Windows backup, openSUSE Snapper | Back up user files and settings on a schedule, restore single files | missing | high |
| Disk clean-up | Windows Storage Sense, macOS storage tips, GNOME trash auto-empty | Show what takes space and offer to clear caches, old versions, trash | partial (space shown) | medium |
| Region formats | GNOME, macOS, Windows | Date, number, currency and first weekday apart from language | missing (likely) | medium |
| Online accounts | GNOME, macOS, Windows | One sign-in for mail, calendar and files that apps share | missing | medium |
| Wi-Fi hotspot and sharing the connection | all | Share the machine's internet over Wi-Fi | missing | medium |
| Metered connections and data use | Windows, GNOME (likely) | Hold back updates on a paid connection; show data use per app | missing | medium |
| Firewall by network | Fedora (zones), Windows (public/private) | Trust home networks more than café networks, chosen per connection | missing | medium |
| Update policy | Windows, macOS, GNOME Software | Automatic or not, when to restart, pause for a week, metered rules | partial | medium |
| Logs and problem reports | Cockpit, Windows (troubleshooters), GNOME (diagnostics) | Read system logs per service; send or keep crash reports | missing | medium |
| Health overview | Cockpit Overview, Windows Home | One page of what needs attention: failed services, low disk, updates, disk health | missing | medium |
| Screens: HDR, refresh rate, variable refresh, colour profiles | GNOME 48, macOS, Windows | Better pictures and smooth games on good screens | partial (resolution, rotation) | medium |
| Night light and Do not disturb schedules, Focus modes | macOS (Focus), Windows (Focus), GNOME | Turn on by time or sunset; Focus profiles that silence chosen apps | partial | low |
| Screen time and breaks | GNOME 48 Wellbeing, macOS, Windows | Usage per day, reminders to rest the eyes, limits | missing | low |
| Parental controls | macOS, Windows (Family), GNOME (likely, via Malcontent) | Limits for a child's account: apps, web, time | missing | low |
| Sign-in options | Windows Hello, macOS Touch ID, GNOME | Fingerprint, PIN, passkeys, automatic login | partial (password) | medium |
| Per-app graphics card | Windows, GNOME (likely, by launcher) | Pick which graphics card a game uses | missing | low |
| Per-app volume and output | Windows, GNOME (likely) | Set one app louder, or on other speakers | partial (apps playing) | medium |
| Media and file sharing | GNOME Sharing, macOS Sharing | Share music or files to TVs and phones | partial (share a folder) | low |
| Phone link and nearby sharing | Windows, macOS (Continuity) | Messages, files and notifications from the phone | missing | low |
| Clipboard history | Windows, macOS 26 | Keep past copies, with a time limit | missing | low |
| Workspaces, hot corners, window snapping | GNOME Multitasking, Windows, macOS | How windows tile and workspaces behave | partial (frames, animations) | medium |
| Search providers | GNOME, macOS (Spotlight) | Choose what the launcher search looks in | missing | low |
| Boot and kernel options, security policy | YaST (bootloader, kernel, security centre), Cockpit (SELinux, crypto) | Boot menu delay, kernel options, hardening levels | missing | low |
| Scheduled jobs | Cockpit (timers) | See and add timed jobs | partial (services) | low |
| Several machines from one place | Cockpit | Manage other machines over SSH from one page | missing | low |
| Find my device, location services | Windows, macOS, GNOME | Location for apps, find a lost laptop | missing | low |

## 3. Ideas worth adopting: how to configure, not just what

1. **"Show me the command" on every change** (best done by Cockpit). Under each Apply, show the `system-config set ...` line that does the same thing, ready to copy. We already have the command line, so this costs little. It teaches people and makes scripting easy.
2. **Try now, keep later** (best in Fedora's firewall: runtime and permanent). We already revert risky changes after 60 seconds. Widen it: let any setting be tried for this session only, with "Keep" to make it stay.
3. **One health page** (best in Cockpit's Overview; Windows Home is weaker). Before the groups, show the few things that need you: updates waiting, a failed service, a disk nearly full or ill, a battery worn down, the firewall open. Each links to its page.
4. **Two views of permissions** (best in macOS). Show "by permission" (who may use the camera) next to our "by app" view. The data is the same, so this is only a second page.
5. **Show the admin need before the click** (best in Windows' shield icon and Cockpit's access banner). Mark the settings that will ask for a password. Show "administrator for 4 more minutes" while an approval holds.
6. **Related links at the end of each page** (Windows). Sound links to Bluetooth, Power to Monitors, and so on.
7. **Open a page from anywhere** (macOS and Windows settings links). One link form, such as `settings:network/wifi`, opened by apps, notifications and the health page.
8. **Search that understands plain wishes** (Windows' agent, macOS search). We need no AI here. A list of everyday words for each setting ("bigger text", "too bright", "stop sleeping") would get most of the way.
9. **Snapshot of what changed on disk** (openSUSE Snapper). Our history could show, for each change, which files changed and how. Undo is then something a person can see and trust.
10. **One profile for install and after** (Agama, AutoYaST). Let our export file also drive the installer, so a new machine comes up set the same way.
11. **One plain switch with the reason** (Fedora's third-party repositories). Risky extras sit behind one clear switch that says in a sentence what it does.
12. **Pages that appear when the device does** (macOS AirPods, GNOME Wacom). We already do this. macOS adds one touch worth copying: the device's battery shows in the sidebar.

## 4. Where we already do better

- **Three interfaces, one service.** A window, a terminal app and a web page, all drawn from the same description. GNOME, macOS and Windows have only a window. Cockpit has only a web page. YaST had a window and a terminal, and it is being retired.
- **Risky changes reverse themselves** for network, firewall, airplane mode and screens, even if the interface dies. The others do this only for screens (Cockpit also does it for some network changes, likely).
- **History with undo across every setting.** None of the five has this for settings. Snapper only rolls back whole file-system snapshots.
- **Hand edits are respected.** YaST was known for overwriting files people had edited by hand. We refuse until you agree.
- **Export and import without passwords**, readable by people. macOS and Windows tie this to their cloud accounts.
- **Settings kept per device, by maker and model.** Others mostly have one setting for all mice or all keyboards.
- **Firewall on with nothing open.** Fedora Workstation's default zone opens ports 1025 to 65535. Ubuntu leaves its firewall off.
- **The command line and the windows are equal.** `find`, `watch` and `choices` work everywhere. GNOME and macOS have no command line that matches their windows.
- **The battery limit has a start and a stop level.** GNOME 48 offers only on or off at 80%.
- **Short approvals with no polkit.** An approval lasts five minutes for one program, and is checked over the interface's own connection.

## Sources

- GNOME 48 release notes: https://release.gnome.org/48/
- GNOME 48 features: https://itsfoss.com/news/gnome-48-features/
- Windows Settings agent: https://learn.microsoft.com/en-us/windows/configuration/settings/agent
- Windows 25H2 Settings: https://www.windowscentral.com/microsoft/windows-11/settings-apps-best-features-available-in-2025-on-windows-11-version-25h2-and-24h2 and https://winaero.com/microsoft-rolls-out-a-bunch-of-new-features-and-enhancements-for-windows-11
- macOS Tahoe: https://www.macrumors.com/2025/09/24/all-the-new-macos-tahoe-features/ and https://support.apple.com/122868
- openSUSE Leap 16 without YaST: https://lwn.net/Articles/1019688 and https://forums.opensuse.org/t/yast-is-gone-now-what/196855
- Cockpit automation scripts: https://cockpit-project.org/blog/cockpit-ansible.html and https://docs.oracle.com/en/operating-systems/oracle-linux/cockpit/cockpit-selinux_manage_script.html
