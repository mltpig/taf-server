# 深渊回合制配置

> 当前五人猎首共用本目录的角色、首领、演出与魂玉表。[五人深渊配置](../abyss/README.md)单独生成区域推荐和攻击倍率。[约战配置](../pvp/README.md)负责行动、护卫、怒气、被动及伤害。以下四人阵位、战术、通灵与破势参数仅用于兼容旧战报，调新局请使用 `configs/abyss`。

战斗和纸影动作以 [Datas](Datas) 下的 UTF-8 CSV 为源表。[luban.conf](luban.conf) 通过 [__tables__.csv](Datas/__tables__.csv) 注册各表，使用 [Luban 5.2.0 官方发行版](https://github.com/focus-creative-games/luban/releases/tag/v5.2.0) 的 `--strict -t all -d json` 生成原生 JSON 数组。生成结果提交到 [internal/jade/luban](../../internal/jade/luban)，普通 Go 构建直接嵌入战斗表和首胜奖励表，无需安装 Luban。

## 改表与生成

从服务端仓库根目录执行。将 `LUBAN_HOME` 设为仓库外的空目录。首次运行下面的安装脚本会下载并校验 Luban 和 .NET 10.0.16 Runtime，不修改全局环境。支持 macOS 和 Linux 的 arm64、x64，需要 curl、shasum、tar 以及 bsdtar、7zz、7z 中的一个。

```sh
export LUBAN_HOME="$(mktemp -d)"
./scripts/setup-jade-luban.sh
./scripts/generate-jade.sh --client
./scripts/generate-jade.sh --check --client
go test -count=1 ./internal/jade
```

保留上面的目录，后续只运行生成和测试命令。已有工具时可改用 `LUBAN_DLL` 和 `DOTNET` 指定两个文件的绝对路径。可查阅 [Luban 工具安装文档](https://www.datable.cn/docs/guide/install)。

- 不带参数时只更新本仓库的十八张 JSON 表。
- 加 `--client` 时，额外将下表列出的十五个文件原样复制到 `../ta/assets/resources/json/`。客户端目录不在同级时用 `CLIENT_ROOT` 指定。脚本保留 Cocos 的 .meta 文件。
- 加 `--check` 时重新生成到临时目录，逐个比较文件，内容不一致就报错，不修改产物。与 `--client` 合用会一并比对客户端副本。
- 修改服务端用表后重新编译并重启服务，修改客户端用表后重建客户端。站位、侠客、助灵、敌人与护势表由两端共用，需一起更新。

## 表字段约定

第一行为 `##var`，第二行为 `##type`，第三行为 `##` 中文列注释。新增数据行保留行首空列。建议用可保留 UTF-8 的表格编辑器修改，不手改导出的 JSON。

| 源表 | Luban 生成文件 | 客户端文件 | 改动效果 |
| --- | --- | --- | --- |
| [battle.csv](Datas/battle.csv) | tbbattle.json | 仅服务端 | 回合上限、怒气、攻击系数和招式时间。 |
| [tier.csv](Datas/tier.csv) | tbtier.json | 仅服务端 | 按 id 从 1 起依次关联 `modu_abyss.tiers`，enemyScale 调节敌方伤害，closedPct 为未破势时的伤害百分比，jadeTriggers 控制魂玉是否触发首领受击效果。 |
| [board.csv](Datas/board.csv) | tbboard.json | modu_board.json | 三列横坐标、三路脚底纵坐标、阵位号、护卫位和默认站位。 |
| [skill.csv](Datas/skill.csv) | tbskill.json | modu_units.json | 侠客的职业、气血、出手速度、怒气和技能。 |
| [discipline.csv](Datas/discipline.csv) | tbdiscipline.json | modu_disciplines.json | 按侠客 ID 定义定位、伤害类型、双防、威力和特性。 |
| [spirit.csv](Datas/spirit.csv) | tbspirit.json | modu_spirits.json | 按编号定义开场助灵，全队选一个。 |
| [ward.csv](Datas/ward.csv) | tbward.json | modu_wards.json | id 等于 region 加一，定义防御、破势门槛、分难度攻击曲线与可选推荐队。 |
| [jadeproc.csv](Datas/jadeproc.csv) | tbjadeproc.json | modu_jadeprocs.json 和 `jade/profile` | 按技能模式设置魂玉追击的冷却回合数和效果说明。 |
| [first_reward.csv](Datas/first_reward.csv) | tbfirstreward.json | `jade/profile` 的 first.rule | 单行。region、tier、set、grade 和 slots 从 0 起，hero 用侠客 ID。slots 按优先级列全各部位。dust 为已齐套的折算额，rematchDust 为每阵带玉再战的首次胜利额。key 用于账号去重，改键前请看[领取与迁移约定](../../docs/jade.md#寒江首胜与同档对照)。 |
| [channel.csv](Datas/channel.csv) | tbchannel.json | modu_channels.json | 灵力初值、行动回复、上限、技能栏数、自动条件阈值与免控时长。 |
| [spell.csv](Datas/spell.csv) | tbspell.json | modu_spells.json | 技能费用、冷却回合、合法目标、持续行动数、主副数值和初始触发条件。 |
| [condition.csv](Datas/condition.csv) | tbcondition.json | modu_conditions.json | 自动施法条件及显示说明。 |
| [preset.csv](Datas/preset.csv) | tbpreset.json | modu_presets.json | 强攻、控场、续航的技能优先级。 |
| [intent.csv](Datas/intent.csv) | tbintent.json | modu_intents.json | 按区域配置妖神的招式预告、触发数值、反制说明和应对技能。 |
| [enemy.csv](Datas/enemy.csv) | tbenemy.json | modu_enemies.json | 按深渊区域选出一位妖神，配置其站位格、纸影、属性与技能。 |
| [pose.csv](Datas/pose.csv) | tbpose.json | modu_poses.json | 客户端专用，设置普攻和绝招动作关键帧。 |
| [style.csv](Datas/style.csv) | tbstyle.json | modu_styles.json | 以造型编号编排普攻循环、绝技、位移、弹道和追击姿势。 |
| [stage.csv](Datas/stage.csv) | tbstage.json | modu_stage.json | 客户端专用，控制模型尺寸、前探距离、弹道、受击反馈与震动。 |

## 点睛与魂玉

同一侠客按套装分别计件。每件主属性增加 `(品质 main + 强化等级 × boost)%` 攻击，副属性按 `roll` 计百分比。每强化 `boostEvery` 级随机提升一个已有副属性。两件套加一次 `bonus` 攻击，四件触发第一项效果，六件同时保留两项效果。不同套装的二件加成可以相加。

| 伤害来源 | 作用于基础伤害的魂玉倍率 |
| --- | --- |
| 普攻 | `1 + attack` |
| 绝招直击 | `1 + attack + skill` |
| 魂玉追击 | `1 + proc`，每段另乘 `damage`，最多 `beats` 段 |
| 墨影 | 复制普攻和绝招的直击，不重复触发合招或魂玉 |
| 合招 | 单独使用合招倍率，不叠加上述三项 |

护势、伤害类型和双防仍参与结算。额外命中不返还灵力。追击锁定本次行动目标，目标阵亡就停止，尚未触发的追击保留就绪状态。不同效果独立计算冷却。当前 `cooldownRounds` 为 1 时，每回合最多触发一次。墨影为常驻效果，不计冷却。

服务启动时用 `jadeproc.csv` 匹配 `modu_jade.json` 的 `mode`，更新 `jade/profile` 及装备加成中的说明与冷却。区域、距离、冻结、连段间隔等旧字段不参与回合制计算。已开战的手动会话使用原有配表快照，缺少 `cooldownRounds` 时继续按原命中时间和秒数恢复。

## 通灵与行动顺序

开战传入 `strategy` 才会启用通灵和五区意图。自动与手动共用一套判定。开局 20 灵力，己方侠客行动完毕增加 10，最多 100。合招、分身、魂玉追击不单独给灵力。第一名角色出手后才开放施法，每回合最多一次。第 1 回合使用冷却 2 的技能，第 3 回合再次可用。冷却 0 表示整场限一次。

- 每套方案需要三项不同技能，`rules` 与 `skills` 逐项对应。自动模式按顺序施放首个条件满足、灵力足够、冷却结束且有合法目标的技能。手动模式只在有合法操作时暂停。跳过只放行下一次角色行动。
- `ally` 指本方可受益的存活侠客，`fallen` 指本方阵亡侠客，`pair` 要求两名不同的存活侠客。目标均传侠客编号。其他技能使用 `none`，目标留空或传零。
- 蚀甲符、散灵咒和破军按接下来的我方行动消耗持续次数，虚弱咒按敌方行动计算。背水一战计入施法当回合。缚影只移动本回合的敌方出手次序。镇魂与缚影共享免控，受控行动结束后再保护两次敌方行动。
- 断岳只在已破势且下一位为我方时可用，首击附加伤害受基础攻击倍率上限约束。存在影分身时，首击与影分身均分附加伤害，保留等额镜像。护盾先吸收伤害，完全吸收时命中仍可增加怒气。
- `intent.turns` 对共工表示周期回合，对毕方表示同目标灼烧层数，对夔牛表示两次首领行动之间的受击段数，对九尾狐表示行动周期。刑天的半血线取 `extra`。九尾狐按侠客威力、普攻倍率和魂玉攻击加成选择魅惑目标。
- 回放按 `channel.state` 恢复施法后的行动起点，再逐段应用 `hit.damage` 和 `hit.absorbed`。本次行动结束后的灵力取 `channel.mana`。未完成战报包含 `decision`，仅允许使用其给出的技能和目标，已记录的行动不得变动。

## 战场与交战

`board.csv` 只有一行数据。每组数字用竖线分隔，生成时会转为整数数组。协议格子下标由左到右、由上到下递增。玩家看到的阵位号由 `numbers[cell]` 指定。默认中路最前方的下标 5 显示为 1 号位。

| 脚底 Y | X = −455 | X = −325 | X = −195 |
| --- | --- | --- | --- |
| 上路 70 | 0 | 1 | 2 |
| 中路 −60 | 3 | 4 | 5 |
| 下路 −190 | 6 | 7 | 8 |

`defaultCells` 按队伍次序给四名侠客分配互不重复的位置。敌方 `cell` 采用同一编号，横坐标取镜像，纵坐标不变。每场仅有一位妖神，战报单位编号均为 -1，站在中路 4 号格。`enemy.csv` 的 `region` 对应 `modu_abyss.regions` 的数组下标，每区一行。客户端以 `-enemy.id` 匹配 `style.id`。旧侍卫的造型编号 2、3 不再使用。

| region | 深渊 | 妖神 | 造型编号 | 招式画法 | 普攻循环 | 绝技 | 段数 |
| ---: | --- | --- | ---: | --- | --- | --- | ---: |
| 0 | 寒江 | 共工 | 4 | flood | floodCoil、floodRush | 怒决天河 floodDeluge | 4 |
| 1 | 焚骨 | 毕方 | 5 | cinder | cinderPeck、cinderDive | 焚羽燎原 cinderSun | 5 |
| 2 | 雷鸣 | 夔牛 | 6 | thunder | thunderStamp、thunderRam | 震鼓崩霄 thunderDrum | 2 |
| 3 | 万剑 | 刑天 | 1 | tide | lordReap、lordTurn、lordBreak | 干戚裂岳 lordTide | 3 |
| 4 | 幽冥 | 九尾狐 | 7 | phantom | phantomClaw、phantomWisp | 九尾夺魄 phantomVeil | 3 |

- `battle.csv` 的 `roundLimit` 当前为 20 回合。击败首领或全队阵亡立即结束，未分胜负才进入下一回合。每回合所有存活单位按 `speed` 降序各行动一次。同速时优先按队伍顺序出手，随后由妖神出手。阵亡者跳过。
- 存活的 guard 前卫站在 guardSeat 指定的阵位可拦截并减伤。无人拦截时，妖神绝技优先选最后列，再按排距、队伍顺序选择。普攻首选同排存活对手，再按排距从近到远选择。排距相同优先攻击前列，再看中列、后列。双方的前列均为 2、5、8 号格。选中目标后，本次行动的所有伤害段都指向该目标，目标阵亡即停。调整默认布阵后可通过 `go test -run TestAbyssProgression -count=1 -v ./internal/jade` 复核样例胜负和时长。
- `rageAttack` 决定普攻增加的怒气，`rageHit` 决定普通受击每段增加的怒气。妖神绝技全中时共增加 `3 × rageHit`，按段数分摊。达到 `rageMax` 后轮到自己即释放绝技。普攻和绝技分别使用 `normalMs` 与 `ultimateMs`，时长至少覆盖相应的首击时间与 `recoverMs` 之和。
- `skill.csv` 按 `modu_roster` 的侠客 ID 关联。侠客和敌人共用参数 `role`（近战 melee、远程 ranged）、`speed`（出手速度）、`rage`（初始怒气）和 `beats`（绝技段数）。远近战均按相同规则选敌。
- 侠客的 `normal` 和 `damage` 分别是普攻倍率与绝招每段倍率，合招发起者的 `combo` 对应 `modu_effects.combos` 中的键。首领的 `hpScale` 固定为 1，初始气血取自各难度，`normal` 和 `damage` 分别为普攻和绝招每段伤害。妖神绝技总伤害以 `damage × beats × enemyScale` 为基础，乘以战术倍率后四舍五入到整数，再按段分摊。伤害和受击怒气均取相邻两段累计取整值之差，确保各区绝技节奏不同仍能保持相同的整招数值。

### 破势与伤害

- 助灵从开场生效。每名侠客在首次出手前施加自己的增益或减益，阵亡后下一次出手重新计算。相同侠客多次出手不会累加。破甲 shred 与破法 sunder 各自最多 80%，削攻 weaken 最多 60%。不同来源按百分点相加，鼓舞 rally 只取最大值。
- 护势要求由 trait 指定。armor 看破甲，resist 看破法，weaken 看削攻，guard 同时要求前卫在护卫位且破甲达标，dual 要求双破分别达标。若低于 threshold，当前难度依次只保留 10%、8%、6% 的伤害。满足条件后恢复正常倍率。以首领当前有效防御计算，不将破防重复套用到伤害上。
- 物理攻击读物防，法术攻击读法防。首领有效防御按基础防御乘剩余百分比取最近整数。双方防御倍率均为 `defenseBase / (defenseBase + 有效防御)`。侠客另乘 power 百分比、鼓舞、特性和护势倍率。crush 破势后增伤，burst 仅增强绝招直击，finish 在该组伤害开始前按气血是否到达 finishPct 判定。首领另乘 enemyPower、削攻后剩余攻击比例和护卫减伤倍率。
- 通过 `go test -count=1 -v -run 'Test(WardCounters|SupportTimingAndReplay|SpiritAlternativesAndCaps|AbyssLineupSweep)' ./internal/jade` 核对推荐队、单变量换阵、助灵替代和可通关组合数。修改数值时同步更新配置表内的说明文案。

### 幽渊与极渊

- `tier.jadeTriggers` 为真时，每段魂玉追击和墨影都会增加首领受击怒气，并计入夔牛两次行动间的雷怒段数。浅渊为真，幽渊、极渊为假。技能直击、合招、护盾与伤害段数规则不变。
- `ward.attackPct` 按浅、幽、极顺序填写三个正整数。100 表示保留原攻击，叠乘在 `enemyPower` 与 `enemyScale` 上。`rampRounds=0` 时开场生效。大于零时，第 1 回合从 100% 开始，线性变化，在第 `rampRounds + 1` 回合达到目标后保持。`attackOnOpen=true` 时只在该次攻击已经破势的情况下生效。
- 夔牛在幽渊、极渊每轮分别增加 25、30 个百分点，第 6 回合达到 225%、250%。虚弱咒仍可以平息雷怒。刑天在前卫守位且破甲达标时，幽渊、极渊攻击分别为原来的 95%、88%。其余区域沿用 100%。
- 新开战必须读取完整表。老的 `turn_sessions` 缺少新字段时，继续按每段受击累积怒气和雷怒，攻击倍率保持 100%。恢复时不读取新配置覆盖快照。阵位、装备和掉落索引不变。

[平衡报告与复测命令](../../docs/jade-balance.md) 包含 19 名侠客组合、三种助灵、九宫排布、自动与手动通灵对照，以及六件零强化璞玉的通关路径。

## 客户端纸影演出

### 角色出招曲线与基础模板

[pose.csv](Datas/pose.csv) 的 `clip` 标识出招动作。每个动作分别设置 `in` 蓄力、`hit` 出手和 `out` 收势。近战在首次命中时出手，远程在弹道开始时出手。全表 1761 个关键帧中，1551 个用于 74 套在用招式。其余 210 个用于下列九套可复用模板。

| 招式 | 普攻 | 绝技 | 动作特点 |
| --- | --- | --- | --- |
| 近战 | `normal`、`returnCut`、`thrust` | `ultimate` | 踏步下斩、低身反向返斩或贴地突刺。绝技先下蹲再腾空劈落。 |
| 重兵器 | `normal` | `heavy` | 长蓄力后快速下劈，落地压低重心。纸影从举刀帧直接切到击中帧。 |
| 弓手 | `shot` | `volley` | 平射保持水平瞄准，齐射向斜上方拉满，松弦后收弓待机。 |
| 法师 | `chant` | `surge` | 凝气时轻微起伏，绝技升空蓄势，在空中释放后缓降。 |

每个阶段的 `frame` 从 0 严格递增至 100，代表该阶段的相对时间百分比。`travel` 为向目标前探的距离百分比，`lift` 为竖向抬升量，`tilt` 为倾角，`zoom` 为缩放百分比。相邻阶段交界处的动作数值必须一致。整招起止时前探、抬升和倾角均为 0，缩放为 100%。

- `pose` 控制原侠客骨架的动作进度。普攻出手重音在 45，绝技在 44。出招前后由 `in`、`hit` 的交界值对准战报时间。
- `cel` 的 0 至 5 表示基础纸影的站立、预备、抬刀或瞄准、冲锋或满弓、出招、受击。6 至 11 切换到 `folio` 的六幅新姿势。`joint` 的 0 至 100 表示该幅姿势内部的骨骼动画进度。
- 沈照红与刑天各有三招普攻、一招绝技。其余 18 位侠客与 4 位妖神各有两招普攻、一招绝技。普通连招按节奏分配次级重音。沈照红的四剑与刑天的三刀对齐各自真实命中，战斗提前终止时跳过余下的演出。

### 站位与反馈

[stage.csv](Datas/stage.csv) 的位移只影响画面。实际位置、行动时间、伤害和胜负以服务端战报为准。

- `heroScale` 是侠客缩放百分比，`heroHeight` 是定位用的基准高度。`lordHeight` 控制妖神的高度，默认 204。`breathMs` 设置待机呼吸周期。
- 近战跃进由 `leap` 控制弧高，`advancePct` 设置抵达目标所占前摇比例，`spacingPct` 调整近战身位间距，`returnPct` 设置返阵所占收势比例。`meleeStep` 与 `rangedStep` 分别设置近战与远程跟步幅度。`shotMs` 控制弹道时长。
- `recoverPose` 为进入收势的动作进度。`recoil` 控制受击退让距离。`hurtMs`、`fallMs`、`holdMs` 分别设置受击、退场和命中停顿的毫秒数。`shake` 设置震动幅度，`shakeMs` 设置震动时长。
- `depthShift` 和 `spanBoost` 按百分比设置三路的横向错位和中线展开幅度，`calloutMs` 为合招与绝技的题字时长。

现有的魂玉、深渊掉落池、侠客 ID、合招和公共成长数据仍由 [sync-jade.sh](../../scripts/sync-jade.sh) 同步到 [config](../../internal/jade/config)。这与本目录的生成脚本分工独立。


### 分角色编排

[style.csv](Datas/style.csv) 19 位侠客和 5 位妖神各占一行。正编号与侠客表对应，负编号与敌人表的 id 取反对应。用竖线分隔 routine 的普攻动作。普通攻击按顺序循环，释放 finisher 不挤掉下一次普攻。stepPct 和 risePct 分别缩放前探距离和升降幅度，近战以目标的固定阵位为进攻参照。projectile 选择 ink、arrow、needle、thread、wind、fire、ice。filmHeight 是每位角色离线出帧的基准高度。

stage 的 recoverPose 控制侠客从出招过渡到收势的动作进度。快速连击的相邻视觉重音至少相隔 holdMs，命中数、目标和伤害始终使用战报。普通攻击、绝技以外的合招和装备触发使用独立效果。此表不改变服务端战斗结果。


`art` 选择客户端中的招式画法，每个出战角色各有一套。`folio` 为空时采用原角色素材出帧。填 `shen` 或 `regent` 可启用对应的附加六姿势图集。`pin` 选 `grip` 从手部出招，选 `edge` 从兵器末端出招。当前画帧缺少末端时回退到握点。普通动作名以 `Return` 结尾使用返手，以 `Pierce` 结尾使用直刺轨迹。保持客户端画法、骨骼与表中的名称一致。


### 序列帧与绝技镜头

`stage.csv` 中 `normalFrames`、`ultimateFrames` 分别给出普攻与绝技三段帧数。`restFrames` 依次对应待机、受击、退场。`closeZoom` 为近战绝技的最大画面缩放百分比，`focusInk` 设置背景遮罩的透明通道值（0 至 255）。动作图集来自客户端离线导出。修改姿势、帧数、图集来源或出帧高度后，请先导出 Luban 表，再在 ta 执行 `node scripts/jade-films.cjs`。运行时的深渊人物只播放整帧图片。
