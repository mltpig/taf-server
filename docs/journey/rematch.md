# 带玉困难再战

[主会话验收记录](../../../ta/docs/modu/journey/acceptance.md) · [点睛与奖励](../../../ta/docs/modu/journey/04-jade.md) · [普通山海难度](after.md)

初版带玉再战叠加友方点睛与合招，异兽沿用普通数值。固定默认队、五人各穿六件零强化凝霜时全程留手可赢 30 阵，无法用来验证养成以外的出令选择。主会话加入独立的[再战强度表](../../configs/story/Datas/rematch.csv)，与普通阵法一起由 Luban 生成。参数为相对普通版的总百分比。

| 可选再战 | 敌方气血 | 普攻与绝招基础威力 |
| --- | ---: | ---: |
| 1–6 | 140% | 115% |
| 7–12 | 150% | 120% |
| 13–18 | 175% | 125% |
| 19–24 | 220% | 140% |
| 25–30 | 265% | 155% |

## 数据和兼容性

- untilStage 是一基包含上界，必须递增且覆盖所有阵。档位百分比校验 100–500。客户端按已通关数量获得 difficulty 数组，选阵预览同时显示两项倍率与魂玉生效提示。请求不能指定倍率。
- [StartRematch](../../internal/pvp/rematch_scale.go) 在开局复制单关快照。分别调整异兽基础威力与阵主加值，最终气血按每只异兽独立取整。百分比按最接近的整数取值，0.5 进一。已有战斗使用保存的数值和装备，重连不重新放大。主线、通灵教学与真人房使用原规则，单独保存的再战纪录和每阵首次玉髓沿用原协议。
- [自动回放](../../internal/jade/rematch_routes_test.go) 逐阵检查默认队在不同养成阶段的合法解。测试装备为未强化璞玉，按主阵顺序给前 0、1、2、3 或 5 人配套。只代表可行路径。末六阵固定同一组凝霜、焚天、修罗、焚天、修罗，对照全留手与改令。逐阵最多两次非空令，其余主动留手。普通阵容和 PvP 隔离另有快照测试。
- 从服务端根目录执行下列命令。Luban 环境参考[服务端约定](README.md)。

```sh
sh scripts/generate-story.sh --check
go test -count=1 ./internal/pvp ./internal/jade ./web/app -run 'TestStorySourceTables|TestRematch|TestJourneyRematchRoutes|TestJadeRematch' -v
```

以上是确定性样局，不能外推玩家胜率或首周配齐五套的实际用时。
