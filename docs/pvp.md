# 墨渡 · 渡口论剑协议

两位已登录玩家各自布置五名侠客并选择一位通灵守护，可由房主建房，对方凭六位数字加入，也可直接匹配在线对手。采用[六阵通灵](journey/medium-game.md)和[暗选灵令](../configs/pvp/README.md)。房号、快配和再战共用同一套灵令，双方锁定或到期后同时揭令。房号与快配要求各自持有五名侠客，双方独立计算[修炼与装备](../configs/roster/README.md)。不足五人仍可玩三段演练。侠客被动、守护加成、反制示例、九宫格编号、同速先手、上限裁定与配置生成见[约战 Luban 表说明](../configs/pvp/README.md)。

## 接口

沿用 CloudCommand.request。所有接口均为 POST，请求前缀为 `/api/v1/pvp/`，请求头使用 `Authorization: Bearer <token>`。每个写请求都要带 `requestId`，下表省略这个公共字段。房号 `code` 只用于加入，后续操作一律使用完整的 `room.id`。

| 路径 | 请求参数 | 行为 |
| --- | --- | --- |
| `profile` | `{}` 或 `{"id":"…","rev":2}` | 首次进入、断线恢复用空对象。轮询可带已知房间和版本，若本人仍在此房、状态未变且无到期事件，返回 `{time,unchanged:true}`。 |
| `save` | `{"team":[10001,10010,10006,10007,10002],"cells":[2,3,6,8,5],"spirit":1}` | 无房间且未排队时保存该账号独立阵容。五名不同侠客，站位一一对应且互异，下标为 0 到 8。守护编号必须来自 `rules.spirits`。省略时保留现有选择。 |
| `create` | `{}` | 以当前阵容建房，锁定配置快照与房主席位。 |
| `join` | `{"code":"123456"}` | 以当前阵容加入。只允许另一个账号，首个成功加入的请求消耗房号。 |
| `order` | `{"id":"…","round":1,"skill":0,"target":0}` | 锁定本轮灵令。双零为主动留手，其他令使用本局 skill 编号与带正负号的 target。已结算回合的迟到请求只同步战报。 |
| `leave` | `{"id":"…","phase":"waiting"}` | 必须带客户端所见阶段。候场取消整间房，战中认负并返回结果，已完则只确认本人的结果。过时的取消不会被当作认负。 |

成功时 HTTP 200，响应为 `{"status":0,"data":{...}}`。除未变化的轮询外，所有成功响应的 `data` 均含服务器毫秒时间戳 `time`、个人阵容 `formation`、当前规则 `rules`，在房内另有 `room`。房间、棋谱、演练各用开局快照，其余使用新局规则。真人占席时只读本人已穿戴的魂玉。完成真人对局或作答一段演练能推进对应的周任务。阵容、背包与塔防存档不互相写入。

个人信息包含 `owned`、`bonusBP`、`canDuel`。模板不能直接参战。缺少已招募侠客时保存阵容、创建、加入与快配会返回 409。真人房间的 `room.growth` 按带正负号的战斗编号保存修炼加成，单位为万分之一。每方独立冻结[论剑魂玉](journey/turn.md)与触发记录。公开规则的 `duelGear` 只含配表，不公开对手背包。战报可含 `kind=jade` 的追击，旧房间沿用原规则。

错误状态码同时作为 HTTP 状态及 JSON 的 `status`，说明在 `data.error`。参数、目标或灵力无效返回 400，身份失效返回 401，房间不可访问或邀请码过期返回 404，过时回合、已锁、重复占房或请求号冲突返回 409。冲突后用空对象拉取完整档案。

## 演练、真人快配和棋谱

同一前缀、登录和请求号规则。下表只有 `record` 是无请求号的读取。演练独立存档，跳过时只拉取 `profile {}`。随时可转 `create`、`join` 或 `match`，均以本人上次确认的真人阵容为准。大厅返回 `hasDrill` 和本人的 `drillRef={id,rev}`，不预取任何脚本。

| 路径 | 请求参数 | 行为 |
| --- | --- | --- |
| `drill` | `{}` | 创建或续玩一份三段演练，返回 `data.drill`。 |
| `drillOrder` | `{id,rev,skill,target}` | 对本段下令，使用带符号的战斗目标，留手用双零。仅执行一个首轮。 |
| `drillNext` | `{id,rev}` | 当前段已揭令且有下一段时推进。 |
| `drillRetry` | `{id,rev}` | 已揭令且允许再试时回到本段开局，保留原对手令。 |
| `drillReset` | `{id,rev}` | 玩家明确选择重开，生成新 ID 和新脚本。旧快照无法恢复返回 422，可用本人的 drillRef 重开。 |
| `match` | `{}` | 加入唯一队列，返回 `queue` 或已开战的 `room`。 |
| `again` | `{id}` | 接受自然终局的再战邀请。 |
| `adjust` | `{id,cells,spirit}` | 双方同意后锁定一次互换及守护灵。 |
| `cancel` | `{id}` | 仅能取消本人对应的 queue.id，过时、已成房或已换票返回 409。 |
| `record` | `{}` | 本人的首场完整棋谱，返回 `archive=true`、`recordId`、本人视角的终局 `room` 和原规则。没有可看棋谱返回 404。 |

**三段演练**　`drill` 含 `id,rev,stage,side,done,hasNext,canRetry,allowed,battle,history`。每段开放真人局四道灵令与留手，使用相同的 `battle.tactics`、`battle.skills` 和逐招战报。前两段有 `enemy`、`hint`。第三段揭令前公开抢势候选 `candidates`、同序的 `tieFirst` 和前两段战报。每个 `tieFirst[i]` 是双方同时抢势该侠客时先出手者的带符号编号，以未加抢势的出手顺序为准。对手的选择在开档时确定，重试不重抽。

每段只打一轮，无倒计时，不计真人战绩。以 `done` 判断是否已揭令。揭令后播放 `battle.rounds[0]`，此时才有本段 `result`、对方令和重试用的 `previous`。摘要含双方指令 `orders`、灵令效果 `tactic`、队首的带符号编号 `first`、观察席 `attacker`、观察席的令是否被反制 `blocked` 与该席前两招 `hits[{hero,target,guard,damage,absorbed}]`。每招标明主目标，伤害与吸收按整招合并。版本 1 的演练存档在续练时升级，保留演练 ID、段数与玩家作答，按新脚本重算并递增一次 `rev`，不重复计周任务。配置位于 [arena 源表](../configs/arena/Datas)，使用与 PvP 相同的 LUBAN_HOME，运行 `sh scripts/generate-arena.sh` 和 `sh scripts/generate-arena.sh --check`，产物只嵌入服务端。

**排队与再战**　[快配与盲调规则](journey/queue.md)使用入队时的星级、魂玉和阵容。按双方可接受的气血与输出倍率差、独立快配经验筛选，再看平滑胜率。轮询 `profile` 更新心跳，不延长搜索时限。排队时禁止交叉操作，取消或超时后可转演练。双方同意再战后可以暗调一对位置和守护灵，切换同速先手。再战保留实装，不覆盖原棋谱。

**战绩。** 至少揭过一轮的真人终局计入战绩。确认结果后大厅有 `recordId` 即可重看。优先首个自然完局，尚无自然完局时可先看第一份有战报的认负或超时局。只读回看不占席，返回时拉 `profile {}`，无需 leave。连续失利时 `suggestPractice` 和 `suggestion` 根据末局已揭令回合提示换目标、防守、抢势或截脉，绝不预测未揭令。

## 身份与数据

```ts
type Formation = {team:number[], cells:number[], spirit?:number}
type Effect = "block"|"dodge"|"immune"|"crit"
type Spirit = {id:number, name:string, effect:Effect, bonus:number}
type Passive = {
  name:string, effect:Effect, condition:string, hint:string,
  initial:number, gain:number, threshold:number
}
type Order = {skill:number, target:number}
type Impact = {hero:number, target:number, damage:number}
type Room = {
  id:string, code:string, rev:number, phase:"waiting"|"playing"|"done",
  side:0|1, names:string[], deadline:number, locked:boolean[],
  misses:number[], mine?:Order, battle?:Battle, growth?:Record<number,number>,
  again?:{deadline:number, accepted:boolean[], locked:boolean[], mine?:Formation},
  difference?:{round:number, before:Impact, after:Impact}
}
type Skill = {
  id:number, name:string, cost:number, aim:"ally"|"enemy",
  mode:"focus"|"ward"|"drain"|"charge", value:number, hint:string
}
type Unit = {
  id:number, name:string, cell:number, ultimate:string, speed:number, ranged:boolean,
  maxHp:number, hp:number, rage:number, shield:number, guard:boolean,
  passive?:Passive, meter?:number,
  // 仅旧房快照可能含有以下几率
  immunePct?:number, dodgePct?:number, blockPct?:number, critPct?:number
}
type Tactics = {firstMs:number, decisionMs:number, restBonus:number, counterBonus:number, cooldown:number}
type Rules = {
  automatic?:boolean, tactics?:Tactics, tacticSkills?:Skill[],
  heroes:(Unit & {normalDamage:number,ultimateDamage:number})[], skills:Skill[],
  numbers:number[], guardSeat:number, guardHits:number, guardPct:number,
  rageMax:number, rageAttack:number, rageHit:number, manaMax:number, startMana:number,
  manaGain:number, roomSeconds:number, firstSeconds:number, turnSeconds:number,
  roundLimit:number, missLimit:number, blockReductionPct:number, critDamagePct:number,
  ultimateHoldMs:number, spirits?:Spirit[], defaultSpirit?:number, spiritMax?:number
}
type Battle = {
  tactics?:Tactics,
  round:number, roundLimit:number, priority:0|1, rageMax:number, manaMax:number,
  mana:number[], units:Unit[], skills:Skill[], rounds:Round[], winner:-1|0|1,
  reason:"pending"|"wipe"|"limit"|"timeout"|"resign", spirits?:number[]
}
type Round = {
  queue?:number[], tactic?:{before:number[], after:number[], blocked:boolean[], rage:number[]},
  round:number, orders:Order[], auto:boolean[], start:Unit[],
  events:Attack[], durationMs:number, playbackMs?:number
}
type Attack = {
  round:number, at:number, end:number, hero:number, target:number, rage:number,
  kind:"normal"|"ultimate", guard?:boolean, hits:Hit[],
  immune?:boolean, dodge?:boolean, block?:boolean, crit?:boolean,
  heroMeter?:number, targetMeter?:number, heroBonus?:number, targetBonus?:number
}
type Hit = {
  at:number, target:number, damage:number, hp:number, rage:number, absorbed?:number,
  kind:"normal"|"ultimate", fx:string
}
```

- 身份只来自令牌。房主是席 0，来客是席 1。所有按双方索引的数组都固定按此顺序。阵容传正数侠客 ID，战斗中席 0 用正数、席 1 用负数。双方可上阵同一侠客。客户端即使镜像画面也要原样传带符号的目标。服务器拒绝客户端传入 `side`、`uid`、战果或战斗状态。
- `room.mine` 仅向已锁定的本人返回，断线重连仍可看到。尚未揭令时不会预扣灵力或更改战斗快照。双方揭令后，`rounds` 中的完整指令、逐击时间线和结果对两边一致，清除本轮的 `mine` 和 `locked`。
- `rules.heroes[].guard` 表示可担任护卫。战斗内 `unit.guard` 表示实际站在指定阵位的护卫。`priority` 只处理跨队同速，首轮由服务器等概率抽签，后续逐轮轮换。
- `round` 从 1 开始。每轮从应用双方灵令后的 `start` 播放，时间均为相对本回合起点的毫秒。按 `events` 更新行动者怒气，按 `hits` 更新受击气血、怒气与吸收值。服务端完整历史只能追加。客户端仅播放新片段，播放后与 `battle.units` 同步。
- `winner=-1` 在 `pending` 时表示尚无结果，结束时表示平局。其他数值均为胜者席位。终局阶段固定为 `done`，`deadline=0`。战中认负会结束对局，双方各自再发 `leave` 并带 `phase:"done"` 才能各自开新房。一方确认不影响另一方查看结果。

## 暗选与反制

`rules.automatic=true` 代表六阵通灵的逐招战报格式。客户端以 `battle.tactics` 判断是否进入暗选，按 `battle.skills` 显示本局灵令。大厅说明读 `rules.tactics`、`rules.tacticSkills`。演练按脚本选择对手令。缺少新表的旧自动房间仍可由任一方推进。

1. 两人基于同一轮初状态锁令。服务器验证席位、轮数、灵力、冷却、目标阵营与存活。只提交一方时不修改公开战场、灵力或上一轮战报。锁令后禁止换令。
2. 双方指向同一带符号编号时，护心挡破阵或截脉，截脉打断抢势。双方均扣费并进入冷却。抢势保留两人原先的相对顺序，排到队首，不重复行动。实际队列见 `round.queue`。
3. `round.tactic` 的四个数组均按下令席位排列。`blocked[i]` 表示自己的令被化解，`rage[i]` 记录自己的令实际造成的有符号怒气变化，`before[i]` 和 `after[i]` 是揭令前与扣费回灵后的灵力。对局仅公开已结算的这组结果，再战从初始灵力和空冷却开始。

## 被动、守护与战报

新房中，编队、守护、同速先手和历次指令相同时，服务器计算出相同的战报。19 项被动按各自条件积势，分别触发格挡、闪避、免疫或暴击，只有开局同速优先方需要抽签。每次出手以首击前的状态检查一次条件，多段绝技共用同一结果。

- `formation.spirit` 为当前账号已保存的守护。仅 `save` 接收此参数，显式传入 0、空值或未配置编号均返回 400。首次读取无守护的旧档案时保存 `rules.defaultSpirit`。建房固定房主选择，加入时固定来客选择，开战后 `battle.spirits` 的两个编号按席位 0、1 排列。守护只强化己方匹配的被动，全场不额外扣灵力。
- `rules.heroes[].passive` 与战斗中 `Unit.passive` 给出名称、效果、条件、说明、初势与每次积势。条件参数 `threshold` 可为气血百分比、怒气点数或无参数时的 0。显示文字直接用 `hint`。缺少 `passive` 的侠客不会获得守护加成。
- `Unit.meter` 是当前势，省略表示零。被动条件满足时加上 `passive.gain`，若本方守护的 `effect` 匹配再加 `Spirit.bonus`。达到 `rules.spiritMax` 时本招触发并扣除该值，余势带入后续行动。未满足条件则不积势。
- 每次变化时 `Attack.heroMeter` 和 `targetMeter` 分别给出出手者和受击者的最新势。**省略表示该方未变，显式 0 表示已清零。** `heroBonus` 和 `targetBonus` 是本次各自实际获得的额外积势，已计入对应最新值，省略表示无加成。按战报直接覆盖，重放时不要重复相加。
- 例如陆横舟初势 35，首次护卫拦截基础积势 45，镇岳龟额外加 20。战报含 `{"guard":true,"block":true,"targetMeter":0,"targetBonus":20}`。同一场内若敌方点杀直接指定陆横舟，该次没有护卫拦截，铁壁不会积势。

### 新增条件

服务端只读取带符号的站位与动作历史，无须上传任何标记或计数。每次出手之前检查，当前招式的后续段数不参与。所有时间窗口都可从公开战报复核。

| condition | 条件 |
| --- | --- |
| afterUltimate | 受击者最近一次出手为绝招，先查本轮已完成的动作，再查上轮。 |
| beforeTurnUltimate | 来袭为绝招且受击者本轮尚未出手。 |
| sameLane | 攻击者和目标的 `floor(cell / 3)` 相等且本次命中。 |
| allyUltimate | 命中的目标本轮或上轮被其他己方侠客绝招的任一段打掉过气血。 |
| repeatTarget | 攻击者上轮命中该目标且再次命中。 |
| afterBloom | 唐小满的「彼岸花海」命中后，到下一轮结束首次受击积势。护盾完全吸收仍算命中，闪避或免疫不展开花界。首次受击消耗这次机会，无论是否满势。 |
| repeatHit | 仅旧房快照沿用。同轮已被命中后再次受击，多段算同一招。 |
| frontOrLane | 受击者在前排（`cell % 3 == 2`）或与攻击者同路。两项都满足也只积一次。 |

## 命中与演出

- 所有判定都在 `Attack`，省略表示未触发。先检查受击者被动。免疫 `immune` 或闪避 `dodge` 触发时保留全部命中时刻和特效编号，各段 `damage=0`，无吸收，受击气血与怒气不变。出手者不积累也不消耗暴击势，仍按普攻加怒、绝技清怒。
- 未免疫且未闪避时才可能格挡 `block` 或暴击 `crit`。两者可以同时触发。格挡减伤 `blockReductionPct`%，暴击按 `critDamagePct`% 总倍率计算。护卫拦截 `guard` 单独消耗拦截次数，可与以上任一判定共存。所有倍率、取整、护盾和气血上限均已计入战报，客户端直接使用各段 `damage`、`absorbed`、`hp` 和 `rage`。
- `Attack.at`、`Attack.end` 和 `Hit.at` 都使用原始时间线，最后一次出手的 `end` 等于 `durationMs`。服务器另为每次绝技预留 `rules.ultimateHoldMs` 毫秒停顿，整轮预算为 `playbackMs = durationMs + 绝技次数 × ultimateHoldMs`。历史战报若省略 `playbackMs` 则按 `durationMs` 播放。

旧房以建房时的规则快照为准。`rules.spiritMax` 缺失时，战斗不带守护和势。已使用守护但仅有 12 名侠客拥有被动的房间保留原被动、气血和伤害。带四项几率的房间继续使用原有私有种子和每招四次判定，更早的房间保留原时序且无随机效果。加入旧邀请不会覆盖本人的新守护存档。修改配置不改变任何存量房间的战报。

## 超时和恢复

服务器以锁住房间时的时间为准。候场 10 分钟自动失效。[真人灵令表](../configs/pvp/Datas/tactics.csv)配置首回合 30 秒，后续决策 16 秒，另加刚生成战报的 `playbackMs`。客户端根据 `deadline - time` 显示剩余时间。

到期只给未提交的席位补留手，`auto` 对应值为真。主动留手额外回灵，超时仅回基础灵力。连续缺席记录在 `misses`，不再判负。旧手令快照保留原超时判负规则。

没有常驻房间计时器。两人均离线时，下一次访问从原截止时刻逐次补算，离线与服务重启不会延长时限。每个完整响应都含已确认战报。客户端恢复时应先请求 `profile {}`，核对房间、席位、版本与历史前缀，丢弃旧响应。重连时登录原账号。

## 事务与重试

[MySQL 独立表](../internal/store/pvp.sql)由服务初始化。`pvp_profiles` 保存五人阵、守护和本人唯一房间指针。`pvp_rooms` 保存版本、截止时刻、候场码与压缩的私有快照。快照内两份 `turn.Seat` 记录真实身份与阵容，两个独立的暗令槽允许同回合任意一方先提交。用户行锁串行化本人的写入，再以主键锁定唯一房间，房号约战和战中下令无需锁对方的账号。快配成房时以 `FOR UPDATE SKIP LOCKED` 尝试取得候选账号，重查票据和房间，将双席指针、缓存待写记录和删除两张票据合并为一次事务。成功加入与销毁邀请码同事务，第二条暗令与推进回合同事务。

`arena_drills` 按账号存压缩的私有演练快照及版本，`arena_queue` 存单人票据、心跳与入队规则，`arena_results` 按人和房间唯一引用原始终局。三者直接读写 MySQL。已结束的房间保留原始战报，回看前再次核对席位。

Redis 的 `taf:pvp:<uid>:profile` 缓存布阵与房间指针，`taf:pvp:room:<id>` 缓存含暗令的私有房间快照。版本与截止时间始终取自 MySQL。服务器在玩家锁和房间锁下核验快照摘要，按当前席位生成响应，取消候场时删除相应房间缓存。与[魂玉双写](jade.md)共用 `snapshot_outbox`，断线、重启和延迟回填不会改变已提交的回合。

每个账号的 PVP 写接口共享请求号空间，编号匹配 `^[A-Za-z0-9_-]{16,64}$`。网络重试复用编号、操作与参数。`pvp_requests` 与实际写入同时提交，失败回滚不占用编号。相同编号重试返回该账号**最新**状态，不重建旧房、不重复出手、不确认新房结果。相同编号更换操作或参数会冲突。新动作必须换编号。

## 验证

在 due-server 根目录运行 [`./scripts/test-pvp.sh`](../scripts/test-pvp.sh)。脚本使用 Go 竞争检测器运行战斗、席位和约战接口测试，启动独立的临时 MySQL 与 Redis，使用随机回环端口并在退出时清理。包含[三段演练](../web/app/arena_drill_test.go)与[快配、棋谱和公平性](../web/app/arena_match_test.go)的认证、重登、并发和逐轮对照。完整项目可另跑 `make test` 和 `make integration`。

[房间测试](../web/app/pvp_test.go)覆盖 6 人并发抢同一邀请码、12 条并发灵令仅两席各成功一次、登录身份隔离、同名侠客、暗令和种子保密、服务重建后恢复、同轮 10 次绝技的停顿预算、到期轮询、认负、过时取消、结果独立确认和整场战报一致性。服务测试直接设置临时数据库的截止时间来验证超时路径。正常客户端无权传入时间。

[守护存档测试](../web/app/pvp_spirit_test.go)覆盖两账号不同守护、保存与出手重试、越权传参、同名侠客按席位加成、缺失守护的存量档案和旧邀请加入。[被动测试](../internal/pvp/passive_test.go)验证 19 名侠客的触发条件、守护适配和攻守相遇时的判定顺序。[升级测试](../web/app/pvp_upgrade_test.go)覆盖已锁令的旧房用原规则继续战斗和新开房启用全员被动。
