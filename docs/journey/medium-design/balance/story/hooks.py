"""Patch only the temporary overlay. Reject unexpected base changes."""
from pathlib import Path


def edit(files):
    def patch(name, source, target):
        name = "internal/pvp/" + name
        text = files.get(name)
        if text is None:
            text = Path(name).read_text()
        if text.count(source) != 1:
            raise ValueError("Recheck story overlay at " + source)
        files[name] = text.replace(source, target)

    patch("rules.go", "type Rules struct {", 'type Rules struct {\nAuto *AutoStory `json:"-"`')
    patch("story_effects.go", "func (s storyTurn) open() {",
          "func (s storyTurn) open() {\nif s.r.Auto != nil { s.autoOpen() }")
    patch("story_effects.go", 'case "summons": if s.r.Lab != nil { return fallback }',
          'case "summons": if s.r.Auto != nil { return s.autoSummons(fallback) }; if s.r.Lab != nil {return fallback}')
    patch("story_effects.go", 'case "eclipse": if s.r.Lab != nil { return 100 }',
          'case "eclipse": if s.r.Auto != nil {return s.autoEclipse(actor,ultimate)}; if s.r.Lab != nil {return 100}')
    patch("battle.go", "actor.Rage = min(r.RageMax, actor.Rage+r.RageAttack)",
          "actor.Rage = r.autoNormal(actor, round)")
    patch("battle.go", "r.channelCast(b, log, actor, target, guard, effects)",
          """r.channelCast(b, log, actor, target, guard, effects)
          if r.Auto != nil && effects.story != nil {
              effects.story.autoAfter(log.Events[len(effects.current)],effects.current)
          }""")
    patch("rematch_scale.go", "s, d := rules.Story, rematchScales[stage]",
          """s, d := rules.Story, rematchScales[stage]
          if r.Auto != nil { d = r.Auto.Hard }""")
    patch("battle.go", "hit(i, power, move.Echo.Kind, move.Echo.FX)",
          """echo := power
          if move.Echo.RateBP > 0 {
              echo = move.Echo.AfterMitigation(cumulative) - move.Echo.AfterMitigation(cumulative-power)
          }
          hit(i, echo, move.Echo.Kind, move.Echo.FX)""")
    equipment = "internal/jade/equipment.go"
    files[equipment] = Path(equipment).read_text()
    for old,new in [
        ("type equippedHero struct {","type equippedHero struct {\n EchoBP int"),
        ('{Kind: "jade", FX: "echo"}','{Kind: "jade", FX: "echo", RateBP:h.EchoBP}'),
    ]:
        if files[equipment].count(old) != 1:
            raise ValueError(old)
        files[equipment] = files[equipment].replace(old,new)

    # Only the craft experiment sets this deterministic permutation source.
    ledger = "internal/jade/ledger.go"
    text = Path(ledger).read_text()
    source = "sub := rand.Perm(len(j.Stats))[:n]"
    if text.count(source) != 1:
        raise ValueError("Recheck jade substat rolls")
    files[ledger] = text.replace(source, "sub := storyPermutation(len(j.Stats))[:n]")
