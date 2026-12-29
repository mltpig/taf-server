# 墨渡 · 回合制侠客账号

## 配表与校验

- [rule.csv](Datas/rule.csv) 配置五位初始侠客及上阵顺序、新号招募帖、主线助战候选、常规助战数、第二阵一次性招募帖、常驻池概率、保底、心愿、合成与余片兑换。阵号从 1 开始。普通位的小片概率为 100% 减去整卡和大片概率。
- [pool.csv](Datas/pool.csv) 定义等概率招募名单，medium 标记六位[通灵师](../../docs/journey/medium-game.md)。启动时与战斗白名单及阵法表逐项核对。新增角色进入招募池，须通过招募或合成获得。
- [star.csv](Datas/star.csv) 按当前星级连续排列，每行是本星每次修炼消耗。五次自动进一星，六星封顶。加成按累计次数乘 stepBP，从一星 0 到六星 1000（10%），按角色单独计算。
- [talent.csv](Datas/talent.csv) 中每行给出目标等级、所需星级、升级消耗的蓄势丹和累计开局怒气加成。等级从一开始连续，二至六星可分别升至一至五级。全程消耗 1、2、4、8、15 枚，开局加成依次为 10、20、40、60、80。基础值按侠客或通灵师表读取。
- [shop.csv](Datas/shop.csv) 是天赋商城的商品表。1、5、10 枚蓄势丹分别卖 3、14、27 玉髓。所有侠客共用库存，初始为零。深渊、分解和困难首胜提供玉髓。
- [周任务](../onboarding/Datas/weekly_task.csv) 与首次通关独立结算，两个来源的招募帖共用同一份账本。另按[周规则](../onboarding/Datas/weekly_rule.csv)自动发放可跨周保留的自选碎片，详见[定向培养](../../docs/journey/training.md)。

在服务端仓库设置 `LUBAN_HOME` 后运行 `sh scripts/generate-roster.sh`。校验生成物用 `sh scripts/generate-roster.sh --check`。服务启动时校验名单、补位、消耗、概率、保底周期与可达关卡。

## 存档与操作

在玩家行锁内调用 `rosterFor`。缺少侠客档时，按 rule.csv 的 starters 创建五名一星侠客。主线、深渊和论剑按相同顺序默认上阵，沿用[阵位表](../pvp/Datas/formation.csv)中的格下标。带玉再战读取深渊阵容。五人均为永久拥有，主线需要时仍能换入一位临时助战。

| 侠客 | 编号 | 格下标 | 显示站位 |
|---|---|---|---|
| 沈照红 | 10001 | 2 | 2 |
| 白凝霜 | 10010 | 3 | 7 |
| 江听澜（通灵师） | 10034 | 6 | 9 |
| 顾雁行 | 10007 | 8 | 3 |
| 陆横舟 | 10002 | 5 | 1 |

仅建档时将 rules.initialTickets 的 50 帖写入 profile.tickets，初始 profile.draws 为 0。可立即十连五次，累计到第 10 和 30 抽各有一次自选，每十抽另得一次心愿。重登、重启、切换模式和跨周均保留实际余额。签到仍送一位未拥有侠客，首通第二阵另发 10 帖。首次主线开阵可独立触发本周历练，未消耗招募帖且无其他奖励时，前两阵后合计 63 帖。玩法重构时执行[本机清档步骤](../../docs/HANDOFF.md#重构清档)。

鉴权 `POST /api/v1/roster/profile` 传空对象。响应 data 包含 profile、rules、weekTasks、weekRule、time。英雄以 profile.heroes 中的编号查找。stars 为 0 代表待招募，step 表示本星已练次数，shards 包括满星余片，bonusBP 表示累计万分比。heroes[id].talent 为已学等级，profile.pills 为蓄势丹余额。rules.talents 和 rules.shop 对应天赋与商城表，当前玉髓余额来自 jade/profile。signin 为 0 可领取，大于 0 为签到获得的编号，-1 表示已满员且无需签到。

鉴权 `POST /api/v1/roster/action` 传 requestId、rev、op 及下表参数。服务端按账号和 requestId 记录入参及结果，同一请求重试返回原 results 与最新 profile。返回 409 时先刷新，禁止把重试改成新消费。

| op | 参数 | 效果 |
| --- | --- | --- |
| signin | 无 | 生涯一次，从未拥有名单等概率给一名一星侠客 |
| draw | count 为 1 或 10 | 前九抽独立随机。每十抽的最后一位给整卡，并另给一次心愿。第 10 抽及 30 的倍数改为待自选整卡，随时可用 |
| choose | id | 使用一次 choices。firstChoice 为真时须选未拥有且未凑齐合成所需碎片的侠客。无此人时可任选。新卡保留已有碎片，重复卡转 20 片 |
| wish | id | 使用一次 wishes 获 10 片，可选未拥有者 |
| assign | id、count | 将指定正数的 trainingShards 转为已拥有侠客的同名碎片，不能给未招募者或临时助战 |
| compose | id | 20 同名片合成一星 |
| train | id、count | 明确传 1 练一次，0 练到当前碎片可达的最高进度 |
| buy | id 为商品编号 | 按表扣玉髓，发放蓄势丹。返回最新 dust 及 pills 回执。玩家锁内同时写入点睛档、侠客档和请求回执 |
| talent | id 为自有侠客编号 | 校验下一等级的星级与丹药，扣除蓄势丹并提升一级。talent 回执的 amount 是升完后的等级 |
| exchange | from、id、count | from 为已满星来源，id 为未满星目标，count 为目标所得片数。每得一片消耗来源 5 片 |

主线、困难再战、深渊在开局锁定自有侠客的天赋，临时助战保持基础初怒。真人论剑在入座或进队列时冻结数值，同名对手按正负编号独立保存，原阵再战复用双方的冻结加成。战中升级只影响之后的新局。

`GOFLAGS='-run=^(TestRoster|TestTalentBattle)' make integration` 使用隔离数据库验证交易、重试、重登、四种对战与原阵再战。

`go test -count=1 ./internal/roster ./web/app -run '^TestRoster'` 覆盖配置、随机区间、单抽与十抽累计、初始持有、修炼及兑换边界。交易和并发重试测试需要隔离 MySQL 的 `TAF_TEST_ADDR` 与 `TAF_DB_PASSWORD`。完整新号路径见 [HTTP 验收](../../test/journey/README.md)。
