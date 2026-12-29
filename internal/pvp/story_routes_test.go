package pvp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// Test input only. The browser replays these same intents via the public API.
type storyRoute struct {
	Spirit int
	Move   []int   // hero ID, displayed seat
	Orders [][]int // round, skill, target. Unspecified rounds are active holds.
}

func replayRoute(t *testing.T, r *Rules, id int, route storyRoute) string {
	t.Helper()
	f := r.Default
	var steps []string
	if route.Spirit != 0 {
		f.Spirit = route.Spirit
		steps = append(steps, r.spirit(f.Spirit).Name)
	}
	if len(route.Move) > 0 {
		if len(route.Move) != 2 {
			t.Fatal("invalid move")
		}
		hero, seat := route.Move[0], route.Move[1]
		f.Cells = slices.Clone(f.Cells)
		i := slices.Index(f.Team, hero)
		if i < 0 {
			t.Fatalf("unknown hero %d", hero)
		}
		f.Cells[i] = slices.Index(r.Numbers, seat)
		steps = append(steps, fmt.Sprintf("%s移至%d号", r.Heroes[hero].Name, seat))
	}
	b, err := r.StartStory(id, f)
	if err != nil {
		t.Fatal(err)
	}
	used, cost := 0, 0
	for b.Reason == "pending" {
		if b.Round > 20 || b.RoundLimit != 20 {
			t.Fatalf("stage %d: invalid limit", id+1)
		}
		var o Order
		if used < len(route.Orders) {
			next := route.Orders[used]
			if len(next) != 3 || next[0] < b.Round {
				t.Fatalf("stage %d: invalid order sequence %v", id+1, next)
			}
			if b.Round == next[0] {
				o = Order{next[1], next[2]}
				if o.Skill == 0 || !r.ValidOrder(&b, 0, o) {
					t.Fatalf("stage %d: invalid order %v", id+1, next)
				}
				s := r.skill(o.Skill)
				steps = append(steps, fmt.Sprintf("第%d轮%s%s", b.Round, s.Name, b.unit(o.Target).Name))
				cost += s.Cost
				used++
			}
		}
		if err = r.ResolveStory(id, &b, [2]Order{o, r.StoryOrder(id, &b)}, [2]bool{}); err != nil {
			t.Fatal(err)
		}
	}
	a := resultOf(&b)
	if used != len(route.Orders) || a.winner != 0 || a.alive == 0 {
		t.Fatalf("stage %d: failed %v, result %+v", id+1, route, a)
	}
	return fmt.Sprintf("%s · %d灵 · %d轮胜 · %d人 / %d血", strings.Join(steps, "，"), cost, a.rounds, a.alive, a.hp)
}

func (a storyResult) String() string {
	label := map[int]string{-1: "平", 0: "胜", 1: "负"}[a.winner]
	return fmt.Sprintf("%s%d/%d", label, a.rounds, a.alive)
}

func TestStoryRoutes(t *testing.T) {
	raw, err := os.ReadFile("testdata/story-routes.json")
	if err != nil {
		t.Fatal(err)
	}
	var routes [][]storyRoute
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&routes); err != nil || len(routes) != storyCount {
		t.Fatalf("invalid routes: %v", err)
	}
	r := rules(t)
	var scores, paths, segments strings.Builder
	var totals [2][3]int
	var segment [3]int
	firstDefeat := 0
	for i, pair := range routes {
		current, err := r.ForStory(i)
		if err != nil {
			t.Fatal(err)
		}
		legacy, err := r.RestoreStory(i)
		if i < legacyStoryCount && err != nil {
			t.Fatal(err)
		}
		if i >= legacyStoryCount && err == nil {
			t.Fatalf("unexpected V1 rules for stage %d", i+1)
		}
		name := current.Story.Name
		fmt.Fprintf(&scores, "| %d %s |", i+1, name)
		// The old transcript is verified separately by TestStoryMigration.
		for version, frozen := range []*Rules{legacy, current} {
			if frozen == nil {
				fmt.Fprint(&scores, " — | — | — |")
				continue
			}
			for mode := range 3 {
				a := storySample(t, frozen, i, frozen.Story.StoryStage, mode, nil)
				fmt.Fprintf(&scores, " %s |", a)
				if a.winner == 0 {
					totals[version][mode]++
					if version == 1 {
						segment[mode]++
					}
				} else if version == 1 && mode == 0 && firstDefeat == 0 {
					firstDefeat = i + 1
				}
			}
		}
		fmt.Fprintln(&scores)
		size := 6
		if i >= legacyStoryCount {
			size = 5
		}
		if (i+1)%size == 0 {
			t.Logf("stages %d–%d: wins %v / %d", i+2-size, i+1, segment, size)
			fmt.Fprintf(&segments, "| %d–%d | %d | %d | %d |\n", i+2-size, i+1, segment[0], segment[1], segment[2])
			if i >= 17 && slices.Contains(segment[:], size) {
				t.Fatalf("one strategy cleared segment ending %d", i+1)
			}
			segment = [3]int{}
		}
		if len(pair) != 2 || pair[0].Spirit != 0 || len(pair[0].Move) != 0 {
			t.Fatalf("stage %d: expected two routes, first on default team", i+1)
		}
		a, b := replayRoute(t, current, i, pair[0]), replayRoute(t, current, i, pair[1])
		if a == b {
			t.Fatalf("stage %d: duplicate route", i+1)
		}
		fmt.Fprintf(&paths, "| %d %s | %s | %s |\n", i+1, name, a, b)
	}
	if firstDefeat < 7 || firstDefeat > 11 || totals[0] != [3]int{25, 28, 26} {
		t.Fatalf("invalid difficulty curve: %d %v", firstDefeat, totals)
	}
	t.Logf("%d x 2 routes, first hold defeat %d, wins %v", len(routes), firstDefeat, totals)
	if out := os.Getenv("STORY_REPORT"); out != "" {
		before, err := os.ReadFile("../../docs/journey/before.md")
		if err != nil {
			t.Fatal(err)
		}
		_, table, found := strings.Cut(string(before), "| 阵 |")
		if !found {
			t.Fatal("missing original table")
		}
		var report strings.Builder
		fmt.Fprint(&report, "# 山海五十阵 · 迁移、调优与双路线回归\n\n")
		fmt.Fprintf(&report, "默认队和镇岳龟全程主动留手，第一场失利在第 %d 阵。三种固定策略分别拿下 %d、%d、%d 阵。下表是独立开局的确定性样本，不能推算玩家胜率。普通主线统一属性，不带玉。\n\n", firstDefeat, totals[1][0], totals[1][1], totals[1][2])
		fmt.Fprint(&report, "| 调后分段 | 留手胜场 | 点杀阵主胜场 | 点杀残血胜场 |\n|---|---:|---:|---:|\n", segments.String(), "\n")
		fmt.Fprint(&report, "## 调前\n\n[开发前原始记录](before.md)按胜负和回合数列出。点杀阵主取首兽，点杀残血取在场敌人中绝对气血最低者，同值取列表首位，灵力不足或目标不合法时留手。\n\n| 阵 |"+table)
		fmt.Fprint(&report, "\n## 无损迁移与调后\n\n每格为胜负、回合数 / 我方生还人数。V1 是旧存档兼容表，只覆盖前 30 阵。后 20 阵没有 V1 数据，以横线标出。迁表前的 90 局共 806 轮逐轮指令、含命中和结算的战场摘要见[原始对照](../../internal/pvp/testdata/story-v1.tsv)。\n\n")
		fmt.Fprint(&report, "| 阵 | V1 留手 | V1 阵主 | V1 残血 | 调后留手 | 调后阵主 | 调后残血 |\n|---|---:|---:|---:|---:|---:|---:|\n", scores.String())
		fmt.Fprintf(&report, "| 胜场 | %d/30 | %d/30 | %d/30 | %d/50 | %d/50 | %d/50 |\n", totals[0][0], totals[0][1], totals[0][2], totals[1][0], totals[1][1], totals[1][2])
		fmt.Fprint(&report, "\n## 两条通关路线\n\n每阵重新使用默认五侠、默认站位和镇岳龟。仅按表内指示换守护、移动到显示编号或在指定轮下令，其余轮主动留手。灵力为累计下令费用，末列数字为我方生还人数与合计剩余气血。路线甲全程无需调整阵容，路线乙展示不同取舍。\n\n")
		fmt.Fprint(&report, "| 阵 | 路线甲 | 路线乙 |\n|---|---|---|\n", paths.String())
		fmt.Fprint(&report, "\n[测试输入](../../internal/pvp/testdata/story-routes.json)按阵序排列。orders 每项依次为回合、灵令 ID、目标 ID，move 为侠客 ID 和显示位号，spirit 为守护 ID。所有敌令均由服务器独立决定。\n\n在服务端根目录复测并重生成本页。\n\n```sh\nSTORY_REPORT=\"$PWD/docs/journey/after.md\" go test -count=1 -v ./internal/pvp -run '^TestStory(Migration|Routes)$'\n```\n")
		if err := os.WriteFile(out, []byte(report.String()), 0644); err != nil {
			t.Fatal(err)
		}
	}
}
