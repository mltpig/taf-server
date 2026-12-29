# 六阵通灵 · 常规游戏

[服务入口](../../web/app/server.go)加载 `jade.LoadGame()`，由主线、带玉再战、深渊和真人论剑共享五人对战规则。三段演练使用真人论剑的四道灵令和同一套逐招结算，每日、每周残局保留原手令。塔防独立。

## 组队与养成

- [招募池](../../configs/roster/Datas/pool.csv)共有 25 人。通灵师与其他侠客共用签到、抽取、自选、心愿、合成、修炼和魂玉装备。[新号](../../configs/roster/README.md)直接拥有沈照红、白凝霜、江听澜、顾雁行、陆横舟和 50 张招募帖。三个模式的默认阵容都用这五人，无需助战。首次十抽可自选一位符合条件的新侠客，首通第二阵另获十帖。
- 每队五人中可有零或一位通灵师，各占一个站位。允许双方使用同一位通灵师。服务端会拒绝同队两位通灵师。各玩法都在开局时冻结自有侠客的修炼、[蓄势天赋](../../configs/roster/README.md)与装备。[普通主线](story-growth.md)允许临时助战，助战使用基础属性。其他三种模式只使用已招募侠客。
- 主线周任务「主线通灵开阵」在我方首次开阵的回合结算，沿用[周任务表](../../configs/onboarding/Datas/weekly_task.csv)的奖励和任选三项上限。

## 个人怒气

侠客、异兽和首领的普通攻击、受击、灵令和阵法回怒均可超过一次绝招的消耗。每次正常出手至多施放一招。每次绝招扣除 `rageMax`，多段、群攻只扣一次。200 怒可连续两轮各消耗 100 怒。潮甲等延后首领绝招的规则仍生效，期间怒气继续积累。

服务端以 `carryRage` 标记新规则。未带该字段的旧快照和固定手令题保留原有规则。客户端使用完整战报值，怒条的刻度表示一次绝招消耗。

## 通灵与战报

[通灵规则](medium-roster/Datas/channel.csv)与[阵法](medium-roster/Datas/field.csv)由 Luban 导出。每次完整行动积 8 点，每轮首次满足所属阵法条件额外积 8 点。积满 100 后，存活的通灵师在整招结束时开阵一次，保留个人怒气。开阵后本人退场，阵法继续生效。无通灵师时也能积攒进度。通灵师满怒后攻击存活敌人，主目标和其他目标按[分摊表](medium-roster/Datas/spread.csv)分别结算。

| 侠客 | 阵法 | 额外通灵条件 |
| --- | --- | --- |
| 10034 江听澜 | 回潮阵 | 护卫拦截 |
| 10035 凤离歌 | 焚羽阵 | 暴击造成实伤 |
| 10036 夜无眠 | 锁夜阵 | 命中高怒敌人 |
| 10037 苏长生 | 回春阵 | 普攻实际治疗 |
| 10038 楚惊雷 | 奔雷阵 | 两名队友在同轮打伤同一主目标 |
| 10039 洛九幽 | 渡魂阵 | 队友首次进入危线或直接倒下 |

- 常规对战下发 `automatic=true`，通灵师在 `heroes` 内标为 `profession=medium`。旧 `spirit` 仍表示守护灵。主线、带玉再战的 `order` 参数 `skill` 与 `target` 均传 0。新开[真人论剑](../pvp.md)带 `battle.tactics`，每人每轮暗锁一道灵令或主动留手，齐令或到期结算，缺席不判负。旧自动房间仍可由任一方推进。主线无暂停教学，旧的改令复练仅提供战报回看。
- 主线、带玉再战、真人论剑看 `battle.rounds[].actions`，时间为回合内毫秒。同轮的 `queue` 记录按实际先手排序的轮初存活者 ID，轮中阵亡的角色仍在队列中。深渊看 `battle.actions`，时间为全局毫秒。每次施法占一个 action，`events` 按目标拆分，`changes` 记增益、控怒、治疗、附伤和通灵来源，`after` 给出整招结算后的全场状态。每名 `opened` 中的通灵师在该招结束后依序插入 1800 毫秒觉醒。按带符号 ID 区分双方，镜像同名时切勿合并。原有攻击数组继续返回。
- 规则继承自 [MR8 数值试验](medium-roster.md)。[独立试阵](six-fields.md)适合不登录账号查看换位、群攻与阵效。MR6 制作回放、江听澜单独演示均保留其历史数值。

## 生成和验证

先按[配表说明](../../configs/pvp/README.md)设置 `LUBAN_HOME`。修改 CSV 后运行对应脚本，再用 `--check` 验证并重编 Go 服务端。客户端同时同步通灵四表。

```sh
for group in medium roster story onboarding; do
    sh "scripts/generate-$group.sh" --check || exit 1
done
DUE_ETC="$PWD/etc" go test -count=1 ./...
DUE_ETC="$PWD/etc" go test -race -count=1 ./internal/roster ./web/app -run 'TestMedium|TestRosterWeeklyCutoff'
python3 test/journey/six.py --server-test
```

[服务端测试](../../web/app/medium_game_test.go)覆盖自动首通、镜像对战、装备、群攻、逐招时间和存档重载。[名册测试](../../internal/roster/roster_test.go)覆盖同队限制与星级成长。以上命令不依赖清档。
