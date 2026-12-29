# 墨渡服务端接手与运行手册

**当前规则**　[蓄势天赋与商城](../configs/roster/README.md)、[六阵通灵](journey/medium-game.md)和[真人论剑暗选灵令](pvp.md)。重启、联调和构建均保留当前进度。

2026-12-26 · [双仓总目录、美术与技能制作](https://github.com/mltpig/taf-client/blob/main/docs/HANDOFF.md) · [本地入口与常用协议](../README.md) · [容器发布](../deploy/README.md)

## 目录

- [启动与定位](#启动与定位)
- [关卡、技能和模式边界](#关卡技能和模式边界)
- [数据生成与回归](#数据生成与回归)
- [接口和存档](#接口和存档)
- [重构清档](#重构清档)
- [临时库与常驻库](#临时库与常驻库)
- [发布核对](#发布核对)

## 启动与定位

客户端仓库 taf-client 放在 `../ta`，当前仓库 taf-server 命名为 `due-server`。做服务端单测只需 Go 1.25+ 和已提交的生成表。联调另需 Docker Compose、Make 和 OpenSSL。

```sh
git status -sb
make test
go vet ./...
make integration
```

交互开发用 `make run`，另一终端执行 `curl -fsS http://127.0.0.1:18080/healthz`，返回 `{"ok":true}` 表示 MySQL、Redis 均可用。`make stop` 停止本机服务并保留开发卷。浏览器、双账号、断线和首周测试按 [客户端联调步骤](https://github.com/mltpig/taf-client/blob/main/docs/HANDOFF.md#联调与清理) 执行，勿让测试脚本连接线上。

| 目的 | 先读 | 接下来 |
|---|---|---|
| 新增路由或定位 4xx | [进程入口](../web/main.go)、[路由和请求封装](../web/app/server.go)、[鉴权](../web/app/auth.go) | 在同域 handler 校验输入与归属。联动客户端 CloudCommand 和对应 Service，补接口文档、拒绝路径与重试测试 |
| 调整伤害或回放 | [读表](../internal/pvp/rules.go)、[回合计算](../internal/pvp/battle.go)、[被动](../internal/pvp/passive.go) | 分清普通关卡、竞技对战、单首领。输出逐击对照，测试旧战报与首次开局 |
| 查跨玩法流程 | [首周索引](journey/README.md)、[真实 HTTP 用例](../test/journey/README.md)、[阵容预览](journey/formation.md) | 分清阵容草稿与正式保存。跨模式复制只取玩家自己的兼容字段 |
| 查账号或数据异常 | [建表入口](../internal/store/store.go)、[快照](../web/app/snapshot_cache.go)、[双写说明](story.md) | 先查 MySQL 提交与请求回执，再查缓存摘要、积压和重试日志 |
| 改聊天、礼品、排行 | [聊天](../web/app/chat.go)、[推送](../web/app/chat_live.go)、[兑换](../web/app/gifts.go)、[榜单](../web/app/rank.go) | 回归多实例推送、票据重放、限频、重复领取和最佳成绩，附带运行 `make integration` |

## 关卡、技能和模式边界

| 模式 | 逻辑入口与源表 | 容易混淆的规则 |
|---|---|---|
| [侠客收集](../configs/roster/README.md) | `web/app/roster*.go`、`internal/roster`、`configs/roster` 与周任务表 | 初始五人含江听澜，建档赠 50 帖，首签一名新人，第二阵首通另赠十帖，六星封顶。真人论剑、深渊和困难再战按各自的五名自有侠客、修炼、天赋及魂玉计算 |
| [山海](story.md) | `web/app/story*.go`，`internal/pvp/story*.go`，[story](../configs/story/README.md) | 普通五对五，[自有侠客带入修炼与魂玉](journey/story-growth.md)，临时助战使用基础属性。stage 为 0–49，界面第 1–50 阵。冻结的 V1 兼容表仍为 0–29。异兽战报 ID 为 `-1-id`。关卡首兽是阵主，按阵容自动战斗 |
| [教学](../configs/onboarding/README.md)、[复练](../configs/practice/README.md) | `internal/onboarding`，`story_lesson.go`，`story_practice*.go`，`story_puzzle.go` | practice 表按界面阵号从 1 开始。新主线取消停表教学，战报只读。每日、每周残局继续使用各自的手令题目 |
| [困难再战](journey/rematch.md) | `web/app/jade_rematch*.go`、`internal/pvp/rematch*.go`、`story/Datas/rematch.csv` | 独立成绩。前 30 阵每六阵一档，后 20 阵每五阵一档。气血和威力百分比见再战表，只影响新开的困难局 |
| [五人猎首](jade.md) | `web/app/jade*.go`、`internal/jade/five*.go`、`internal/pvp/encounter.go`、[abyss](../configs/abyss/README.md) | 五侠对一神，有点睛，无灵令和守护。协议 region 从 0 开始，boss.csv 从 1 开始。四人战术和旧版[平衡报告](jade-balance.md)仅供兼容性排查 |
| [论剑](pvp.md) | `web/app/pvp*.go`、`arena*.go`、`internal/arena`、[pvp](../configs/pvp/README.md) | 真人房号只用于加入。后续传 room.id，按 round 推进。双方暗锁灵令，齐令或到期揭令。缺席自动留手，不判负。快配排队的 45 秒单独计算 |

**技能评审顺序**　先确定作用范围。公共技能看 `configs/jade/Datas/skill.csv`，个体修正看 `configs/pvp/Datas/scale.csv`，系统常量看 `rule.csv`，护卫与显示号看 `formation.csv`，被动和通灵看 `passive.csv` 与 `spirit.csv`。单独调深渊首领应优先改 `configs/abyss/Datas/boss.csv`。英雄技能与竞技修正会被多个模式读取。

1. `Rules.reveal` 同时处理双方指令。初始灵力 3，上限 5，每轮恢复 1。点杀、金钟、镇魂、传功分别耗 2、2、1、2。留手仍然出手。速度优先，跨队同速逐轮交替，同队同速用显示编号。
2. `target` 处理护卫和同路目标。显示 1 号位对应格下标 5。符合资格的前卫每回合拦截前两次常规选敌，减伤 30%。点杀绕开护卫。金钟可抵消同一人的点杀或镇魂，另有当轮 500 盾。
3. `strike` 在出手时判怒气。普攻回 40，每次绝技扣 100 怒并保留余怒，200 怒可连续两轮施放，受击回怒按整招计算。条件被动积势到 100 触发，保留余势。格挡减伤 40%，暴击总倍率 150%。`damage` 组合倍率后取整，逐击按累计差分拆，盾先于气血。不能把浮点取整提前或按动画格重算伤害。
4. 首先对照 `Attack.Hits` 的时间、伤害、吸收、血量、怒气，再看客户端表现。普通回合上限 20，未分胜负先比存活数，再比剩余总血占开局总血比例。服务端修改需检查同名镜像、提前击退、旧局快照、暂停恢复和双方视角。

## 数据生成与回归

源表在 `configs/<模块>/Datas`，表注册看 `__tables__.csv`。已提交的 JSON 随 Go 编译嵌入。安装工具只在没有现成 Luban 时运行一次，使用独立空目录并保留路径。可用现成的 `DOTNET` 和 `LUBAN_DLL` 替代。详见 [Luban 设置](../configs/jade/README.md)。

```sh
export LUBAN_HOME="$HOME/.local/share/taf-luban"
sh scripts/setup-jade-luban.sh
```

`jade` 写 `internal/jade/luban`，加 `--client` 同步客户端表。`abyss` 写同目录的 tbhunt。`pvp、story、practice` 共用 `internal/pvp/luban`。`arena` 和 `onboarding` 分别写各自的 luban 子目录。不要整目录替换。例子为 `sh scripts/generate-story.sh` 和 `sh scripts/generate-jade.sh --client`。反向复制六张手写表用 `sh scripts/sync-jade.sh`，先检查双方 diff。校验命令只比对产物。

```sh
sh scripts/generate-jade.sh --client --check
for module in roster pvp story practice abyss arena onboarding; do
    sh "scripts/generate-$module.sh" --check || exit 1
done
go run ./docs/journey/baseline.go
go test -count=1 ./internal/pvp -run '^TestStory(Migration|Routes)$'
go test -count=1 ./internal/jade -run 'TestFive|TestHuntBalance|TestJourneyRematchRoutes'
go run ./scripts/pvp-balance.go -quick
```

- **普通关基准**　默认队独立开局，全留手、点阵主、点最低血分别 12、19、18 胜。第 9 阵首次留手失利。对照[调后记录](journey/after.md)及双路线，不覆盖 [before.md](journey/before.md)、v1 表或迁移夹具。客户端 `node test/shanhai-server.cjs` 可复验 150 局 1,428 轮历史一致性。
- **深渊与竞技**　五人难度表按每区每档 200 队、两种初始先手对照 0/2/4/6 件。分开记录裸装、推荐队和极端站位。论剑先做镜像和先手互换，再用 `go run ./scripts/pvp-balance.go -compare` 观察被动分布。模拟胜场不能直接解释为线上胜率。
- **专项测试**　`sh scripts/test-pvp.sh`、`sh scripts/test-onboarding.sh`、`sh scripts/test-practice.sh` 各开临时数据库，可串行跑。全包竞态用 `GOFLAGS=-race make integration`。未设置测试数据库时，普通 Go 单测会跳过部分接口用例。

## 接口和存档

[账号登录](../README.md#客户端协议)首次提交时创建 UID。账号长度由 [account.csv](../configs/account/Datas/account.csv) 配置。修改后用 `sh scripts/generate-account.sh --client` 生成，追加 `--check` 可核对客户端与服务端。

HTTP 前缀 `/api/v1`，POST JSON。除登录外携带 Bearer。免密登录账号、游客密钥、token、聊天票据和未揭令不得进入日志、测试夹具或 Git。聊天用一次性票据连接 `/api/v1/chat/ws`。查看版本与状态用 `profile`，复制阵容用只读 `formation/preview`。

- 写入沿用各路由的请求号、版本和归属校验。网络重试保留原请求号和原参数。冲突时刷新档案后重新决策。`jade/finish` 以 battleId 结算去重，首胜补件有账号级唯一性。不能把客户端上报的胜负或掉落当作结算依据。
- `internal/store/store.go` 启动时执行 schema、pvp、story、jade_rematch、roster 五份 SQL。新增表注意幂等。已有表加列要设计可重跑的迁移，建表语句本身不会补列。测试空库和升级库，保留旧战报读取路径。
- 玩家、共享房间、业务快照、回执和 `snapshot_outbox` 按事务边界落 MySQL。提交后发布 Redis，失败由 `RunSnapshotRepair` 每 3 秒重试，每批至多 16 键。查积压用 `SELECT COUNT(*), MIN(queued_at) FROM snapshot_outbox`。缓存摘要不符回源 MySQL。定位故障时先查 `/healthz` 和服务日志，避免通过清卷重置状态。

## 重构清档

本项目玩法重构时，清理本机开发环境的老账号和全部关联数据。以五名初始侠客和 50 张招募帖重新开始，取消老号继承和补偿。每次重构切换只执行一次，禁止挂入常规启动、构建或健康检查。普通重启不重复执行。

1. 停止本仓本地 API，确保无人写库，保留本地 MySQL 和 Redis 运行。若之前执行过 `make stop`，先用 `make db`。只处理本仓根目录 compose.yaml 的本机 `taf` 项目，保持独立预览和部署环境不变。
2. 运行 `python3 scripts/reset-local-accounts.py` 查看逐表计数。核对数据归属与表清单。新增玩家表须纳入[清档脚本](../scripts/reset-local-accounts.py)。脚本拒绝未知表与远程 Docker。
3. 执行 `make reset-local-accounts`。这一步会永久删除本机旧账号、会话、对战、阵容、积累资产、奖励回执、聊天、榜单和快照待写记录，清理 Redis 的 `taf:*` 键。保留表结构和礼品码定义。再次执行只读计数，确认账号表和玩法表为零。
4. 同步递增客户端 `ProgressReset.ts` 的清档版本。用隔离预览库验证同名账号重建、五名自有侠客含江听澜、50 帖、未签到、旧离线存档失效、二次启动可继续。记录清档范围、前后行数和结果。线上发布与清档需有明确的环境授权。

## 临时库与常驻库

| Compose 项目 | 识别方式 | 收尾 |
|---|---|---|
| 本机 `taf` | 本仓根 compose.yaml，默认 MySQL 13306、Redis 16379 | `make stop`，保留 `taf_mysql-data` |
| 集成、专项和预览 | 随机后缀，常见 `taf-test-*`、`taf-pvp-*`。客户端预览在终端显示 Session、项目名和两个本地网址 | 前台按 Ctrl+C，等脚本退出。异常残留按下方操作 |
| 部署 `taf-server` | 服务器 `/opt/taf-server`，独立 .env，容器 mysql、redis、api | 保留 `taf-server_mysql-data`。不执行带卷删除的命令 |

异常清理先用 `docker context show` 和 `docker compose ls -a` 确认当前 Docker 主机、项目名和配置路径。核对进程和端口，先停止相应预览脚本。以下示例仅接受客户端预览的 16 位随机后缀，并核实工作目录。一次处理一个已确认废弃的项目。

```sh
# 在 due-server 根目录执行，先设置 PREVIEW 为日志里的完整项目名
(
  set -eu
  : "${PREVIEW:?请指定需要清理的预览项目}"
  printf '%s\n' "$PREVIEW" | grep -Eq '^taf-pvp-[0-9a-f]{16}$'
  cwd=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project.working_dir"}}' "${PREVIEW}-mysql-1")
  test "$cwd" = "$(pwd -P)"
  docker compose -f compose.yaml -p "$PREVIEW" down --volumes
  docker compose ls -a
  docker volume ls --filter "label=com.docker.compose.project=$PREVIEW"
)
```

## 发布核对

先验证双仓提交和数据表，备份数据库、.env 与当前可回退构建。使用 [deploy 说明](../deploy/README.md) 交叉编译 Linux amd64，更新服务器构建上下文。发布客户端时配置 API 与允许的浏览器来源，默认本机端口不会自动切到公网。检查 `docker compose ps`、`/healthz`、登录校时、旧局恢复、新局、聊天连接与 MySQL 持久化。失败时先定位日志与迁移兼容性，再按备份恢复对应版本。Git 推送不会自动把本地二进制上传到主机。
