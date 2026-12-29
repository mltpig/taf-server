# 墨渡 · 通灵对弈首版

本轮先完成真人论剑的魂玉折算、实装快配、盲调再战，以及主线败局的一次改令。寒江验证一个可复刷首领，每周历练补足定向培养。三处都使用原有账号，不增加体力或每日签到门槛。[操作和截图](../../../ta/docs/modu/journey/08-turn.md)在相邻客户端仓库。

## 主线败局能否只改一步

[practice.csv](../../configs/practice/Datas/practice.csv) 的 rescueRounds 当前为 4。普通主线每局固化该值。自然结算失败时，按轮检查我方每个合法选项，含留手，排除当时实际使用的令。按该轮已揭敌令分叉，之后按快照中的敌方策略和新局势重选。其余我方原令能用则保留，目标死亡或灵力不够时改为留手。超过原局长度也留手，至清场或原回合上限。只有能胜且未迫使后续改令时，才用首个符合条件的回合作为 rescueRound。没有找到时仍可用原先的受击提示。服务端不直接给解法。

- [重建与选轮](../../internal/pvp/story_practice.go)只核对本人的已揭历史。进行中、退出与未能重建的局不外推。旧存档缺少搜索轮数时按 0 处理。
- [推演](../../internal/pvp/story_projection.go)沿用 story/practice。只有正常结束的战报提交试令时，才附带 result 与 projection。两者均含 winner、rounds、hp 和 alive，己方下标 0。projection.skipped 为失效的后续我方原令数，零时省略。原令、原战报、首胜与存档均不改。改令仍可按原规则计一次周历练和试练印记，不会重领副本掉落。
- [自动回归](../../internal/pvp/story_projection_test.go)逐关独立启动默认队伍。全程留手过 14 关，另外 27 关在前四轮仅改一次令即可获胜。第 50 阵第 4 轮，金钟给陆横舟仍在第 8 轮负，敌方余 3,512。给沈照红则第 10 轮胜，己方余 1,876。另有 [HTTP 回归](../../web/app/story_practice_test.go)核对权限、未揭令、重试、存档、换阵和归档复算。

## 论剑十套魂玉

[装备预算](../../configs/pvp/Datas/gear.csv)与[十套触发条件](../../configs/pvp/Datas/set.csv)由 Luban 生成到 internal/pvp/luban。套装 ID 与名字必须和点睛源表一致。服务端通过 [FreezeDuel](../../internal/jade/pvp_gear.go)分别冻结两席装备，按带符号的战斗 ID 隔离。旧快照缺少新规则时保留旧冷却逻辑。[当前普通破阵](story-growth.md)、困难和深渊都使用 PvE 追击与合招。

1. 先按侠客修炼计算气血和本招基础威力 B。保留已穿装备的属性、强化和副词条。每种达标的两件套攻击加成为 4%，同一套只给一次。
2. 按原词条先算未折算的装备增量 E。令 K 为 B 乘 20%，实际直击威力为 B 加上按最近整数取整的 E × K / (E + K)。随后照常算暴击、护卫、格挡，得到护盾前直击 D。免疫和闪避不产生追击。
3. 四件使用该套常态或触发追击率，六件同套乘 1.5，四加二乘 1.43。整招仅追加一个追击，按 D × 追击率 × 件数倍率 × (1 + 追击词条) 计算，倍率先取整至万分位。护盾依次吸收，目标死亡即截断。多段共用整招预算和一次受击回怒。
4. 归魂与修罗读取出招前气血，镜花记受击，寒锋记拦截，无相记上次目标，万剑检查其他侠客对这个目标的近轮绝招。进入再战保留实装与星级，清空触发历史。规则提示下发到 rules.duelGear。匹配试招用独立固定靶，不会推进战斗状态。

[快配与再战](queue.md)列出双向差距、12 秒邀请、15 秒盲调及断线语义。[平衡回归](duel-balance.md)分开报告调参和留出样本。两批合计 48 万局，首轮同速优先方胜率 53.13%，略高于预定上界。满练修罗四加二留手时两批均偏弱。保留两项观察，不再按本批样本反复拟合。缺少真实人群的排队时长、技能分布与满意度数据。

## 配套玩法及数据边界

- [寒江共工](tide.md)以站位接力和连续拦截为两条路线。其余四区与困难关暂未加入新首领机制。
- [每周定向培养](training.md)在原五选三历练每项增加 2 枚指定碎片，余额跨周留存，仅分给已拥有侠客。升星规则与塔防分支保持原样。
- 按项目清档规则，本轮客户端进度版本从 1 升为 2。核对本机 taf 维护库归属、补齐新表并停止本地接口后，执行一次显式清档。30 张账号及业务表清理前后均为 0 行，保留礼品码定义 28 条，taf 前缀缓存为空。新增 arena_rated_rooms 在 pvp_rooms 前清理。临时预览、外部数据库与部署环境均未参与此次清档。普通启动不重复清理。

## 验收入口

从服务端仓库执行以下命令。配置比对要求已设置 LUBAN_HOME。数据库联调使用独立容器。完整双种子换边试算见平衡回归。

```sh
for module in pvp practice arena abyss onboarding roster story account
do
    sh "scripts/generate-$module.sh" --check || exit 1
done
make test
go vet ./...
make integration
TAF_DUEL_BALANCE=1 go test -count=1 -run '^TestDuelSetBalance$' ./internal/jade
TAF_DUEL_BALANCE=holdout go test -count=1 -run '^TestDuelSetBalance$' ./internal/jade
```
