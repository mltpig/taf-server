# 跨玩法真实接口验收

[项目总验收](../../../ta/docs/modu/journey/acceptance.md) · [服务端约定](../../docs/journey/README.md) · [只读阵容](../../docs/journey/formation.md)

当前五人开局和自动战斗的测试见[招募与初始队伍](../../configs/roster/README.md)、[六阵通灵](../../docs/journey/medium-game.md)。在服务端仓库运行 `DUE_ETC="$PWD/etc" go test -count=1 ./internal/roster ./web/app -run '^TestRoster|^TestMedium|^TestAccountLoginAndIsolation'`。配置隔离测试库后可验证三种模式分别首次进入、首抽消费、重登和另开账号的余额。

## 真人论剑与双端验收

下列脚本会创建新账号并写入测试进度、结算和房间。仅用于本机一次性预览库。不会读取玩家的浏览器存档。测试期间不要让其他玩家或并行脚本进入同一匹配队列。示例使用 `PVP_BASE_PORT=19461` 启动的隔离预览。

在服务端仓库执行下列命令。需要 Python 3.10 以上。

```sh
python3 -B test/journey/duel.py http://127.0.0.1:19461 --timeout
```

检查五人开局、三段独立演练、匹配与取消、房号、身份隔离、双方暗锁与重登、灵力账目、反制、冷却、抢先队列、首场棋谱与两账号独立装备和成长。加 `--timeout` 等待真实排队超时和连续两次超时留手，检查迟到请求不会替下一轮下令。

演练使用真人论剑的四道灵令。第一段检查破阵的前两次集火，第二段对照留手和护心。第三段依次截脉白凝霜和江听澜，核对重试前后的暗选目标、抢势反制与先手，再让江听澜抢势，逐人核对群攻伤害。

在客户端仓库执行触屏测试。首个脚本从演练进入房号和快配，验证灵令提示、重试对照、重播和真人棋谱。加 `--runback` 检查快配再战的暗调、同速先手与灵力重置。招募用例覆盖修炼与魂玉配装、两轮同目标反制和第三轮抢势。拖动用例只读取静态资源，分别用触屏和鼠标操作四令。

```sh
PVP_BASE_PORT=19461 node test/arena-online.cjs
PVP_BASE_PORT=19461 node test/arena-online.cjs --runback
PVP_BASE_PORT=19461 node test/roster-duel-web.cjs
BRUSH_URL=http://127.0.0.1:19462/ node test/spirit-drag-web.cjs
```

## 历史手令版本

`journey-http.mjs` 保留三人开局和旧教学的验收条件，供比对历史版本使用。需要 Node.js 20 以上。

```sh
node test/journey/journey-http.mjs http://127.0.0.1:19461/api/v1 --full-pause --defer
```

脚本沿用同一个新号，另建一个身份做隔离验证。从三名初始侠客开始，第二阵后补签，验证十抽自选和修炼，随后对照深渊与困难再战的实际气血和伤害。前六阵含跨端停表、换位、改令、第三阵配玉、四件追击、带玉首胜和再次挑战、第六阵论剑、日周残局与回到第七阵。检查异常请求按预期拒绝、重复请求不重发物品、普通首战重新开局与装备前相同。加 `--full-pause` 等超过服务端决策时间，`--defer` 选择延后领取。
