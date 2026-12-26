// Command baseline prints a reproducible story balance comparison without a database.
package main

import (
	"fmt"
	"taf-server/internal/pvp"
)

func main() {
	r, err := pvp.Load()
	if err != nil {
		panic(err)
	}
	focus := 0
	for _, skill := range r.Skills {
		if skill.Mode == "focus" {
			focus = skill.ID
		}
	}
	if focus == 0 {
		panic("missing focus order")
	}
	stages := pvp.StoryStages()
	fmt.Println("# 山海破阵 · 默认阵容独立开局对照")
	fmt.Println()
	fmt.Println("每格为胜负及回合数。留手主动提交空令。点杀不可用时留手，最低血量按存活敌人的绝对气血选取，同值取战场列表首位。阵主取每关首只异兽。各阵单独开局，未模拟账号解锁。")
	fmt.Println()
	fmt.Println("| 阵 | 阵名 | 全程留手 | 点杀阵主 | 点杀最低血量 |")
	fmt.Println("|---:|---|---:|---:|---:|")
	var wins [3]int
	for i, s := range stages {
		fmt.Printf("| %d | %s |", i+1, s.Name)
		for mode := range wins {
			b, err := r.StartStory(i, r.Default)
			if err != nil {
				panic(err)
			}
			for b.Reason == "pending" {
				if len(b.Rounds) >= r.RoundLimit {
					panic("round limit exceeded")
				}
				o := pvp.Order{}
				switch mode {
				case 1:
					o = pvp.Order{Skill: focus, Target: -1 - s.Foes[0]}
				case 2:
					weak := 0
					for _, u := range b.Units {
						if u.ID < 0 && u.HP > 0 && (weak == 0 || u.HP < weak) {
							o = pvp.Order{Skill: focus, Target: u.ID}
							weak = u.HP
						}
					}
				}
				if !r.ValidOrder(&b, 0, o) {
					o = pvp.Order{}
				}
				e := r.StoryOrder(i, &b)
				if err := r.ResolveStory(i, &b, [2]pvp.Order{o, e}, [2]bool{}); err != nil {
					panic(err)
				}
			}
			result := "负"
			if b.Winner == 0 {
				result = "胜"
				wins[mode]++
			} else if b.Winner != 1 {
				result = "平"
			}
			fmt.Printf(" %s · %d |", result, len(b.Rounds))
		}
		fmt.Println()
	}
	fmt.Printf("| | **胜场 / %d** | **%d** | **%d** | **%d** |\n", len(stages), wins[0], wins[1], wins[2])
}
