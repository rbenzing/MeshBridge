#!/usr/bin/env python3
"""Fail-closed gate for advancing minor milestones. Does not certify evidence itself."""
import argparse
import json
from pathlib import Path
import re
import sys

VERSIONS = [f'0.{i}.0' for i in range(1, 10)] + ['1.0.0']

def gate(data, target, release=False):
    if not re.fullmatch(r'\d+\.\d+\.0', target) or target not in VERSIONS:
        raise ValueError('target must be a known minor milestone (0.1.0 through 1.0.0)')
    milestones = data['milestones']
    if [m['version'] for m in milestones] != VERSIONS:
        raise ValueError('milestone inventory is incomplete or out of order')
    ids = set()
    blockers = []
    for m in milestones:
        if not m['criteria']:
            raise ValueError('empty milestone criteria')
        for c in m['criteria']:
            if not c['id'] or c['id'] in ids or c['status'] not in {'pass','open','blocked'} or not c['evidence'].strip():
                raise ValueError('invalid criterion or missing evidence')
            ids.add(c['id'])
            # Include target itself for GA: its final sign-off is required.
            if (VERSIONS.index(m['version']) < VERSIONS.index(target) or (release and m['version'] == target) or target == '1.0.0' and m['version'] == target) and c['status'] != 'pass':
                blockers.append((m['version'], c['id'], c['evidence']))
    return blockers

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('target')
    p.add_argument('--release', action='store_true', help='also require the target milestone to pass')
    p.add_argument('--manifest', type=Path, default=Path(__file__).resolve().parents[1]/'docs/MILESTONE-GATES.json')
    a=p.parse_args()
    try:
        blockers=gate(json.loads(a.manifest.read_text(encoding='utf-8')), a.target, a.release)
    except (OSError, ValueError, KeyError, TypeError, AttributeError) as e:
        print(f'INVALID GATE: {e}',file=sys.stderr)
        return 2
    for v,i,e in blockers: print(f'{v} {i}: {e}')
    print(f'{a.target}: {"BLOCKED" if blockers else "PASS"} ({len(blockers)} unresolved criteria)')
    return int(bool(blockers))

if __name__=='__main__': sys.exit(main())
