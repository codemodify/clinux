#!/usr/bin/env bash
set -euo pipefail
[[ ${CODA_SANDBOX_E2E_DISPOSABLE:-} == 1 ]] || exit 99
user=${CODA_SANDBOX_TEST_USER:-sandbox-test}
uid=$(id -u "$user")
store=${CODA_SANDBOX_TEST_STORE:-/sandbox-data/store}
binary=/usr/local/lib/codalinux/coda-sandbox
coda() { runuser -u "$user" -- env HOME="$(getent passwd "$user" | cut -d: -f6)" XDG_RUNTIME_DIR="/run/user/$uid" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" "$binary" --store "$store" "$@"; }
reject() { if "$@"; then printf 'Expected rejection: %q\n' "$*" >&2; exit 90; fi; }
coda --yes network demo offline
coda run demo /bin/bash -c 'set -e; test "$(id -u)" = 1000; test ! -e /sandbox-data; test ! -e /home/sandbox-test; test ! -e /run/user/1001/bus; test ! -w /usr/bin/bash; grep -q "NoNewPrivs:.*1" /proc/self/status; grep -q "Seccomp:.*2" /proc/self/status; echo durable-state > "$HOME/canary"'
set +e
coda run demo /bin/bash -c 'exit 42'
rc=$?
set -e
[[ $rc == 42 ]]
reject coda run --background demo /command-does-not-exist
# Missing mandatory setup protection cannot start the target command.
init=/usr/local/lib/codalinux/coda-sandbox-init
mv "$init" "$init.e2e-disabled"
trap 'test ! -f "$init.e2e-disabled" || mv "$init.e2e-disabled" "$init"' EXIT
reject coda run --background demo /bin/bash -c 'touch "$HOME/unexpected-unprotected-start"'
[[ ! -e "$store/demo/data/home/unexpected-unprotected-start" ]]
mv "$init.e2e-disabled" "$init"
trap - EXIT
coda run --background demo /bin/bash -c 'trap "exit 0" TERM; echo background-ready; while :; do sleep 1; done'
coda status demo | grep 'coda-sandbox-'
coda logs demo | grep background-ready
coda stop demo
coda status demo | grep 'No running managed processes'
# Incomplete stops must retain state and permissions and must not force-kill.
coda run --background demo /bin/bash -c 'trap "" TERM; while :; do sleep 1; done'
reject coda --yes network demo internet
coda permissions demo | grep '"network": "offline"'
coda status demo | grep 'coda-sandbox-'
# Fixture cleanup is explicit, outside the product's no-force-kill interface.
units=$(coda status demo | sed -n '/^coda-sandbox-.*\.service$/p')
for unit in $units; do runuser -u "$user" -- env XDG_RUNTIME_DIR="/run/user/$uid" systemctl --user kill --signal=SIGKILL --kill-whom=all "$unit"; done
sleep 0.3
coda status demo | grep 'No running managed processes'
external=$(mktemp -d /tmp/coda-external.XXXXXX)
chown "$user:$user" "$external"
printf 'external-safe\n' > "$external/sentinel"
chmod 644 "$external/sentinel"
coda --yes grant demo folder "$external" /mnt/external
coda run demo /bin/bash -c 'set -e; grep external-safe /mnt/external/sentinel; test ! -w /mnt/external/sentinel; if echo bad >/mnt/external/new-file 2>/dev/null; then exit 91; fi'
reject coda --yes clone demo rejected-clone
coda --yes --no-copy-grants clone demo copied
coda permissions copied | grep '"network": "offline"'
coda run copied /bin/bash -c 'set -e; grep durable-state "$HOME/canary"; test ! -e /mnt/external; echo clone-only > "$HOME/canary"'
coda run demo /bin/bash -c 'grep durable-state "$HOME/canary"'
reject coda del copied </dev/null
coda --yes del copied
[[ -f "$external/sentinel" ]]
# Failed package resolution and protected-runtime removal cannot activate.
before=$(sha256sum "$store/demo/metadata.json")
reject coda --yes install demo definitely-nonexistent-coda-package-2026
[[ "$before" == "$(sha256sum "$store/demo/metadata.json")" ]]
reject coda --yes remove demo bash
[[ "$before" == "$(sha256sum "$store/demo/metadata.json")" ]]
coda --yes remove demo jq
coda run demo /bin/bash -c 'set -e; ! command -v jq; grep durable-state "$HOME/canary"'
coda --yes install demo jq
coda run demo jq --version
coda --yes update --all
coda run demo /bin/bash -c 'grep durable-state "$HOME/canary"'
coda --yes revoke demo folder /mnt/external
[[ -f "$external/sentinel" ]]
rm -rf "$external"
printf 'PASS isolation, exit status, background readiness/logs, graceful/refused stop, clone, failed plans, remove/install/update, durable data\n'
