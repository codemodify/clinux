# settings

`coda-settings`, the Settings window of CodaLinux. It draws the areas, fields and
actions that Baseline's settings engine (`system-config`) describes, and knows no
setting itself: a setting added there shows up here. `coda-settings network` opens
that page.

It uses goframework's desktop-ui. `scripts/build-packages.sh` prepares `go.work`
and builds it into the desktop package. The look is
`packaging/codalinux-desktop/look.json`, which each person gets a copy of.

Test without a display: `GOPROXY=off go test ./...`, after `build-packages.sh` or
goframework's `tools/app-workspace.py` wrote `go.work`. `SHOTS=FOLDER` keeps pictures.
