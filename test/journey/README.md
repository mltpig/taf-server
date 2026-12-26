# 跨玩法真实接口验收

[项目总验收](../../../ta/docs/modu/journey/acceptance.md) · [服务端约定](../../docs/journey/README.md) · [只读阵容](../../docs/journey/formation.md)

脚本会创建新游客并写入测试进度、结算和房间。仅用于本机一次性预览库。不会读取玩家的浏览器存档。测试期间不要让其他玩家或并行脚本进入同一匹配队列。

使用 Node.js 20 以上版本及 Python 3。下列示例对应命令行设置了 PVP_BASE_PORT=19461 的本地预览。其他端口请替换为相应 API 端口。

```sh
node test/journey/journey-http.mjs http://127.0.0.1:19461/api/v1 --full-pause --defer
python3 -B test/journey/duel.py http://127.0.0.1:19461 --timeout
```

- 第一项沿用同一个新号，另建一个身份做隔离验证。前六阵含跨端停表、换位、改令、第三阵配玉、四件追击、带玉首胜和再次挑战、第六阵论剑、日周残局与回到第七阵。检查异常请求按预期拒绝、重复请求不重发物品、普通首战重新开局与装备前相同。加 --full-pause 等超过服务端决策时间，--defer 选择延后领取。
- 第二项检查三段演练、匹配与取消、房号、双端交令与重登、另一个账号无法查询他人房间、首场棋谱以及魂玉隔离。加 --timeout 等待真实排队超时。预期时长跟随配表。
- 以上只验证公开 HTTP 行为。Cocos 触屏与截图由客户端 scripts/accept-journey.sh 分组执行。锁、事务和缓存降级由带测试库的 Go 测试覆盖。
