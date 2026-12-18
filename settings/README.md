# settings

`clinux-settings`, the Settings window of clinux. It draws the areas, fields and
actions that blinux's settings engine (`system-config`) describes, and knows no
setting itself: a setting added there shows up here. `clinux-settings network` opens
that page.

It uses goframework's desktop-ui. `scripts/build-packages.gos` prepares `go.work`
and builds it into the desktop package. The look is
`packaging/clinux-desktop/look.json`, which each person gets a copy of.

Test without a display: `GOPROXY=off go test ./...`, after `build-packages.gos` or
goframework's `tools/app-workspace.py` wrote `go.work`. `SHOTS=FOLDER` keeps pictures.
