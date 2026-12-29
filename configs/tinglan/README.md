# 江听澜 · 独立试阵

`hero.csv` 只供试阵使用。Luban 将同一行写入 `internal/tinglan/luban/tbtinglan.json` 和客户端 `assets/resources/json/modu_tinglan.json`。`trial.csv` 的阵容只生成到服务端。运行命令时在进程内新建一份论剑规则，将 10034 注册到该副本。常规游戏中的江听澜另用 [MR8 规则](../../docs/journey/medium-game.md)。

从服务端根目录运行。已有生成表时，导出战报无需安装 Luban 或启动数据库。

```sh
sh scripts/generate-tinglan.sh --client
sh scripts/generate-tinglan.sh --client --check
go test -count=1 ./internal/tinglan ./internal/pvp ./internal/roster ./internal/jade
go run ./cmd/tinglan > /tmp/tinglan.json
```

前两条命令沿用 [Luban 环境](../jade/README.md)。修改试验值后需重新导出战报。单测固定了当前两条路线的验收基线，改值后先审阅行为差异。

## 试验口径

两支五人队伍按速度自动行动。己方只更换 9 号位的顾雁行和祝飞焰。双方陆横舟按正负 ID 分开。为保留首个群攻时的五个活目标，仅对方 1 号位护卫裴止戈使用 190% 气血。老侠客沿用论剑倍率、护卫、被动和逐击结算。本局不使用手令、旧守护、星级与魂玉。

- 每边独立累计，整招结束加一次，首次实际拦截为防守方额外加一次。无通灵师时进度可满。仅存活的江听澜可开阵，本局只开一次，之后即使倒下阵仍在。
- 开阵占独立事件，保留个人怒气。开阵后的己方绝招按存活 1 号位最大气血叠当轮盾，取整向下。跨轮清盾，1 号位倒下不顺延。
- 万川归海按一招计怒和通灵，对每个存活对手分别结算。每人吃满三段的基础伤害为 `round(0.7 × 110 × 3)`，单个目标提前倒下即停该目标余段。群攻跳过单体护卫改向，各自触发防御被动。
- 本场五对五与单首领演示使用不同对手。第三轮快线先获 160 盾，燕北川的六雁齐飞实扣 429。慢线沈照红先出剑，实扣 589。两线第三轮群攻均产生 15 条命中。该对照只验证出手时序和表现。

## 回放

`battles[].units` 为初始状态，`numbers[cell]` 为显示阵位。每个事件的 `at`、`end` 和 `hits[].at` 从开战起按毫秒计。按 `hits[].target` 播放命中，群攻的 `target` 只指首个对手，`defenses` 标记各目标的防御被动。跨轮先清盾，再应用该轮事件。每招末尾 `bonus` 和 `beneficiary` 给出实际获盾量和目标，`after` 可用于跳转校验。两边的 `charge` 和 `open` 顺序均为己方、敌方。达到阈值的出手仍记录旧阵状态，下一个独立的 `awaken` 事件才激活法阵。
