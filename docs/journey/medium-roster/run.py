"""Strictly export local Luban tables, compile temporary Go overlays, verify or save results."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
PVP = ROOT / 'internal/pvp'


def generate(tmp, version):
    home = Path(os.environ.get('LUBAN_HOME', Path.home() / '.local/share/taf-luban'))
    if 'LUBAN_HOME' not in os.environ and not home.exists():
        home = Path.home() / 'Documents/Codex/2026-12-21/new-chat-2/work/luban'
    source = tmp / 'source'
    source.mkdir()
    conf = source / 'luban.conf'
    shutil.copy(HERE / conf.name, conf)
    shutil.copytree(HERE / 'Datas', source / 'Datas')
    if version:
        for file in (HERE / version).glob('*.csv'):
            shutil.copy(file, source / 'Datas')
    subprocess.run([os.environ.get('DOTNET', str(home / 'runtime/dotnet')),
                    os.environ.get('LUBAN_DLL', str(home / 'Luban/Luban.dll')),
                    '--conf', str(conf), '-t', 'server', '--strict', '-d', 'json',
                    '-x', 'outputDataDir=' + str(tmp / 'json')], cwd=tmp, check=True)
    for item in (tmp / 'json').glob('tb*.json'):
        item.rename(tmp / item.name)
    version = json.loads((tmp / 'tbchannel.json').read_text())[0]['version']
    print('Luban', version, flush=True)
    return version


def overlay(tmp):
    replacements = {}
    # The production engine now contains the MR8 action/field pipeline.
    # Only the isolated measurement tests need a virtual package entry.
    for src in sorted((HERE / '_lab').glob('*/*_test.go')):
        dest = ROOT / 'internal' / src.parent.name / src.name
        if dest.exists():
            raise FileExistsError(dest)
        replacements[str(dest)] = str(src)
    out = tmp / 'overlay.json'
    out.write_text(json.dumps({'Replace': replacements}))
    return out


def fingerprint(version=None):
    files = [ROOT / 'go.mod', HERE / 'run.py', HERE / 'luban.conf']
    for name in ['pvp', 'jade', 'roster']:
        base = ROOT / 'internal' / name
        files.extend(base.glob('*.go'))
        files.extend(base.rglob('*.json'))
    files.extend(HERE.glob('Datas/*.csv'))
    files.extend(HERE.glob('_lab/*/*.go'))
    if version:
        files.extend((HERE / version).glob('*.csv'))
    digest = hashlib.sha256()
    for file in sorted(files):
        digest.update(str(file.relative_to(ROOT)).encode() + b'\0' + file.read_bytes() + b'\0')
    return digest.hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--save', action='store_true', help='save generated outputs under results/')
    parser.add_argument('--probe', action='store_true', help='small tuning run')
    parser.add_argument('--only', default='', help='Go test suffix, e.g. Duel')
    parser.add_argument('--version', choices=['MR1','MR2','MR3','MR4','MR5','MR6','MR7'], help='use archived tables')
    parser.add_argument('--export', action='store_true', help='export reviewed JSON only')
    parser.add_argument('--check-export', action='store_true', help='check saved JSON against a fresh strict export')
    args = parser.parse_args()
    if not args.only and (args.probe or args.version):
        args.only = 'Duel'
    with tempfile.TemporaryDirectory(prefix='six-') as path:
        tmp = Path(path).resolve()
        stamp = fingerprint(args.version)
        version = generate(tmp, args.version)
        if version != (args.version or 'MR8'):
            raise ValueError('Unexpected version ' + version)
        if args.check_export or (not args.version and not args.export and not args.save):
            dest = HERE / 'export' / version
            for file in tmp.glob('tb*.json'):
                if (dest / file.name).read_bytes() != file.read_bytes():
                    raise ValueError('Stale export ' + file.name)
            print('Checked strict export', dest)
            if args.check_export:
                return
        if args.export:
            dest = HERE / 'export' / version
            dest.mkdir(parents=True, exist_ok=True)
            for file in tmp.glob('tb*.json'):
                shutil.copy(file, dest)
            print(dest)
            return
        env = dict(os.environ, ROSTER_DIR=str(tmp), ROSTER_PROBE=str(int(args.probe)), GOWORK='off')
        subprocess.run(['go', 'test', '-count=1', '-overlay=' + str(overlay(tmp)),
                        './internal/pvp', './internal/jade', '-run', '^TestRoster' + args.only],
                       cwd=ROOT, env=env, check=True)
        if stamp != fingerprint(args.version):
            raise ValueError('Inputs changed during run. Re-run with stable sources.')
        print('Inputs SHA256', stamp)
        dest = HERE / 'results' / (version + ('-probe' if args.probe else ''))
        if args.save:
            dest.mkdir(parents=True, exist_ok=True)
        outputs = sorted(f for f in tmp.iterdir() if f.suffix in ('.csv', '.json') and
                         f.name != 'overlay.json' and not f.name.startswith('tb'))
        if not args.only:
            expected = {'duel.csv', 'story.csv', 'hunt.csv', 'fox.csv', 'examples.csv', 'budget.csv'}
            expected.update('battle-%d.json' % i for i in range(10034, 10040))
            if set(o.name for o in outputs) != expected:
                raise ValueError('Incomplete test suite')
        for file in outputs:
            data = file.read_bytes()
            target = dest / file.name
            if args.save:
                target.write_bytes(data)
            elif not target.exists() or target.read_bytes() != data:
                raise ValueError('Result differs from ' + str(target))
            print(file.name, hashlib.sha256(data).hexdigest())


if __name__ == '__main__':
    main()
