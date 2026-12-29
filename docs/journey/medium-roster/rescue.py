"""Run an independent two-dose study on fixed owned rosters and loadouts."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
from run import HERE, ROOT, generate, overlay

study = HERE / 'sensitivity'
with tempfile.TemporaryDirectory(prefix='rescue-') as path:
    tmp = Path(path).resolve()
    inputs = tmp / 'study'
    inputs.mkdir()
    shutil.copy(study / 'heal.csv', inputs)
    with (inputs / '__tables__.csv').open('wb') as out:
        out.write((HERE / 'Datas/__tables__.csv').read_bytes())
        out.write(b',TbRescue,Rescue,true,heal.csv,id,map,,paired study,,\n')
    # generate accepts a table override directory. Absolute paths only here.
    if generate(tmp, inputs) != 'MR8':
        raise ValueError('Study baseline must be MR8')
    mounted = overlay(tmp)
    config = json.loads(mounted.read_text())
    file = ROOT / 'internal/jade/roster_rescue_test.go'
    if file.exists():
        raise FileExistsError(file)
    config['Replace'][str(file)] = str(study / '_go/rescue_test.go')
    mounted.write_text(json.dumps(config))
    subprocess.run(['go','test','-count=1','-overlay='+str(mounted),'./internal/jade','-run','^TestRescueStudy$'],
                   cwd=ROOT, env=dict(os.environ, ROSTER_DIR=str(tmp), GOWORK='off'), check=True)
    result = (tmp / 'rescue.csv').read_bytes()
    dest = study / 'rescue.csv'
    if '--save' in sys.argv:
        dest.write_bytes(result)
    elif result != dest.read_bytes():
        raise ValueError('Rescue study results changed')
    print(result.decode())
