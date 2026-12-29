# 首六阵的目标与教学

服务端根目录运行下列命令。Luban 安装路径见 [服务端约定](../../docs/journey/README.md)。也可设置 DOTNET 与 LUBAN_DLL。

```sh
sh scripts/generate-onboarding.sh
sh scripts/generate-onboarding.sh --check
go test ./internal/onboarding ./web/app -run 'TestGoal|TestLesson'
sh scripts/test-onboarding.sh
```

- 编辑 Datas/goal.csv 和 lesson.csv。stage 从 0 起，目标的 -1 表示通配。round 从 1 起。copy 引用 ta/assets/resources/json/modu_text.json 的 StoryGuide。由 Luban 生成 internal/onboarding/luban 下的两张表，服务端构建时嵌入。
- goal 只匹配当前阶段事件。playing 到 settled、settled 到 leave、selected 或 cleared 到 win，分别对应继续、查看结果、推进或重打。每种状态只选优先级最高的一项。firstWin 到 leave 是结果页附加入口，只在尚未首胜时冻结到新局。
- lesson 按行顺序匹配，除 interval 每轮刷新外，每种步骤在同一账号只触发一次。subject 为有条件的优先人选，0 使用守卫、阵主或画面格位。mode 引用 PvP 灵令机制。period 须匹配 story 表的对应周期，cells 为格下标。feedback 是上一轮揭令后要观察的事件。pause 只允许前两阵，reveal 只允许首阵第二轮的护卫分支读取已锁定的传功令。不能从客户端请求暂停或预告。
- 周任务数据位于 [weekly_task.csv](Datas/weekly_task.csv) 与 [weekly_rule.csv](Datas/weekly_rule.csv)，同步生成 tbweeklytask、tbweeklyrule，奖励流程见[定向培养](../../docs/journey/training.md)。
- test.compose.yaml 只供本地一次性测试库限制内存。不会改写运行中的数据库配置。客户端构建、触屏用例及证据见 [01 验收页](../../../ta/docs/modu/journey/01-onboarding.md)。
