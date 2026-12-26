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


def verify_lesson(view, expected_target, blocked):
    result = view['result']
    check(view['done'] and len(view['battle']['rounds']) == 1 and view['canRetry'],
          'Each lesson must resolve exactly one round and support retry')
    turn = view['battle']['rounds'][0]
    check(result['orders'] == turn['orders'] and result['blocked'] == blocked, 'Lesson reveal mismatch')
    hits = result['hits']
    ids = find_units(view['battle'])
    check([h['hero'] for h in hits] == [ids['顾雁行'], ids['沈照红']], 'Wrong first two attackers')
    for h, attack in zip(hits, [e for e in turn['events'] if e['hero'] > 0][:2], strict=True):
        check(h['target'] == expected_target == attack['target'] and h['hero'] == attack['hero']
              and h['guard'] == blocked == attack.get('guard', False), 'Incorrect lesson target')
        check(h['damage'] == sum(hit['damage'] for hit in attack['hits']) > 0, 'Fake summary damage')
    return [h['damage'] for h in hits]


def drill(a, b):
    start = a.call('drill')
    d = start['drill']
    f = start['formation']
    sk = skill_ids(start['rules'])
    ids = find_units(d['battle'])
    bai, lu, zhu = (-ids[n] for n in ('白凝霜', '陆横舟', '祝飞焰'))
    focus, ward = order(sk['focus'], bai), order(sk['ward'], bai)
    check(d['stage'] == 1 and d['side'] == 0 and d['enemy'] == order() and d['hint'] == focus,
          'Unexpected first face-off')
    check(not d['done'] and len(d['battle']['units']) == 10, 'Drill must start 5v5')
    b.call('drillOrder', 409, id=d['id'], rev=d['rev'], **focus)

    def step(op, o=None):
        nonlocal d
        args = dict(id=d['id'], rev=d['rev'], requestId=receipt(), **(o or {}))
        new = a.call(op, **args)['drill']
        check(new['rev'] == d['rev'] + 1, f'{op} wrong revision')
        check(a.call(op, **args)['drill'] == new, f'{op} retry changed drill')
        a.call(op, 409, **(args | {'requestId': receipt()}))
        d = new

    step('drillOrder', focus)
    direct = verify_lesson(d, bai, False)
    step('drillNext')
    check(d['stage'] == 2 and d['side'] == 1 and d['enemy'] == focus and d['hint'] == ward
          and len(d['history']) == 1, 'Wrong second lesson')
    step('drillOrder', order())
    verify_lesson(d, bai, False)
    step('drillRetry')
    step('drillOrder', ward)
    shield = verify_lesson(d, lu, True)
    check(not d['previous']['blocked'], 'Loss of lesson retry history')
    step('drillNext')
    check(d['stage'] == 3 and d['side'] == 0 and not d['hasNext'] and len(d['history']) == 2,
          'Missing third blind lesson')
    check(not d['battle']['rounds'] and not set(d).intersection({'enemy','hint','previous','result','scripts'}),
          'Blind lesson reveals enemy order')
    blind = d
    a.reconnect()
    check(a.call('drill')['drill'] == blind, 'Blind lesson changed on reconnect')
    step('drillOrder', focus)
    first = d['result']
    sealed = d['enemy']
    check(sealed in (ward, order(sk['ward'], zhu)), 'Unexpected opposing order')
    verify_lesson(d, lu if sealed == ward else bai, sealed == ward)
    step('drillRetry')
    check(d == (blind | {'rev': d['rev']}), 'Retry exposes a hidden order')
    step('drillOrder', order(sk['focus'], zhu))
    verify_lesson(d, lu if sealed != ward else zhu, sealed != ward)
    check(d['enemy'] == sealed and d['previous'] == first, 'Opponent rerolled after retry')
    result = a.call()
    check(result['formation'] == f and result['hasDrill'] and 'recordId' not in result
          and not b.call().get('hasDrill'), 'Drill polluted competitive data')
    emit('drill', stages=3, direct=direct, guarded=shield, retryChangedTarget=True, hidden=True)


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
    check(x['rules'] == y['rules'] and x['formation'] == y['formation'], 'New accounts use different rules')
    sk = skill_ids(x['rules'])
    battle = left['battle']
    ids = find_units(battle)
    units = {u['id']: u for u in battle['units']}
    check(len(units) == 10 and all((u | {'id':-uid}) == units[-uid] for uid,u in units.items()),
          'Jade/equipment may be leaking into mirrored PvP units')
    check(a.call(id=rid, rev=left['rev']).get('unchanged'), 'Unchanged polling failed')
    a.call('match', 409)
    b.call('create', 409)
    count = 0
    while battle['reason'] == 'pending':
        count += 1
        check(count == battle['round'] <= 20, 'Incorrect turn or over 20 rounds')
        orders = [order(), order()]
        if count == 1:
            target = -ids['白凝霜']
            orders = [order(sk['focus'], target), order(sk['ward'], target)]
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
        reveal = other.call('order', id=rid, round=count, **orders[1-side])['room']
        check(not any(reveal['locked']) and 'mine' not in reveal, 'Order lock remained after reveal')
        after = reveal['battle']
        turn = after['rounds'][-1]
        check(turn['orders'] == orders and not any(turn['auto']) and turn['round'] == count
              and len(after['rounds']) == count and turn['events']
              and after['rounds'][:-1] == (battle['rounds'] or []), 'Replay diverged or history changed')
        check(first.call('order', **msg)['room']['battle'] == after, 'Retry resolved twice')
        battle = after
    check(battle['reason'] in ('wipe','limit') and reveal['deadline'] == 0 and reveal['phase'] == 'done',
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
    drill(a, b)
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
    for p, saved in zip((a,b), before):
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
    parser.add_argument('--timeout', action='store_true', help='also await real queue expiry (currently 45s)')
    args = parser.parse_args()
    try:
        run(API(args.api), args.timeout)
    except Exception as exc:
        import traceback
        last = traceback.extract_tb(exc.__traceback__)[-1]
        emit('fail', error=type(exc).__name__, message=str(exc), check=last.name, line=last.lineno)
        sys.exit(1)
