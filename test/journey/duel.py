#!/usr/bin/env python3
"""Independent black-box acceptance of the real, local Mo Du 5v5 API.

Use ONLY with a local disposable server with no other matchmaking clients.
No DB, client savefile, configuration, credential or third-party dependency needed.
"""
import argparse
import http.client
import json
import re
import sys
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import urlsplit


def check(ok, message):
    if not ok:
        raise AssertionError(message)


def receipt():
    return uuid.uuid4().hex


def emit(event, **detail):
    print(json.dumps(dict(event=event, **detail), ensure_ascii=False), flush=True)


def order(skill=0, target=0):
    return dict(skill=skill, target=target)


class API:
    def __init__(self, base):
        u = urlsplit(base)
        check(u.scheme == 'http' and u.hostname in ('127.0.0.1', 'localhost', '::1')
              and u.path.rstrip('/') in ('', '/api/v1') and 1023 < (u.port or 0) < 65536
              and not (u.username or u.password or u.query or u.fragment),
              'Use http://127.0.0.1:<port> or http://127.0.0.1:<port>/api/v1 on an isolated server')
        self.host = '::1' if u.hostname == '::1' else '127.0.0.1'
        self.port = u.port

    def post(self, path, payload, token='', expected=200):
        conn = http.client.HTTPConnection(self.host, self.port, timeout=10)
        try:
            headers = {'Content-Type': 'application/json'}
            if token:
                headers['Authorization'] = 'Bearer ' + token
            conn.request('POST', '/api/v1/' + path, body=json.dumps(payload).encode(), headers=headers)
            res = conn.getresponse()
            code = res.status
            raw = res.read()
        finally:
            conn.close()
        try:
            result = json.loads(raw)
        except ValueError:
            raise AssertionError(f'{path} returned HTTP {code} without a JSON envelope') from None
        expected = (expected,) if isinstance(expected, int) else expected
        check(code in expected and result['status'] == (0 if code == 200 else code),
              f'{path} expected {expected}, got HTTP {code}, API status {result.get("status")}')
        return result['data']


class Player:
    def __init__(self, api):
        self.api = api
        login = api.post('login', {})
        self.key, self.uid, self.token = (login[k] for k in ('guestKey', 'uid', 'token'))

    def reconnect(self):
        login = self.api.post('login', {'guestKey': self.key})
        check(login['uid'] == self.uid, 'Guest reconnect changed account')
        self.token = login['token']
        return self.call()

    def call(self, op='profile', expected=200, **payload):
        if op not in ('profile', 'record'):
            payload.setdefault('requestId', receipt())
        return self.api.post('pvp/' + op, payload, self.token, expected)

    def jade(self):
        return self.api.post('jade/profile', {}, self.token)

    def change_jade(self, op, hero, uid):
        return self.api.post('jade/action', dict(op=op, uid=uid, id=hero, requestId=receipt()), self.token)


def find_units(b):
    return {u['name']: abs(u['id']) for u in b['units']}


def skill_ids(rules):
    return {s['mode']: s['id'] for s in rules['skills']}


def recruit(player, train):
    def post(route, **body):
        return player.api.post(route, body, player.token)

    state = post('story/profile')
    for stage in range(2):
        def command(op, **fields):
            nonlocal state
            state = post('story/' + op, requestId=receipt(), rev=state['rev'], **fields)
        command('start', stage=stage)
        rid = state['room']['id']
        check(state['rules']['automatic'] and 'tactics' not in state['room']['battle'],
              'Competitive orders leaked into the campaign')
        while state['room']['phase'] == 'playing':
            command('order', id=rid, round=state['room']['battle']['round'], **order())
        check(state['room']['battle']['winner'] == 0, 'Starter party failed to earn tickets')
        command('leave', id=rid)
    data = post('roster/profile')
    profile, rules = data['profile'], data['rules']
    weekly = sum(t['tickets'] for i, t in enumerate(data['weekTasks']) if profile['paid'][i])
    check(profile['counted'] == 5 and profile['first']
          and profile['tickets'] == rules['initialTickets'] + rules['firstTickets'] + weekly,
          'Fresh account entitlement or first clear incorrect')

    def act(op, **fields):
        nonlocal profile
        profile = post('roster/action', requestId=receipt(), rev=profile['rev'], op=op, **fields)['profile']

    act('signin')
    check(profile['counted'] == 6, 'Sign-in did not recruit a new hero')
    act('draw', count=rules['batch'])
    target = next(i for i in rules['storySupport'] + rules['pool']
                  if not profile['heroes'][str(i)]['stars'] and profile['heroes'][str(i)]['shards'] < rules['compose'])
    act('choose', id=target)
    if train:
        act('wish', id=10001)
        for _ in range(rules['steps']):
            act('train', id=10001, count=1)
    lobby = player.call()
    check(lobby['canDuel'] and set(lobby['formation']['team']) <= set(lobby['owned']),
          'New roster did not unlock a valid party')
    return lobby['formation']


def verify_lesson(view, blocked, target):
    result = view['result']
    check(view['done'] and len(view['battle']['rounds']) == 1 and view['canRetry'],
          'Each lesson must resolve exactly one round and support retry')
    turn = view['battle']['rounds'][0]
    attacker = 1 if view['stage'] == 3 else 0
    check(result['orders'] == turn['orders'] and result['attacker'] == attacker
          and result['tactic'] == turn['tactic'] and result['blocked'] == blocked[attacker]
          and result['first'] == turn['queue'][0] == turn['actions'][0]['actor'], 'Lesson reveal mismatch')
    casts = [a for a in turn['actions'] if (a['actor'] < 0) == bool(attacker)][:2]
    check(len(casts) == 2, 'Missing first two actions')
    for h, a in zip(result['hits'], casts, strict=True):
        hits = [hit for event in a['events'] for hit in event['hits']]
        check(h['hero'] == a['actor'] and h['target'] == a['target']
              and h['guard'] == a['events'][0].get('guard', False)
              and h['damage'] == sum(hit['damage'] for hit in hits)
              and h['absorbed'] == sum(hit.get('absorbed', 0) for hit in hits),
              'Summary must count a multi-target action once, with all its damage')
    if target is not None:
        ids = find_units(view['battle'])
        check([h['hero'] for h in result['hits']] == [ids['顾雁行'], ids['沈照红']]
              and all(h['target'] == target and h['guard'] == blocked[0] and h['damage'] > 0
                      for h in result['hits']), 'Wrong opening focus or guard')


def drill(a, b):
    start = a.call('drill')
    d = start['drill']
    f = start['formation']
    rules = start['rules']
    sk = skill_ids(d['battle'])
    check(rules['automatic'] and set(sk) == {'focus', 'ward', 'drain', 'charge'}, 'Missing tactical rules')
    ids = find_units(d['battle'])
    bai, lu, jiang = (-ids[n] for n in ('白凝霜', '陆横舟', '江听澜'))
    focus, ward = order(sk['focus'], bai), order(sk['ward'], bai)
    check(d['stage'] == 1 and d['side'] == 0 and d['enemy'] == order() and d['hint'] == focus,
          'Unexpected first face-off')
    check(not d['done'] and len(d['battle']['units']) == 10, 'Drill must start 5v5')
    b.call('drillOrder', 409, id=d['id'], rev=d['rev'], **focus)

    def step(op, o=None, target=None):
        nonlocal d
        args = dict(id=d['id'], rev=d['rev'], requestId=receipt(), **(o or {}))
        new = a.call(op, **args)['drill']
        check(new['rev'] == d['rev'] + 1, f'{op} wrong revision')
        check(a.call(op, **args)['drill'] == new, f'{op} retry changed drill')
        a.call(op, 409, **(args | {'requestId': receipt()}))
        if op == 'drillOrder':
            battle = d['battle']
            check(battle['tactics'] == rules['tactics'] and battle['skills'] == rules['tacticSkills']
                  and battle['mana'] == [rules['startMana']]*2 and sorted(d['allowed']) == [0, 1, 2, 3, 4]
                  and {u['id'] for u in battle['units']} == {sign*i for sign in (1, -1)
                       for i in (10001, 10002, 10007, 10010, 10034)}, 'Drill differs from live duel opening')
            enemy = new['enemy']
            orders = [o, enemy] if d['side'] == 0 else [enemy, o]
            blocked = [d['stage'] == 2 and o == ward,
                       d['stage'] == 3 and o == order(sk['drain'], enemy['target'])]
            verify_tactic(rules, battle, new['battle'], orders, blocked)
            verify_lesson(new, blocked, target)
        d = new

    step('drillOrder', focus, bai)
    direct = [h['damage'] for h in d['result']['hits']]
    step('drillNext')
    check(d['stage'] == 2 and d['side'] == 1 and d['enemy'] == focus and d['hint'] == ward
          and len(d['history']) == 1, 'Wrong second lesson')
    step('drillOrder', order(), bai)
    step('drillRetry')
    step('drillOrder', ward, lu)
    shield = [h['damage'] for h in d['result']['hits']]
    check(next(u for u in d['battle']['rounds'][0]['start'] if u['id'] == bai)['shield'] == 450,
          'Counter did not also grant the shield')
    check(not d['previous']['blocked'], 'Loss of lesson retry history')
    step('drillNext')
    check(d['stage'] == 3 and d['side'] == 0 and not d['hasNext'] and len(d['history']) == 2,
          'Missing third blind lesson')
    check(not d['battle']['rounds'] and not set(d).intersection({'enemy','hint','previous','result','scripts'}),
          'Blind lesson reveals enemy order')
    check(d['candidates'] == [bai, jiang] and all(u['rage'] == 70 for u in d['battle']['units']
          if -abs(u['id']) in d['candidates']), 'Unequal or missing rush candidates')
    blind = d
    a.reconnect()
    check(a.call('drill')['drill'] == blind, 'Blind lesson changed on reconnect')
    sealed = previous = None
    for cmd in (order(sk['drain'], bai), order(sk['drain'], jiang), order(sk['charge'], -jiang)):
        if previous:
            step('drillRetry')
            check(d == (blind | {'rev': d['rev']}), 'Retry exposes a hidden order')
        step('drillOrder', cmd)
        turn = d['battle']['rounds'][0]
        if not sealed:
            sealed = d['enemy']
            check(sealed in (order(sk['charge'], bai), order(sk['charge'], jiang)), 'Unexpected opposing order')
        check(d['enemy'] == sealed and d.get('previous') == previous, 'Opponent rerolled after retry')
        previous = d['result']
        if cmd['skill'] == sk['drain']:
            stopped = cmd['target'] == sealed['target']
            check(turn['tactic']['rage'] == [-40, 0 if stopped else 30]
                  and previous['first'] == (-ids['顾雁行'] if stopped else sealed['target'])
                  and turn['actions'][0]['kind'] == ('normal' if stopped else 'ultimate'),
                  'Drain must interrupt a rush only on the same target')
        else:
            group = next(a for a in turn['actions'] if a['actor'] == -jiang)
            check(turn['queue'][:2] == [sealed['target'], -jiang] and turn['tactic']['rage'] == [30, 30]
                  and group['kind'] == 'ultimate' and len(group['events']) == 5
                  and {e['target'] for e in group['events']} == {-i for i in ids.values()},
                  'Dual rush initiative or group ultimate is incorrect')
    result = a.call()
    check(result['formation'] == f and result['hasDrill'] and 'recordId' not in result
          and not b.call().get('hasDrill'), 'Drill polluted competitive data')
    emit('drill', stages=3, direct=direct, guarded=shield, hidden=True, rushCounter=True, groupTargets=5)


def queue(a, b, wait):
    rid = receipt()
    entry = a.call('match', requestId=rid)
    q = entry['queue']
    check('room' not in entry and entry['time'] < q['suggestAt'] < q['deadline'], 'Bad solo queue')
    check(a.call('match', requestId=rid)['queue'] == q == a.reconnect()['queue'], 'Requeue on reconnect')
    a.call('create', 409)
    a.call('match', 409)
    b.call('cancel', 409, id=q['id'])
    cancel = dict(id=q['id'], requestId=receipt())
    check('queue' not in a.call('cancel', **cancel), 'Cancel retained ticket')
    check('queue' not in a.call('match', requestId=rid), 'Old receipt recreated ticket')
    new = a.call('match')['queue']
    check(new['id'] != q['id'] and a.call('cancel', **cancel)['queue'] == new, 'Old cancel removed new ticket')
    a.call('cancel', 409, id=q['id'])
    if wait:
        remaining = (new['deadline'] - a.call()['time']) / 1000
        check(0 < remaining < 120, 'Implausible timeout')
        time.sleep(remaining + .25)
        expired = a.call()
        check(expired.get('queueExpired') and not expired.get('room') and not expired.get('queue'),
              'Queue timeout substituted a bot or retained ticket')
    else:
        a.call('cancel', id=new['id'])
    emit('queue', duplicate=True, cancelled=True, timeout=wait)


def verify_tactic(rules, before, after, orders, blocked, auto=(False, False)):
    turn = after['rounds'][-1]
    report = turn['tactic']
    check(turn['orders'] == orders and turn['auto'] == list(auto) and report['blocked'] == blocked,
          'Secret order, timeout or counter result changed')
    check(report['before'] == before['mana'] and report['after'] == after['mana'],
          'Order history lost the pre/post mana snapshots')
    costs = {s['id']: s['cost'] for s in before['skills']}
    cfg = before['tactics']
    for side, cmd in enumerate(orders):
        gain = rules['manaGain']
        if not cmd['skill'] and not auto[side]:
            gain += cfg['restBonus']
        if blocked[1-side]:
            gain += cfg['counterBonus']
        expected = min(before['manaMax'], before['mana'][side] - costs.get(cmd['skill'], 0) + gain)
        check(expected == after['mana'][side], 'Incorrect order cost or mana gain')


def timed_duel(a, b):
    waiting = a.call('create')['room']
    game = b.call('join', code=waiting['code'])
    rid, battle = waiting['id'], game['room']['battle']
    check(game['room']['side'] == 1, 'Invitee has wrong seat')
    for n in (1, 2):
        locked = a.call('order', id=rid, round=n, **order())
        seconds = (locked['room']['deadline'] - locked['time']) / 1000
        check(0 < seconds < 120, 'Invalid turn deadline')
        time.sleep(seconds + .25)
        # The late order itself encounters the elapsed deadline, so it must
        # neither replace the forced pass nor lock the next round.
        room = b.call('order', id=rid, round=n, **order(skill_ids(battle)['focus'], 10001))['room']
        after = room['battle']
        check(room['phase'] == 'playing' and room['misses'] == [0, n] and not any(room['locked'])
              and after['round'] == n + 1 and len(after['rounds']) == n, 'Late order or timeout forfeited')
        verify_tactic(game['rules'], battle, after, [order(), order()], [False, False], (False, True))
        check(a.call()['room']['battle'] == after, 'Clients disagree after timeout')
        battle = after
    b.call('leave', id=rid, phase='playing')
    for p in (a, b):
        p.call('leave', id=rid, phase='done')
    emit('tacticalTimeout', forcedPass=True, replayedLateOrder=False, consecutiveMisses=2)


def check_duel(a, b, mode, original=None):
    x, y = a.call(), b.call()
    check('queue' not in x and 'queue' not in y, 'Matched players still queued')
    left, right = x['room'], y['room']
    check(left['id'] == right['id'] and {left['side'], right['side']} == {0,1}
          and left['battle'] == right['battle'] and left['phase'] == right['phase'] == 'playing',
          'Not one two-person room')
    players = [a,b] if left['side'] == 0 else [b,a]
    rid = left['id']
    check(all(left['names'][k].endswith(p.uid[-6:]) for k,p in enumerate(players)), 'Unexpected participants')
    check(left['battle']['roundLimit'] == 20 == right['battle']['roundLimit'], 'Unexpected round limit')
    check(x['rules'] == y['rules'], 'Accounts use different base rules')
    battle = left['battle']
    rules = x['rules']
    check(rules['automatic'] and rules['tactics'] == battle['tactics']
          and battle['skills'] == rules['tacticSkills'] and battle['mana'] == [rules['startMana']]*2
          and 0 < left['deadline']-x['time'] <= battle['tactics']['firstMs'],
          'Missing tactical opening or incorrect decision window')
    sk = skill_ids(battle)
    check(set(sk) == {'focus', 'ward', 'drain', 'charge'} and battle['tactics']['cooldown'] == 1,
          'Missing PvP tactics or cooldown')
    values = {s['mode']: s['value'] for s in battle['skills']}
    ids = find_units(battle)
    units = {u['id']: u for u in battle['units']}
    hero = next(u for u in x['rules']['heroes'] if u['id'] == 10001)
    trained_id = hero['id'] if left['side'] == 0 else -hero['id']
    check(len(units) == 10 and units[trained_id]['maxHp'] == (hero['maxHp']*102+50)//100
          and units[-trained_id]['maxHp'] == hero['maxHp'], 'Star HP must be scoped to each seat')
    gear = rules['duelGear']
    jade = a.jade()
    bonus = jade['bonuses'][str(hero['id'])]
    attack = bonus['stats']['attack']
    for i, n in enumerate(bonus['counts']):
        if n >= jade['jade']['thresholds'][0]:
            attack += gear['pairBP']/10000 - jade['jade']['sets'][i]['bonus']
    check(a.call(id=rid, rev=left['rev']).get('unchanged'), 'Unchanged polling failed')
    a.call('match', 409)
    b.call('create', 409)
    count = 0
    while battle['reason'] == 'pending':
        count += 1
        check(count == battle['round'] <= 20, 'Incorrect turn or over 20 rounds')
        orders = [order(), order()]
        blocked = [False, False]
        if count == 1:
            target = -ids['白凝霜']
            orders = [order(sk['focus'], target), order(sk['ward'], target)]
            blocked[0] = True
            players[0].call('order', 400, id=rid, round=count, **order(sk['focus'], -target))
        elif count == 2:
            # Blocked orders and counters both go on cooldown.
            for seat, previous in enumerate(battle['rounds'][0]['orders']):
                players[seat].call('order', 400, id=rid, round=count, **previous)
            target = -ids['沈照红']
            orders = [order(sk['drain'], target), order(sk['charge'], target)]
            blocked[1] = True
        elif count == 3:
            target = ids['江听澜']
            orders[0] = order(sk['charge'], target)
        side = (count - 1) % 2
        first, other = players[side], players[1-side]
        msg = dict(requestId=receipt(), id=rid, round=count, **orders[side])
        locked = first.call('order', **msg)['room']
        check(locked['mine'] == orders[side] and locked['battle'] == battle
              and locked['locked'] == [side == 0, side == 1], 'Wrong owner view after lock')
        if count == 1:
            check(first.reconnect()['room'] == locked, 'Reconnection lost own lock')
            first.call('order', 409, **(msg | {'requestId':receipt()}))
            first.call('order', 409, **(msg | order()))
            data = other.reconnect()
            check('"target":' not in json.dumps(data) and 'mine' not in data['room'],
                  'First secret target leaked before reveal')
        else:
            data = other.call()
        opponent = data['room']
        visible = {k:v for k,v in locked.items() if k != 'mine'} | {'side':1-side}
        check(opponent == visible, 'Other view exposed secret or changed battle')
        response = other.call('order', id=rid, round=count, **orders[1-side])
        reveal = response['room']
        check(not any(reveal['locked']) and 'mine' not in reveal, 'Order lock remained after reveal')
        after = reveal['battle']
        turn = after['rounds'][-1]
        verify_tactic(rules, battle, after, orders, blocked)
        if after['reason'] == 'pending':
            left_ms = reveal['deadline'] - response['time']
            check(turn['playbackMs'] < left_ms <= turn['playbackMs'] + battle['tactics']['decisionMs'],
                  'Missing playback grace or wrong next decision window')
        if count == 1:
            start = next(u for u in turn['start'] if u['id'] == target)
            check(start['shield'] == values['ward'] and turn['tactic']['rage'] == [0, 0] and
                  all(e.get('guard') and e['target'] == -ids['陆横舟']
                      for e in [a for a in turn['events'] if a['hero'] > 0][:values['focus']]),
                  'A countered focus bypassed the guard or lost its shield')
            totals = []
            for actor, bp, rate in ((trained_id, 200, attack), (-trained_id, 0, 0)):
                event = next(e for e in turn['events'] if e['hero'] == actor)
                check(event['kind'] == 'normal', 'Unexpected first cast')
                normal = (hero['normalDamage']*(10000+bp)+5000)//10000
                extra = int(normal*(1+rate)+0.5) - normal
                soft = normal*gear['softBP']
                denom = soft + 10000*extra
                power = normal + (extra*soft + denom//2)//denom
                guard = 100-x['rules']['guardPct'] if event.get('guard') else 100
                block = 100-x['rules']['blockReductionPct'] if event.get('block') else 100
                crit = x['rules']['critDamagePct'] if event.get('crit') else 100
                expected = (power*guard*block*crit+500000)//1000000
                hit = event['hits'][0]
                check(expected == hit['damage'] + hit.get('absorbed', 0), 'Seat-specific damage mismatch')
                totals.append(power)
            check(totals[0] > totals[1], 'Jade and star training had no effect')
            emit('growth', base=totals[1], trainedWithGear=totals[0], maxHP=units[trained_id]['maxHp'])
        elif count in (2, 3):
            old = next(u for u in battle['units'] if u['id'] == target)['rage']
            new = next(u for u in turn['start'] if u['id'] == target)['rage']
            expected = max(0, old-values['drain']) if count == 2 else min(battle['rageMax'], old+values['charge'])
            check(new == expected and turn['tactic']['rage'] == [new-old, 0] and
                  (turn['queue'][0] == target) == (count == 3),
                  'A cancelled rush moved first or a valid rush did not')
        check(turn['orders'] == orders and not any(turn['auto']) and turn['round'] == count
              and len(after['rounds']) == count and turn['events']
              and after['rounds'][:-1] == (battle['rounds'] or []), 'Replay diverged or history changed')
        check(first.call('order', **msg)['room']['battle'] == after, 'Retry resolved twice')
        battle = after
    check(count > 3 and battle['reason'] in ('wipe','limit') and reveal['deadline'] == 0 and reveal['phase'] == 'done',
          'Expected a natural finish')
    archive_id, archive_battle = original if original else (rid, battle)
    for p in players:
        result = p.call('leave', id=rid, phase='done')
        check('room' not in result and result['recordId'] == archive_id, 'Missing first completed battle')
        check(p.reconnect()['recordId'] == archive_id, 'Lost archive after relogin')
        archive = p.call('record')
        check(archive['archive'] and archive['room']['battle'] == archive_battle
              and archive['room']['id'] == archive_id and 'room' not in p.call(),
              'Archive lost, mutated or claimed a room')
        if not original:
            check(archive['room']['side'] == players.index(p), 'Archive used wrong perspective')
    emit(mode, turns=count, reason=battle['reason'], reconnect=True, mutualReveal=True,
         firstRecordRetained=True, roundLimit=battle['roundLimit'])
    return archive_id, archive_battle


def run(api, wait):
    a,b,c = [Player(api) for _ in range(3)]
    check(len({a.uid,b.uid,c.uid}) == 3, 'Guest accounts are not independent')
    api.post('pvp/match', {}, expected=401)
    c.call('record', 404)
    f = a.call()['formation']
    check(b.call()['formation'] == f, 'Fresh teams disagree')
    for player in (a, b, c):
        p = player.api.post('roster/profile', {}, player.token)['profile']
        check(player.call()['canDuel'] and p['tickets'] == 50 and p['signin'] == 0
              and p['counted'] == 5 and 10034 in f['team'], 'Incorrect fresh duel entitlement')
    drill(a, b)
    formations = [recruit(p, p is a) for p in (a, b, c)]
    queue(a, b, wait)
    hero = next(u['id'] for u in a.call()['rules']['heroes'] if u['name'] == '沈照红')
    for j in a.jade()['profile']['bag']:
        a.change_jade('equip', hero, j['uid'])
    before = [p.jade() for p in (a,b)]
    check(before[0]['bonuses'][str(hero)]['stats']['attack'] > 0 and str(hero) not in before[1]['bonuses'],
          'Missing asymmetric jade bonus')
    ticket = a.call('match')['queue']['id']
    b.call('match')
    a.call('cancel', 409, id=ticket)
    original = check_duel(a, b, 'match')
    c.call('record', 404)
    w = a.call('create')['room']
    check(w['phase'] == 'waiting' and re.fullmatch('[0-9]{6}', w['code']), 'Not a six-digit room code')
    a.call('join', 409, code=w['code'])
    b.call('join', code=w['code'])
    c.call('join', 404, code=w['code'])
    a.call('leave', 409, id=w['id'], phase='waiting')
    check_duel(a, b, 'invite', original)
    if wait:
        timed_duel(a, b)
    for p, saved, f in zip((a,b), before, formations[:2], strict=True):
        after = p.jade()
        check(after['profile'] == saved['profile'] and after['bonuses'] == saved['bonuses']
              and p.call()['formation'] == f, 'PvP wrote to progression or loadout')
    emit('isolation', authenticatedPlayers=2, observerDenied=True, differentJade=True)
    # Competing cancel and admission must either release A or form one pair.
    ticket = a.call('match')['queue']['id']
    with ThreadPoolExecutor(max_workers=2) as pool:
        cancel = pool.submit(a.call, 'cancel', (200,409), id=ticket)
        admission = pool.submit(b.call, 'match')
        cancelled = 'error' not in cancel.result()
        admission.result()
    first, second = a.call(), b.call()
    if cancelled:
        check('room' not in first and 'queue' not in first and 'room' not in second, 'Cancelled but entered room')
        b.call('cancel', id=second['queue']['id'])
    else:
        check(first['room']['id'] == second['room']['id'], 'Lost cancellation without forming room')
        check_duel(a, b, 'raceComplete', original)
    emit('race', winner='cancel' if cancelled else 'match')
    emit('pass', timeoutChecked=wait)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('api', help='isolated local origin, optionally ending in /api/v1')
    parser.add_argument('--timeout', action='store_true', help='also await queue expiry and two real decision timeouts')
    args = parser.parse_args()
    try:
        run(API(args.api), args.timeout)
    except Exception as exc:
        import traceback
        last = traceback.extract_tb(exc.__traceback__)[-1]
        emit('fail', error=type(exc).__name__, message=str(exc), check=last.name, line=last.lineno)
        sys.exit(1)
