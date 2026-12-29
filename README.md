# TAF 小游戏服务端

**[六阵通灵](docs/journey/medium-game.md)与[论剑灵令](configs/pvp/README.md)**　常规游戏已接入六位通灵师。每个新号按[招募表](configs/roster/README.md)拥有五位一星侠客，含江听澜，并获 50 张招募帖。主线、真人论剑、带玉再战、深渊都按队伍自动积攒通灵值。真人局每轮暗选破阵、护心、截脉、抢势或留手，双方锁定或到期后同时揭令。

**[AI 接手与运行手册](docs/HANDOFF.md)** · [双仓总目录、美术与技能](https://github.com/mltpig/taf-client/blob/main/docs/HANDOFF.md) · [配表回归](docs/HANDOFF.md#数据生成与回归) · [临时库清理](docs/HANDOFF.md#临时库与常驻库) · [容器发布](deploy/README.md)

[客户端仓库](https://github.com/mltpig/taf-client) · [数据库结构](internal/store/schema.sql) · [全服聊天](#全服聊天) · [山海破阵和双写](docs/story.md) · [侠客约战](docs/pvp.md) · [魂玉与深渊](docs/jade.md)

项目保留 Due v2.5 容器和 HTTP 组件，通过 HTTP 和 WebSocket 为 Cocos 客户端提供服务。MySQL 8.4 存储回合制对局、养成、账号、游客、会话、排行榜、兑换记录和全服聊天。Redis 7.4 缓存已提交的战斗与养成快照、最近消息、保存一次性连接票据、限制发送频率，并用 Pub/Sub 通知各服务实例。

## 本机启动

准备 Go 1.25 及以上版本、Docker Compose、Make 和 OpenSSL。在终端执行以下命令即可启动服务。

```sh
git clone https://github.com/mltpig/taf-server.git
cd taf-server
make run
```

首次运行会生成仅当前用户可读写的 `.env`，启动本机 MySQL 和 Redis，编译并运行服务。浏览器打开 [健康检查](http://127.0.0.1:18080/healthz) 应看到 `{"ok":true}`。在 taf 项目用 Cocos Creator 重新编译或预览源码，旧构建产物不会自动更新。

- `make db` 启动 MySQL 和 Redis。VS Code 可随后用 **TAF Due** 调试。
- `make stop` 停止由 `make run` 启动的服务和该项目的 MySQL 和 Redis，保留 MySQL 数据卷。
- `make test` 运行无需数据库的测试。`make integration` 使用临时 Docker 项目、随机端口和独立数据卷，结束后销毁测试环境。
- `make jade-preview` 使用独立 MySQL、Redis 和 18081 端口联调魂玉，退出自动清理测试数据。
- 运行 `go vet ./...` 进行静态检查。

MySQL 默认只监听 `127.0.0.1:13306`，库名与用户名均为 `taf`。请将 `.env` 内的 `TAF_DB_PASSWORD` 和数据卷一起保管。已有数据卷的密码不会随文件修改自动改变。

Redis 只监听 `127.0.0.1:16379`，密码由 `make init` 生成并追加到项目根目录的 `.env`。升级旧环境时执行 `make run` 即可自动补齐密码和新表，原 MySQL 密码和数据卷保持不变。使用 `docker compose exec redis redis-cli ping` 验证连接。Redis 为临时缓存，重启后历史从 MySQL 恢复。服务启动需要 MySQL。Redis 暂时不可达时，回合制仍可读写 MySQL，缓存待写记录由后台任务补发。Redis 密码仍需正确配置。`/healthz` 检查两项服务，任一不可用时返回 503。

直接运行编译后的服务时可通过环境变量配置 `TAF_ADDR`（默认 `127.0.0.1:18080`）、`TAF_DB_ADDR`、`TAF_DB_PASSWORD`、`TAF_REDIS_ADDR` 和 `TAF_REDIS_PASSWORD`。本机允许预览跨域，绑定非回环地址时须用 `TAF_ORIGINS` 指定浏览器来源列表，多个来源用逗号隔开。真机要把客户端的 API 地址改成可访问的服务地址。上线前配置 HTTPS、访问频率限制及可信的账号绑定机制。

## 客户端协议

统一前缀为 `http://127.0.0.1:18080/api/v1`，使用 POST 和 JSON 对象。除登录外均发送 `Authorization: Bearer <token>`。成功时 HTTP 200，响应为 `{"status":0,"data":{"time":毫秒时间戳,...}}`。业务错误返回 HTTP 4xx，`status` 对应 HTTP 状态码，`data.error` 为提示。业务请求的令牌过期后，客户端使用本次登录时选择的账号重新登录。

| 路径 | 请求 | 成功时 data 的其他字段 |
| --- | --- | --- |
| `/login` | `{"account":"<账号>"}` | 自动建号或恢复，返回 uid、小写 account、token 和 expiresAt（毫秒，7 天有效） |
| `/getServerTime` | `{}` | ver 为 1.1.49，verNum 为 1149，review 为 false，adMode 为 free |
| `/getServerRank` | `{"index":1,"runeType":1}` | list，元素含 uid、name、wave、score |
| `/updateServerRank` | index、runeType、data，格式见下文 | 仅 time |
| `/getCode` | `{"code":"tttttd","requestId":"example_12345678"}` | code、totalCode，奖励值是客户端可 JSON.parse 的字符串 |

账号同时包含 ASCII 字母和数字，共 2–24 位，不区分大小写。长度见 [Luban 源表](configs/account/Datas/account.csv)。同一账号可跨设备使用。首次并发创建受 `named_accounts` 唯一键保护。知道账号即可进入该存档，免密模式没有身份核验。账号、游客凭据和会话令牌不得写入日志或公开展示。

旧调用方仍可单独发送 `{}` 或 `{"guestKey":"..."}` 进入游客流程。混传账号和游客密钥、重复键、空字符串和未知字段均返回 400。游客和命名账号相互独立。游戏客户端使用命名账号。

以下命令仅用于隔离的本地预览库，每次生成临时账号并校时。

```sh
base=http://127.0.0.1:18080/api/v1
account="Dev1$(openssl rand -hex 6)"
token=$(curl -fsS -H 'Content-Type: application/json' -d "{\"account\":\"$account\"}" "$base/login" |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["data"]["token"])')
curl -fsS -H 'Content-Type: application/json' -H "Authorization: Bearer $token" -d '{}' "$base/getServerTime"
```

## 全服聊天

登录后在主界面进入「全服聊天」。联调两个玩家时使用两个不同账号。HTTP 请求沿用上述前缀和 Bearer 鉴权。

| POST 路径 | 请求 | 响应 data |
| --- | --- | --- |
| `/chat/ticket` | `{}` | ticket，30 秒内可用一次 |
| `/chat/send` | `{"name":"小塔","text":"有人一起玩吗？","requestId":"chat_20261217_0001"}` | message |
| `/chat/history` | `{}` 或 `{"beforeId":"51","limit":50}` | list 按 ID 升序排列，hasMore 表示还可向前翻页 |

向 `ws://127.0.0.1:18080/api/v1/chat/ws?ticket=<ticket>` 发起连接。每次重连都要领取新票。WebSocket 只推送消息，客户端通过 HTTP 发送。首次收取最近 50 条，之后实时接收其他玩家和自己的消息。反向代理需支持 WebSocket 升级，外网使用 WSS，日志中隐藏查询参数。

```json
{"type":"history","list":[],"hasMore":false}
```

```json
{"type":"message","message":{"id":"51","uid":"8cad01dc97f16cd30ee16484d63fe4a2","name":"小塔","text":"有人一起玩吗？","time":1797498000123}}
```

- 所有消息的 id 都是十进制字符串，按整数顺序排列。客户端以 id 合并推送、发送回执和历史页。翻页传当前最小 id，返回结果不含该条。每页最多 50 条。
- uid 来自登录会话，昵称由客户端提供且可能重名。限制昵称 1–32 个字符、消息 1–200 个字符，按 Unicode 码点计数。只接受单行纯文本。每个 uid 每秒可发送一条，过快返回 429。请求编号规则与兑换相同，重试相同内容时返回已有消息，同编号不同内容返回 409。
- `chat_head` 保证全服消息按提交顺序编号。`chat_messages` 按玩家和请求编号去重，保存消息正文及当时的昵称。当前没有自动删除历史、举报或禁言功能。公开运营前应确定留存时间并配置内容审核。
- Redis 使用 `taf:world:` 前缀。最新一页按当前最大编号缓存 30 秒。每个进程订阅一个通知频道，从已提交的消息中顺序补读，并每 3 秒检查遗漏。Redis 短暂不可用时仍可读历史，新票据和新消息返回 503，客户端可在恢复后重试。
- `GOFLAGS=-race make integration` 启动独立 MySQL、Redis 和两个本地监听端口，覆盖跨实例推送、票据重放、限频、重试、通知遗漏、重连和冷缓存恢复。

## 数据规则

[建表脚本](internal/store/schema.sql) 在启动时执行。首次启动导入 [28 个原有兑换码](internal/store/gifts.json)。重启会补充缺失条目，保留同名条目的人工修改。停用某个码时设置 `gift_codes.enabled=0`。

- **兼容游客**。服务端只保存随机凭据的 SHA-256 摘要。公开 uid 不能用于登录。丢失 guestKey 后无法自助找回游客账号。已失效云环境的历史用户和榜单没有导入。回合制和养成记录按账号保存。塔防关卡与普通道具仍在客户端。
- **排行**。普通地图 1–6、特殊地图 7–15，每张图按 runeType 1、2 分榜。上报的 data 含 name、wave、score、secret，兼容外层和内层 uid。secret 按原客户端对 uid、十进制波次、十进制积分依次拼接后做 Base64。身份来自会话，此校验无法证明真实战斗过程。波次须为正整数，按 1.1.49 版关卡表的 round 字段限制最大值（地图 9 为 539，地图 11 为 387，其余为 450）。积分按当前游戏每次加 10 的规则校验。每位玩家每榜只保留最佳成绩，按波次降序、积分降序、uid 升序取前 100。
- **兑换**。同一玩家每个码只能领取一次。输入 666 会领取剩余全部有效码。每次操作生成 16–64 位字母、数字、下划线或短横线组成的 requestId。网络重试须沿用相同编号，以取回首次发放的内容。使用新编号重复领取返回 409。
- **免费奖励**。广告中心不限制次数，无需播放、等待冷却或累计观看。战斗结算每场可额外领取一次。客户端直接发奖，无广告接口、票据或广告 SDK 配置要求。


## 开发与许可

主分支为 `main`。提交前运行 `make test`、`go vet ./...` 和 `make integration`。修改 API 时同步更新客户端和本页协议。请勿提交本地密码、玩家数据或构建产物。

本仓库的 TAF 原创服务端代码采用 [MIT 许可](LICENSE)。依赖 [Due](https://github.com/dobyte/due) 和其他 Go 模块，第三方组件遵循各自许可。旧示例的业务代码、数据库及资源未收录。游戏数据来自 [tatatata3](https://github.com/mltpig/tatatata3)，不在本仓库的 MIT 授权范围内。
