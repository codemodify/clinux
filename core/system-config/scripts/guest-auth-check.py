#!/usr/bin/env python3
"""Destructive test fixtures only in a disposable Coda QEMU guest, never the host.

Exercises real polkit/PAM text authentication, two account isolation, denied
machine writes, and root ownership. Deletes only the accounts it created and
restores the locale file. It never prints the temporary account password.
"""
import json
import os
from pathlib import Path
import pty
import pwd
import re
import secrets
import select
import signal
import socket
import stat
import subprocess
import sys
import time


def run(*args, **kwargs):
    return subprocess.run(args, check=True, text=True, capture_output=True, **kwargs)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def request(op):
    with socket.socket(socket.AF_UNIX) as conn:
        conn.settimeout(10)
        conn.connect('/run/coda-system-config/apply.sock')
        conn.sendall(json.dumps({'v': 1, 'id': 'auth-test', 'op': 'exec',
                                 'plan': {'ops': [op]}}).encode() + b'\n')
        return json.loads(conn.makefile('rb').readline())


if len(sys.argv) == 2 and sys.argv[1] == '--denied-child':
    # Safe when called outside the test: an unprivileged denied request only.
    require(os.getuid() != 0, 'denial child must be unprivileged')
    response = request({'type': 'locale.lang', 'value': 'POSIX'})
    require(not response['ok'] and 'not authorized' in response.get('error', ''),
            'unattended machine mutation was not denied by polkit')
    sys.exit(0)

require(sys.argv[1:] == ['--guest'], 'usage: guest-auth-check.py --guest (disposable QEMU guest only)')
release = dict(line.split('=', 1) for line in Path('/etc/os-release').read_text().splitlines() if '=' in line)
require(release.get('ID', '').strip('"') == 'codalinux', 'refusing: not CodaLinux')
require(run('systemd-detect-virt', '--vm').stdout.strip() in ('qemu', 'kvm'), 'refusing: not a QEMU/KVM guest')
require(os.geteuid() == 0, 'guest check must run as root')
run('systemctl', 'is-active', 'system-config-apply.service')
run('systemctl', 'is-active', 'polkit.service')

locale = Path('/etc/locale.conf')
original = locale.read_bytes() if locale.exists() else None
original_mode = stat.S_IMODE(locale.stat().st_mode) if locale.exists() else 0o644
etc_owner = (Path('/etc').stat().st_uid, Path('/etc').stat().st_gid)
require(etc_owner == (0, 0), 'fixture /etc must already be root-owned')
created = []
children = []
admin, other = 'coda-auth-check-a', 'coda-auth-check-b'
password = secrets.token_urlsafe(24)


def user_command(name, *args, **kwargs):
    uid = pwd.getpwnam(name).pw_uid
    return run('runuser', '-u', name, '--', 'env', 'LC_ALL=C',
               f'XDG_RUNTIME_DIR=/run/user/{uid}', *args, **kwargs)


def terminal_apply(tui=False):
    pid, fd = pty.fork()
    if pid == 0:
        uid = pwd.getpwnam(admin).pw_uid
        command = ['system-config-tui', '-path', 'locale'] if tui else ['system-config', 'apply', 'locale']
        os.execvp('runuser', ['runuser', '-u', admin, '--', 'env', 'LC_ALL=C',
                             f'XDG_RUNTIME_DIR=/run/user/{uid}', *command])
    children.append(pid)
    output = b''
    supplied_password = False
    selected_identity = False
    edited = False
    quit_sent = False
    deadline = time.monotonic() + 90
    try:
        while time.monotonic() < deadline:
            ready, _, _ = select.select([fd], [], [], 0.2)
            if ready:
                try:
                    data = os.read(fd, 16384)
                except OSError:
                    break
                if not data:
                    break
                output += data
                text = output.decode(errors='replace')
                if tui and 'Coda Settings' in text and not edited:
                    # Enter the LANG editor, replace its value, then apply.
                    os.write(fd, b'l\r' + b'\x7f' * 64 + b'POSIX\ra')
                    edited = True
                if 'Choose identity' in text and not selected_identity:
                    match = re.search(r'(?m)^\s*(\d+)\.\s+[^\r\n]*\b' + re.escape(admin) + r'\b', text)
                    require(match is not None, 'test administrator missing from polkit identity list')
                    os.write(fd, (match.group(1) + '\n').encode())
                    selected_identity = True
                if 'Password:' in text and not supplied_password:
                    os.write(fd, (password + '\n').encode())
                    supplied_password = True
                if tui and 'applied locale' in text and not quit_sent:
                    os.write(fd, b'q')
                    quit_sent = True
        else:
            raise RuntimeError('terminal authentication timed out')
        _, status = os.waitpid(pid, 0)
        children.remove(pid)
        clean = output.decode(errors='replace').replace(password, '[redacted]')
        require(supplied_password, 'CLI never requested a PAM password: ' + clean)
        require(os.waitstatus_to_exitcode(status) == 0, 'authenticated CLI failed: ' + clean)
        require(('applied locale' if tui else '"ok": true') in clean,
                'terminal client did not report successful apply: ' + clean)
    finally:
        os.close(fd)


try:
    for name in (admin, other):
        try:
            pwd.getpwnam(name)
        except KeyError:
            pass
        else:
            raise RuntimeError('fixture user already exists: ' + name)
        run('useradd', '-m', '-s', '/bin/bash', name)
        created.append(name)
        run('loginctl', 'enable-linger', name)
        run('systemctl', 'start', f'user@{pwd.getpwnam(name).pw_uid}.service')
    run('usermod', '-aG', 'wheel', admin)
    run('chpasswd', input=admin + ':' + password + '\n')
    for name in created:
        uid = pwd.getpwnam(name).pw_uid
        model = Path(f'/run/user/{uid}/coda/system-configd.sock')
        deadline = time.monotonic() + 10
        while not model.exists() and time.monotonic() < deadline:
            time.sleep(0.1)
        require(model.exists(), 'per-user model did not start without graphics')
        require(model.stat().st_uid == uid and stat.S_IMODE(model.stat().st_mode) == 0o600,
                'model socket has unsafe owner/mode')
        user_command(name, 'system-config', 'get', 'submodels')
        user_command(name, sys.executable, __file__, '--denied-child')
    require((locale.read_bytes() if locale.exists() else None) == original, 'denied request changed locale')
    print('PASS: two accounts denied unattended machine mutation; terminal services available')

    foreign = f'/run/user/{pwd.getpwnam(other).pw_uid}/coda/system-configd.sock'
    cross = subprocess.run(['runuser', '-u', admin, '--', 'env',
                            'CODA_SYSTEM_CONFIG_SOCKET=' + foreign,
                            'system-config', 'get', 'submodels'], capture_output=True)
    require(cross.returncode != 0, 'account could read another account model')
    print('PASS: model sockets isolate accounts')

    user_command(admin, 'system-config', 'set', 'locale', '{"lang":"C.UTF-8"}')
    terminal_apply()
    require(b'LANG=C.UTF-8' in locale.read_bytes(), 'authorized locale not persisted')
    require(locale.stat().st_uid == 0 and locale.stat().st_gid == 0, 'machine file lost root ownership')
    require(stat.S_IMODE(locale.stat().st_mode) == 0o644, 'unexpected locale mode')
    require((Path('/etc').stat().st_uid, Path('/etc').stat().st_gid) == etc_owner,
            '/etc ownership changed')
    user_command(admin, sys.executable, __file__, '--denied-child')
    require(b'LANG=C.UTF-8' in locale.read_bytes(), 'authorization persisted across requests')
    print('PASS: real CLI text-agent/PAM authentication, root ownership, no cached authorization')

    terminal_apply(tui=True)
    require(b'LANG=POSIX' in locale.read_bytes(), 'TUI did not persist authorized setting')
    print('PASS: TUI yields the terminal to text authentication without consuming its password')

    for operation in ({'type': 'execute.arbitrary'}, {'type': 'display.scale', 'output': 'TEST', 'scale': 2}):
        require(not request(operation)['ok'], 'root executor accepted unknown/session operation')
    print('PASS: root executor rejects unknown and session operations')
finally:
    for pid in children:
        try:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
        except ProcessLookupError:
            pass
    if original is None:
        locale.unlink(missing_ok=True)
    else:
        locale.write_bytes(original)
        os.chmod(locale, original_mode)
    for name in reversed(created):
        uid = pwd.getpwnam(name).pw_uid
        subprocess.run(['loginctl', 'disable-linger', name], capture_output=True)
        subprocess.run(['systemctl', 'stop', f'user@{uid}.service'], capture_output=True)
        subprocess.run(['userdel', '-r', name], capture_output=True)
