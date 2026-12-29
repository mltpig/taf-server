# 定向培养与每周历练

本轮收集成长接入五选三历练。玩家在现有任务里攒自选碎片，抽卡自选整卡可以继续用来扩充阵容。分配后还需修炼，侠客成长才会进入[普通破阵](story-growth.md)、深渊、困难再战和真人论剑。塔防不消费也不发放这类碎片。

## 领取路径

1. 完成主线三胜、深渊三胜、主线通灵开阵一次、解开一次残局、作答一段演练或完成论剑这五类中的任意三类。演练与论剑共用一类。
2. 每完成一类，结算自动记入 3 张招募帖和 2 片自选碎片，第三类另得 1 帖。合计每周最多 10 帖、6 片。可一项完成就领，不必等三项。
3. 在「任务 → 分配自选碎片」中选择自己已经招募的侠客。可领一片或全部，剩一片时只显示一个领取按钮。返回、取消、换页均不消耗余额。满星侠客会提示余片兑换，未拥有者和临时助战不会出现在候选中。
4. 确认分配后自动回到该侠客详情，领取的同名碎片可用于单次或一键修炼。分配不会直接加星，也不会消耗心愿或招募帖。

每周一北京时间零点只重置周任务进度、完成标识与周上限。未分配碎片保存在账号中，跨周不会清零。按当前招募表估算，首通第二关后每周完成三类，每次心愿及本奖励均投入沈照红，30 抽自选始终留给其他侠客，最迟第 7 个完整领奖周可从一星升到六星。建档 50 帖、第二阵首通 10 帖和七周 70 帖共可获得 130 片心愿，另有 42 片自选，超过 160 片累计消耗。此为集中投入的保证进度，不计随机获取与额外赠送。

## 配表和协议

- [weekly_rule.csv](../../configs/onboarding/Datas/weekly_rule.csv) 的 trainingShards 决定每类碎片数，required 控制结算上限，bonus 为完成上限时的额外招募帖。每类目标和帖数在 [weekly_task.csv](../../configs/onboarding/Datas/weekly_task.csv)。编辑后用 `sh scripts/generate-onboarding.sh` 发布，再以 `--check` 对照。修改发放数量不影响已到账余额。
- 服务端 [applyWeekly](../../web/app/weekly.go) 在首次完成时同时写周任务标记与奖励。与现有周进度共用账号事务，重复提交、重放旧战报或已完成三项后继续挑战不会重复计奖。
- 鉴权读取 `POST /api/v1/roster/profile`，`weekRule.trainingShards` 表示完成一项所得，`profile.trainingShards` 为当前可分配总额，`profile.heroes[id].shards` 为同名碎片。沿用现有 JSON 账号快照与请求回执，无新增数据库表。
- `POST /api/v1/roster/action` 增加 assign，传入服务端最新 rev、唯一 requestId、已招募的 id 和正整数 count。成功时 results 返回 shard、目标 id 与本次转入数量，客户端显示回包的最新进度。无效目标编号、零片或负数拒绝为 400。未拥有、余额不足、过期版本或同一请求号更改参数为 409。重放原请求返回原回执和当前最新账号，不能回滚后续修炼。

## 验收

- 在服务端仓库设置 LUBAN_HOME，运行 `sh scripts/generate-onboarding.sh --check`。在独立 MySQL 下设置 TAF_TEST_ADDR、TAF_DB_PASSWORD 与 DUE_ETC 后运行 `go test -count=1 -race ./internal/onboarding ./internal/roster ./web/app -run '^(TestRoster|TestWeekly)'`。缺少 TAF_TEST_ADDR 会跳过数据库相关用例。
- 覆盖跨年周一、三项目上限、跨周留存、零值与负数配置、越权分配、超额请求、部分领取、同名碎片转修炼、真实演练重复结算与旧回执重放。此轮隔离 MySQL 竞争检测与配置对照均通过。
- [客户端](../../../ta/assets/scripts/app/module/pve/RosterPanel.ts) 运行 `npm run typecheck`。本地 Web Mobile 构建连接独立测试 API 后，运行 `PVP_BASE_PORT=19521 BRUSH_SIZE=667x375 node test/roster-web.cjs --via-tasks`，端口按实际服务调整。用例在新账号完成签到、首抽与修炼后答一题演练，通过触控分配一片、领取余量并修炼，重登核对结果。截图包含 weekly 与 assign。
