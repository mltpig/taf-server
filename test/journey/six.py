"""Build or check a loopback-only six-field client against the balance overlay."""
import argparse
import importlib.util
import os
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
LAB = ROOT / 'docs/journey/medium-roster'
CLIENT = Path(os.environ.get('CLIENT_ROOT', ROOT.parent / 'ta')).resolve()
spec = importlib.util.spec_from_file_location('roster_run', LAB / 'run.py')
rules = importlib.util.module_from_spec(spec)
sys.dont_write_bytecode = True
spec.loader.exec_module(rules)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--port', type=int, default=0, help='use a fixed local port')
    parser.add_argument('--cinema', action='store_true', help='assemble optional combat11 presentation modules')
    parser.add_argument('--check', action='store_true', help='run browser tests then exit')
    parser.add_argument('--server-test', action='store_true', help='only run Go tests')
    parser.add_argument('--export', type=Path, help='export a standalone replay collection')
    parser.add_argument('--evidence', type=Path, help='directory for browser captures during --check')
    args = parser.parse_args()
    if args.cinema and args.export and (args.export.is_dir() or args.export.suffix.lower() not in ['.html', '.htm']):
        args.export = args.export / 'cinema.html'
    with tempfile.TemporaryDirectory(prefix='cinema-' if args.cinema else 'six-fields-') as d:
        tmp = Path(d).resolve()
        version = rules.generate(tmp, None)
        # Refuse a mixed-version preview, including hand-edited JSON.
        snapshot = LAB / 'export' / version
        for fresh in tmp.glob('tb*.json'):
            saved = snapshot / fresh.name
            if not saved.is_file() or saved.read_bytes() != fresh.read_bytes():
                raise ValueError('Refresh the reviewed Luban export first: ' + str(saved))
        overlay = '-overlay=' + str(rules.overlay(tmp))
        env = dict(os.environ, GOWORK='off', ROSTER_DIR=str(tmp), SERVER_ROOT=str(ROOT))
        target = './test/journey/_six'
        if args.check or args.server_test:
            subprocess.run(['go', 'test', '-count=1', '-v', overlay, target], cwd=ROOT, env=env, check=True)
            if args.server_test:
                return
        exe = str(tmp / 'trial')
        subprocess.run(['go', 'build', overlay, '-o', exe, target], cwd=ROOT, env=env, check=True)
        web = tmp / 'viewer'
        web.mkdir()
        proc = subprocess.Popen([exe, '-tables', str(tmp), '-web', str(web), '-port', str(args.port)],
                                stdout=subprocess.PIPE, text=True, cwd=ROOT)
        try:
            origin = proc.stdout.readline().strip()
            if not origin.startswith('http://127.0.0.1:'):
                raise RuntimeError('loopback server failed to start')
            build = ['node', 'scripts/six-fields/build.cjs', str(web), origin]
            if args.cinema:
                build.append('--cinema')
            subprocess.run(build, cwd=CLIENT, env=dict(os.environ, SERVER_ROOT=str(ROOT)), check=True)
            print(version, origin, flush=True)
            if args.export:
                subprocess.run(['node', 'scripts/six-fields/export.cjs', origin, str(web),
                                str(args.export.resolve())], cwd=CLIENT, check=True)
            if args.check:
                if args.cinema:
                    subprocess.run(['node', 'test/six-sampler.cjs', origin], cwd=CLIENT, env=env, check=True)
                test = 'scripts/combat11/director/check.cjs' if args.cinema else 'test/six-fields.cjs'
                cmd = ['node', test, origin]
                if args.evidence:
                    env['SIX_EVIDENCE'] = str(args.evidence.resolve())
                if args.export:
                    env['SIX_OFFLINE'] = str(args.export.resolve())
                subprocess.run(cmd, cwd=CLIENT, env=env, check=True)
            elif not args.export:
                proc.wait()
        except KeyboardInterrupt:
            pass
        finally:
            if proc.poll() is None:
                proc.terminate()
            proc.wait()


if __name__ == '__main__':
    main()
