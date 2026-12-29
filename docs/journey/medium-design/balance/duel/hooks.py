"""Compile admission.measure unmodified against the isolated jade test types."""
from pathlib import Path


def edit(files):
    text = Path("web/app/arena_power.go").read_text()
    start = text.index("func (q *admission) measure(")
    stop = text.index("\n}", start) + 2
    name = "internal/jade/duel_power_test.go"
    hook = "// INSERT_MEASUREMENT"
    if files[name].count(hook) != 1:
        raise ValueError("Review the admission measurement test hook")
    files[name] = files[name].replace(hook, text[start:stop])
