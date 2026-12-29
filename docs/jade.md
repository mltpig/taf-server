# 《墨渡》魂玉与深渊协议

[六阵通灵与自动对战](journey/medium-game.md)适用于五人深渊和带玉再战。五人深渊可在战报的 `actions` 读取完整施法与阵效。

沿用 CloudCommand.request。所有路径均为 POST，前缀 `/api/v1/`，请求头带 `Authorization: Bearer <token>`，请求体为 JSON 对象。身份由登录令牌确定。客户端传入的账号、离线存档、属性、血量、时间、胜负和掉落均不参与计算。

成功为 HTTP 200 和 `{"status":0,"data":{"time":毫秒时间戳,...}}`。失败时 HTTP 状态码与 `status` 相同，`data` 含 `time` 和 `error`。下表只列额外字段。

| 路径 | 请求体 | 成功时 data |
| --- | --- | --- |
| `jade/profile` | `{}` | `profile, jade, abyss, bonuses, five, first`，有未结算场次时另含 `battle` |
| `jade/action` | `{"requestId":"jade_action_0001","op":"equip","id":10001,"uid":1}` | `profile, bonuses` |
| `jade/loadout` | `{"requestId":"jade_lineup_0001","rev":1,"team":[10001,10010,10006,10007,10002],"cells":[2,3,6,8,5]}` | `profile, bonuses` |
| `jade/start` | `{"requestId":"jade_battle_0001","loadoutRev":2,"region":0,"tier":0}` | `battle` |
| `jade/command` | `{"requestId":"jade_command_001","battleId":"开局返回的 battle.id","after":1,"skill":7,"target":10001}` | `battle`，仅兼容存量四人手动局 |
| `jade/finish` | `{"battleId":"开局返回的 battle.id"}` | `profile, bonuses, loot, dust, win, first, review?` |
| `jade/claim` | `{"requestId":"jade_claim_00001","key":"hanjiang_frost"}` | `profile, bonuses, first`，键取自 `first.rule.key` |

`requestId` 沿用项目内规则 `^[A-Za-z0-9_-]{16,64}$`，同一玩家的 action、loadout、start、command、claim 和带玉再战写请求共用编号空间。网络重试复用同一编号及参数。成功后同号改参返回 409，失败回滚不占用编号。操作重试返回最新完整档案，开局重试返回原战斗，结算重试返回原奖励和最新完整档案。客户端应覆盖本地镜像，不能再次累加奖励。下一局使用新编号。

## 档案与操作

```ts
type Jade = {
  uid:number, set:number, slot:number, grade:number, level:number,
  owner:number, sub:number[], roll:number[]
}
type Ledger = {
  loadout:{rev:number,team:number[],cells:number[]},
  next:number, dust:number, bag:Jade[],
  plans:Record<string,number[]>, best:Record<number,number>
}
type Technique = {mode:"echo"} | {
  mode:"fan"|"field"|"chain"|"burst", fx:string, cooldown:number, targets:number, radius:number,
  damage:number, freeze:number, beats:number, interval:number, hint?:string, cooldownRounds?:number
}
type Bonuses = Record<number,{
  stats:{attack:number,skill:number,proc:number},
  counts:number[], effects:Technique[]
}>
```

- `profile` 为 Ledger。首次访问按玩家初始化，当前为三件零级璞玉，`uid` 从 1 递增且只在该玩家内唯一。`owner=0` 表示未穿戴。`sub` 是属性索引，`roll` 是同位置的百分数值。空数组为 `[]`，空字典为 `{}`。
- `jade`、`abyss` 为计算使用的完整 JSON 表。套装、部位、品级、方案、区域和难度均从 0 编号。`plans` 以 `侠客ID-方案序号` 为键，`best[region]` 记录历史最高胜利难度加一。
- `bonuses` 只包含已穿戴侠客，缺项按零处理。数值 0.08 表示 8%。`counts` 顺序对应套装表，`effects` 依表顺序列出已激活的套装效果。点睛只服务回合制。塔防主线与试炼独立使用局内武学，不发放魂玉，也不读取装备。在线仅深渊产出随机掉落，另支持消耗玉髓定向合成。

| op | 额外字段 | 行为 |
| --- | --- | --- |
| equip | id, uid | 转移至指定侠客，卸下同部位旧玉 |
| remove | id, uid | 仅允许从当前穿戴者卸下 |
| upgrade | id, uid | 按当前等级扣费，达到强化间隔时随机提高一条副属性 |
| recycle | id, uid | 回收未穿戴魂玉，按品级返还玉髓 |
| auto | id | 各部位依次优先品级、等级、已穿戴，不取其他侠客的装备 |
| fit | id, set | 只将该套闲置玉穿到空位，优先品级、等级。无可穿部位返回 400 |
| save / load | id, index | index 默认 0。保存当前 UID 列表，加载时若有缺件或被其他侠客占用则整体失败 |
| craft | set, slot, grade | 按品级扣费，服务端生成副属性 |

`id` 必须指向已发布侠客。非法参数、无效操作、材料不足返回 400，登录失效返回 401。

## 寒江首胜与同档对照

首胜来源、领取键、推荐侠客、套装、品级、补位顺序及两种玉髓数值取自 [first_reward.csv](../configs/jade/Datas/first_reward.csv)。改动后运行 `sh scripts/generate-jade.sh` 与 `sh scripts/generate-jade.sh --check`。领取键是长期账号标识，改键或重排套装、部位和品级前应迁移历史领取记录及未结算快照。

- `first.rule` 下发该行。状态 `first.status` 为 `locked`、`available` 或 `claimed`。已预留或已领时 `first.award` 为 `{item?:Jade,dust:number}`。补件检查全账号同套不同部位，包括其他侠客已穿戴的玉。追击只认同一侠客身上的实际件数。
- 正常胜利始终先发 `loot` 和 `dust`。新局开战锁定补件规则和副属性。首胜结算再按到账后的库存选首个缺位，齐套折算表中玉髓。默认同事务到账。开局附加 `deferFirst:true` 则只锁定额外奖励，待领物品 UID 为 0，领取时才分配 UID。重登、后续掉落、拆解和重试均不会重选。该选项与其他开局参数一样参与请求去重。
- `jade/claim` 由登录令牌确定账号。无资格或领取键过期返回 409，额外伪造字段返回 400，已领重试返回原领取信息及当前档案。老号最高胜利档正好匹配，或更高且有该档已结算胜场时，可从点睛页领一次。缺少新快照的旧战斗按原规则结算，符合条件后补领。查看档案不会发奖。
- 新五人战报中 `units[].jadeSet` 为开局启用的追击套装名，`hits[].pieces` 标明追击来自哪个件数门槛。只累计实际出现的 `kind=jade` 段，`fx=echo` 单独统计。四件和六件的冷却分别推进。
- 新局 `finish.review` 中的 `extra` 和 `deferred` 只描述本次结算，后续状态以 `first` 为准。原纪录 `previousMs` 是同账号、同首领、同区域同难度下此前有对照快照的最快已结算胜利，0 表示暂无。胜利且有原纪录时 `deltaMs` 为本场减去原纪录，负数代表更快。失败不刷新纪录。`formationChanged`、`gearChanged`、`rulesChanged` 区分阵容或站位、出战装备、规则变化。追击伤害来自战报，时间差受多项因素影响。首次上线前的战报缺少装备对照快照，保留原记录，未纳入此统计。

## 带玉再战

使用 `jade/rematch/` 前缀。仅开放普通山海已通关的章节，编号从 0 起。沿用[山海](story.md)公开房间、令、超时和 20 回合规则。进入再战不改变普通山海进度、教学、印记或真人论剑数值。

| 路径后缀 | 请求体字段 |
| --- | --- |
| profile | 空对象，同步进度并恢复已开局战斗 |
| start | requestId、rev、stage、loadoutRev |
| order | requestId、rev、id、round、skill、target，主动留手为 0 和 0 |
| leave | requestId、rev、id |

响应含 `rev,stage,stages,beasts,best,rules,formation,nextFormation,loadoutRev,rewardDust,dust,room?`。stages 仅含已通关部分，best 是再战最佳胜利回合数，0 表示再战未胜。开战取深渊已保存的五人阵位和默认守护，锁定阵容、有效玉属性、冷却、关卡规则及本阵首胜玉髓。nextFormation 与 loadoutRev 反映下一局的已保存阵容。对手未揭令仅在服务端。追加段沿用 `jade` 和 `combo`。越关、过期进度、阵容或下令版本返回 409。首次胜利在结算事务内入账；`dust` 仅表示当前房间的实得数额，重登时不可再累加。

选关时 `difficulty` 与 `stages` 一一对应，`hpPct` 和 `damagePct` 分别为异兽气血和招式基础威力的百分比。数值来自 `configs/story/Datas/rematch.csv`。开局仅对本场异兽应用一次倍率。续战使用开局已折算的属性和威力，客户端直接播放服务端战报。

启动时增量建表 `jade_first_rewards`、`jade_hunt_reviews`、`jade_rematches`、`jade_rematch_rewards`。前两张由玩家事务直接读写，后两张分别保存独立进度和按账号关卡唯一的奖励凭证。再战进度使用 `taf:jade:<uid>:rematch` 缓存并核对数据库摘要。验证命令和客户端操作见 [04 实现与验证日志](../../ta/docs/modu/journey/04-jade.md)。

## 回合制战报与结算

```ts
type Passive = {
  name:string, effect:"block"|"dodge"|"immune"|"crit", condition:string, hint:string,
  threshold:number, initial:number, gain:number
}
type Unit = {
  id:number, name:string, skin:string, passive?:Passive, guard?:boolean, meter?:number,
  hp:number, rage:number, speed:number, ultimate:string,
  cell:number, ranged:boolean, echo?:boolean
}
type Hit = {
  at:number, target:number, damage:number, hp:number, rage:number, absorbed?:number,
  kind:"normal"|"ultimate"|"jade"|"combo",
  fx:"cross"|"shatter"|"storm"|"wildfire"|"chord"|"echo"|"venom"|"river"
}
type Strategy = { mode:"manual"|"auto", skills:number[], rules:string[] }
type Command = {skill:number, target?:number, swap?:number, auto?:boolean}
type Intent = {id:number, target:number, ultimate:boolean, countered:boolean, active:boolean, stacks:number}
type Decision = {
  round:number, next:number, mana:number, intent:Intent, cooldowns:number[],
  choices:{skill:number, targets:number[]}[]
}
type Channel = {
  mana:number, cast?:Command, intent:Intent,
  state:{id:number, hp:number, rage:number, cell:number, shield:number, negative?:string}[]
}
type Attack = {
  heroMeter?:number, targetMeter?:number, guard?:boolean,
  crit?:boolean, block?:boolean, dodge?:boolean, immune?:boolean,
  channel?:Channel,
  round:number, at:number, end:number, hero:number, target:number,
  kind:"normal"|"ultimate", rage:number, hits:Hit[],
  tactic?: { armor:number, resist:number, armorBreak:number, resistBreak:number,
    weaken:number, rally:number, open:boolean, guard?:boolean }
}
type Battle = {
  mode:"turn", id:string, team:number[], cells:number[], spirit?:number,
  region:number, tier:number, bossId:number, hp:number,
  durationMs:number, roundLimit:number, win:boolean, reason:"kill"|"wipe"|"limit"|"pending",
  strategy?:Strategy, decision?:Decision,
  rageMax:number, spiritMax?:number, units:Unit[], events:Attack[]
}
```

### 五人猎首

1. `jade/profile` 返回本账号的 `profile.loadout`，另有 `five` 提供默认五人和阵位、区域推荐、首领倍率、19 名侠客、积势条件与战斗参数。旧档没有账号阵容时从默认五人开始，保留旧装备、进度和未结战报。本机无账号归属的四人草稿不转存。
2. `jade/loadout` 要求五个不同侠客和五个不同的 0 到 8 格下标。提交当前 `rev`，成功后版本加一。阵容过期或本账号有未结算战斗时返回 409，客户端重新读档。深渊与约战分别保存阵容。
3. `jade/start` 按上表提交当前 `loadoutRev`、区域与难度下标。服务端在玩家行锁内取保存的阵容和装备，拒绝直接上传阵容、助灵或战术的开局。版本过期返回 409。仅已有回执可按原参数重试历史开局。新局完整战报中有五位侠客和一名 id 为 -1 的首领，不产生 `spirit`、`strategy`、`decision`、`tactic`、`channel`、`heroBonus` 或 `targetBonus`。
4. 按[共用战斗规则](../configs/pvp/README.md)进行速度排序、同速轮换、护卫、选敌与怒气结算。每轮每人至多行动一次。五人局每次普攻加 40 怒，受击每招加 5，怒满 100 时下次行动施放绝技。首领每轮也只出一招。20 回合内必须击杀，队伍全灭或超限均失败。
5. `spiritMax` 为侠客自身的势门槛。符合条件时加 `passive.gain`，满 100 当招触发并保留余势。首次命中按 `heroMeter`、`targetMeter` 更新，0 表示清零，缺省表示不变。暴击整招直接伤害 ×1.5，护卫 ×0.7，格挡 ×0.6，减伤相乘。免疫或闪避时每段伤害为 0，不回受击怒气。多段和追击不重复判定。唐小满「彼岸花海」命中后至下轮结束，首领首次攻击她时花界积 60 势。初势 40，满势时整招免疫。
6. `events` 按 `at` 与 `end` 串行播放。出手更新行动者怒气，命中依次更新受击者气血与怒气。新战报按存储快照原样重放。奖励仍以 `jade/finish` 为准。五人区服改表与校验见[独立猎首配置](../configs/abyss/README.md)。

### 四人旧局兼容说明

下列通灵、旧阵位、旧先手和出手时序仅用于解释升级前的快照。已开打的手动局仍能继续决策，旧局结算后下次开局转为五人。

#### 通灵战术与指令

- `jade/start` 可附带 `"strategy":{"mode":"manual","skills":[7,12,10],"rules":["rage","always","danger"]}`。每局带三个不同的技能，条件按同一顺序对应。自动模式从上到下检查条件、费用、冷却和可用目标，使用首个通过的技能。旧请求省略 strategy 时保留原战斗规则。
- 初始 20 灵力，每次己方侠客行动后获得 10，最多 100。敌方行动、额外段数、合招和墨影不再单独获得灵力。每回合最多成功施放一次。手动模式在有合法招式的行动间隙返回 `reason=pending`。只播放已确认的 events，播完等待 decision，禁止结算。灵力规则、推荐、技能、条件和首领机制见 [Luban 配置](../configs/jade/README.md)。
- `jade/command` 的 after 是已确认的 events 条数。只接受 decision.choices 中的技能和目标，targets 为 [0] 时省略 target。传功和复活使用侠客 ID，换位用 target 和 swap 指定两个不同的合法侠客。留手提交 `"skill":0`，本场交给自动战术则附加 `"auto":true`。每个新决定生成新的 requestId。
- 成功后核对同一 battle.id 及不可变的历史前缀，从原游标播放后续行动。相同请求重试返回当前战报。过时位置返回 409，通过 profile 刷新。其他账号访问返回 404。断线后恢复原决策及开局装备，后续换装下场生效。
- channel.state 记录施法后、行动前的站位、气血、怒气、护盾和异常状态，先同步再出手。hit.damage 已扣除吸收量，hit.absorbed 只从盾上扣减。channel.mana 是该行动结束后的灵力。decision.intent 预告首领机制与预计目标，换位或控制可能改变实际结果。
- `turn_sessions` 只保存未完成的手动决策，含私有规则快照、开局装备、双方席位、下一指令归属与指令记录。服务端凭登录身份选择席位，验证后重算并核对已发战报，战斗完成即移除私有快照。当前深渊对手由系统控制。双方席位支持独立账号和同名侠客，双账号约战使用独立的 PVP 房间。

#### 开局与阵位

- `team` 按出场顺序传入四名不同的已发布侠客。`cells` 按同一顺序指定四个互异的整数，范围为 0 到 8。省略时使用表中默认阵位 `[2,3,6,5]`。显式空数组、null、重复或越界均返回 400。重试时请沿用原始参数，包括是否指定阵位。
- `spirit` 为可选助灵 ID，省略默认 1。显式传 null、0 或表外 ID 返回 400。相同请求号重试时须保持传参一致。战斗中断后沿用原助灵和原战报。
- 新战报每次出手附带 `tactic`。armor 和 resist 为首领当次有效双防，armorBreak、resistBreak、weaken、rally 为百分数。open 表示是否已经破势，guard 标识首领本次攻击被拦截。旧战报没有助灵和减益快照时直接回放，客户端不重算。
- 下表为我方九宫格的协议下标，展示阵位取 board.numbers 中对应的值。横轴向右，纵轴向上，坐标原点在场景中心。`unit.cell` 确定角色脚底的站位，敌方使用对应格的水平镜像。

| 阵位 | 后排 x=-455 | 中排 x=-325 | 前排 x=-195 |
| --- | ---: | ---: | ---: |
| 上路 y=70 | 0 | 1 | 2 |
| 中路 y=-60 | 3 | 4 | 5 |
| 下路 y=-190 | 6 | 7 | 8 |

- `units` 依次为四名侠客与本区妖神。侠客沿用正数 ID。敌方仅一位妖神，战报编号恒为 -1，位于 4 号格。服务端按 `region` 在 [enemy.csv](../configs/jade/Datas/enemy.csv) 中匹配寒江共工、焚骨毕方、雷鸣夔牛、万剑刑天或幽冥九尾狐，返回姓名、`skin`、远近战标记与绝技。`bossId` 保留章节 `cast[3]` 的编号，`battle.hp` 表示首领初始气血。
- `Unit.echo=true` 时客户端显示该侠客的墨影，旧战报缺少该字段时保持单人。每次普攻或绝招的本体命中后，如果目标仍存活，服务端在同一时刻追加一条 `kind="jade"` 且 `fx="echo"` 的命中。分身不占回合，也不会复制合招或触发套装。只按战报结算，不在客户端推算额外伤害。
- 服务端在开局时计算整场战斗并锁定胜负和掉落。中途更换装备只影响下一场。离线魂玉无法转入在线档案。

#### 回合与出手

1. 从第 1 回合开始，每回合存活单位按 `speed` 降序各出手一次。同速按 `units` 中的顺序决定先后。轮到已阵亡单位时直接跳过，不占用出手时间。
2. 1 号位（下标 5）的存活前卫拦截首领单体攻击。没有前卫拦截时绝技优先攻击最后列，再按排距、队伍顺序选敌。普攻优先攻击同排的存活对手。如果该排已空，选择排距最近的对手。排距相同则优先前列，再看中列、后列，仍然相同按 `units` 顺序选取。双方的前列均为格子 2、5、8。例如中路的首领先攻击 5 号格的侠客，阵亡后才轮到 4 或 3 号格。
3. 普攻增加 40 怒，普通受击每段增加 5 怒，新版允许积攒超过 100 怒，冻结的旧四人局保留旧上限。幽渊、极渊的魂玉追击与墨影仍造成伤害，首领不因这些额外段数获得怒气或累积雷怒。五位妖神的绝技依次有 4、5、2、3、3 段。全中时受击侠客共得 15 怒，按各招段数分摊。轮到满怒单位时自动释放绝技并扣除 100 怒。多段攻击、合招和魂玉追击都锁定本次出手选中的目标。目标阵亡后立即停止本次余下的伤害，下一位行动者重新选敌。
4. 首领阵亡即胜，`reason=kill`。侠客全灭即败，`reason=wipe`。达到 `roundLimit` 后首领仍存活则为 `limit`，新战斗上限为 20 回合，已开始的对局沿用原战报上限。胜负均以服务端战报为准。

#### 客户端回放顺序

- `events` 按实际出手顺序串行播放，每个事件的 `round` 为所在回合。`at`、`end`、`hits[].at` 均为开战起算的绝对毫秒数。任一行动的 `end` 不晚于下一次出手的 `at`，最后一次收势结束即 `durationMs`。
- 普攻持续 750 毫秒，第 340 毫秒首次命中。绝技持续 1050 毫秒，第 510 毫秒首次命中。每次行动至少有一段伤害，多段伤害依次分配在首击与最后 250 毫秒收势之间。近战跃进和返阵、远程弹道仅为表演，均不改变站位。
- 出手时将 `hero` 对应角色的怒气设为 `attack.rage`。`attack.target` 是起手目标。按数组顺序处理每个命中，将 `hit.target` 的气血、怒气设为 `hit.hp`、`hit.rage`。气血归零即退场。新战报中所有命中的目标均与起手目标一致，旧回合战报中可能出现其他目标。

### 恢复与发奖

- 每人最多一局未结算战斗。退出后通过 profile 恢复，使用新编号开局也会返回同一场。即使时间已到，仍须 finish。重试历史编号只会重放原场次。
- 历史战报在读取时转换为 `turn`，原始快照、战斗 ID、总时长、胜负、奖励和结算截止时间保持不变。单首领旧战报按所在区域切换妖神外观、绝技名和特效，保留原行动顺序、命中段数、时刻和数值。旧并发战报按原始命中顺序整理，跨角色交错的命中拆成独立行动，移除未命中的空动作。历史回放可能超出当前回合上限，请读取本场返回的 `roundLimit`。
- 多敌旧战报的敌方动作转由本区妖神出手。原先由其他敌人实际承受的伤害计入本区妖神初始气血，再逐击扣减，保留原始每段伤害与胜负。若旧目标在本体或分身命中时退场，`hit.truncated=true` 表示这组分身追击因原目标退场而中断，或伤害被其剩余气血限制。新战报不产生此标记。
- 播完后仅提交 battleId。未到服务端截止时间返回 409，稍后使用同一 ID 重试。其他玩家的场次或查无此局返回 404。胜利返回已分配 UID 的 `loot:Jade[]`、本次新增 `dust:number`、`win:true`。失败返回 `loot:[], dust:0, win:false`，不更新 best。

### 四人历史平衡数据

[幽渊与极渊平衡报告](jade-balance.md) 列出五区实战推荐、六件璞玉路线、通灵对照和旧快照回归。

下表取自寒江的 `TestAbyssProgression`，该测试省略 strategy，计时不含加载与网络耗时。裸装采用沈照红、白凝霜、祝飞焰、顾雁行的初始队和默认阵位。两套强化样例采用寒江推荐队与阵位，按部位轮流提升不同副属性。其他深渊的破势条件、阵容与随机强化结果都会影响时长。

| 难度 | 首领气血 | 胜利魂玉 | 玉髓 | 初始队无装备 | 推荐队凝霜神玉六件 +5 | 推荐队凝霜神玉六件 +9 |
| --- | ---: | ---: | ---: | --- | --- | --- |
| 浅渊 | 9000 | 1 | 3 | 18.000 秒击杀 | 9.900 秒击杀 | 9.900 秒击杀 |
| 幽渊 | 12500 | 2 | 5 | 23.100 秒全队阵亡 | 10.650 秒击杀 | 10.650 秒击杀 |
| 极渊 | 16500 | 3 | 8 | 23.100 秒全队阵亡 | 13.500 秒击杀 | 12.750 秒击杀 |

## 配置、双写与联调

- [公共配置目录](../internal/jade/config) 内六张 modu 表由 `./scripts/sync-jade.sh` 从相邻 ta 工程同步，也可传入资源 JSON 目录。同步后自动执行魂玉单测。Go 编译时内嵌，运行时无需客户端工程。已有存档依赖表索引，删除或重排时须同步迁移存档。
- [Luban 配置与生成步骤](../configs/jade/README.md) 说明如何修改战斗参数、阵位、侠客、敌人、难度与动作。服务端编译时内嵌 [战斗表](../internal/jade/luban)，改表后需重新生成并编译。
- 五人局由约战引擎计算直接伤害，普攻击中前乘 `1 + attack`，绝技整招乘 `1 + attack + skill`，首领按区域和难度乘猎首表系数。
- 四人旧局基础攻击取 `progression.attackBase` 与 `attackFloor` 的较大值乘 `attackScale`。普攻再乘普攻倍率和 `1 + attack`，绝招每段乘对应倍率、`progression.ultimate` 和 `1 + attack + skill`。敌方按难度伤害系数结算。妖神绝技的整招基础伤害按难度依次为 750、900、1125。计入怪物攻击系数、区域攻击曲线、削攻、目标防御、护卫减伤和意图等战术效果后取整，再逐段扣除累计四舍五入值之差。其余伤害逐段四舍五入。吸收前每段伤害至少为 1，护盾可完全挡下伤害，实际扣血最多为剩余气血。
- 合招由 `progression.pairs` 中首位侠客释放绝招时触发，搭档必须仍在场。合招伤害和段数取 `effects.combos`。深渊跳过主线武学选技。魂玉套装四件与六件追击按 jadeproc.csv 的 cooldownRounds 独立计算冷却，旧快照仍按原秒数计算，按 `beats` 追加伤害，乘 `1 + proc`。追加伤害不会再次触发魂玉。
- MySQL 的 jade_profiles 保存完整档案快照，jade_battles 保存压缩时间线、截止时间和奖励，jade_requests 保存操作、开局与指令的幂等记录。所有写入在玩家行锁下事务提交，唯一索引限制一场未结算战斗。已结算历史与幂等记录持续保留，便于重试。
- Redis 使用 `taf:jade:<uid>:` 前缀。档案保存在 `profile`，战报保存在 `battle:<battleId>`，未发放奖励、可领取时间和结算标记保存在后端私有的 `settlement:<battleId>`，旧版手动战斗的待决策状态保存在 `decision:<battleId>`，决策结束后删除。客户端只能在可结算时领取服务端生成的奖励。
- MySQL 事务同时写入业务数据和 `snapshot_outbox`，提交后立即尝试发布 Redis，缓存有效期 30 分钟。读取时按 MySQL 摘要核验，缺失、过期或不一致时回源并补齐。Redis 暂不可达时服务仍可启动，进度和领取记录先由 MySQL 持久化。后台任务在启动时和此后每 3 秒检查待写记录。每个缓存键只保留最新值，发布成功后移除对应的待写记录。
- `make test` 运行单测，`make integration` 使用独立的 MySQL 和 Redis 测试并发、隔离、重试、缓存恢复和结算。`make jade-preview` 在 `http://127.0.0.1:18081/api/v1/` 启动独立临时服务，使用新数据库和独立 PID 文件。Ctrl+C 退出时清理该临时环境和数据。每次重新启动临时环境请使用新游客登录。
