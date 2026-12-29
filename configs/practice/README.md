# 山海复盘和残局

**败局改令**　每阵 `rescueRounds` 限制从第 1 轮开始的翻盘搜索，0 为关闭。已结算且提交试令时可对比整局，进行中仍只重算已揭示的回合。详见[规则与验证](../../docs/journey/turn.md)。

只编辑 Datas/*.csv。生成脚本从 Luban 临时目录逐文件比较，只更新 internal/pvp/luban 下的 tbpractice.json、tbpuzzle.json。服务端按开局数据判定，客户端显示当局结果。协议见[山海破阵](../../docs/story.md)。

```sh
export LUBAN_HOME=/Users/hjl/Documents/Codex/2026-12-21/new-chat-2/work/luban
sh scripts/generate-practice.sh
sh scripts/generate-practice.sh --check
go test -count=1 ./internal/pvp -run '^(TestPractice|TestStoryPuzzle|TestJourneyAudit)'
sh scripts/test-practice.sh
sh scripts/test-practice.sh --all
```

最后两个命令需要 Docker Compose。各次使用随机项目、空库、回环随机端口和临时口令，复用 configs/onboarding/test.compose.yaml 的低内存测试设置。默认开启 Go 竞态检测并运行复练、印记、残局、教学及主线相关用例。加 `--all` 顺序运行 internal/pvp、internal/jade、web/app 三个完整包。退出仅清理本次项目的容器、卷和网络。

## practice.csv

按界面阵号逐行配置全部 50 阵，id 从 1 开始。version 是复算协议版本，当前为 1。highlight 从 1 开始，0 自动选择。失败优先真实关键伤害。判据和默认复盘轮分开，events 用竖线分隔，任一成立即可。若同轮多项符合，采用表内首个匹配项的真实攻击下标。name、goal 和 next 分别为印记名、可选目标与进阶练习。新局冻结整行、阵容及战斗规则。

| 事件 | 服务端证据 |
| --- | --- |
| absorb | 金钟目标确有吸收量 |
| bypass | 点杀阵主实际造成伤害，同一侠客在留手对照中被护卫截走 |
| interrupt、accelerate | 同轮同一出手者，相对留手对照分别由绝招变普攻或由普攻变绝招 |
| lordUlt | 绝招打伤阵主 |
| earlyKO、lordKO | 目标本轮尚未出手就被击退。后者限定阵主 |
| reposition | 较默认阵容减少后排人数，移出的侠客在火雨轮实际出手 |

threat 缺省不限定，fire 限火雨轮后排或有效换位，lord 限打断阵主或首次绝招前击退，drum 限首声雷鼓时打断、吸收绝招或及时击退阵主。结算存每阵最近一局，首次实战和首次试练凭据各保留一份，均无战力加成。

## puzzle.csv

日题和周题按同一组连续 id 轮转。anchor 是题库起始周一，zone 是 IANA 时区。日题按当地自然日，周题按当地周一选题。全表共用 anchor 与 zone。stage 使用协议下标，0 为第一阵。team、cells、spirit 填五侠、对应格下标和守护。异兽和阵法取该关开局快照，按实际主线敌令预演至 opening，之前我方主动留手。接手时我方灵力设置为 mana。budget 只计接手后的指令，连同预演不超过 20 轮。objective 取 lord（击退阵主且我方有人存活）或 survive（守至结束且存活数达到 survivors）。goal 使用 {lord}、{budget}、{survivors} 占位。成功首令按技能和目标去重，跨期切题会重置本期记录。

修改题库或基础战斗规则后，用 TestStoryPuzzleVariants 复验每题全留手失败、两种不同首令的成功路线及预算。客户端界面复测与样本见[03 开发日志](../../../ta/docs/modu/journey/03-replay.md)。
