"""Run one isolated balance study at a time. No generation into production paths."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import runpy
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
BASE = runpy.run_path(str(HERE.parent / "run.py"))
ROOT = BASE["ROOT"]
MODES = ("duel", "story", "hunt", "queue")


def generate(folder, tmp):
    BASE["generate"](tmp)
    conf = folder / "luban.conf"
    if not conf.exists():
        return
    source = tmp / "extra"
    source.mkdir()
    home = Path(os.environ.get("LUBAN_HOME", Path.home() / ".local/share/taf-luban"))
    dotnet = os.environ.get("DOTNET", str(home / "runtime/dotnet"))
    dll = os.environ.get("LUBAN_DLL", str(home / "Luban/Luban.dll"))
    subprocess.run([dotnet, dll, "--conf", str(conf), "-t", "server", "--strict", "-d", "json",
                    "-x", "outputDataDir=" + str(source)], cwd=tmp, check=True)
    for file in source.glob("*.json"):
        if (tmp / file.name).exists():
            raise ValueError("Candidate table name conflicts with base " + file.name)
        file.rename(tmp / file.name)


def overlay(folder, tmp):
    path = BASE["overlay"](tmp)
    files = {str(Path(k).relative_to(ROOT)): Path(v).read_text()
             for k, v in json.loads(path.read_text())["Replace"].items()}
    for package, target in [("jade", "internal/jade"), ("pvp", "internal/pvp"), ("app", "web/app")]:
        for file in sorted((folder / "_lab" / package).glob("*.go")):
            name = target + "/" + file.name
            if name in files or (ROOT / name).exists():
                raise FileExistsError(name)
            files[name] = file.read_text()
    if (folder / "hooks.py").exists():
        runpy.run_path(str(folder / "hooks.py"))["edit"](files)
    replace = {}
    for name, body in files.items():
        out = tmp / "overlay" / name
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(body)
        replace[str(ROOT / name)] = str(out)
    path.write_text(json.dumps({"Replace": replace}))
    return path


def fingerprint(mode):
    paths = {ROOT / "go.mod", ROOT / "go.sum", HERE / "run.py", HERE.parent / "run.py"}
    for folder in (HERE.parent, HERE / mode):
        paths.update(folder.glob("Datas/*.csv"))
        paths.update(folder.glob("_lab/*/*.go"))
        paths.update(folder.glob("*.conf"))
    for package in ("jade", "pvp", "roster", "arena"):
        folder = ROOT / "internal" / package
        paths.update(folder.glob("*.go"))
        paths.update(folder.glob("luban/*.json"))
    folder = HERE / mode
    paths.update(folder.glob("*.cjs"))
    paths.update(folder.glob("hooks.py"))
    paths.add(folder / "outputs.txt")
    if mode == "duel":
        paths.update([ROOT / "web/app/arena_power.go", HERE / "queue/Datas/search.csv"])
    if mode == "queue":
        paths.update((ROOT / "web/app").glob("*.go"))
    if mode == "hunt":
        paths.update([ROOT / "configs/tinglan/Datas/hero.csv", HERE.parent / "hunt.csv",
                      ROOT.parent / "ta/assets/scripts/app/module/pve/HuntMotion.ts"])
    digest = hashlib.sha256()
    for path in sorted(paths):
        digest.update(str(path.relative_to(ROOT.parent)).encode() + b"\0" + path.read_bytes() + b"\0")
    return digest.hexdigest()


def run(mode, args):
    folder = HERE / mode
    with tempfile.TemporaryDirectory(prefix="medium-" + mode + "-") as work:
        tmp = Path(work).resolve()
        stamp = fingerprint(mode)
        generate(folder, tmp)
        ov = overlay(folder, tmp)
        env = {k: v for k, v in os.environ.items() if not k.startswith(("TAF_DB_", "TAF_TEST_"))}
        env.update(MEDIUM_DIR=str(tmp), MEDIUM_PROBE=str(int(args.probe)), GOWORK="off")
        env.setdefault("GOMAXPROCS", "5")
        packages = ["./web/app"] if mode == "queue" else ["./internal/pvp", "./internal/jade"]
        tests = "^TestBalance" + mode.title()
        if mode == "duel" and not args.probe:
            tests += "|^TestMediumLab(Windows|LethalAndRestore|Contribution|Hanjiang|Budget)$"
        subprocess.run(["go", "test", "-count=1", "-timeout=15m", "-v", "-overlay=" + str(ov),
                        *packages, "-run", tests], cwd=ROOT, env=env, check=True)
        if args.probe:
            return
        if stamp != fingerprint(mode):
            raise ValueError("Inputs changed during " + mode)
        print(mode, "inputs", stamp, flush=True)
        if mode == "duel":
            for name in ("hanjiang.json", "budget.csv"):
                if (tmp / name).read_bytes() != (HERE.parent / name).read_bytes():
                    raise ValueError("Base regression changed " + name)
        names = (folder / "outputs.txt").read_text().split()
        if not names or any(Path(name).name != name for name in names):
            raise ValueError("Missing output list for " + mode)
        outputs = {name: (tmp / name).read_bytes() for name in names}
        for name, data in outputs.items():
            dest = folder / name
            if not data or dest.is_symlink():
                raise ValueError(name)
            if args.save:
                dest.write_bytes(data)
            elif not dest.exists() or data != dest.read_bytes():
                raise ValueError("Inspect result drift before refreshing " + str(dest))
            print(mode, name, hashlib.sha256(data).hexdigest(), flush=True)


if __name__ == "__main__":
    os.chdir(ROOT)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=(*MODES, "all"), default="all", nargs="?")
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--save", action="store_true", help="refresh files listed by each study")
    group.add_argument("--probe", action="store_true", help="explore without writing reference results")
    args = parser.parse_args()
    for study in MODES if args.mode == "all" else (args.mode,):
        run(study, args)
