# 自动通灵 · 配表、战报与迁移

[玩法与数值](../medium-design.md) · [实测结果](results.md)

下文是接入建议，供正式切换时使用。当前仅 [候选表](Datas/__tables__.csv) 与 [_lab](_lab/) 的仿真逻辑生效。字段名为提案，和现有版本号、客户端清档版本各自独立。

## Luban 字段与发布路径

[独立配置](luban.conf) 使用 `server` 目标，生成文件只在临时目录。BP 均为万分比，整数，毫秒用服务器时间。旧玉系统已有 `tbchannel`，正式生成应改名如 `TbResonanceRule` 并放入独立命名空间，禁止覆盖该表。

| 表与字段 | 类型、单位与使用者 |
|---|---|
| [channel.csv](Datas/channel.csv) · `id, threshold, act, guard, maxCasters, openMs` | 均 int，单行 1。依次为候选规则版本、队伍值上限 100、独立行动 +8、每轮首次护卫 +8、每队最多 1 人、单次入阵演出 320 ms。守护灵不计名额 |
| [medium.csv](Datas/medium.csv) · `id, name, ultimate, fx, role` | 正 int 侠客 ID 作键，其余 string。10034、江听澜、万川归海、river、ranged。river 为试验标识，正式表现键与制作方统一。职业用通灵师表成员关系，不能把现有远近判定的 role 改成未知枚举 |
| `hp, rage, speed, normal, damage, beats` | 气血、初怒、速度、段数均 int，普攻与绝招每段倍率为 double。首版不授护卫，三项 scale 各 100%。试验按公共常量 180 / 110 计算，发布后读公共表与修正，不能再乘一遍 |
| `passive, effect, condition, initial, gain` | 被动名、效果键、条件键为 string，初势与每次积势为 int。听涛 / block / incomingUltimate / 35 / 45，正式 passive 的 threshold 为 0，hint 为「受到绝招」 |
| `field, seat, shieldBP, roundCapBP, duelCapBP` | 阵名 string，其他 int。显示号 1 对应下标 5。单次 800 BP、PvE 累计 1600 BP，论剑累计 800 BP。按最大血量向下取整，实发量取单次值与余下限额的较小者 |
| [spread.csv](Datas/spread.csv) · `id, totalBP, primaryBP` | 均 int。id 必须连续覆盖 1–5 个存活敌人，总额相对单人基数，主额相对本招总额。单人固定 10000 / 10000。缺行、重复、超预算或无副目标份额均拒绝 |

- 首版原型只允许一个 ID，`MediumRules` 向私有规则加一行，遇到同号会停止。正式发布只保留一份数值源。把人物字段分别归入 [skill](../../../configs/jade/Datas/skill.csv)、[scale](../../../configs/pvp/Datas/scale.csv) 和 [passive](../../../configs/pvp/Datas/passive.csv)，通灵表只引用侠客、阵 ID、效果键、数值与使用的群攻曲线。多角色扩展用 `curveID + targetCount` 唯一索引，另设 `gainTrigger` 和 `fieldEffect` 枚举，不靠名字分支。
- 启动检查配置引用、阈值、作用范围、阵位映射、BP、生命、最大段数、守护额外积势上限和 ID 唯一。新职业不能只加一行池。[loadFive](../../../internal/jade/five_rules.go) 校验名单、技能、段数、发布状态、被动。[roster.Validate](../../../internal/roster/tables.go) 校验池与名单一致。复核共享名册映射、塔防隔离和客户端注册，10009 巫青篆保留原样。未准备好时隐藏整套新局入口。正式调整先生成双端并检查 JSON、资源索引、文本、字体及角色序列帧。
- 规则、版本、数值、队伍与装备触发状态随开局冻结。生产增加 `ruleset`、`reportVersion`、规则摘要和资源版本，区分旧战斗、山海历史快照版本、客户端进度版本。摘要包含新增表和模式覆盖项。服务端禁用未知枚举，旧房不在恢复时套用新表。

## 服务端事件顺序

建议为新规则建独立的自动入口，复用 [battle.go](../../../internal/pvp/battle.go)、[passive.go](../../../internal/pvp/passive.go)、[encounter.go](../../../internal/pvp/encounter.go) 的选敌、单击、被动和终局判定。复用 `ResolveDuel` 的带符号练度与装备适配，困难用 `WithGrowth` 和 `ResolveEquippedStory`，深渊用 `SimulateFive`。不持久化逐轮空指令。overlay 的空参数仅用于进入既有函数。

1. **建局。** 服务端在事务内核验归属、模式、版本、阵位与请求号，冻结出战五人、守护灵、星级、魂玉、关卡、敌手、同速优先权和模式规则。持久化每队 `{value,cap,caster,field,state,openedAt,guardPaid,grantedThisRound}`。状态为无师、积累、已满待开或已开，开阵 ID 唯一。无师用空阵主，仍保留数值。旧的 `Mana`、`Spirits` 与 `Meter` 不作同名迁移。
2. **轮初。** 清上一轮的限时盾、授盾额度、护卫次数与奖励标志，再处理关卡轮初事件、控制到期与待开检查。记录轮初快照、排队和优先方。深渊旧 `Encounter` 没有每轮清盾路径，必须补齐，且不得抹掉山海新轮刚施加的盾。已锁队列的中途速度变化默认下轮生效。
3. **行动。** 跳过未能行动者，按签名 ID 选主目标，标记实际拦截。出手时判怒，冻结阵是否已开、主副目标、各目标防御前状态、阵位和技能类型。群攻只调用一次攻击侧技能和装备，用同一 `castId` 表示所有接触。副目标各自走防御判定和直击。旧被动历史的 `actionOf` 只看一次主行动，查询「我是否刚被打过」则查看各接触的目标与实扣。山海受伤同伴按目标去重，统计绝招次数按行动去重。
4. **命中。** 先算每个目标的整招总额，再按累计差分得到逐段伤害。首个有效段回怒一次，先消耗盾再扣血。建议按到期轮、获得事件号依序消费盾层，分别记录来源。每段主目标直击后紧跟同刻墨影，主目标固定追击与合招随后，副目标不触发装备递归。击退即停该人的剩余段，复生不重占本招目标。所有影响开阵资格的死亡、解除与复生先结清。
5. **行动尾。** 已开阵的绝招按剩余额度发盾。双方同一拍结算独立出手与实际护卫贡献，钳位后写出明细。团灭先结束，禁止给已结束的战斗追加开阵。否则检查双方待开，记录触发者与阵主，统一激活后按优先席插播，下一行动时间顺延。插阵没有伤害、怒气、装备和潮甲回调，也不单独占轮。
6. **结局。** 20 轮为顶，论剑和山海先比人数、再用整数交叉相乘比较剩余总血比例，相等为和。深渊只有击杀才胜。结局和奖励按原业务事务提交，回执重试只返回同一场。再战、推演都从各自开局重置装备冷却、连击历史与通灵值，战报重播只读。

## 客户端战报契约（拟定）

旧 [DuelService](../../../../ta/assets/scripts/app/module/pve/DuelService.ts) 要求非空 skills、两条 orders、单目标非重叠攻击，不能把开阵塞成零伤普攻。建议新报告 `reportVersion=2` 用单独的类型、解析与校验器。以下均为公开结果，未锁阵容、权重、私有装备触发器与内部随机种子不得提前下发。

| 记录 | 必需内容与回放规则 |
|---|---|
| 报告头和轮快照 | `battleId, ruleset, reportVersion, mode, priority, roundLimit, round, units, teams, queue, durationMs, playbackMs`。单位 ID 保留正负席位，同名对阵不按名字归并。两队状态含通灵值、阵主、激活与有效盾层 |
| 公共事件头 | `seq, round, at, end, type, side, castId`。seq 全局单调且同刻以序号排序。记录 `clock` 区分轮内与全局毫秒，或统一为全局并附轮偏移。行动尾附属事件可等于上一条 end，禁止负时长或越界 |
| `cast` | `actor, kind, primary, rageBefore, rageAfter, targets[]`。每个目标有 `id, guard, immune, dodge, block, crit, meterAfter, hits[]`。每击含 `at, order, target, kind, fx, pieces, damage, absorbed, hp, rage, shieldAfter`。另列施法者积势、加势来源与可选 tide。每目标分段可并行，不重复播施法、停顿或音效。分支按实际命中时间、段序与显示号归并 |
| `resonance` | 每方 `before, sources[{kind,actor,amount}], after, state, reason`。示例按 +8 记来源，96 封到 100 时实际增加 4，不能把超额留给下一阵 |
| `fieldOpen` | `fieldId, caster, triggerActor, causeSeq, activatedAt, end, duration=untilEnd`。同一边界双开共享激活时刻，演出依序。仅此事件点亮全队法阵。待开状态显示阻塞原因，不能客户端自行点亮 |
| `shield`、`expire`、`status`、`finish` | 盾事件给 `sourceField, sourceCast, target, grant, shieldAfter, expiresRound`。吸收、过期与死亡清除分别可追溯。控制与复生给状态后值。终局给 winner、reason 与服务器结算标识 |

寒江 a 顾组第三轮的示意事件如下，时间沿用猎首绝对毫秒。这里省略其余伤害段，不能当作完整接口夹具。

```json
[
  {"seq":31,"type":"cast","round":3,"at":7440,"end":8490,"castId":13,"actor":10007,"kind":"ultimate","primary":-1},
  {"seq":32,"type":"resonance","at":8490,"side":0,"before":96,"sources":[{"kind":"action","actor":10007,"amount":8}],"after":100},
  {"seq":33,"type":"fieldOpen","at":8490,"end":8810,"side":0,"caster":10034,"triggerActor":10007,"causeSeq":32,"fieldId":"returnTide","activatedAt":8490,"duration":"untilEnd"},
  {"seq":34,"type":"cast","round":3,"at":8810,"end":9860,"castId":14,"actor":10001,"kind":"ultimate","primary":-1},
  {"seq":35,"type":"shield","at":9860,"sourceField":"returnTide","sourceCast":14,"target":10002,"grant":160,"shieldAfter":160,"expiresRound":3},
  {"seq":36,"type":"cast","round":3,"at":9860,"end":10910,"castId":15,"actor":-1,"kind":"ultimate","primary":10002}
]
```

战报按服务器后值播放，不从帧、飘字或客户端表反推。每招只计一次绝招停顿，320 ms 开阵只加一次，`playbackMs` 不能重复计入已含在 duration 的开阵。纯序列帧独立于命中数。倒下保留队伍法阵，复生恢复脚下效果。读档或跳播先取快照再按 seq 追到书签，按 `battleId + seq` 防重复授盾、音效和亮阵。镜像只翻左右，不改签名和格号。退场释放法阵和角色节点。

## 取消四令后，保留哪些选择

| 链路 | 新局建议 | 必查入口与验收 |
|---|---|---|
| 真人约战、快配 | 用保存的五侠、格、守护和实装完成一次战前暗选。创房、入房或入队锁定本方，双方齐备才揭阵并自动结算。对手只看准备状态。移除每轮暗选、锁令、55/35 秒与连续两次超时负或和 | [pvp.go](../../../web/app/pvp.go)、[pvp_store.go](../../../web/app/pvp_store.go)、[arena_match.go](../../../web/app/arena_match.go)。保留约战候场 600 秒、快配 15 秒提示演练及 45 秒退出。队列到期不记败。断线不影响完整结算，身份与房间 ID 校验保持 |
| 再战 | 双方自然完局后邀请从整局播放预算结束计 12 秒，双同意后 15 秒暗调。允许原阵或互换一对已占格，另选守护。未提交方超时沿用原阵。禁止换人、临时改练度。下一局换首轮优先权 | [arena_runback.go](../../../web/app/arena_runback.go) 当前只加末轮预算，需改整局。保留 `FreshDuel`，`firstChange` 对比出手、开阵、盾与各目标。第一次结算须调用且只调用一次 `recordResult/offerRunback`，特别检查 `followRunback` 直接 INSERT 新房与重复轮询 |
| 普通与教学 | 玩家确认布阵后自动整局。敌方取消 `StoryOrder`，不再封存下一令。把原暂停选令改为轮前站位、首次拦截、96→100、首盾实扣四个播放书签。保留正常首通、助战和独立教学恢复 | [story.go](../../../web/app/story.go)、story_lesson.go、onboarding 的 lesson/goal、StoryTeaching。原 `wasPlaying` 过滤会漏掉同一请求内 start→done，改为在首次成功结算时记周胜。冷启动不能重发第二阵十帖 |
| 困难 | 自有五人、星级、装备与默认守护，冻结关卡难度。取消敌令和决策截止，保留独立成绩与奖励 | [jade_rematch.go](../../../web/app/jade_rematch.go)。去掉新局 Enemy、Deadline、Misses 及 advance 超时循环。连同普通关重测 50 阵。客户端 ShanhaiService、JadeRematchService 不能再要求新局 playing 带选令截止时间 |
| 深渊 | 保留自动、无守护灵、五侠对一神。通灵不会占潮甲动作，不能加速首领或触发第二次接力 | [five.go](../../../internal/jade/five.go)、[tide.go](../../../internal/jade/tide.go)。start 与 finish 仍分开，暂停、退出不发奖，按 battleId 去重。允许怒潮前击杀，不为演出拖长战斗 |
| 个人复练 | 仅本人有完整冻结开局的自然终局可以推演。把「改一道令」换为「改一处站位」，枚举 10 对交换及 20 次移动到空格，从开局重算。对比首差异轮、开阵顺序、实吸收、存活与结果。搜索未找到解时只展示威胁和范围，不承诺翻盘 | [story_practice.go](../../../web/app/story_practice.go)、[story_projection.go](../../../internal/pvp/story_projection.go)、[practice.csv](../../../configs/practice/Datas/practice.csv)。替换 rescueRounds 与 50 条印记中的旧令判据，不能仍用 `log.Auto` 否决自动战斗。减少后排人数须允许移空格。真实印记和推演印记分栏，未完局或快照缺失只读。绝不写正式结局、掉落或排名 |
| 日、周残局 | 7 题改为「接手前换一次存活者站位，自动走完剩余轮数」。保留击退阵主与存活目标。用冻结规则自动跑前序，保留上轮历史、当前血怒势盾、开阵状态与剩余预算。换位后重新核准护卫资格，不重领轮初效果，不移动已倒下者 | [story_puzzle.go](../../../internal/pvp/story_puzzle.go)、[puzzle.csv](../../../configs/practice/Datas/puzzle.csv)。去掉接手 mana、敌令和逐轮 play。每题穷举允许动作，至少一解一错、开局目标未达成且仍可达。日周各自存档，跨期重试原题，不记主线进度 |
| 三段演练 | 使用独立教学队。第一段选护卫格，第二段在同一前排下选快慢组合，第三段看敌方阵型选抢先或分路，首次提交后再揭对照。仅首答计任务，重试同题 | [drill.csv](../../../configs/arena/Datas/drill.csv)、mirror.csv、web/app/arena.go。将 `drillOrder` 和 hintSkill/target、allowed、enemySkill 换为方案 ID、预设阵与事件判据。保留镜像、演练与真人分离。同步改连败推荐 `lessonFor` |
| 周历练 | 保留原顺序与 ID。story 主线胜 3、hunt 猎首胜 3、practice 有效异阵复算 1、puzzle 解题 1、arena 首答演练或真人自然局完成确认 1。五选三，每项 3 帖和 2 片，第三项加 1 帖，共 10 帖和 6 片 | [weekly_task.csv](../../../configs/onboarding/Datas/weekly_task.csv)、[weekly.go](../../../web/app/weekly.go)。Weekly/Paid 按索引，不直接重排。上海时区周一重置，未分配片跨周。战报回看、无变化草稿、幂等重试和重复 followRunback 不多计。真人退出结算页与接受再战共用本人该局回执 |

### 十个直接依赖灵力或手令的阵

[stage.csv](../../../configs/story/Datas/stage.csv) 的界面号为 id + 1。下面是**未实测的替代提案**。试验仅停用这些分支，用于估算重调范围。新条件须提供轮前预告和战报依据，既能被无师队触发，也能靠阵容和速度应对。复用已有数值前须重定单位和限次。

| 阵号与键 | 旧依赖 | 建议替代和反制 |
|---|---|---|
| 10 嗔战 wrath | 点杀加阵主怒 | 每轮第二次以阵主为主目标时给其加怒一次，换路分散 |
| 15 潮生 spring | 留手回灵 | 上轮无人放绝招时，本轮给最低怒存活者回怒一次，调速错峰 |
| 17 吞灵 swallow | 周期吞灵换怒 | 周期从当前最高怒侠客转移固定怒气给阵主，抢先花怒 |
| 19 识令 repeat | 连续同令 | 同人连续两轮同一主目标实扣，阵主每轮首次获得怒气。护卫耗尽后改走其他路 |
| 21 食月 eclipse | 空灵减大招 | 指定轮、指定一路绝招减伤，预告后靠战前错路 |
| 23 大旱 drought | 限灵力上限 | 指定轮起普攻回怒下降，靠受击或快杀抢窗口 |
| 29 洞察 insight | 上轮点杀对象得盾 | 上轮被至少两人选为主目标且仍活的异兽取得轮初盾，分路或争取同轮收掉 |
| 36 征鼓 muster | 传功使全敌得怒 | 阵主存活时我方每轮首个绝招后给敌方加怒一次，先压阵主所在路 |
| 45 磬震 chime | 双绝招扣灵 | 上轮两个不同侠客放大则敌方本轮初给残血者盾。错峰或同轮击退 |
| 47 闻叱 summons | 追金钟或传功对象 | 拦截用尽后追上轮给队伍贡献最后一笔有效行动的存活侠客，若无则正常选敌。可用速度安排耐打尾手 |

同步核对 `story_effects.go` 的 open/reveal/prefer/damage、`story_validate.go` 参数白名单、`story_forecast.go` 的预告和占位符。移除新表 opening、drainPhase、finishHP、wardDivisor 等旧选令 AI 参数，保持旧快照原字段。其它 40 阵也要逐条重读 tip、hint、forecast 与客户端文案，尤其护卫改靶、借盾与减怒关。战报解读需要逐目标实扣依据，不能只取主目标。

## 切换与回退检查

1. **先服务端兼容。** 缺版本按旧协议，旧局与冻结棋谱继续用原指令、时钟和版本收尾。新局只允许支持新协议的客户端加入，按版本隔离快配、旧再战及保存中的题目。切换开关只影响新局。拒绝跨版本下令、重复锁阵、伪造对手、越权复练及客户端胜负上报。
2. **再接表现。** DuelRoom、DuelPages、DuelStage、DuelField、HuntPlayback、ShanhaiBattle、DuelPractice、StoryPracticeService、StoryNotebook 与教学页按版本分流，移除新局 OrderDrag、灵力条、等待选令和改令按钮。保留服务器时间、播放进度、阵容预览与草稿确认。667×375、844×390 两侧验证同名镜像、多段群攻、亮阵至结局、提前击杀、跳播和冷启动恢复。
3. **联调与验收。** 在独立预览双账号验证同请求并发、首次进入即完局、断线重登、次轮恢复、重复 finish、快配取消与跨期周任务。比对 MySQL 结果、请求回执与快照，检查重复入榜和补发。若回退只关闭新局创建，保留新版读档与回放。正式切版的版本升级及项目规定的一次性本机开发清档由主会话统筹，本试验无清档或服务操作。
