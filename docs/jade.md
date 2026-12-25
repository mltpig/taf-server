# 《墨渡》魂玉与深渊协议

沿用 CloudCommand.request。所有路径均为 POST，前缀 `/api/v1/`，请求头带 `Authorization: Bearer <token>`，请求体为 JSON 对象。身份由登录令牌确定。客户端传入的账号、离线存档、属性、血量、时间、胜负和掉落均不参与计算。

成功为 HTTP 200 和 `{"status":0,"data":{"time":毫秒时间戳,...}}`。失败时 HTTP 状态码与 `status` 相同，`data` 含 `time` 和 `error`。下表只列额外字段。

| 路径 | 请求体 | 成功时 data |
| --- | --- | --- |
| `jade/profile` | `{}` | `profile, jade, abyss, bonuses`，有未结算场次时另含 `battle` |
| `jade/action` | `{"requestId":"jade_action_0001","op":"equip","id":10001,"uid":1}` | `profile, bonuses` |
| `jade/start` | `{"requestId":"jade_battle_0001","team":[10001,10010,10006,10007],"cells":[2,3,6,5],"region":0,"tier":0}` | `battle` |
| `jade/finish` | `{"battleId":"开局返回的 battle.id"}` | `profile, bonuses, loot, dust, win` |

`requestId` 沿用项目内规则 `^[A-Za-z0-9_-]{16,64}$`，同一玩家的 action 和 start 共用编号空间。网络重试复用同一编号及参数。成功后同号改参返回 409，失败回滚不占用编号。操作重试返回最新完整档案，开局重试返回原战斗，结算重试返回原奖励和最新完整档案。客户端应覆盖本地镜像，不能再次累加奖励。下一局使用新编号。

## 档案与操作

```ts
type Jade = {
  uid:number, set:number, slot:number, grade:number, level:number,
  owner:number, sub:number[], roll:number[]
}
type Ledger = {
  next:number, dust:number, bag:Jade[],
  plans:Record<string,number[]>, best:Record<number,number>
}
type Technique = {mode:"echo"} | {
  mode:"fan"|"field"|"chain"|"burst", fx:string, cooldown:number, targets:number, radius:number,
  damage:number, freeze:number, beats:number, interval:number, hint?:string
}
type Bonuses = Record<number,{
  stats:{attack:number,skill:number,proc:number},
  counts:number[], effects:Technique[]
}>
```

- `profile` 为 Ledger。首次访问按玩家初始化，当前为三件零级璞玉，`uid` 从 1 递增且只在该玩家内唯一。`owner=0` 表示未穿戴。`sub` 是属性索引，`roll` 是同位置的百分数值。空数组为 `[]`，空字典为 `{}`。
- `jade`、`abyss` 为计算使用的完整 JSON 表。套装、部位、品级、方案、区域和难度均从 0 编号。`plans` 以 `侠客ID-方案序号` 为键，`best[region]` 记录历史最高胜利难度加一。
- `bonuses` 只包含已穿戴侠客，缺项按零处理。数值 0.08 表示 8%。`counts` 顺序对应套装表，`effects` 依表顺序列出达到件数阈值的武学。主线和试炼可直接使用。在线仅深渊产出随机掉落，另支持消耗玉尘定向合成。

| op | 额外字段 | 行为 |
| --- | --- | --- |
| equip | id, uid | 转移至指定侠客，卸下同部位旧玉 |
| remove | id, uid | 仅允许从当前穿戴者卸下 |
| upgrade | id, uid | 按当前等级扣费，达到强化间隔时随机提高一条副属性 |
| recycle | id, uid | 回收未穿戴魂玉，按品级返还玉尘 |
| auto | id | 各部位依次优先品级、等级、已穿戴，不取其他侠客的装备 |
| save / load | id, index | index 默认 0。保存当前 UID 列表，加载时若有缺件或被其他侠客占用则整体失败 |
| craft | set, slot, grade | 按品级扣费，服务端生成副属性 |

`id` 必须指向已发布侠客。非法参数、无效操作、材料不足返回 400，登录失效返回 401。

## 回合制战报与结算

```ts
type Unit = {
  id:number, name:string, skin:"hero"|"lord"|"blade"|"archer",
  hp:number, rage:number, speed:number, ultimate:string,
  cell:number, ranged:boolean, echo?:boolean
}
type Hit = {
  at:number, target:number, damage:number, hp:number, rage:number,
  kind:"normal"|"ultimate"|"jade"|"combo",
  fx:"cross"|"shatter"|"storm"|"wildfire"|"chord"|"echo"|"venom"|"river"
}
type Attack = {
  round:number, at:number, end:number, hero:number, target:number,
  kind:"normal"|"ultimate", rage:number, hits:Hit[]
}
type Battle = {
  mode:"turn", id:string, team:number[], cells:number[],
  region:number, tier:number, bossId:number, hp:number,
  durationMs:number, roundLimit:number, win:boolean, reason:"kill"|"wipe"|"limit",
  rageMax:number, units:Unit[], events:Attack[]
}
```

### 开局与阵位

- `team` 按出场顺序传入四名不同的已发布侠客。`cells` 按同一顺序指定四个互异的整数，范围为 0 到 8。省略时使用表中默认阵位 `[2,3,6,5]`。显式空数组、null、重复或越界均返回 400。重试时请沿用原始参数，包括是否指定阵位。
- 下表为我方九宫格。横轴向右，纵轴向上，坐标原点在场景中心。`unit.cell` 确定角色脚底的站位，敌方使用对应格的水平镜像。

| 阵位 | 后排 x=-455 | 中排 x=-325 | 前排 x=-195 |
| --- | ---: | ---: | ---: |
| 上路 y=70 | 0 | 1 | 2 |
| 中路 y=-60 | 3 | 4 | 5 |
| 下路 y=-190 | 6 | 7 | 8 |

- `units` 依次为四名侠客与刑天。侠客沿用正数 ID。五处深渊只有一个敌方单位，编号 -1，位于 4 号格。姓名「刑天」和绝技「干戚裂岳」来自 `enemy.csv`。`bossId` 保留章节 `cast[3]` 的编号，`battle.hp` 表示首领初始气血。
- `Unit.echo=true` 时客户端显示该侠客的墨影，旧战报缺少该字段时保持单人。每次普攻或绝招的本体命中后，如果目标仍存活，服务端在同一时刻追加一条 `kind="jade"` 且 `fx="echo"` 的命中。分身不占回合，也不会复制合招或触发套装。只按战报结算，不在客户端推算额外伤害。
- 服务端在开局时计算整场战斗并锁定胜负和掉落。中途更换装备只影响下一场。离线魂玉无法转入在线档案。

### 回合与出手

1. 从第 1 回合开始，每回合存活单位按 `speed` 降序各出手一次。同速按 `units` 中的顺序决定先后。轮到已阵亡单位时直接跳过，不占用出手时间。
2. 出招时优先攻击同排的存活对手。如果该排已空，选择排距最近的对手。排距相同则优先前列，再看中列、后列，仍然相同按 `units` 顺序选取。双方的前列均为格子 2、5、8。例如中路的首领先攻击 5 号格的侠客，阵亡后才轮到 4 或 3 号格。
3. 普攻增加 40 怒，每次受击增加 5 怒，上限 100。轮到满怒单位时自动释放绝技并清空怒气。多段攻击、合招和魂玉追击都锁定本次出手选中的目标。目标阵亡后立即停止本次余下的伤害，下一位行动者重新选敌。
4. 首领阵亡即胜，`reason=kill`。侠客全灭即败，`reason=wipe`。达到 `roundLimit` 后首领仍存活则为 `limit`，当前上限为 5 回合。胜负均以服务端战报为准。

### 客户端回放顺序

- `events` 按实际出手顺序串行播放，每个事件的 `round` 为所在回合。`at`、`end`、`hits[].at` 均为开战起算的绝对毫秒数。任一行动的 `end` 不晚于下一次出手的 `at`，最后一次收势结束即 `durationMs`。
- 普攻持续 750 毫秒，第 340 毫秒首次命中。绝技持续 1050 毫秒，第 510 毫秒首次命中。每次行动至少有一段伤害，多段伤害依次分配在首击与最后 250 毫秒收势之间。近战跃进和返阵、远程弹道仅为表演，均不改变站位。
- 出手时将 `hero` 对应角色的怒气设为 `attack.rage`。`attack.target` 是起手目标。按数组顺序处理每个命中，将 `hit.target` 的气血、怒气设为 `hit.hp`、`hit.rage`。气血归零即退场。新战报中所有命中的目标均与起手目标一致，旧回合战报中可能出现其他目标。

### 恢复与发奖

- 每人最多一局未结算战斗。退出后通过 profile 恢复，使用新编号开局也会返回同一场。即使时间已到，仍须 finish。重试历史编号只会重放原场次。
- 历史战报在读取时转换为 `turn`，原始快照、战斗 ID、总时长、胜负、奖励和结算截止时间保持不变。单首领旧战报保留四位侠客与首领，原回合战报保留行动顺序及命中时间。旧并发战报按原始命中顺序整理，跨角色交错的命中拆成独立行动，移除未命中的空动作。历史回放可能超出当前回合上限，请读取本场返回的 `roundLimit`。
- 多敌旧战报的敌方动作转由刑天出手。原先由其他敌人实际承受的伤害计入刑天初始气血，再逐击扣减，保留原始每段伤害与胜负。若旧目标在本体或分身命中时退场，`hit.truncated=true` 表示这组分身追击因原目标退场而中断，或伤害被其剩余气血限制。新战报不产生此标记。
- 播完后仅提交 battleId。未到服务端截止时间返回 409，稍后使用同一 ID 重试。其他玩家的场次或查无此局返回 404。胜利返回已分配 UID 的 `loot:Jade[]`、本次新增 `dust:number`、`win:true`。失败返回 `loot:[], dust:0, win:false`，不更新 best。

初始队为沈照红、白凝霜、祝飞焰、顾雁行。初始队按默认阵位裸装进入浅渊时，第 3 回合四名侠客和首领均会释放绝技，冰剑碎玉与风火燎原两组合招均会触发。下表为 `TestAbyssProgression` 使用默认配置计算出的战报时长，不含加载与网络耗时。强化样例按部位轮流提升不同副属性，随机强化结果会影响时长。

| 难度 | 首领气血 | 胜利魂玉 | 玉尘 | 初始队无装备 | 全队凝霜神玉六件 +5 |
| --- | ---: | ---: | ---: | --- | --- |
| 浅渊 | 9000 | 1 | 3 | 13.500 秒击杀 | 9.900 秒击杀 |
| 幽渊 | 12500 | 2 | 5 | 19.800 秒回合耗尽 | 10.950 秒击杀 |
| 极渊 | 16500 | 3 | 8 | 18.750 秒回合耗尽 | 13.050 秒击杀 |

## 配置、双写与联调

- [公共配置目录](../internal/jade/config) 内七张 modu 表由 `./scripts/sync-jade.sh` 从相邻 ta 工程同步，也可传入资源 JSON 目录。同步后自动执行魂玉单测。Go 编译时内嵌，运行时无需客户端工程。已有存档依赖表索引，删除或重排时须同步迁移存档。
- [Luban 配置与生成步骤](../configs/jade/README.md) 说明如何修改战斗参数、阵位、侠客、敌人、难度与动作。服务端编译时内嵌 [五张战斗表](../internal/jade/luban)，改表后需重新生成并编译。
- 基础攻击取 `progression.attackBase` 与 `attackFloor` 的较大值乘 `attackScale`。普攻再乘普攻倍率和 `1 + attack`，绝招每段乘对应倍率、`progression.ultimate` 和 `1 + attack + skill`。敌方按难度伤害系数结算。各段伤害四舍五入后至少为 1，最多扣除剩余气血。
- 合招由 `progression.pairs` 中首位侠客释放绝招时触发，搭档必须仍在场。合招伤害和段数取 `effects.combos`。深渊跳过主线武学选技。魂玉套装在出手时按预计首次命中时间判定各自冷却，按 `beats` 追加伤害，乘 `1 + proc`。追加伤害不会再次触发魂玉。
- MySQL 的 jade_profiles 保存完整档案快照，jade_battles 保存压缩时间线、截止时间和奖励，jade_requests 保存操作及开局幂等记录。所有写入在玩家行锁下事务提交，唯一索引限制一场未结算战斗。已结算历史与幂等记录持续保留，便于重试。
- 提交后同步写 Redis 的 `taf:jade:<uid>:profile` 和 `taf:jade:<uid>:battle:<battleId>`，有效期 30 分钟。读取时核对 MySQL 快照摘要，缓存缺失、过期或不一致则回源并回填。两套存储没有跨库原子提交，缓存失败不撤销已提交的奖励。运行中 Redis 故障时魂玉接口可回源，服务冷启动沿用现有聊天模块的 Redis 依赖。
- `make test` 运行单测，`make integration` 使用独立的 MySQL 和 Redis 测试并发、隔离、重试、缓存恢复和结算。`make jade-preview` 在 `http://127.0.0.1:18081/api/v1/` 启动独立临时服务，使用新数据库和独立 PID 文件。Ctrl+C 退出时清理该临时环境和数据。每次重新启动临时环境请使用新游客登录。
