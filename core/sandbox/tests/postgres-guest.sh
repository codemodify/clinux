#!/usr/bin/env bash
set -euo pipefail
[[ ${CODA_SANDBOX_E2E_DISPOSABLE:-} == 1 ]] || exit 99
user=${CODA_SANDBOX_TEST_USER:-sandbox-test}
uid=$(id -u "$user")
store=${CODA_SANDBOX_TEST_STORE:-/sandbox-data/store}
binary=/usr/local/lib/codalinux/coda-sandbox
coda() { runuser -u "$user" -- env HOME="$(getent passwd "$user" | cut -d: -f6)" XDG_RUNTIME_DIR="/run/user/$uid" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" "$binary" --store "$store" "$@"; }
coda --yes network demo offline
coda --yes install demo postgresql
coda run demo /bin/bash -c 'set -e; mkdir -p "$HOME/postgres-socket"; if ! test -f "$HOME/postgres-data/PG_VERSION"; then initdb -D "$HOME/postgres-data" --no-locale --encoding=UTF8 --auth-local=peer --auth-host=scram-sha-256; fi'
coda run --background demo postgres -D /home/sandbox/postgres-data -k /home/sandbox/postgres-socket -h ''
coda run demo /bin/bash -c 'for attempt in $(seq 1 30); do pg_isready -h "$HOME/postgres-socket" && break; sleep 1; done; psql -h "$HOME/postgres-socket" -d postgres -Atc "SELECT 40+2"' | grep '^42$'
coda run demo /bin/bash -c 'if pg_isready -h 127.0.0.1 -t 2; then exit 1; fi'
coda stop demo
coda status demo | grep 'No running managed processes'
printf 'PASS real PostgreSQL background service and separate client communicate through private Unix socket while offline; no TCP listener\n'
