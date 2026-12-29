"""Summarize count-weighted rates and ranges across individual seed/layout rows."""
import csv
from pathlib import Path


def take(**filters):
    return [r for r in rows if all(r[k] == v for k, v in filters.items())]


def ratio(group, num, den="games"):
    return 100 * sum(int(r[num]) for r in group) / sum(int(r[den]) for r in group)


def span(group, num, den="games"):
    values = [ratio([r], num, den) for r in group]
    return f"{min(values):.3f}–{max(values):.3f}"


if __name__ == "__main__":
    with Path(__file__).with_name("duels.csv").open() as file:
        rows = list(csv.DictReader(file))
    print("rows/games/swaps/draws/limit", len(rows),
          *(sum(int(r[key]) for r in rows) for key in ("games", "swappedChecked", "draws", "limit")))
    for mode in ["none", "jiang", "both", "mirror"]:
        group = [r for r in take(config="trial", mode=mode) if r["a"] == r["b"]]
        print(mode, "win", span(group, "wins"), "priority", span(group, "priorityWins"),
              "queued", span(group, "tiePriorityWins", "ties"),
              "acted", span(group, "livePriorityWins", "liveTies"))
    for level in ("bare", "basic4", "mid4", "midMix", "fullMix", "full6"):
        group = take(config="trial", a=level, b=level, mode="jiang")
        print(level, *(f"{ratio([r],'wins'):.2f}" for r in group))
    groups = [r for r in rows if r["config"]=="trial" and r["seed"] == "491087" and r["a"]==r["b"]]
    if groups:
        print("Sixth seed alone", span([r for r in groups if r['mode']=="jiang"],"wins"),
              span(groups,"priorityWins"), span(groups,"livePriorityWins","liveTies"))
    rows = [r for r in rows if r["seed"] not in ("35477", "60013", "491087")]
    print("Jiang A: all wins / range / frontKO2 / cast / granted / absorbed / early death / open")
    for level in ("bare", "basic4", "mid4", "midMix", "fullMix", "full6"):
        for case in ("old", "trial"):
            group = take(config=case, a=level, b=level, mode="jiang")
            print(case, level, f"{ratio(group, 'wins'):.2f}", span(group, "wins"),
                  *(f"{ratio(group, k):.2f}" for k in ("frontKO2","cast","granted","absorbed","earlyDeath","open")))
    print("Cross-tier: A wins and range")
    for a, b in sorted({(r["a"], r["b"]) for r in rows if r["a"] != r["b"] and r["mode"]=="none"}):
        for case in ("old", "trial"):
            group = take(config=case, a=a, b=b, mode="none")
            print(case, a, b, f"{ratio(group, 'wins'):.2f}", span(group, "wins"))
    with Path(__file__).with_name("power.csv").open() as file:
        rows = list(csv.DictReader(file))
    print("4% raw threshold by mode and matchup: eligible/games / win before and after filter")
    for mode, a, b in sorted({(r["mode"], r["a"], r["b"]) for r in rows}):
        group = take(mode=mode, a=a, b=b, pct="4")
        n = sum(int(r["eligible"]) for r in group)
        print(mode, a, b, n, "/", sum(int(r["games"]) for r in group),
              f"{ratio(group,'wins'):.2f}",
              f"{ratio(group,'eligibleWins','eligible'):.2f}" if n else "---")
    with Path(__file__).with_name("admitted.csv").open() as file:
        extended = list(csv.DictReader(file))
    for r in extended:
        key = {k: r[k] for k in ("seed", "stream", "layout", "mode", "a", "b")}
        original, = take(**key, pct="4")
        if (original["eligible"], original["eligibleWins"]) != (r["originalEligible"], r["originalWins"]):
            raise ValueError("Admission extension lost its original prefix " + str(key))
    rows = extended
    print("Longer sample for midMix: eligible, linear rate and range, current rate and range")
    for mode, a, b in sorted({(r["mode"], r["a"], r["b"]) for r in rows}):
        group = take(mode=mode, a=a, b=b)
        print(mode, a, b, sum(int(r["eligible"]) for r in group),
              f"{ratio(group,'linearWins','eligible'):.2f}", span(group, "linearWins", "eligible"),
              f"{ratio(group,'wins','eligible'):.2f}", span(group, "wins", "eligible"))
