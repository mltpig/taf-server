# 墨渡 · 回合制新手与首周服务端约定

**[当前玩法与常规服务协议](medium-game.md)**　六位通灵师已经加入招募池。本文下方的试验、手令教学与数值记录保留当时的版本边界。

[四侠演武联调验收与战报对照](../../../ta/docs/modu/journey/11-acceptance.md) · [五组共用约定](../../../ta/docs/modu/journey/11-combat.md)

[六阵演武联调与复跑](six-fields.md)

**五位新通灵师**　[10 名册、六阵玩法与试阵分工](../../../ta/docs/modu/journey/10-medium-roster.md)记录两端共用的侠客编号、开阵条件与验证范围。

**制作与设计中**　[09 通灵师·角色制作与玩法设计共用约定](../../../ta/docs/modu/journey/09-medium.md)记录自动通灵的设计边界与寒江对照用例。现行规则见上方常规服务协议。

**本轮主线**　[通灵复练与论剑魂玉](turn.md) · [换边回归](duel-balance.md) · [实装快配与盲调再战](queue.md) · [共工](tide.md) · [每周定向培养](training.md)。

**当前版本**　[06 收集养成](../../../ta/docs/modu/journey/06-roster.md) · [Luban 配置与账号接口](../../configs/roster/README.md)。玩法重构按[清档流程](../HANDOFF.md#重构清档)清理开发数据，新号拥有五名一星侠客（含通灵师江听澜）和 50 帖，不从旧玩法推断侠客权益。[普通破阵](story-growth.md)带入自有侠客的修炼与魂玉，助战使用基础属性。真人论剑、深渊和困难再战只读各自已拥有的侠客，冻结个人星级加成与魂玉。

[统一联调与验收](../../../ta/docs/modu/journey/acceptance.md) · [带玉困难再战](rematch.md) · [客户端共享总纲](../../../ta/docs/modu/journey/README.md) · [完整策划案](../../../ta/docs/modu/journey/plan.md) · [会话登记](../../../ta/docs/modu/journey/sessions.md)

客户端仓库 ta 与服务端仓库 due-server 放在同一父目录。当前工作区分别为 /Users/hjl/Desktop/ddd/ta 和 /Users/hjl/Desktop/ddd/due-server，后者在 Codex 中名为 taf-server。跨仓相对链接按此目录布局解析。单仓浏览时请另打开 ta/docs/modu/journey。任务页为唯一实现日志，下面表名指推荐源表分区，具体生成文件以任务页为准。

| 会话 | 配表与 Go 责任 | 隔离要求 |
| --- | --- | --- |
| [01 首六阵](../../../ta/docs/modu/journey/01-onboarding.md) | lesson、goal，主线教学、暂停与恢复 | 仅适用的首次教学停表，原局恢复，真人时钟不变 |
| [02 三十阵](../../../ta/docs/modu/journey/02-balance.md) | story，关卡、异兽、机制参数与兼容快照 | 先复现旧战报再改平衡，旧手令样本使用统一属性 |
| [03 改令复练](../../../ta/docs/modu/journey/03-replay.md) | practice，历史复算、印记与残局 | 仅本人已揭示的回合，只改变当轮己方令 |
| [04 魂玉成长](../../../ta/docs/modu/journey/04-jade.md) | jade / first_reward，首胜补件、带玉再战 | 账号唯一领取、结算事务、独立成绩 |
| [05 渡口论剑](../../../ta/docs/modu/journey/05-arena.md) | arena，训练脚本、匹配与房间转换 | 真人未揭令保密，匹配与训练分开，杜绝重复占房 |

## 已有协议与新增规则

- [山海破阵](../story.md)的 stage 从 0 开始，界面显示从 1 开始。主动留手与超时分开记录。原有写入使用 rev 和 requestId。教学暂停状态必须随服务器存档恢复。复算先重建下令前状态，正常对局仍由服务端裁决。
- [五侠约战](../pvp.md)沿用六位房号和双方暗选。个人可见信息经现有公开结构裁剪。演练与真人独立，不能让客户端预取下一轮真实决策。
- [魂玉和深渊](../jade.md)保留原有 battleId 结算去重，首胜补件另有账号级唯一约束。发奖、台账与重试返回保持一致。回放、查看和刷新不能产生新的正式奖励。
- 持久化沿用项目 MySQL 与缓存恢复路径。配置版本和复算所需规则由开局时冻结。表键错误、模式不匹配、存量版本无法重建时应显式降级或拒绝。新功能的请求、响应、错误、兼容方式及测试写到对应任务页。测试使用隔离的本地数据。

## 生成及验收

现有 [PvP 表说明](../../configs/pvp/README.md) 与 [生成脚本](../../scripts/generate-pvp.sh) 可作参考。此机可用的 Luban 目录如下。在服务端仓库根目录执行，新增表由各会话补充对应的生成与 --check 命令。

```sh
export LUBAN_HOME=/Users/hjl/Documents/Codex/2026-12-21/new-chat-2/work/luban
sh scripts/generate-pvp.sh --check
go test ./internal/pvp ./internal/jade ./web/app
go run ./docs/journey/baseline.go
```

[固定基准](before.md)由[复测程序](baseline.go)在本轮开发前生成。以默认五侠、镇岳龟、正常提交空令或合法点杀独立跑完 30 阵。留手 25 胜，点杀阵主 28 胜，点杀当前绝对气血最低者 26 胜。首个留手败局是第 12 阵。目标为让不同威胁需要不同选择。02 迁表时另比逐轮事件与最终状态，调优后另存 after.md。不要覆盖开发前基准。

## 2026-12-26 开工验证

协调会话在新功能接入前执行了上方 PvP 配表校验和三个 Go 包的测试，均通过。重新执行 baseline.go 生成的输出与 before.md 逐字节一致。新增的复测程序可通过 go test ./docs/journey 编译检查。结果仅描述本轮开发起点，各任务仍需用完成后的代码独立复测，客户端体验与双账号联调另行验收。

## 联合验收完成

五个开发会话已经交付。参见[真实接口复跑说明](../../test/journey/README.md)、[只读阵容接口](formation.md)、[普通主线双路线报告](after.md)和[统一验收](../../../ta/docs/modu/journey/acceptance.md)。开发前的 before.md 保留作对照。原三十阵三种固定策略分别为 12、19、18 胜。扩展到五十阵后分别为 14、22、22 胜。普通主线与带玉困难再战使用独立的数值、通关记录和验收样例。
