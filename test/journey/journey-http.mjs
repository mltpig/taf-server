#!/usr/bin/env node
// Node 20+. Only creates fresh guests in a disposable local taf-server environment.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { setTimeout as wait } from 'node:timers/promises'

const url = new URL(process.argv[2] ?? 'about:blank')
if (url.protocol !== 'http:' || !['localhost', '127.0.0.1', '[::1]'].includes(url.hostname) ||
    url.username || url.password || url.search || url.hash || !url.port ||
    !['/', '/api/v1', '/api/v1/'].includes(url.pathname)) {
    throw Error('Usage: node journey-http.mjs http://127.0.0.1:PORT/api/v1 [--full-pause] [--defer]  (isolated DB only)')
}
const fullPause = process.argv.includes('--full-pause')
const deferFirst = process.argv.includes('--defer')
const apiRoot = url.origin + '/api/v1/'
const payload = (fields = {}) => ({...fields, requestId:randomUUID()})
const clean = ({time, ...rest}) => rest
const unchanged = (a, b, msg) => assert.deepEqual(clean(a), clean(b), msg)
const pick = (x, ...keys) => Object.fromEntries(keys.map(k => [k,x[k]]))
const stats = {posts:0, expectedErrors:0, stages:[], hunts:[], rematch:[], drills:[]}
const started = Date.now()
const log = (...args) => console.log('['+((Date.now()-started)/1000).toFixed(1)+'s]', ...args)
const allHits = log => log.events.flatMap(e => e.hits)
const jadeHits = b => (b.rounds ?? [b]).flatMap(allHits).filter(hit => hit.kind === 'jade')
const order = (b,mode,target) => ({skill:b.skills.find(s=>s.mode===mode).id,target})
const hold = {skill:0,target:0}

async function guest() {
    let token, guestKey
    const call = async (route, body={}, want=200) => {
        ++stats.posts
        const headers = {'content-type':'application/json'}
        if (token && route !== 'login') headers.authorization = 'Bearer '+token
        const response = await fetch(apiRoot+route,{method:'POST',redirect:'error',headers,
            body:JSON.stringify(body),signal:AbortSignal.timeout(10000)})
        const {status,data} = await response.json()
        assert.equal(response.status, want, route+' HTTP '+response.status+' '+(data.error ?? ''))
        assert.equal(status, want===200 ? 0 : want, route+' API status')
        if (want!==200) ++stats.expectedErrors
        return data
    }
    async function login() {
        const auth = await call('login',guestKey ? {guestKey} : {})
        assert.ok(auth.token && auth.guestKey && (!guestKey || auth.guestKey===guestKey),'Fresh guest / resumed login')
        token = auth.token
        guestKey = auth.guestKey
    }
    await login()
    return Object.assign(call,{login})
}

// Keep full public state checks across requests. Never log tokens or guest keys.
const a = await guest(), other = await guest()
let initialPvP = await a('pvp/profile')
let initialJade = await a('jade/profile')
const newcomer = await a('roster/profile')
assert.equal(newcomer.profile.counted,3)
assert.equal("legacy" in newcomer.profile,false)
assert.equal(initialPvP.canDuel,false)
assert.equal(initialJade.canHunt,false)
await a('pvp/create',payload(),409)
await a('jade/start',payload({region:0,tier:0,loadoutRev:initialJade.profile.loadout.rev}),409)
let story = await a('story/profile')
const originalFormation = story.formation
assert.equal(story.stage,0)
assert.deepEqual(story.best,[])
assert.equal(story.stages.length,50)
assert.equal(story.rules.roundLimit,20)
assert.equal(story.goal.entry,'start')
assert.equal(initialJade.first.status,'locked')
assert.equal(initialJade.profile.bag.length,3)
assert.ok(!initialPvP.recordId && !initialPvP.room)
await a('story/start',payload({stage:1,rev:story.rev}),409)
const otherStory = await other('story/profile')
const otherStart = await other('story/start',payload({stage:0,rev:otherStory.rev}))
const skipped = await other('story/skip',payload({id:otherStart.room.id,rev:otherStart.rev}))
assert.ok(skipped.skipped && !skipped.room.lesson && skipped.room.deadline>skipped.time)
await other.login()
unchanged(skipped,await other('story/profile'),'Skip state persists on another login')
await other('story/leave',payload({id:skipped.room.id,rev:skipped.rev}))
log('New guest, other account skipped tutorial, no unauthorized stage selection')

async function mutateStory(action,fields={},retry=false) {
    const body = payload({rev:story.rev,...fields})
    const next = await a('story/'+action,body)
    assert.equal(next.rev,story.rev+1,'story/'+action+' single revision')
    if (retry) unchanged(next,await a('story/'+action,body),action+' retry')
    story = next
}

let archive, opening
async function play(stage) {
    assert.equal(story.stage,stage)
    assert.equal(story.best.length,stage)
    if (stage === 1) {
        // The corresponding cells come from the same formation table as the UI.
        const f = structuredClone(story.formation)
        const fire = story.rules.heroes.find(h=>h.name==='祝飞焰').id
        assert.equal(story.rules.numbers[f.cells[f.team.indexOf(fire)]],9)
        f.cells[f.team.indexOf(fire)]=story.rules.numbers.indexOf(4)
        await mutateStory('save',f,true)
        assert.deepEqual(story.formation,f)
        unchanged(initialJade,await a('jade/profile'),'Story formation must not alter jade')
        unchanged(initialPvP,await a('pvp/profile'),'Story formation must not alter duel')
    }
    if (stage===2) await mutateStory('save',originalFormation)
    await mutateStory('start',{stage},true)
    if (stage===0) opening = story.room.battle
    assert.equal(story.room.stage,stage)
    assert.equal(story.room.battle.units.length,10)
    assert.equal(story.goal.entry,'resume')
    const lessonIDs=[]
    while (story.room.phase==='playing') {
        const {battle:b, lesson, id, deadline} = story.room
        const t = b.round
        assert.ok(t===b.rounds.length+1 && t<=20)
        if (lesson) lessonIDs.push(lesson.id)
        assert.ok(!('enemy' in story.room))
        const expectPaused = (stage===0 && t<=2) || (stage===1 && t===1)
        assert.equal(Boolean(lesson?.paused),expectPaused,'Pause on expected steps only')
        if (expectPaused) {
            assert.equal(deadline,0)
            assert.ok(lesson.remainingMs>0)
            if (stage===0 && t===1) {
                // Optional real-time test: wait past the normal server timeout.
                await wait(fullPause ? lesson.remainingMs+350 : 130)
            }
            await a.login()
            unchanged(story,await a('story/profile'),'Paused lesson, round and saved decision time survive reconnect')
            if (stage===0 && t===1) {
                await a('story/practice',{id,rev:story.rev,round:t},409)
                await mutateStory('ack',{id},true)
                assert.equal(story.room.lesson.paused,false)
                assert.ok(story.room.deadline>story.time && story.room.deadline<=story.time+lesson.remainingMs)
                await a('story/ack',payload({id,rev:story.rev}),409)
            }
        } else assert.ok(deadline>story.time)
        if (stage===0 && t===2) assert.ok(lesson.preview,'configured preview')
        else assert.ok(!lesson?.preview)
        if (stage===5 && t<=3) assert.ok(lesson.level==='clock' && !lesson.skill && !lesson.target)
        let cmd=hold
        if (stage===0 && t===2) cmd=order(b,'ward',lesson.target)
        if (stage===2 && t===1) cmd=order(b,'focus',b.units.find(u=>u.name==='当康').id)
        if (stage===3 && t===2) cmd=order(b,'charge',b.units.find(u=>u.name==='白凝霜').id)
        if (stage===4 && t===5) cmd=order(b,'drain',b.units.find(u=>u.name==='刑天').id)
        if (stage===5 && t===3) cmd=order(b,'drain',b.units.find(u=>u.name==='夔牛').id)
        await mutateStory('order',{id,round:t,...cmd},t===1 || t===2)
        const turn=story.room.battle.rounds[t-1]
        assert.deepEqual(turn.orders[0],cmd)
        assert.equal(turn.auto[0],false)
        if (stage===0 && t===1) assert.equal(story.room.lessonNote.event,'intercept')
        if (stage===0 && t===2) {
            assert.deepEqual(turn.orders[1],lesson.preview)
            assert.equal(story.room.lessonNote.event,'absorb')
            const body = {id,rev:story.rev,round:t}
            await other('story/practice',body,409)
            await a('story/practice',{...body,round:t+1},409)
            await a('story/practice',payload({...body,skill:cmd.skill,target:-1}),400)
            const original = await a('story/practice',body)
            assert.deepEqual(original.comparison.original.log,turn)
            assert.ok(!original.comparison.trial)
            const test = payload({...body,...hold})
            const review = await a('story/practice',test)
            unchanged(review,await a('story/practice',test),'Practice retry')
            const compare=review.comparison
            assert.deepEqual(compare.original.log,turn)
            assert.deepEqual(compare.trial.log.orders[1],turn.orders[1])
            assert.deepEqual(compare.trial.log.orders[0],hold)
            const sum=(log,key)=>allHits(log).filter(h=>h.target===cmd.target).reduce((v,h)=>v+(h[key]||0),0)
            const blocked=sum(turn,'absorbed')
            const saved=sum(compare.trial.log,'damage')-sum(turn,'damage')
            assert.ok(blocked>0 && saved===blocked,'Ward must have real effect against the same enemy order')
            unchanged(story,await a('story/profile'),'Practising must not modify live battle, deadline or revision')
            stats.blocked=blocked
            log('Reloaded paused turns and reproduced actual ward savings',blocked)
        }
    }
    const b=story.room.battle
    assert.equal(b.winner,0,'Stage '+(stage+1)+' failed')
    assert.equal(story.stage,stage+1)
    assert.equal(story.best[stage],b.rounds.length)
    assert.equal(jadeHits(b).length,0,'No jade hits in standard PvE')
    assert.ok(story.room.review)
    if (stage===2 || stage===5) assert.equal(story.detour.entry,stage===2?'jade':'arena')
    else assert.ok(!story.detour)
    if (stage===0) archive={id:story.room.id,rev:story.rev,round:2,turn:b.rounds[1]}
    stats.stages.push({stage:stage+1,name:story.stages[stage].name,turns:b.rounds.length,lessonIDs:[...new Set(lessonIDs)]})
    log('Stage',stats.stages.at(-1))
    const completedId=story.room.id
    await mutateStory('leave',{id:completedId},true)
    assert.ok(!story.room)
    assert.equal(story.stage,stage+1)
    const entry = (await a('story/notebook')).entries.find(e=>e.stage===stage)
    assert.equal(entry.id,completedId)
    if (stage===0) {
        assert.ok(entry.official)
        assert.equal(entry.id,archive.id)
        assert.equal(entry.rev,archive.rev)
        assert.deepEqual((await a('story/practice',{id:entry.id,rev:entry.rev,round:2})).comparison.original.log,archive.turn)
    }
}
async function recruit(){
    let {profile:p,rules:r,weekTasks}=await a('roster/profile')
    const weekly=weekTasks.reduce((n,t,i)=>n+(p.paid[i]?t.tickets:0),0)
    assert.ok(p.first && p.tickets===r.firstTickets+weekly && p.counted===3)
    const act=async (op,fields={})=>{
        const cmd=payload({rev:p.rev,op,...fields})
        const res=await a('roster/action',cmd)
        unchanged(res,await a('roster/action',cmd),'No duplicate roster '+op)
        p=res.profile
        return res
    }
    await act('signin')
    assert.ok(p.counted===4 && !r.starters.includes(p.signin))
    await a('roster/action',payload({op:'signin',rev:p.rev}),409)
    const drawn=await act('draw',{count:r.batch})
    assert.ok(p.firstChoice && p.choices===1 && p.wishes===1 && drawn.results[9].kind==='choice')
    await a('roster/action',payload({op:'choose',rev:p.rev,id:10001}),409)
    const id=[...r.storySupport,...r.pool].find(id=>!p.heroes[id].stars && p.heroes[id].shards<r.compose)
    await act('choose',{id})
    await act('wish',{id:10001})
    // Random shards can leave enough for more than one star. Take exactly five steps.
    for(let i=0;i<r.steps;i++) await act('train',{id:10001,count:1})
    assert.equal(p.heroes[10001].bonusBP,200)
    assert.equal(p.heroes[10001].stars,2)
    assert.ok(p.counted>=5)
    await a.login()
    assert.deepEqual((await a('roster/profile')).profile,p)
    initialPvP=await a('pvp/profile')
    initialJade=await a('jade/profile')
    assert.ok(initialPvP.canDuel && initialJade.canHunt)
    assert.ok(initialJade.profile.loadout.team.every(id=>p.heroes[id].stars))
    log('Three starters, delayed sign-in, second stage tickets, select and train',p.counted)
}
for (let i=0;i<3;i++) {
    await play(i)
    if (i===1) await recruit()
}

const shen=initialJade.five.heroes.find(u=>u.id===10001)
const grown=n=>Math.round(n*102/100)

async function hunt(prof, rule, index) {
    const fields = {loadoutRev:prof.loadout.rev, region:rule.region,tier:rule.tier}
    if (index===0 && deferFirst) fields.deferFirst = true
    const startCmd = payload(fields)
    const opened = await a('jade/start',startCmd)
    const b = opened.battle
    assert.equal(b.units.find(u=>u.id===shen.id).hp,grown(shen.maxHp))
    const first=b.events.find(e=>e.hero===shen.id && e.round===1)
    const gear=opened.bonuses?.[shen.id] ?? (await a('jade/profile')).bonuses[shen.id]
    assert.ok(gear.stats.attack>0)
    assert.equal(first.hits[0].damage,Math.round(grown(shen.normalDamage)*(1+gear.stats.attack)))
    assert.ok(b.win,'Recommended lineup failed the first hunt')
    assert.ok(b.durationMs>0 && b.durationMs<60000)
    assert.deepEqual(b.team,prof.loadout.team)
    assert.deepEqual(b.cells,prof.loadout.cells)
    unchanged(opened,await a('jade/start',startCmd),'Idempotent hunt start')
    const finishCmd={battleId:b.id}
    await a('jade/finish',finishCmd,409)
    await other('jade/finish',finishCmd,404)
    await a.login()
    assert.equal((await a('jade/profile')).battle.id,b.id)
    const procs=jadeHits(b)
    if (index===0) assert.equal(procs.length,0)
    else assert.ok(procs.length>0 && procs.some(hit=>hit.damage>0),'Fourth piece must trigger extra damage')
    stats.hunts.push({durationMs:b.durationMs,hitCount:procs.length,damage:procs.reduce((n,x)=>n+x.damage,0)})
    log('Shallow hunt',stats.hunts.at(-1),'Waiting for server settlement clock')
    await wait(b.durationMs+100)
    const result = await a('jade/finish',finishCmd)
    assert.equal(result.win,true)
    unchanged(result,await a('jade/finish',finishCmd),'Idempotent hunt finish')
    assert.ok(result.dust>0)
    assert.ok(result.loot.length>0)
    assert.equal(result.profile.dust,prof.dust+result.dust)
    if (index===0) {
        assert.equal(result.first.status,deferFirst?'available':'claimed')
        assert.ok(result.review.extra?.item)
        const normalSlots=[...prof.bag,...result.loot].filter(x=>x.set===rule.set).map(x=>x.slot)
        const expected=rule.slots.find(x=>!normalSlots.includes(x))
        assert.equal(result.review.extra.item.slot,expected,'Missing slot chosen after normal loot')
        assert.equal(result.profile.bag.length,prof.bag.length+result.loot.length+(deferFirst?0:1))
    } else {
        assert.equal(result.first.status,'claimed')
        assert.ok(!result.review.extra)
        assert.equal(result.profile.bag.length,prof.bag.length+result.loot.length)
        assert.equal(result.review.gearChanged,true)
        assert.equal(result.review.formationChanged,false)
        assert.equal(result.review.previousMs,stats.hunts[0].durationMs)
        assert.equal(result.review.deltaMs,b.durationMs-stats.hunts[0].durationMs)
    }
    return result
}

async function jadeDetour(){
    unchanged(initialJade,await a('jade/profile'),'Initial stage clears left jade intact')
    const rule=initialJade.first.rule
    const team=structuredClone(pick(initialJade.profile.loadout,'team','cells'))
    ;[team.cells[0],team.cells[1]]=[team.cells[1],team.cells[0]]
    const change=payload({...team,rev:initialJade.profile.loadout.rev})
    const lineup=await a('jade/loadout',change)
    assert.deepEqual(pick(lineup.profile.loadout,'team','cells'),team)
    assert.notDeepEqual(team,pick(story.formation,'team','cells'))
    const fit=()=>a('jade/action',payload({op:'fit',id:rule.hero,set:rule.set}))
    const starter=await fit()
    assert.equal(starter.bonuses[rule.hero].counts[rule.set],3)
    await a('jade/claim',payload({key:rule.key}),409)
    const first=await hunt(starter.profile,rule,0)
    const claimCmd=payload({key:rule.key})
    const claimed=await a('jade/claim',claimCmd)
    assert.equal(claimed.first.status,'claimed')
    assert.equal(claimed.profile.bag.length,first.profile.bag.length+(deferFirst?1:0))
    unchanged(claimed,await a('jade/claim',claimCmd),'Idempotent claim')
    unchanged(claimed,await a('jade/claim',payload({key:rule.key})),'Another claim must not grant twice')
    const equipped=await fit()
    stats.pieces=equipped.bonuses[rule.hero].counts[rule.set]
    assert.ok(stats.pieces>=4 && equipped.bonuses[rule.hero].effects.length>=1)
    log('Claimed once, set equipped',stats.pieces,'pieces')
    const next=await hunt(equipped.profile,rule,1)
    const jade=await a('jade/profile')
    assert.deepEqual(jade.profile,next.profile)
    unchanged(story,await a('story/profile'),'Hunts must preserve stage four, best and formation')
    unchanged(initialPvP,await a('pvp/profile'),'Hunts must not change PvP')
    assert.equal(story.stage,3)
    return jade
}

async function rematch(jade) {
    let book=await a('jade/rematch/profile')
    const original=book.best
    assert.deepEqual(original,story.best.map(()=>0))
    await a('jade/rematch/start',payload({rev:book.rev,stage:original.length,loadoutRev:book.loadoutRev}),409)
    for (let n=0;n<2;n++) {
        const start=payload({rev:book.rev,stage:0,loadoutRev:book.loadoutRev})
        book=await a('jade/rematch/start',start)
        assert.equal(book.difficulty.length,original.length)
        const scale=book.difficulty[0]
        assert.equal(book.room.battle.units.find(u=>u.id===shen.id).maxHp,grown(shen.maxHp))
        assert.ok(scale.hpPct>100 && scale.damagePct>=100)
        for(const unit of book.room.battle.units.filter(u=>u.id<0)){
            const foe=opening.units.find(u=>u.id===unit.id)
            assert.equal(unit.hp,Math.round(foe.maxHp*scale.hpPct/100))
            assert.equal(unit.maxHp,unit.hp)
        }
        assert.deepEqual(book.formation.team,jade.profile.loadout.team)
        assert.deepEqual(book.formation.cells,jade.profile.loadout.cells)
        await a.login()
        unchanged(book,await a('jade/rematch/profile'),'Resume same equipped battle')
        while (book.room.phase==='playing') {
            const b=book.room.battle
            assert.ok(b.round<=20 && b.round===b.rounds.length+1)
            const cmd=payload({id:book.room.id,rev:book.rev,round:b.round,...hold})
            book=await a('jade/rematch/order',cmd)
            unchanged(book,await a('jade/rematch/order',cmd),'Rematch retry')
        }
        const b=book.room.battle
        assert.equal(b.winner,0,'Equipped stage 1')
        assert.ok(jadeHits(b).length>0)
        const strike=b.rounds[0].events.find(e=>e.hero===shen.id)
        assert.equal(strike.kind,'normal')
        const power=Math.round(grown(shen.normalDamage)*(1+jade.bonuses[shen.id].stats.attack))
        const guard=strike.guard ? 100-book.rules.guardPct : 100
        const block=strike.block ? 100-book.rules.blockReductionPct : 100
        const crit=strike.crit ? book.rules.critDamagePct : 100
        const first=strike.hits[0]
        assert.equal(first.damage+(first.absorbed??0),Math.round(power*guard*block*crit/1e6))
        assert.equal(book.dust,n===0 ? book.rewardDust:0)
        assert.ok(book.best[0]>0 && book.best.slice(1).every(x=>!x))
        stats.rematch.push({turns:b.rounds.length,procs:jadeHits(b).length,dust:book.dust})
        log('Equipped rematch',stats.rematch.at(-1))
        book=await a('jade/rematch/leave',payload({id:book.room.id,rev:book.rev}))
        const fresh=await a('jade/profile')
        assert.deepEqual(fresh.profile,{...jade.profile,dust:jade.profile.dust+book.rewardDust})
        unchanged(story,await a('story/profile'),'Equipped mode did not overwrite normal progress')
    }
    return book
}

const postHunts=await jadeDetour()
for (let i=3;i<6;i++) await play(i)
const postRematch=await rematch(postHunts)
const postJade=await a('jade/profile')

async function drills(){
    unchanged(initialPvP,await a('pvp/profile'),'Ordinary stages and rematch change no PvP data')
    const f=structuredClone(initialPvP.formation)
    ;[f.cells[0],f.cells[1]]=[f.cells[1],f.cells[0]]
    const lobby=await a('pvp/save',payload(f))
    assert.deepEqual(lobby.formation,f)
    assert.notDeepEqual(f,story.formation)
    const invoke=async (name,d,fields={})=>{
        const body=payload({...d ? pick(d,'id','rev') : {},...fields})
        const response=await a('pvp/'+name,body)
        unchanged(response,await a('pvp/'+name,body),'Drill retry')
        assert.deepEqual(response.formation,f)
        return response.drill
    }
    let d=await invoke('drill')
    for(let stage=1;stage<=3;stage++){
        assert.equal(d.stage,stage)
        assert.equal(d.history.length,stage-1)
        assert.equal(d.battle.rounds.length,0)
        assert.equal(d.done,false)
        if (stage===3) {
            assert.ok(!d.enemy && !d.hint && !d.previous)
            await a.login()
            assert.deepEqual(await invoke('drill'),d)
        } else assert.ok(d.enemy && d.hint)
        d=await invoke('drillOrder',d,d.hint ?? order(d.battle,'focus',-10010))
        assert.equal(d.battle.rounds.length,1)
        assert.deepEqual(d.result.orders,d.battle.rounds[0].orders)
        assert.equal(d.result.hits.length,2)
        assert.equal(jadeHits(d.battle).length,0)
        assert.equal(d.done,true)
        if (stage<=2) {
            assert.equal(d.result.blocked,stage===2)
            assert.ok(d.result.hits.every(hit=>hit.damage>0 && hit.guard===(stage===2)))
            assert.deepEqual(d.result.hits.map(hit=>hit.target),stage===1?[-10010,-10010]:[-10002,-10002])
        }
        stats.drills.push({stage,blocked:d.result.blocked,hits:d.result.hits.map(hit=>hit.damage)})
        if (stage===3) {
            const prev=d
            d=await invoke('drillRetry',d)
            assert.ok(!d.enemy && !d.hint && !d.previous && !d.done)
            d=await invoke('drillOrder',d,order(d.battle,'focus',-10006))
            assert.deepEqual(prev.result,d.previous)
            assert.deepEqual(prev.enemy,d.enemy)
            assert.notEqual(prev.result.blocked,d.result.blocked)
        } else d=await invoke('drillNext',d)
    }
    const post=await a('pvp/profile')
    assert.ok(post.hasDrill && !post.recordId && !post.room && !post.queue)
    assert.deepEqual(post.formation,f)
    log('Three drills, blind retry and real PvP inventory isolation',stats.drills)
    return post
}

async function puzzles(){
    for (const mode of ['daily','weekly']){
        const profile={mode,action:'profile'}
        const start=await a('story/puzzle',profile)
        assert.equal(start.puzzle.mode,mode)
        assert.ok(start.puzzle.budget>0 && start.puzzle.battle.rounds.length===0 && !start.puzzle.done)
        assert.deepEqual(start.puzzle,(await other('story/puzzle',profile)).puzzle)
        const key=start.puzzle.key
        const attempt=payload({mode,key,rev:start.rev,action:'order',round:start.puzzle.battle.round,...hold})
        const progress=await a('story/puzzle',attempt)
        assert.equal(progress.puzzle.used,1)
        unchanged(progress,await a('story/puzzle',attempt),'Duplicate puzzle order')
        await a.login()
        unchanged(progress,await a('story/puzzle',profile),'Puzzle reconnect')
        const replay=await a('story/puzzle',payload({mode,key,rev:progress.rev,action:'restart'}))
        assert.deepEqual(replay.puzzle,start.puzzle)
        log(mode,'puzzle, same across identities, restored exact initial board',start.puzzle.title)
    }
}

const postPvP=await drills()
await puzzles()
unchanged(story,await a('story/profile'),'Puzzle + drills must not update main story')
unchanged(postJade,await a('jade/profile'),'Puzzle + drills must not update inventory and loadout')
unchanged(postRematch,await a('jade/rematch/profile'),'Puzzle + drills must not update rematch')
const old = (await a('story/practice',{...pick(archive,'id','rev','round')})).comparison.original.log
assert.deepEqual(old,archive.turn,'Stage 1 report survives all handoffs')
const progress=story.best
await mutateStory('start',{stage:0})
assert.equal(story.room.lesson,undefined)
assert.deepEqual(story.room.battle,opening,'Equipped loadout cannot alter ordinary stage 1 units')
for (const [idx,cmd] of [hold,archive.turn.orders[0]].entries()){
    await mutateStory('order',{id:story.room.id,round:idx+1,...cmd})
}
assert.deepEqual(story.room.battle.rounds[1],archive.turn,'Equipment cannot alter ordinary damage, passive or timing')
await mutateStory('leave',{id:story.room.id})
await mutateStory('select',{stage:6})
assert.deepEqual(story.best,progress)
await a.login()
unchanged(story,await a('story/profile'),'Resume at stage seven')
unchanged(postPvP,await a('pvp/profile'),'Story replay must not affect PvP')
unchanged(postJade,await a('jade/profile'),'Story replay must not affect inventory')
unchanged(postRematch,await a('jade/rematch/profile'),'Story replay must not affect rematch')
log('PASS',JSON.stringify({...stats,fullPause,deferFirst,best:progress}))
