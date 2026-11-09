#!/usr/bin/env bash
# Retired: generation verification belongs to the transaction engine.
printf '%s\n' \
  'coda-install-verify.sh is retired; its legacy layout/session checks cannot verify a generation.' \
  'Use coda-update for automatic QEMU verification and boot health assessment.' \
  'Use scripts/qemu-install-e2e.sh for a disposable end-to-end installation/update test.' >&2
exit 2
