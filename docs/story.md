# 山海破阵与回合制存档

[新手与首周开发约定、基准和任务索引](journey/README.md)

主线破阵、[约战](pvp.md)、[深渊和魂玉](jade.md)共用账号，分别管理阵容。主线沿用约战的 5v5、速度、护卫、怒气和[六阵通灵规则](journey/medium-game.md)。新局按阵容自动推进，下文教学停表、改令复练和超时判负仅针对历史规则。[Luban 关卡表](../configs/story/Datas/stage.csv)定义五十阵及各自的难度和提示，[异兽表](../configs/story/Datas/beast.csv)配置招式与被动。[战斗机制](../internal/pvp/story_effects.go)按机制键处理阵法效果，[战斗模块](../internal/pvp/story.go)控制异兽。服务器只接收玩家意图，计算每次命中、胜负、解锁和最佳回合数。登录不导入客户端旧成绩。

[破阵养成路线与十四种破招](journey/story-growth.md)记录普通与困难的实测样例。普通新局使用主线阵容，按上阵的自有侠客冻结修炼和已穿魂玉，助战使用基础属性。服务端只读装备记录，未进入点睛也能开战。客户端收到 `room.equipped=true` 时可展示我方追击与合招，私有装备配置不随响应下发。中途换装、修炼仅影响下一场。既有战局沿用原有规则。

### 配置和开局快照

在服务端根目录按[配表说明](../configs/story/README.md)设置 `LUBAN_HOME`。修改 CSV 后重新生成，编译前用 `--check` 校验。独立样本按原口径运行三种策略，双路线测试另核对主动指令、胜负、回合和生还。保留[调前记录](journey/before.md)，[三阶段对照](journey/after.md)可重复生成。

```sh
sh scripts/generate-story.sh
sh scripts/generate-story.sh --check
sh scripts/generate-practice.sh
sh scripts/generate-practice.sh --check
go run ./docs/journey/baseline.go
STORY_REPORT="$PWD/docs/journey/after.md" go test -count=1 -v ./internal/pvp -run '^TestStory(Migration|Routes)$'
```

新局调用 `rules.ForStory(stage)` 固定当前一阵、五只异兽、敌令偏好、提示和机制参数，并将返回值随对局私存。重连调用 `RestoreStory`，原存档缺少 `Rules.Story` 时使用 [V1 兼容表](../configs/story/Datas/v1/)，未知版本或关号不符时报错。复算使用开局规则，轮初效果不会在恢复时重放。进行中的关卡说明也取自该快照。可选的 `room.forecast` 只描述当前公开阵面和已揭历史，自动战斗把同一提示写入 `room.battle.rounds[].forecast`，客户端按播放到的回合展示。阵法说明页仍可查看完整提示。

### 异兽绝招与多目标战报

普通和困难新局的 `stages[].beastSkills` 与 `foes` 按位对应。每项公开 `name`、`hint` 和含主目标的最大人数 `targets`。异兽满怒时，同一份说明随 `rounds[].actions[].beast` 下发。旧对局缺失该字段时按原战报播放。技能参数见[技能表说明](../configs/story/README.md#异兽绝招)。

一招占一次行动。护卫拦截后，`action.target` 和 `action.events[0].target` 标识实际主目标。所有目标共享起止时间，各自保留防御标记和逐段命中，同时写入本轮的扁平 `events`。击退后只截断该目标的后续段数。客户端按最长的受击序列播放一次施法，并逐目标表现每段。

整招结算时 `changes` 记录实际变化，来源为施法异兽。回血、加盾、回怒、减怒分别为 `beastHeal`、`beastWard`、`beastRage`、`beastDrain`。减怒为负值，吸取拆为减怒和回怒两条。最终状态取 `after`，无需按命中段数重复叠加。

### 升级到五十阵

历史三十阵的编号和 V1 兼容表保持原样。第 31 阵起使用相同的 V2 开局快照，不需要 SQL 迁移。已有 30 条首通成绩的账号可以直接选择第 31 阵（`stage=30`），原先选中的应龙关卡仍可重打。第 50 阵通关后 `best` 长度为 50，选中关卡停在 49。重打只保留更少的回合数。服务端用 `go:embed` 打包主线、复练和带玉再战配置，更新时要重编服务并配套发布能显示全部 50 位阵主的客户端。

## 主线接口

向 `/api/v1/story/` 下的路径发送 JSON POST，使用登录颁发的 Bearer 令牌。所有写操作都带上最近一次读取的 `rev`、本次唯一的 `requestId`。请求编号使用 16 至 64 个字母、数字、下划线或短横线。相同操作重试使用原编号和原参数，返回最新存档。相同编号改传其他参数或使用过期版本时返回 409。重新获取档案后再操作。

| 路径 | 额外字段 | 结果 |
| --- | --- | --- |
| `profile` | 空对象，无需版本和请求编号 | 获取当前档案，恢复上次进度 |
| `select` | `stage` | 选择已解锁的副本。第 1 关传 0，第 50 关传 49 |
| `save` | `team`、`cells`、`spirit` | 保存五名侠客、五个不重复的九宫格位置和通灵守护 |
| `start` | `stage` | 使用已保存的阵容进入关卡。上一场结束后可重试或进入下一关 |
| `order` | `id`、`round`、`skill`、`target` | 本场编号、从 1 开始的回合号，后两项传 0，服务器结算一轮 |
| `ack` | `id` | 结束当前教学停表，保留这一步的提示，按剩余决策时间启动倒计时 |
| `skip` | 房内传 `id`，首页省略 | 跳过该账号的后续新手教学和首胜分流。如正在停表则恢复倒计时 |
| `leave` | `id` | 撤出当前对局或关闭已结算的战报，保留已获得的进度 |

响应的 `data` 含服务器毫秒时间、版本、阵容、选中关卡、已通关的连续成绩数组 `best`、规则、异兽名称和机制。存在 `room` 时可继续或查看结果。自动破阵每次请求推进一轮，离线时停留在已保存的轮次。旧手令房间才有封令和连续超时判负。胜利的战报和通关记录在同一笔事务保存，无客户端报胜或写分接口。

### 首六阵教学

[教学与目标源表](../configs/onboarding/Datas/)按已通过阵数、所选关卡与当前房间筛选 `goal`。布阵危险格 `danger` 使用格下标，站位显示编号由 `rules.numbers` 转换。第一阵首胜的 `arrangeNext` 允许先预览下一阵格位。首胜分流 `detour.entry` 仅在对应战报有效，先 `leave` 再进入点睛或演练，主线仍可直接开下一关。

只有前两阵的首次教学点可出现 `room.lesson.paused=true`。此时 `deadline=0` 且 `remainingMs` 为冻结的决策毫秒数。允许直接下令、确认、跳过、撤退。重登保持原步骤，撤退后已出现的单次教学不再停表。未带教学快照的历史对局保留原时限。仅第一阵第二轮教学可在 `lesson.preview` 显示已经锁定且匹配配置的传功令。其他暗令一律待揭令后读取。`lessonNote` 指向已揭示回合，具体伤害、吸收与气血取自对应事件。详见[验收日志](../../ta/docs/modu/journey/01-onboarding.md)。

### 已揭令复练、战术印记与山海残局

完整败局的 `room.review.rescueRound` 可指向一个可逆转的回合，省略代表未找到。已正常结算的本人战报提交试令后，`comparison.result` 和 `comparison.projection` 返回原局与推演终局，具体规则见[改令推演](journey/turn.md)。

复练沿用登录和请求回执，版本以所读战报或残局为准。结算的 `room.review` 提供回合号、攻击下标、可选印记与首次达成轮。缺失时仍可看原战报。第一个回合是 1，攻击下标从 0 起算。

| POST 路径 | 请求 | 行为 |
| --- | --- | --- |
| `notebook` | `{}` | 逐阵返回最近的已结算战报 `id`、归档 `rev`、`stage`，以及可选的首次实战与复练凭据 `official`、`trial` |
| `practice` | `id, rev, round`，改令另加 `requestId, skill, target` | 只读本人已揭令历史。还原成功时返回轮前 `before`、灵力、技能、站位号、原轮 `original` 和可选 `trial`。各轮含逐击 `log`、拦截前目标 `protected` 和达成依据 `seal`。无法还原时读取返回 `readOnly, log, skills`，改令返回 409 |
| `puzzle` | `mode` 选 `daily` 或 `weekly`，`action` 选 `profile`、`order`、`restart` 或 `current` | 读取返回本期或上次未切换的 `puzzle`、独立 `rev`、可否切题 `newPeriod` 和本期成功首令 `openers`。除读取外均带 `puzzle.key` 对应的 `key`、`rev`、`requestId`，下令还需 `round, skill, target` |

复练从开局私有快照和双方已揭令历史重建，使用原令逐轮核对，固定对方当轮指令。拒绝越权、未来轮和过期战报（409），拒绝非法目标或灵力不足（400）。不会追赶正式计时，也不触发正式结算。每阵只保留最近的已结算对局和两类首次证据。印记不发奖、不加属性。残局通过 `done` 和 `won` 判断题目完成情况，`opening` 为接手轮，`battle.rounds` 从玩家第一道令开始，`previous` 只提供已揭示的前一轮。跨期 `restart` 仍重开原题，明确提交 `current` 才换新题。见[源表与验证](../configs/practice/README.md)和[客户端验收日志](../../ta/docs/modu/journey/03-replay.md)。

## MySQL 和 Redis

启动时自动创建[主线表](../internal/store/story.sql)、[约战与待写表](../internal/store/pvp.sql)和[养成表](../internal/store/schema.sql)。主线存档按账号保留当前对局，查看完战报离场后释放当前对局。约战、深渊和主线互不覆盖。

| 数据 | MySQL | Redis |
| --- | --- | --- |
| 主线阵容、关卡、成绩、当前对局 | `story_profiles` | `taf:story:<uid>:profile` |
| 逐阵归档与首次印记 | `story_reports`、`story_marks` | 只读 MySQL |
| 今日与本周残局 | `story_puzzles` | `taf:story:<uid>:puzzle:<mode>` |
| 约战阵容与房间 | `pvp_profiles`、`pvp_rooms` | `taf:pvp:<uid>:profile`、`taf:pvp:room:<id>` |
| 魂玉、深渊阵容及进度 | `jade_profiles` | `taf:jade:<uid>:profile` |
| 战报、预生成奖励与领取状态 | `jade_battles` | `taf:jade:<uid>:battle:<id>`、`taf:jade:<uid>:settlement:<id>` |

[双写实现](../web/app/snapshot_cache.go)在 MySQL 事务中锁定玩家记录。涉及共享对局还会锁定房间。业务数据、请求回执和 `snapshot_outbox` 中的待写内容一起提交。提交成功后立即向 Redis 发布，缓存有效期 30 分钟。发布失败时 MySQL 仍持有待写内容，同一键只保留最新版本。后台每 3 秒重试，每批最多 16 个键。缓存服务恢复后无需客户端再次请求即可补写。

读取时服务端先从 MySQL 获取有效摘要或版本。缓存丢失、内容过期或校验不符时，从 MySQL 回读并刷新缓存。Redis 网络中断时主线、约战和养成可继续使用 MySQL。MySQL 不可用时操作失败，不允许只写缓存或接受客户端结算。检查积压可运行 `SELECT COUNT(*), MIN(queued_at) FROM snapshot_outbox`。不要将含有未揭灵令或未领取奖励的私有快照直接返回给客户端。

## 验证

运行 `GOFLAGS=-race make integration`，在独立 MySQL 和 Redis 上执行[主线 API 测试](../web/app/story_test.go)、[缓存故障测试](../web/app/snapshot_cache_test.go)和完整服务端测试。运行 `go test ./internal/pvp` 可单独检查副本和约战结算。
