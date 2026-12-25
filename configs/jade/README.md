# 深渊回合制配置

战斗和纸影动作以 [Datas](Datas) 下的 UTF-8 CSV 为源表。[luban.conf](luban.conf) 通过 [__tables__.csv](Datas/__tables__.csv) 注册各表，使用 [Luban 5.2.0 官方发行版](https://github.com/focus-creative-games/luban/releases/tag/v5.2.0) 的 `--strict -t all -d json` 生成原生 JSON 数组。生成结果提交到 [internal/jade/luban](../../internal/jade/luban)，普通 Go 构建直接嵌入五张战斗表，无需安装 Luban。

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

- 不带参数时只更新本仓库的八张 JSON 表。
- 加 `--client` 时，额外将下表列出的六个文件原样复制到 `../ta/assets/resources/json/`。客户端目录不在同级时用 `CLIENT_ROOT` 指定。脚本保留 Cocos 的 .meta 文件。
- 加 `--check` 时重新生成到临时目录，逐个比较文件，内容不一致就报错，不修改产物。与 `--client` 合用会一并比对客户端副本。
- 修改服务端用表后重新编译并重启服务，修改客户端用表后重建客户端。站位、侠客和敌人表由两端共用，需一起更新。

## 表字段约定

第一行为 `##var`，第二行为 `##type`，第三行为 `##` 中文列注释。新增数据行保留行首空列。建议用可保留 UTF-8 的表格编辑器修改，不手改导出的 JSON。

| 源表 | Luban 生成文件 | 客户端文件 | 改动效果 |
| --- | --- | --- | --- |
| [battle.csv](Datas/battle.csv) | tbbattle.json | 仅服务端 | 回合上限、怒气、攻击系数和招式时间。 |
| [tier.csv](Datas/tier.csv) | tbtier.json | 仅服务端 | 按 id 从 1 起依次关联 `modu_abyss.tiers`，enemyScale 调节敌方伤害。 |
| [board.csv](Datas/board.csv) | tbboard.json | modu_board.json | 三列横坐标、三路脚底纵坐标和默认站位。 |
| [skill.csv](Datas/skill.csv) | tbskill.json | modu_units.json | 侠客的职业、气血、出手速度、怒气和技能。 |
| [enemy.csv](Datas/enemy.csv) | tbenemy.json | modu_enemies.json | 刑天的站位格、纸影形象、属性与技能。 |
| [pose.csv](Datas/pose.csv) | tbpose.json | modu_poses.json | 客户端专用，设置普攻和绝招动作关键帧。 |
| [style.csv](Datas/style.csv) | tbstyle.json | modu_styles.json | 以战报单位编号编排普攻循环、绝技、位移、弹道和追击姿势。 |
| [stage.csv](Datas/stage.csv) | tbstage.json | modu_stage.json | 客户端专用，控制模型尺寸、前探距离、弹道、受击反馈与震动。 |

## 战场与交战

`board.csv` 只有一行数据。每组数字用竖线分隔，生成时会转为整数数组。九宫格编号由左到右、由上到下递增。

| 脚底 Y | X = −455 | X = −325 | X = −195 |
| --- | --- | --- | --- |
| 上路 70 | 0 | 1 | 2 |
| 中路 −60 | 3 | 4 | 5 |
| 下路 −190 | 6 | 7 | 8 |

`defaultCells` 按队伍次序给四名侠客分配互不重复的位置。敌方 `cell` 采用同一编号，横坐标取镜像，纵坐标不变。五处深渊均单独迎战刑天。`enemy.csv` 只有一行，id 为 1，战报单位编号为 -1，位于中路 4 号格。姓名与绝技名均从这行读取。

- `battle.csv` 的 `roundLimit` 规定每场最多进行多少回合。每回合所有存活单位按 `speed` 降序各行动一次。同速时优先按队伍顺序出手，随后由刑天出手。阵亡者跳过。
- 首选同排存活对手，再按排距从近到远选择。排距相同优先攻击前列，再看中列、后列。双方的前列均为 2、5、8 号格。选中目标后，本次行动的所有伤害段都指向该目标，目标阵亡即停。调整默认布阵后可通过 `go test -run TestAbyssProgression -count=1 -v ./internal/jade` 复核样例胜负和时长。
- `rageAttack` 决定普攻增加的怒气，`rageHit` 决定受击每段增加的怒气。达到 `rageMax` 后轮到自己即释放绝技。普攻和绝技分别使用 `normalMs` 与 `ultimateMs`，时长至少覆盖相应的首击时间与 `recoverMs` 之和。
- `skill.csv` 按 `modu_roster` 的侠客 ID 关联。侠客和敌人共用参数 `role`（近战 melee、远程 ranged）、`speed`（出手速度）、`rage`（初始怒气）和 `beats`（绝技段数）。远近战均按相同规则选敌。
- 侠客的 `normal` 和 `damage` 分别是普攻倍率与绝招每段倍率，合招发起者的 `combo` 对应 `modu_effects.combos` 中的键。首领的 `hpScale` 固定为 1，初始气血取自各难度，`normal` 和 `damage` 分别为普攻和绝招每段伤害。

## 客户端纸影演出

### 角色出招曲线与基础模板

[pose.csv](Datas/pose.csv) 的 `clip` 标识出招动作。每个动作分别设置 `in` 蓄力、`hit` 出手和 `out` 收势。近战在首次命中时出手，远程在弹道开始时出手。全表 1510 个关键帧中，1300 个用于 62 套在用招式。其余 210 个用于下列九套可复用模板。

| 招式 | 普攻 | 绝技 | 动作特点 |
| --- | --- | --- | --- |
| 近战 | `normal`、`returnCut`、`thrust` | `ultimate` | 踏步下斩、低身反向返斩或贴地突刺。绝技先下蹲再腾空劈落。 |
| 重兵器 | `normal` | `heavy` | 长蓄力后快速下劈，落地压低重心。纸影从举刀帧直接切到击中帧。 |
| 弓手 | `shot` | `volley` | 平射保持水平瞄准，齐射向斜上方拉满，松弦后收弓待机。 |
| 法师 | `chant` | `surge` | 凝气时轻微起伏，绝技升空蓄势，在空中释放后缓降。 |

每个阶段的 `frame` 从 0 严格递增至 100，代表该阶段的相对时间百分比。`travel` 为向目标前探的距离百分比，`lift` 为竖向抬升量，`tilt` 为倾角，`zoom` 为缩放百分比。相邻阶段交界处的动作数值必须一致。整招起止时前探、抬升和倾角均为 0，缩放为 100%。

- `pose` 控制原侠客骨架的动作进度。普攻出手重音在 45，绝技在 44。出招前后由 `in`、`hit` 的交界值对准战报时间。
- `cel` 的 0 至 5 表示基础纸影的站立、预备、抬刀或瞄准、冲锋或满弓、出招、受击。6 至 11 切换到 `folio` 的六幅新姿势。`joint` 的 0 至 100 表示该幅姿势内部的骨骼动画进度。
- 沈照红与首领各有三招普攻、一招绝技。其余 20 人各有两招普攻、一招绝技。普通连招按节奏分配次级重音。沈照红的四剑与首领的三刀对齐各自真实命中，战斗提前终止时跳过余下的演出。

### 站位与反馈

[stage.csv](Datas/stage.csv) 的位移只影响画面。实际位置、行动时间、伤害和胜负以服务端战报为准。

- `heroScale` 是侠客缩放百分比，`heroHeight` 是定位用的基准高度。`lordHeight` 控制刑天的高度，默认 204。`breathMs` 设置待机呼吸周期。
- 近战跃进由 `leap` 控制弧高，`advancePct` 设置抵达目标所占前摇比例，`spacingPct` 调整近战身位间距，`returnPct` 设置返阵所占收势比例。`meleeStep` 与 `rangedStep` 分别设置近战与远程跟步幅度。`shotMs` 控制弹道时长。
- `recoverPose` 为进入收势的动作进度。`recoil` 控制受击退让距离。`hurtMs`、`fallMs`、`holdMs` 分别设置受击、退场和命中停顿的毫秒数。`shake` 设置震动幅度，`shakeMs` 设置震动时长。
- `depthShift` 和 `spanBoost` 按百分比设置三路的横向错位和中线展开幅度，`calloutMs` 为合招与绝技的题字时长。

现有的魂玉、深渊掉落池、侠客 ID、合招和公共成长数据仍由 [sync-jade.sh](../../scripts/sync-jade.sh) 同步到 [config](../../internal/jade/config)。这与本目录的生成脚本分工独立。


### 分角色编排

[style.csv](Datas/style.csv) 19 位侠客和刑天各占一行。正编号与侠客表对应，负编号与敌人表的 id 取反对应。用竖线分隔 routine 的普攻动作。普通攻击按顺序循环，释放 finisher 不挤掉下一次普攻。stepPct 和 risePct 分别缩放前探距离和升降幅度，近战以目标的固定阵位为进攻参照。projectile 选择 ink、arrow、needle、thread、wind、fire、ice。filmHeight 是每位角色离线出帧的基准高度。

stage 的 recoverPose 控制侠客从出招过渡到收势的动作进度。快速连击的相邻视觉重音至少相隔 holdMs，命中数、目标和伤害始终使用战报。普通攻击、绝技以外的合招和装备触发使用独立效果。此表不改变服务端战斗结果。


`art` 选择客户端中的招式画法，每个出战角色各有一套。`folio` 为空时采用原角色素材出帧。填 `shen` 或 `regent` 可启用对应的附加六姿势图集。`pin` 选 `grip` 从手部出招，选 `edge` 从兵器末端出招。当前画帧缺少末端时回退到握点。普通动作名以 `Return` 结尾使用返手，以 `Pierce` 结尾使用直刺轨迹。保持客户端画法、骨骼与表中的名称一致。


### 序列帧与绝技镜头

`stage.csv` 中 `normalFrames`、`ultimateFrames` 分别给出普攻与绝技三段帧数。`restFrames` 依次对应待机、受击、退场。`closeZoom` 为近战绝技的最大画面缩放百分比，`focusInk` 设置背景遮罩的透明通道值（0 至 255）。动作图集来自客户端离线导出。修改姿势、帧数、图集来源或出帧高度后，请先导出 Luban 表，再在 ta 执行 `node scripts/jade-films.cjs`。运行时的深渊人物只播放整帧图片。
