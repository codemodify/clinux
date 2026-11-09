#!/usr/bin/env bash
# Compatibility entry point; fresh installs share the Go engine.
set -euo pipefail
exec /usr/local/bin/coda-install "$@"
