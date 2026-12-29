"""Generate isolated candidate tables, then run the Go experiment via -overlay."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
PVP = ROOT / 'internal/pvp'
JADE = ROOT / 'internal/jade'


def generate(tmp):
    home = Path(os.environ.get('LUBAN_HOME', Path.home() / '.local/share/taf-luban'))
    dotnet = os.environ.get('DOTNET', str(home / 'runtime/dotnet'))
    dll = os.environ.get('LUBAN_DLL', str(home / 'Luban/Luban.dll'))
    subprocess.run([dotnet, dll, '--conf', str(HERE / 'luban.conf'), '-t', 'server',
                    '--strict', '-d', 'json', '-x', 'outputDataDir=' + str(tmp)],
                   cwd=tmp, check=True)


def overlay(tmp):
    replace = {}
    # Fail on engine drift. No writes to either package tree.
    def patch(file, edits):
        src = (PVP / file).read_text()
        for old, new in edits:
            if src.count(old) != 1:
                raise ValueError('Check engine change in ' + file + ' around ' + old)
            src = src.replace(old, new)
        (tmp / file).write_text(src)
        replace[str(PVP / file)] = str(tmp / file)

    patch('rules.go', [('type Rules struct {', 'type Rules struct {\n Lab *MediumLab `json:"-"`')])
    patch('battle.go', [
        ('plans := r.reveal(b, orders)', 'var plans [2]plan; if r.Lab == nil { plans = r.reveal(b, orders) }'),
        ('story.reveal(orders[0])', 'if r.Lab == nil { story.reveal(orders[0]) }'),
        ('for i := range b.Mana {', 'for i := range b.Mana { if r.Lab != nil { break }'),
        ('type Battle struct {', 'type Battle struct {\n Channel [2]ChannelState'),
        ('queue := make([]*Unit', 'if r.Lab != nil { r.beginChannelRound(b) }\n queue := make([]*Unit'),
        ('for _, actor := range queue {', 'if r.Lab != nil && r.Lab.SplitTies { alternateTies(queue) }\n for _, actor := range queue {'),
        ('action := r.strike(actor, target, b.Round, log.DurationMs, guard, effects)',
         '''if r.Lab != nil {
            r.channelCast(b, log, actor, target, guard, effects)
            continue
        }
        action := r.strike(actor, target, b.Round, log.DurationMs, guard, effects)'''),
    ])
    patch('story_effects.go', [
        ('func (s storyTurn) open() {', """func (s storyTurn) open() {
        if s.r.Lab != nil && (s.Key=="chime" || s.Key=="drought" || s.Key=="insight") { return }"""),
        ('case "eclipse":', 'case "eclipse": if s.r.Lab != nil { return 100 }'),
        ('case "summons":', 'case "summons": if s.r.Lab != nil { return fallback }'),
    ])
    for package in (PVP, JADE):
        for source in sorted((HERE / '_lab' / package.name).glob('*.go')):
            path = package / source.name
            if path.exists():
                raise FileExistsError(path)
            replace[str(path)] = str(source)
    out = tmp / 'overlay.json'
    out.write_text(json.dumps({'Replace': replace}))
    return out


def fingerprint():
    files = []
    for name in ['pvp', 'jade', 'roster']:
        base = ROOT / 'internal' / name
        files.extend(base.glob('*.go'))
        files.extend(base.rglob('*.json'))
    files.extend(HERE.glob('Datas/*.csv'))
    files.extend(HERE.rglob('_lab/*/*.go'))
    files.extend([HERE / 'run.py', HERE / 'luban.conf', ROOT / 'go.mod'])
    digest = hashlib.sha256()
    for file in sorted(files):
        digest.update(str(file.relative_to(ROOT)).encode() + b'\0' + file.read_bytes() + b'\0')
    return digest.hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--save', action='store_true', help='refresh results in this design directory')
    parser.add_argument('--probe', action='store_true', help='small tuning sample only, no result writes')
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix='medium-') as path:
        tmp = Path(path).resolve()
        generate(tmp)
        stamp = fingerprint()
        env = dict(os.environ, MEDIUM_DIR=str(tmp), MEDIUM_PROBE=str(int(args.probe)), GOWORK='off')
        subprocess.run(['go', 'test', '-count=1', '-v', '-overlay=' + str(overlay(tmp)),
                        './internal/pvp', './internal/jade', '-run', '^TestMediumLab'],
                       cwd=ROOT, env=env, check=True)
        if args.probe:
            return
        if stamp != fingerprint():
            raise ValueError('Inputs changed during run')
        print('Inputs SHA256', stamp)
        for name in ['hanjiang.json', 'budget.csv', 'duel.csv', 'story.csv', 'hunt.csv', 'early.json']:
            data = (tmp / name).read_bytes()
            dest = HERE / name
            if args.save:
                dest.write_bytes(data)
            elif not dest.exists() or data != dest.read_bytes():
                raise ValueError('Results differ for ' + name + '. Inspect before using --save.')
            print(name, hashlib.sha256(data).hexdigest())


if __name__ == '__main__':
    main()
