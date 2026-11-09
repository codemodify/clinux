#!/usr/bin/env bash
# Destructive fixture setup is confined to an explicitly disposable QEMU guest.
set -euo pipefail
[[ ${CODA_SANDBOX_E2E_DISPOSABLE:-} == 1 ]] || exit 99
user=${CODA_SANDBOX_TEST_USER:-sandbox-test}
uid=$(id -u "$user")
store=${CODA_SANDBOX_TEST_STORE:-/sandbox-data/store}
binary=/usr/local/lib/codalinux/coda-sandbox
coda() { runuser -u "$user" -- env HOME="$(getent passwd "$user" | cut -d: -f6)" XDG_RUNTIME_DIR="/run/user/$uid" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" "$binary" --store "$store" "$@"; }
http="$(mktemp -d /tmp/coda-net-test.XXXXXX)"
printf 'coda-host-service\n' > "$http/index.html"
cat > "$http/server.py" <<'PYTHON'
import socket, sys
s=socket.socket(socket.AF_INET6 if ":" in sys.argv[1] else socket.AF_INET,socket.SOCK_STREAM)
s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
s.bind((sys.argv[1],int(sys.argv[2])))
s.listen()
while True:
 c,_=s.accept()
 with c:
  c.recv(8192)
  c.sendall(b"HTTP/1.0 200 OK\r\nContent-Length: 18\r\n\r\ncoda-host-service\n")
PYTHON
python3 "$http/server.py" 127.0.0.1 18888 >"$http/http.log" 2>&1 &
http_pid=$!
python3 "$http/server.py" ::1 18890 >"$http/http6.log" 2>&1 &
http6_pid=$!
trap 'kill "$http_pid" "$http6_pid" 2>/dev/null || true; rm -rf "$http"; for pid in $(ip netns pids coda-e2e-lan 2>/dev/null); do kill "$pid" 2>/dev/null || true; done; ip netns del coda-e2e-lan 2>/dev/null || true; ip link del coda-e2e-host 2>/dev/null || true; ip address del 203.0.115.1/32 dev lo 2>/dev/null || true' EXIT
# A real separately addressed LAN peer distinguishes local permission from host.
ip netns add coda-e2e-lan
ip link add coda-e2e-host type veth peer name coda-e2e-peer
ip link set coda-e2e-peer netns coda-e2e-lan
ip address add 10.77.0.1/24 dev coda-e2e-host
ip address add 203.0.114.1/24 dev coda-e2e-host
ip -6 address add fd77::1/64 dev coda-e2e-host nodad
ip link set coda-e2e-host up
ip -n coda-e2e-lan address add 10.77.0.2/24 dev coda-e2e-peer
ip -n coda-e2e-lan address add 203.0.114.2/24 dev coda-e2e-peer
ip -n coda-e2e-lan -6 address add fd77::2/64 dev coda-e2e-peer nodad
ip -n coda-e2e-lan link set lo up
ip -n coda-e2e-lan link set coda-e2e-peer up
ip netns exec coda-e2e-lan python3 "$http/server.py" 10.77.0.2 18889 >"$http/lan.log" 2>&1 &
ip netns exec coda-e2e-lan python3 "$http/server.py" 203.0.114.2 18891 >"$http/lan-public.log" 2>&1 &
ip netns exec coda-e2e-lan python3 "$http/server.py" fd77::2 18892 >"$http/lan6.log" 2>&1 &
sleep 1
curl -fsS --max-time 5 http://127.0.0.1:18888/ || { cat "$http/http.log"; exit 97; }
curl -fsS --max-time 5 http://10.77.0.2:18889/ || { cat "$http/lan.log"; ip -n coda-e2e-lan address; ip netns exec coda-e2e-lan ss -lntp; nft list ruleset; exit 98; }
nft_before=$(nft list ruleset | sha256sum)
coda --yes network demo offline
coda run demo /bin/bash -c 'if curl -fsS --max-time 3 https://archlinux.org >/dev/null 2>&1; then exit 91; fi'
coda --yes network demo internet
coda run demo /bin/bash -c 'set -e; curl -fsS --max-time 20 https://archlinux.org >/dev/null; for address in 10.0.2.2:18888 10.77.0.2:18889 203.0.114.2:18891 "[fd77::2]:18892" "[fec0::2]:18890" "[fd00::2]:18890" "[::ffff:10.0.2.2]:18888"; do if curl -gfsS --max-time 2 "http://$address/" >/dev/null 2>&1; then echo "unexpected access $address"; exit 92; fi; done'
coda --yes network demo local
coda run demo /bin/bash -c 'set -e; curl -fsS --max-time 5 http://10.77.0.2:18889/ | grep coda-host-service; curl -fsS --max-time 5 http://203.0.114.2:18891/ | grep coda-host-service; curl -gfsS --max-time 15 "http://[fd77::2]:18892/" | grep coda-host-service; if curl -fsS --max-time 2 http://10.0.2.2:18888/; then exit 93; fi; if curl -fsS --max-time 3 https://archlinux.org >/dev/null 2>&1; then exit 94; fi'
coda --yes network demo host
coda run demo /bin/bash -c 'set -e; curl -fsS --max-time 5 http://10.0.2.2:18888/ | grep coda-host-service; curl -gfsS --max-time 15 "http://[fd00::2]:18890/" | grep coda-host-service; if curl -fsS --max-time 2 http://10.77.0.2:18889/; then exit 95; fi; if curl -fsS --max-time 3 https://archlinux.org >/dev/null 2>&1; then exit 96; fi'
# A host address change must revoke transport while preserving the app.
coda --yes network demo internet
rm -f "$store/demo/data/home/network-initial" "$store/demo/data/home/network-recheck" "$store/demo/data/home/network-revoked"
coda run --background demo /bin/bash -c 'set -e; trap "exit 0" TERM; curl -fsS --max-time 20 https://archlinux.org >/dev/null; echo unsaved-work > "$HOME/network-state"; touch "$HOME/network-initial"; until test -e "$HOME/network-recheck"; do sleep 0.1; done; if curl -fsS --max-time 3 https://archlinux.org >/dev/null 2>&1; then exit 97; fi; grep unsaved-work "$HOME/network-state"; touch "$HOME/network-revoked"; while :; do sleep 1; done'
for unused in {1..100}; do [[ -f "$store/demo/data/home/network-initial" ]] && break; sleep 0.1; done
[[ -f "$store/demo/data/home/network-initial" ]]
ip address add 203.0.115.1/32 dev lo
sleep 0.2
touch "$store/demo/data/home/network-recheck"
for unused in {1..100}; do [[ -f "$store/demo/data/home/network-revoked" ]] && break; sleep 0.1; done
[[ -f "$store/demo/data/home/network-revoked" ]]
coda status demo | grep '^coda-sandbox-'
coda stop demo
ip address del 203.0.115.1/32 dev lo
coda --yes network demo offline
[[ "$nft_before" == "$(nft list ruleset | sha256sum)" ]]
printf 'PASS offline, Internet, IPv4/IPv6 local peer and host-service separation; address-change disconnect preserves app; host firewall unchanged\n'
