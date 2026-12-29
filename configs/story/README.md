# 墨渡 · 山海五十阵

普通主线使用 [stage.csv](Datas/stage.csv)、[beast.csv](Datas/beast.csv) 和 [beast_skill.csv](Datas/beast_skill.csv)。带玉再战另用 [rematch.csv](Datas/rematch.csv) 分段放大已解锁关卡的敌方属性，普通首通、真人对战和塔防不读再战倍率。旧局缺少开局配置时读取 [v1](Datas/v1/) 中冻结的迁移表，日常调参只改当前源表。

当前自动破阵的[养成路线与破招](../../docs/journey/story-growth.md)使用自有侠客的修炼与魂玉。每阵的 initialRage、lordRage 都为 50，部署后才执行和鸣、卷怒等轮初效果。[orders.csv](Datas/orders.csv)固定手令演练、残局及历史对照的基础气血、普攻、绝招和两列初怒，key 非空时还替换整套机制参数与文案。手令旧版再战倍率见 [orders_rematch.csv](Datas/orders_rematch.csv)。这两张表不参与自动破阵新局。

## 生成与复测

在 due-server 根目录执行。沿用约战使用的 Luban，也可指定 DOTNET 和 LUBAN_DLL。脚本先严格生成到临时目录，再用 Go 交叉检查五兽、阵位、机制、被动与守护，最后逐个更新 internal/pvp/luban 的目标文件。缺文件、输出不一致或参数错会以非零状态退出。`--check` 不回写工程。

```sh
export LUBAN_HOME=/Users/hjl/Documents/Codex/2026-12-21/new-chat-2/work/luban
sh scripts/generate-story.sh
sh scripts/generate-story.sh --check
sh scripts/generate-practice.sh
sh scripts/generate-practice.sh --check
go test -count=1 -race ./internal/pvp ./internal/jade -run 'Story|Beast|Rematch'
go run ./docs/journey/baseline.go
STORY_REPORT="$PWD/docs/journey/after.md" go test -count=1 -v ./internal/pvp -run '^TestStory(Migration|Routes)$'
```

[三阶段对比](../../docs/journey/after.md)保留调前数字、V1 回算、调后结果和两路通关输入。原 Go 引擎的 [90 局摘要](../../internal/pvp/testdata/story-v1.tsv)固定开局地图、默认队、双方指令，以及轮后战场连同完整历史。V1 不得跟着新数值更新。ta 仓库可运行 `node test/shanhai-server.cjs`，另用冻结的 TS 夹具比较旧版随机编队与出招。新路线在 [story-routes.json](../../internal/pvp/testdata/story-routes.json)，仅测试使用。

## 读表约定

- `id` 为 0–49，冻结的 V1 表为 0–29。异兽编号对应客户端序列帧，战报 ID 为 `-1-id`。每阵的 `foes` 和 `cells` 都恰好五项，用竖线隔开，各自不可重复。首兽是阵主，编号与本阵 id 相等。位置填 0–8 格下标，显示号按 [formation.csv](../pvp/Datas/formation.csv) 的 numbers 转换。spirit 必须是有效的 [守护](../pvp/Datas/spirit.csv)。
- 物种的 speed、ranged、ultimate、fx、beats 决定速度、远程标记、招式、特效和段数。passiveHero 指向 [被动](../pvp/Datas/passive.csv) 的来源侠客，覆盖名称时用副本。护卫拦截类被动只允许放在护卫格。
- 气血取 hp，阵主、近战、护卫分别叠加 lordHP、meleeHP、guardHP。普通异兽用 initialRage，阵主用 lordRage。lordSpeed 非零时只覆盖本阵阵主速度。普攻与绝招基础威力取 normal 和 power，阵主另加 lordNormal 和 lordPower。伤害、取整、势和每次命中由同一个战斗内核结算。
- opening 的 hold 强制首轮留手，ward 和 focus 是首轮没有更高优先级动作时的偏好。drainPhase 为 0–2。灵力多于 1 时，轮号加相位为 3 的倍数就让过本次优先镇魂。finishHP 为低血追击阈值，wardDivisor 是濒危加盾血线的分母。敌令在接收玩家意图前封存。
- mechanic 是显示名，key 选择 [Go 机制](../../internal/pvp/story_effects.go)。[校验规则](../../internal/pvp/story_validate.go)列出各键允许的正数列，未用列须为零。period 是周期或大旱起始轮。破鼓的 quorum 是上轮打伤夔牛所需的不同侠客人数。rage、ward、mana 指怒、盾和灵的数量。pct 与 altPct 为伤害增减幅度，hpPct 为触发血线。藏甲依次填普攻减幅和绝招增幅，折光依次填同路增幅和跨路减幅。
- hint 供选关和说明页展示，tip 用于应对建议。用 `{rage}`、`{pct}` 等占位符同步参数。可选 forecast 只取轮前可见事实，昼夜和两仪用两段，涨水和风雷雨用三段，五残用五段，以竖线分隔。可用字段见 [story_forecast.go](../../internal/pvp/story_forecast.go)。预告不读取待揭令，不高亮答案。空串时保留 hint。
- 服务端 [ForStory](../../internal/pvp/story_tables.go) 克隆当前单关存入私有 Rules.Story。旧档使用 RestoreStory 恢复已冻结行。协议与回放见 [story.md](../../docs/story.md)。

## 异兽绝招

- [技能表](Datas/beast_skill.csv)每个物种一行，阵主与随从共用。只在自动破阵和困难再战满怒出招时生效。招式名称、动画和段数仍取物种表。每阵五只异兽的技能随私有开局快照一起冻结。缺少整套技能的旧快照维持原有单攻。
- `area` 取 single 单攻、lane 同路、rank 同一前中后排、cross 上下左右、weak 剩余气血最少、swift 速度最高、all 全队。`targets` 包含主目标。先结算护卫拦截，再以实际主目标锁定范围。同值按显示号从小到大，跳过已退场者。
- `primaryPct` 和 `splashPct` 分别乘本招原始威力，取最近整数，再独立计算每个目标的阵法、闪避、格挡、护盾、回怒。找不到副目标时主目标承受原始威力。整招只消耗一次怒气、触发一次进攻被动，主目标中途退场不打断其他人的受击。
- `effect`、`value`、`threshold` 对应[条件和效果](../../internal/pvp/beast_skill.go)。增伤在出手前判定，回血、护盾和怒气变化在整招结束后结算。吸血只计实际直击扣血。说明支持 `{targets}`、`{value}`、`{threshold}`。范围倍率合计上限为 200%，按人数上限校验。
- [选敌与复播测试](../../internal/pvp/beast_targets_test.go)覆盖六种范围、拦截与独立防御。[技能测试](../../internal/pvp/beast_skill_test.go)逐只检查绝招及公开说明，并验证旧局、站位条件、伤害与整招结算。

## 第 31 至 50 阵

- 旧账号的 best 长度为 30 时可直接进入泿水阵。新战斗使用现行表已有的 V2 快照格式。没有快照的旧档只可从三十阵 V1 表恢复。
- 修改关数时需同步[逐阵复练表](../practice/Datas/practice.csv)和[带玉再战强度表](Datas/rematch.csv)。运行上方两组 Luban 生成命令后重新编译服务。客户端负数角色 ID 的绝对值对应图集编号，更新 beats 后也需复核逐击取帧。
- 绞缠、逆刺、分流、疫痕和腹鼓只读已结算的上一轮。整招被盾吸收、被免疫或被闪避时均未伤及气血。逆刺与腹鼓按出手计数，分流按不同同伴计数。自动关卡的叠响按绝招打伤异兽的不同侠客计数，手令表的磬震只数放招的侠客。
- 巡圃按存活的上、下路判断。驭龙用 foes 紧随阵主的两个位置判定攻、防，依次放应龙和烛龙。五残按五轮循环，第二、四轮在下令前处理怒气，第一、三、五轮在出手时处理伤害。
- [机制与逐击测试](../../internal/pvp/story_expansion_test.go)检查每一阵的触发与反制，并在每个可击杀位置核对截断时点、格挡和闪避。[存档集成](../../web/app/story_expansion_test.go)从已过 30 阵的旧档通过 HTTP 继续到终关，检查重连、锁关、战报和带玉再战解锁。
