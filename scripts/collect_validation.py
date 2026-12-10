#!/usr/bin/env python3
"""Collect real host test evidence; never edits the acceptance ledger."""
import argparse
import datetime
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--output', type=Path, required=True, help='new directory for evidence logs')
    p.add_argument('--native', action='store_true', help='also attempt Windows Wails/React build and actual native simulator smoke')
    a = p.parse_args()
    if a.native and os.name != 'nt':
        p.error('--native requires Windows')
    out = a.output.resolve()
    out.mkdir(parents=True, exist_ok=False)
    report = {'format': 'meshbridge-host-validation-v1', 'utc': datetime.datetime.now(datetime.timezone.utc).isoformat(), 'platform': platform.system(), 'release': platform.release(), 'machine': platform.machine(), 'checks': [], 'hardware_validated': False, 'native_requested': a.native}
    source = ROOT / 'internal/application/application.go'
    report['version_source_sha256'] = hashlib.sha256(source.read_bytes()).hexdigest()

    def run(name, cmd, timeout=300):
        log = out / (name + '.log')
        status, rc = 'fail', None
        with log.open('wb') as f:
            try:
                proc = subprocess.run(cmd, cwd=ROOT, stdout=f, stderr=subprocess.STDOUT, timeout=timeout, check=False)
                rc = proc.returncode
                status = 'pass' if rc == 0 else 'fail'
            except (OSError, subprocess.TimeoutExpired) as e:
                f.write(('\n' + str(e) + '\n').encode())
        report['checks'].append({'name': name, 'status': status, 'returncode': rc, 'log': log.name, 'sha256': hashlib.sha256(log.read_bytes()).hexdigest()})
        print(f'{name}: {status}', flush=True)
        (out / 'report.json').write_text(json.dumps(report, indent=2) + '\n', encoding='utf-8')
        return status == 'pass'

    with tempfile.TemporaryDirectory(prefix='meshbridge-validation-') as d:
        exe = str(Path(d) / ('meshbridge.exe' if os.name == 'nt' else 'meshbridge'))
        run('go-version', ['go', 'version'])
        run('go-tests', ['go', 'test', '-count=1', '-json', './...'])
        run('go-vet', ['go', 'vet', './...'])
        if os.name != 'nt':
            run('go-race', ['go', 'test', '-count=1', '-race', './...'])
        if run('host-build', ['go', 'build', '-trimpath', '-o', exe, './cmd/meshbridge']):
            report['executable_sha256'] = hashlib.sha256(Path(exe).read_bytes()).hexdigest()
            run('storage-runtime', [sys.executable, 'test/storage_smoke.py', exe], 120)
        else:
            report['checks'].append({'name': 'storage-runtime', 'status': 'not-run', 'reason': 'host build failed'})
        if a.native:
            shell = shutil.which('powershell.exe') or shutil.which('pwsh.exe') or 'powershell.exe'
            run('native-desktop-smoke', [shell, '-NoProfile', '-File', 'desktop/build-windows.ps1', '-NativeSmoke'], 1800)
    report['note'] = 'Host evidence only. Physical CP2102, BLE, real firmware, notification display and UI parity require separate verification. No ledger status is changed.'
    (out / 'report.json').write_text(json.dumps(report, indent=2) + '\n', encoding='utf-8')
    return int(any(x['status'] != 'pass' for x in report['checks']))


if __name__ == '__main__':
    sys.exit(main())
