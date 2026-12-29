# 六阵服务端战报与制作交接

**本目录以 MR8 为数值候选，保留 MR1、MR6 供制作侧按编号对照。** [共用名册](../../../../ta/docs/modu/journey/10-medium-roster.md) · [MR8 的 JSON](export/MR8/) · [MR6 的 JSON](export/MR6/) · [MR1 的 JSON](export/MR1/) · [逐招 Go 结算](_lab/pvp/roster_cast.go) · [实战样例与读回验证](_lab/jade/roster_examples_test.go)

## 不同快照的接法

- 江听澜原[制作试阵](../../../configs/tinglan/Datas/hero.csv) 1800 血、普攻 1.1、每名敌人 3 段 × 0.7，不分总额。原[数值稿](../medium-design/Datas/medium.csv) 1860 血、4 段 × 1.8，另有 320 ms 开阵试算。六阵从 MR1 起使用整招总额分摊和完整 1800 ms 原地觉醒。MR8 江为 1870 血、普攻 1.15、4 段 × 2.07。
- 五位新侠的[制作试阵源表](../../../configs/mediumroster/Datas/hero.csv)在本次交接核对时已有 MR6 快照。与数值表按正侠客编号关联，制作侧 spirit 为阵名、trait 为 trigger、limit 对应 duelMax、awakenMs 对应 openMs。以表内 version 决定读哪份数值。MR6 和 MR8 的普攻名、阵名、群攻名、射程、段数、表现键与速度相同。MR6、MR8 共用 140% 五人总额、65% 主目标份额。不能用 MR1 的 150% / 54%。
- 从 MR6 换到 MR8，要同时读新版面板及阵法。苏普攻有效治疗 4 次降为 3 次。楚原固定 58 变成主目标直击实扣 12%、上限 80。洛原固定 75 变成 15%、上限 110。夜对深渊首领或山海阵主改为 72 点附伤。仅将伤害上限填进旧 damageFlat 会高估弱击。所有数值见 [medium.csv](Datas/medium.csv)、[field.csv](Datas/field.csv)、[spread.csv](Datas/spread.csv)、[channel.csv](Datas/channel.csv)。正式表、旧战报、制作侧资源均未在本试验改动。

## 一次行动如何读

[江](results/MR8/battle-10034.json) · [凤](results/MR8/battle-10035.json) · [夜](results/MR8/battle-10036.json) · [苏](results/MR8/battle-10037.json) · [楚](results/MR8/battle-10038.json) · [洛](results/MR8/battle-10039.json)

每份文件是两局数组，第一局为推荐站位，第二局仅改一处站位。team 含双方队伍与格下标，start 为实装后的出场快照，正负 ID 区分镜像双方。winner 为席号，0 正方、1 负方、-1 平。open 是正方触发开阵的全局行动号，0 未开。procs 是正方阵法受益总次数。首轮优先席为 0。

| frames 字段 | 播放约定 |
|---|---|
| version、round、action | 校验配置版本。每次独立行动一条，action 在整场从 1 连续编号。按对局、action、数组下标去重 |
| actor、target、kind、at、end | 带符号施放人、主目标、普攻或绝招、起止毫秒。论剑和山海为轮内时钟，深渊为整战时钟。end 不含随后插阵 |
| events | 原 Go Attack，先主目标，副目标按显示号升序，同一个动作时钟。逐目标播放 hits，按 hit.at 排时，含伤害、吸收、剩余血怒。装备只从主目标出一次。演员的 rage 和 heroMeter 只取主事件，目标的 targetMeter 分别更新 |
| changes | 全招命中完成后按数组顺序处理。side 是受益队伍，source 与 target 带符号，reason 见下表，amount 为有符号实际变化，absorbed 为耗盾量。actor 是本招触发者，阵法来源可已倒下 |
| value、procs | 正负两队招后通灵与累计实际触发次数。procs 计授盾，不能据此推断盾被吸收。普通治疗与点灯本身不算阵法受益 |
| opened、preOpened | 本招后新开的阵主 ID 列表。双满先同时确定资格，再按本轮优先席顺播，下一招双方都已生效。轮初解除封阵或模拟复生后若触发，首招用 preOpened 标识，发生于 at 之前。空数组或 null 均无事发生 |

| reason | 变化 |
|---|---|
| act、guard、crit、rage、heal、focus、danger | 依次表示独立行动、护卫、暴击、高怒命中、有效普攻治疗、两人集火、队友遇险。只记封顶后的实际通灵增量，96 到 100 只记 +4 |
| shield | 存活 1 号位获得当轮盾，按轮清空。护卫本身不等于上盾 |
| feather、bell、thunder、lamp | 火羽、首领替代伤害、雷击、灯影。amount 为负实扣血。灯影触发后消费已亮的灯 |
| drain | 非首领目标扣怒。hit.rage 是扣怒前，随后应用此事件 |
| herb、spring | 苏的普攻治疗与阵法急救，amount 为有效加血 |
| light、extinguish | 给指定存活队友点灯、灯主倒下熄灯。灯数 +1 或 -1，不改变血怒 |

按顺序清轮盾、播本招、处理 changes、插入 opened。战斗只放原地觉醒、群攻及受益者序列帧，无技能立绘或额外停帧。场上光阵持续到战斗终局。图鉴独立。场内跳转应使用同一份战报。已将十二场样例写入 JSON 再读回，从 start 仅按事件更新，断言逐击 HP、通灵、时间与终局血量、怒气、积势均同 Go 一致。现有正式 Attack 或深渊旧 Events 单独不足以重放阵法变化。此处的扩展记录由 overlay 观察器输出，未接正式网络、持久化或客户端。
