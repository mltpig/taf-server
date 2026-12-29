// Use the actual client scoring functions offline. No Cocos or account required.
const assert = require("node:assert/strict")
const fs = require("node:fs")
const path = require("node:path")
const root = path.resolve(__dirname, "../../../../..")
const client = path.resolve(root, "../ta")
const ts = require(path.join(client, "node_modules/typescript"))
const files = process.env.MEDIUM_DIR
const read = name => fs.readFileSync(path.join(files, name), "utf8")
const code = fs.readFileSync(path.join(client, "assets/scripts/app/module/pve/HuntMotion.ts"), "utf8")
const out = ts.transpileModule(code, {compilerOptions: {
    module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2020,
}})
const motion = {}
// Only timeline and stageClock are used. They do not depend on the artwork.
new Function("exports", "require", out.outputText)(motion, name => {
    assert.equal(name, "./ModuTables")
    return {onTables() {}}
})
const bosses = JSON.parse(fs.readFileSync(path.join(root, "internal/jade/luban/tbenemy.json"), "utf8"))
const {awakenMs} = JSON.parse(read("tbawakensource.json"))[0]
const {stageClock, timeline} = motion

function presentation(b, art) {
    // Warp each cast inside its own server slot. A whole-battle warp would
    // compress the 16-frame awakening and move every subsequent opening.
    const slots = b.events.map(e => {
        const length = e.end - e.at
        const local = {...e, at: 0, end: length,
            hits: e.hits.map(h => ({...h, at: h.at - e.at}))}
        return {at: e.at, end: e.end, time: stageClock([local], length, art, length)}
    })
    const gaps = []
    let end = 0
    for (const slot of slots) {
        if (slot.at !== end) {
            assert.equal(slot.at - end, awakenMs)
            gaps.push([end, slot.at])
        }
        end = slot.end
    }
    assert.ok(gaps.length <= 1)
    assert.equal(end, b.durationMs)
    let i = 0
    return {gaps, clock(ms) {
        if (ms >= end) return end
        while (i < slots.length - 1 && ms >= slots[i].end) i++
        while (i > 0 && ms < slots[i - 1].end) i--
        const slot = slots[i]
        if (ms < slot.at) return ms // Awakening uses wall time at 1x.
        return slot.at + slot.time(ms - slot.at)
    }}
}

function run(b, fps) {
    const art = -bosses.find(e => e.region === b.region).id
    const {gaps, clock} = presentation(b, art)
    for (const [start, end] of gaps) {
        assert.equal(clock(start), start)
        assert.equal(clock((start + end) / 2), (start + end) / 2)
        assert.equal(clock(end), end)
    }
    const cues = timeline(b.events)
    let previous = 0, wall = 0, cursor = 0
    for (let frame = 0; frame <= Math.ceil(b.durationMs * fps / 1000); frame++) {
        wall = frame * 1000 / fps
        const now = clock(wall)
        assert.ok(now >= previous && now <= b.durationMs)
        while (cursor < cues.length && cues[cursor].at <= now) cursor++
        previous = now
        if (now === b.durationMs) break
    }
    assert.equal(cursor, cues.length)
    assert.equal(previous, b.durationMs)
    assert.ok(wall >= b.durationMs && wall < b.durationMs + 1000 / fps + 1e-6)
    // The unmodified client clock adds hit-stop holds. Record the naive
    // unbounded duration on the same report, with portraits disabled.
    const vanilla = stageClock(b.events, b.durationMs, art)
    let lo = 0, hi = 4 * b.durationMs
    assert.equal(vanilla(hi), b.durationMs)
    while (hi - lo > 1) {
        const mid = Math.floor((lo + hi) / 2)
        if (vanilla(mid) < b.durationMs) lo = mid
        else hi = mid
    }
    return {wall, vanilla: hi, hits: cues.length - b.events.length, openings: gaps.length}
}

const rows = [["sample", "fps", "games", "casts", "hits", "openings", "minMs", "p50Ms",
    "p90Ms", "maxMs", "maxEndLagMs", "uncappedP50Ms", "uncappedP90Ms"]]
const groups = new Map()
for (const line of read("cues.ndjson").trim().split("\n")) {
    const {sample, battle} = JSON.parse(line)
    if (!groups.has(sample)) groups.set(sample, [])
    groups.get(sample).push(battle)
}
for (const [sample, games] of groups) {
    for (const fps of [30, 60]) {
        const result = games.map(b => run(b, fps))
        const ordered = key => result.map(r => r[key]).sort((a, b) => a - b)
        const frames = ordered("wall"), vanilla = ordered("vanilla")
        const maxLag = Math.max(...result.map((r, i) => r.wall - games[i].durationMs))
        const total = key => result.reduce((sum, x) => sum + x[key], 0)
        const quantile = (x, p) => Math.ceil(x[Math.ceil(x.length * p) - 1])
        if (sample === "recommended" || sample === "chain" || sample === "random-standard") {
            assert.ok(quantile(frames, .5) >= 18000 && quantile(frames, .5) <= 22000)
            assert.ok(quantile(frames, .9) <= 26000)
        }
        rows.push([sample, fps, games.length, games.reduce((sum, b) => sum + b.events.length, 0),
            total("hits"), total("openings"), Math.ceil(frames[0]), quantile(frames, .5),
            quantile(frames, .9), Math.ceil(frames.at(-1)), maxLag.toFixed(3),
            quantile(vanilla, .5), quantile(vanilla, .9)])
    }
}
fs.writeFileSync(path.join(files, "clock.csv"), rows.map(r => r.join(",")).join("\n") + "\n")
