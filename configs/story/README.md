# 墨渡 · 山海三十阵

普通主线使用 [stage.csv](Datas/stage.csv) 和 [beast.csv](Datas/beast.csv)。带玉再战另用 [rematch.csv](Datas/rematch.csv) 分段放大已解锁关卡的敌方属性，普通首通、真人对战和塔防不读再战倍率。旧局缺少开局配置时读取 [v1](Datas/v1/) 中冻结的迁移表，日常调参只改当前源表。

## 生成与复测

在 due-server 根目录执行。沿用约战使用的 Luban，也可指定 DOTNET 和 LUBAN_DLL。脚本先严格生成到临时目录，再用 Go 交叉检查五兽、阵位、机制、被动与守护，最后逐个更新 internal/pvp/luban 的目标文件。缺文件、输出不一致或参数错会以非零状态退出。`--check` 不回写工程。

```sh
export LUBAN_HOME=/Users/hjl/Documents/Codex/2026-12-21/new-chat-2/work/luban
sh scripts/generate-story.sh
sh scripts/generate-story.sh --check
go test -count=1 -race ./internal/pvp
go run ./docs/journey/baseline.go
STORY_REPORT="$PWD/docs/journey/after.md" go test -count=1 -v ./internal/pvp -run '^TestStory(Migration|Routes)$'
```

[三阶段对比](../../docs/journey/after.md)保留调前数字、V1 回算、调后结果和两路通关输入。原 Go 引擎的 [90 局摘要](../../internal/pvp/testdata/story-v1.tsv)固定开局地图、默认队、双方指令，以及轮后战场连同完整历史。V1 不得跟着新数值更新。ta 仓库可运行 `node test/shanhai-server.cjs`，另用冻结的 TS 夹具比较旧版随机编队与出招。新路线在 [story-routes.json](../../internal/pvp/testdata/story-routes.json)，仅测试使用。

## 读表约定

- `id` 为 0–29。异兽编号对应客户端序列帧，战报 ID 为 `-1-id`。每阵的 `foes` 和 `cells` 都恰好五项，用竖线隔开，各自不可重复。首兽是阵主，编号与本阵 id 相等。位置填 0–8 格下标，显示号按 [formation.csv](../pvp/Datas/formation.csv) 的 numbers 转换。spirit 必须是有效的 [守护](../pvp/Datas/spirit.csv)。
- 物种的 speed、ranged、ultimate、fx、beats 决定速度、远程标记、招式、特效和段数。passiveHero 指向 [被动](../pvp/Datas/passive.csv) 的来源侠客，覆盖名称时用副本。护卫拦截类被动只允许放在护卫格。
- 气血取 hp，阵主、近战、护卫分别叠加 lordHP、meleeHP、guardHP。普通异兽用 initialRage，阵主用 lordRage。lordSpeed 非零时只覆盖本阵阵主速度。普攻与绝招基础威力取 normal 和 power，阵主另加 lordNormal 和 lordPower。伤害、取整、势和每次命中由同一个战斗内核结算。
- opening 的 hold 强制首轮留手，ward 和 focus 是首轮没有更高优先级动作时的偏好。drainPhase 为 0–2。灵力多于 1 时，轮号加相位为 3 的倍数就让过本次优先镇魂。finishHP 为低血追击阈值，wardDivisor 是濒危加盾血线的分母。敌令在接收玩家意图前封存。
- mechanic 是显示名，key 选择 [Go 机制](../../internal/pvp/story_effects.go)。[校验规则](../../internal/pvp/story_validate.go)列出各键允许的正数列，未用列须为零。period 是周期或大旱起始轮。rage、ward、mana 指怒、盾和灵的数量。pct 与 altPct 为伤害增减幅度，hpPct 为触发血线。藏甲依次填普攻减幅和绝招增幅，折光依次填同路增幅和跨路减幅。
- hint 供选关和说明页展示，tip 用于应对建议。用 `{rage}`、`{pct}` 等占位符同步参数。可选 forecast 只取轮前可见事实，昼夜用两段、涨水和风雷雨用三段，以竖线分隔。可用字段见 [story_forecast.go](../../internal/pvp/story_forecast.go)。预告不读取待揭令，不高亮答案。空串时保留 hint。
- 服务端 [ForStory](../../internal/pvp/story_tables.go) 克隆当前单关存入私有 Rules.Story。旧档使用 RestoreStory 恢复已冻结行。协议与回放见 [story.md](../../docs/story.md)。
