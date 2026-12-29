"""Compare the isolated art trial with a six-field snapshot, without updating either."""
import argparse
import json
import os
from pathlib import Path
import runpy
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
DESIGN = ROOT / "docs/journey/medium-roster"
TRIAL = ROOT / "internal/mediumroster"
PIN = "MR6"


def rows(folder, table):
    return json.loads((folder / (table + ".json")).read_text())


def diff(folder):
    channel = rows(folder, "tbchannel")[0]
    medium = {h["id"]: h for h in rows(folder, "tbmedium")}
    fields = {f["id"]: f for f in rows(folder, "tbfield")}
    trial = TRIAL / "luban"
    if rows(trial, "tbspread") != rows(folder, "tbspread"):
        yield "spread.csv"
    if channel["maxCasters"] != 1:
        yield f"maxCasters 1 -> {channel['maxCasters']}"
    for h in rows(trial, "tbmediumroster"):
        hero = h["id"]
        f = fields[hero]
        expected = dict(medium[hero])
        expected.update(act=channel["act"], bonus=channel["bonus"], threshold=channel["threshold"],
                        awakenMs=channel["openMs"], trait=f["trigger"], spirit=f["name"],
                        damageFlat=f["damage"], limit=f["duelMax"])
        expected.update({k: f[k] for k in ("battleMax", "gateRage", "drain", "resistRounds",
                                           "hpBP", "healBP", "normalHealBP", "normalMax")})
        for key, value in expected.items():
            if value != h[key]:
                yield f"{hero} {key} {h[key]} -> {value}"
        if f.get("directBP"):
            yield f"{hero} directBP 0 -> {f['directBP']}"


def show_diff(folder, version):
    changes = list(diff(folder))
    print(f"{PIN} -> {version}  {len(changes)} differences", flush=True)
    for change in changes:
        print(change)
    return changes


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    versions = {p.name for parent in (DESIGN, DESIGN / "export") for p in parent.glob("MR*") if p.is_dir()}
    parser.add_argument("--against", default=PIN, choices=["Datas"] + sorted(versions),
                        help="MR6 runs per-action parity. Datas or another archive prints differences.")
    args = parser.parse_args()
    published = DESIGN / "export" / args.against
    if args.against != PIN and (published / "tbchannel.json").is_file():
        show_diff(published, args.against)
        return
    if not (DESIGN / args.against / "channel.csv").is_file():
        parser.error("missing candidate channel.csv")
    lab = runpy.run_path(str(DESIGN / "run.py"))
    with tempfile.TemporaryDirectory(prefix="medium-compare-") as folder:
        tmp = Path(folder)
        version = lab["generate"](tmp, None if args.against == "Datas" else args.against)
        changes = show_diff(tmp, version)
        if version != PIN:
            return
        if changes:
            raise SystemExit("Unexpected divergence from pinned version")
        # The six-field experiment uses a private Go overlay. Add only a test
        # to that temporary overlay, keeping both implementations independent.
        overlay = lab["overlay"](tmp)
        data = json.loads(overlay.read_text())
        data["Replace"][str(TRIAL / "candidate_test.go")] = str(HERE / "_compare/candidate_test.go")
        overlay.write_text(json.dumps(data))
        subprocess.run(["go", "test", "-count=1", "-v", "-overlay=" + str(overlay),
                        "./internal/mediumroster", "-run", "^TestCandidate$"],
                       cwd=ROOT, check=True, env=dict(os.environ, ROSTER_DIR=str(tmp), GOWORK="off"))


if __name__ == "__main__":
    main()
