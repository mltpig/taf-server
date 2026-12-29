# 六阵演武 · Go 与客户端联调

[六阵数值](medium-roster.md) · [战报字段](medium-roster/events.md) · [客户端试阵与验收](../../../ta/docs/modu/journey/10-acceptance.md)

从本仓根目录运行。需要 Go、Python 3、Node、Luban、Chrome 和相邻的 ta 仓库。可用 `CLIENT_ROOT` 指定客户端路径，Luban 位置沿用 [生成脚本](medium-roster/run.py) 的 `LUBAN_HOME`、`DOTNET` 和 `LUBAN_DLL`。

```sh
python3 test/journey/six.py --server-test
python3 test/journey/six.py --check --export /tmp/六阵演武.html --evidence /tmp/六阵验收
python3 test/journey/six.py --port 8106
```

最后一条在本机启动交互试阵。打开终端打印的地址，结束时用 Ctrl+C。省略端口会分配空闲端口。浏览器验收和导出完成后会自动关闭临时服务。双击导出的 HTML 可在支持 DecompressionStream 的浏览器中离线回放全部预设组合。

## 数据与边界

- [入口](../../test/journey/six.py)在临时目录严格生成 Luban，逐文件比对数值会话的冻结导出。使用同一套 Go overlay 编译[本地试阵](../../test/journey/_six/main.go)，不在正式进程注册新路由或侠客。仅监听回环地址，不连接账号、匹配、数据库、奖励或清档流程。
- `GET /api/config` 返回源表的通灵、面板、阵法、分摊及正式默认阵容和格位。双方取同一基础练度。客户端可在原五侠中替换一名通灵师，或选无阵。双方均可选同一人。角色资源取编号绝对值，战斗状态始终按带符号编号区分。
- `POST /api/fight` 只收规则版本、两份阵容与起始优先席。旧版本返回 409。非法队伍、超员、重复、非试阵成员、未知字段或附带自行计算的伤害返回 400。服务端逐招记录目标、命中时间、通灵来源、特效、双满开阵顺序与十人状态。终局另发回合清盾后的快照。
- [Go 回归](../../test/journey/_six/main_test.go)核对镜像换边、完整行动、上限、逐目标群攻、开阵前后和退场留阵。[TS 对照](../../../ta/test/six-sampler.cjs)对每一笔真实 HTTP 战报采样。[浏览器验收](../../../ta/test/six-fields.cjs)复用正式纸片图集、制作会话的播放器和六阵适配器。
- 这里的同练度对照用于排查表现和时序。实际星玉与不同养成档位、山海、深渊的试验口径以[数值报告](medium-roster.md)为准。常规游戏集成见[六阵通灵](medium-game.md)。
