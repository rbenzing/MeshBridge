"""Key recovery through the real CLI, for every purpose in -key-list.

usage: python key-recovery-cli.py MESHBRIDGE.exe

For each purpose: start the host once (creates every store and key), stop it,
export the key with -key-export (passphrase on redirected stdin, -key-file
omitted so the registry default is used), delete the key, check the host now
refuses to start, check a wrong passphrase is refused, restore, and check the
host starts again.
"""
import signal, subprocess, sys, tempfile
from pathlib import Path

exe = sys.argv[1]
PASS = b'correct horse battery staple 42\n'


def host(tmp):
    p = subprocess.Popen([exe, '-no-browser', '-profiles', str(tmp / 'profiles.json')], stdout=subprocess.PIPE,
                         stderr=subprocess.STDOUT, text=True, creationflags=subprocess.CREATE_NEW_PROCESS_GROUP)
    first = p.stdout.readline()
    line = p.stdout.readline()
    if not line.startswith('Local session: '):
        rest, _ = p.communicate(timeout=10)
        text = (first + line + rest).strip()
        return False, text.splitlines()[-1] if text else ''
    p.send_signal(signal.CTRL_BREAK_EVENT)
    p.wait(timeout=10)
    assert p.returncode == 0, p.returncode
    return True, ''


def cli(tmp, *args, stdin=PASS):
    r = subprocess.run([exe, '-profiles', str(tmp / 'profiles.json'), *args], input=stdin, capture_output=True)
    return r.returncode, (r.stdout + r.stderr).decode(errors='replace').strip()


with tempfile.TemporaryDirectory() as d:
    tmp = Path(d)
    ok, _ = host(tmp)
    assert ok
    code, listing = cli(tmp, '-key-list', stdin=b'')
    assert code == 0, listing
    rows = [line.split('\t') for line in listing.splitlines()]
    purposes = [r[0] for r in rows]
    assert purposes == ['chat', 'profiles', 'observations'], purposes
    for purpose, key in rows:
        key = Path(key)
        assert key.exists(), key
        bundle = tmp / (purpose + '.mbkey')
        code, out = cli(tmp, '-key-export', str(bundle), '-key-purpose', purpose)
        assert code == 0, out
        key.unlink()
        ok, refusal = host(tmp)
        assert not ok, f'{purpose}: host started without its key'
        assert not key.exists(), f'{purpose}: replacement key created'
        code, out = cli(tmp, '-key-restore', str(bundle), '-key-purpose', purpose, stdin=b'wrong passphrase, long enough\n')
        assert code != 0 and not key.exists(), f'{purpose}: wrong passphrase accepted'
        code, out = cli(tmp, '-key-restore', str(bundle), '-key-purpose', purpose)
        assert code == 0, out
        ok, why = host(tmp)
        assert ok, f'{purpose}: host refused restored key: {why}'
        reason = refusal.split(' ', 2)[-1]  # drop the log timestamp
        print(f'{purpose}: export, loss refused ("{reason}"), wrong passphrase refused, restore, restart: PASS')
print('key recovery CLI: PASS')
