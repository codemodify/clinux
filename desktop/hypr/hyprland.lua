-- CodaLinux Hyprland session (Lua / Hyprland 0.55+).
-- The panel is coda-ags. A person's own ~/.config/hypr/hyprland.lua replaces this file.
-- Super+T / bar Tile↔Stack = overlapping float (coda-hypr-ws), not tabbed groups.
-- Floating titlebars: the hyprbars plugin. It only loads in the Hyprland version it was
-- built for. After an update without a matching one, windows work but have no titlebar.
-- Docs: https://wiki.hypr.land/Configuring/Start/

local hyprbars_so = "/usr/lib/codalinux/hyprbars.so"
if hl.plugin and hl.plugin.load then
    pcall(function()
        hl.plugin.load(hyprbars_so)
    end)
end

-- nil when the plugin did not load
local hyprbars = hl.plugin and hl.plugin.hyprbars

-- coda-session sets this in a virtual machine, which has no graphics acceleration.
local vm = os.getenv("CODA_VM") ~= nil

-- The machine's keyboard layout. systemd's table translates console names to these.
local layout, variant = "us", ""
pcall(function()
    local console
    for line in io.lines("/etc/vconsole.conf") do
        console = line:match('^KEYMAP="?([^"%s]+)') or console
    end
    for line in io.lines("/usr/share/systemd/kbd-model-map") do
        local name, x, _, v = line:match("^([^#%s]%S*)%s+(%S+)%s+(%S+)%s+(%S+)")
        if name and name == console then
            layout, variant = x, v ~= "-" and v or ""
            break
        end
    end
end)

local terminal = "foot"
local fileManager = "commander-gui"
local browser = "firefox"
local launcher = "coda-ags toggle launcher"
local settings = "coda-ags toggle control-center"
local clipboard = "coda-ags toggle clipboard"
local mainMod = "SUPER"

-- A virtual screen lists 640x480 as its best mode.
hl.monitor({
    output   = "",
    mode     = vm and "1920x1080@60" or "preferred",
    position = "auto",
    scale    = vm and 1 or "auto",
})

hl.env("XCURSOR_SIZE", "24")
hl.env("XDG_CURRENT_DESKTOP", "Hyprland")
hl.env("XDG_SESSION_TYPE", "wayland")
hl.env("XDG_SESSION_DESKTOP", "Hyprland")

hl.on("hyprland.start", function()
    -- Services may only start once they can find the desktop.
    hl.exec_cmd("dbus-update-activation-environment --systemd WAYLAND_DISPLAY HYPRLAND_INSTANCE_SIGNATURE XDG_CURRENT_DESKTOP XDG_SESSION_TYPE"
        .. " && systemctl --user restart hypridle.service")
    hl.exec_cmd("systemctl --user start pipewire pipewire-pulse wireplumber")
    hl.exec_cmd("/usr/lib/polkit-gnome/polkit-gnome-authentication-agent-1")
    hl.exec_cmd("coda-wallpaper")
    hl.exec_cmd("coda-ags")
    hl.exec_cmd("wl-paste --type text --watch cliphist store")
end)

hl.config({
    general = {
        gaps_in     = 6,
        gaps_out    = 12,
        border_size = 4,
        -- Floating/tiled: grab edges and corners without Super.
        resize_on_border = true,
        extend_border_grab_area = 16,
        hover_icon_on_border = true,
        col = {
            active_border   = { colors = { "rgba(3dd6f5ff)" } },
            inactive_border = "rgba(3a4550ff)",
        },
    },

    decoration = {
        rounding = 8,
        -- Keep chrome readable on floating/overlapping windows.
        shadow = {
            enabled = true,
            range   = 12,
            render_power = 3,
            color   = "rgba(00000066)",
        },
        blur = {
            enabled = not vm,
        },
    },

    animations = {
        enabled = false,
    },

    input = {
        kb_layout    = layout,
        kb_variant   = variant,
        follow_mouse = 1,
        touchpad = {
            natural_scroll = true,
            tap_to_click   = true,
        },
    },

    misc = {
        disable_hyprland_logo     = true,
        disable_splash_rendering  = true,
        force_default_wallpaper   = 0,
        -- coda-hyprlock starts a new lock when the first one crashed.
        allow_session_lock_restore = true,
    },

    cursor = {
        no_hardware_cursors = vm,
    },
})

if hyprbars then
    hl.config({
        plugin = {
            hyprbars = {
                enabled = true,
                bar_height = 28,
                bar_color = "rgba(18, 32, 40, 0.94)",
                ["col.text"] = "rgba(232, 238, 242, 1.0)",
                bar_text_font = "Liberation Sans",
                bar_text_size = 12,
                bar_text_align = "left",
                bar_buttons_alignment = "right",
                bar_padding = 10,
                bar_button_padding = 8,
                bar_part_of_window = true,
                bar_precedence_over_border = true,
                bar_blur = false,
                icon_on_hover = false,
                on_double_click = "hyprctl dispatch 'hl.dsp.window.fullscreen({ mode = \"maximized\", action = \"toggle\" })'",
            },
        },
    })

    -- Titlebar only on floating windows (Stack). Tiled stays border-only.
    hl.window_rule({
        name = "no-hyprbars-on-tiled",
        match = { float = false },
        ["hyprbars:no_bar"] = true,
    })

    -- Buttons are right-to-left: close is the rightmost (Windows/KDE order).
    hl.plugin.hyprbars.add_button({
        bg_color = "rgb(e05a5a)",
        fg_color = "rgb(ffffff)",
        size = 12,
        icon = "x",
        action = "hyprctl dispatch 'hl.dsp.window.close()'",
    })
    hl.plugin.hyprbars.add_button({
        bg_color = "rgb(3dd6f5)",
        fg_color = "rgb(102028)",
        size = 12,
        icon = "+",
        action = "hyprctl dispatch 'hl.dsp.window.fullscreen({ mode = \"maximized\", action = \"toggle\" })'",
    })
    hl.plugin.hyprbars.add_button({
        bg_color = "rgb(8a9aa3)",
        fg_color = "rgb(ffffff)",
        size = 12,
        icon = "-",
        -- Absolute path: hyprbars runs action via exec, which may lack PATH.
        action = "/usr/bin/coda-hypr-ws minimize",
    })
end

if hl.permission then
    pcall(hl.permission, hyprbars_so, "plugin", "allow")
end

hl.bind(mainMod .. " + Return", hl.dsp.exec_cmd(terminal))
hl.bind(mainMod .. " + Q", hl.dsp.window.close())
hl.bind(mainMod .. " + E", hl.dsp.exec_cmd(fileManager))
hl.bind(mainMod .. " + F", hl.dsp.exec_cmd(browser))
hl.bind(mainMod .. " + L", hl.dsp.exec_cmd("coda-hyprlock"))
hl.bind(mainMod .. " + D", hl.dsp.exec_cmd(launcher))
hl.bind(mainMod .. " + SPACE", hl.dsp.exec_cmd(launcher))
hl.bind(mainMod .. " + comma", hl.dsp.exec_cmd(settings))
hl.bind(mainMod .. " + V", hl.dsp.exec_cmd(clipboard))
hl.bind(mainMod .. " + N", hl.dsp.exec_cmd("coda-hypr-ws add"))
hl.bind(mainMod .. " + equal", hl.dsp.exec_cmd("coda-hypr-ws add"))
hl.bind(mainMod .. " + SHIFT + equal", hl.dsp.exec_cmd("coda-hypr-ws add"))
hl.bind(mainMod .. " + plus", hl.dsp.exec_cmd("coda-hypr-ws add"))
hl.bind(mainMod .. " + minus", hl.dsp.exec_cmd("coda-hypr-ws remove"))
hl.bind(mainMod .. " + T", hl.dsp.exec_cmd("coda-hypr-ws toggle-stack"))
hl.bind(mainMod .. " + TAB", hl.dsp.window.cycle_next())
hl.bind(mainMod .. " + SHIFT + TAB", hl.dsp.window.cycle_next({ next = false }))

-- New windows on a stacked (floating) workspace join the overlap cascade.
hl.on("window.open", function()
    hl.exec_cmd("coda-hypr-ws apply-new")
end)

for i = 1, 10 do
    local key = i % 10
    hl.bind(mainMod .. " + " .. key, hl.dsp.focus({ workspace = i }))
    hl.bind(mainMod .. " + SHIFT + " .. key, hl.dsp.window.move({ workspace = i }))
end

hl.bind(mainMod .. " + mouse:272", hl.dsp.window.drag(), { mouse = true })
hl.bind(mainMod .. " + mouse:273", hl.dsp.window.resize(), { mouse = true })
-- Extra resize grab if Super is awkward on a VM tablet mouse.
hl.bind("ALT + mouse:273", hl.dsp.window.resize(), { mouse = true })
-- hyprbars has no scroll hook. Non-consuming binds; coda-hypr-ws no-ops
-- unless the pointer is on a floating titlebar (KDE shade / roll-up).
hl.bind("mouse_up", hl.dsp.exec_cmd("/usr/bin/coda-hypr-ws shade up"), { n = true })
hl.bind("mouse_down", hl.dsp.exec_cmd("/usr/bin/coda-hypr-ws shade down"), { n = true })

hl.bind("XF86AudioRaiseVolume", hl.dsp.exec_cmd("wpctl set-volume -l 1 @DEFAULT_AUDIO_SINK@ 5%+"), { locked = true, repeating = true })
hl.bind("XF86AudioLowerVolume", hl.dsp.exec_cmd("wpctl set-volume @DEFAULT_AUDIO_SINK@ 5%-"), { locked = true, repeating = true })
hl.bind("XF86AudioMute", hl.dsp.exec_cmd("wpctl set-mute @DEFAULT_AUDIO_SINK@ toggle"), { locked = true })
hl.bind("XF86AudioMicMute", hl.dsp.exec_cmd("wpctl set-mute @DEFAULT_AUDIO_SOURCE@ toggle"), { locked = true })
hl.bind("XF86MonBrightnessUp", hl.dsp.exec_cmd("brightnessctl -e4 -n2 set 5%+"), { locked = true, repeating = true })
hl.bind("XF86MonBrightnessDown", hl.dsp.exec_cmd("brightnessctl -e4 -n2 set 5%-"), { locked = true, repeating = true })
hl.bind("XF86AudioNext", hl.dsp.exec_cmd("playerctl next"), { locked = true })
hl.bind("XF86AudioPause", hl.dsp.exec_cmd("playerctl play-pause"), { locked = true })
hl.bind("XF86AudioPlay", hl.dsp.exec_cmd("playerctl play-pause"), { locked = true })
hl.bind("XF86AudioPrev", hl.dsp.exec_cmd("playerctl previous"), { locked = true })

-- Last, so that what was set in Settings wins: screens, mouse, touchpad and key repeat.
pcall(dofile, (os.getenv("XDG_CONFIG_HOME") or os.getenv("HOME") .. "/.config") .. "/system-config/hyprland.lua")
