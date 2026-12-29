package pvp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRematchBandValidation(t *testing.T) {
	valid := rematchBand{2, RematchScale{110, 105}}
	for _, bands := range [][]rematchBand{
		{}, {valid}, {valid, valid}, {{4, valid.RematchScale}}, {{3, RematchScale{0, 105}}}, {{3, RematchScale{120, 99999}}},
	} {
		if _, err := expandRematch(bands, 3); err == nil {
			t.Fatalf("accepted invalid rematch bands %v", bands)
		}
	}
}
func TestRematchFrozenChallenge(t *testing.T) {
	base := rules(t)
	live, err := base.WithMediums()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("orders", func(t *testing.T) { checkRematch(t, base) })
	t.Run("automatic", func(t *testing.T) { checkRematch(t, live) })
}

func checkRematch(t *testing.T, r *Rules) {
	scales := r.RematchScales(len(StoryStages()))
	for stage, d := range scales {
		ordinary, err := r.StartStory(stage, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		hard, b, err := r.StartRematch(stage, r.Default)
		if err != nil {
			t.Fatal(err)
		}
		for i, u := range ordinary.Units {
			if u.Rage != b.Units[i].Rage {
				t.Fatalf("stage %d rematch changed rage for %d", stage, u.ID)
			}
			if u.ID > 0 && !reflect.DeepEqual(u, b.Units[i]) {
				t.Fatalf("stage %d changed ally", stage)
			}
			if u.ID < 0 && (b.Units[i].HP != (u.MaxHP*d.HPPct+50)/100 || b.Units[i].HP != b.Units[i].MaxHP) {
				t.Fatalf("stage %d HP", stage)
			}
		}
		if hard.Story.Normal != (r.story(stage).Normal*d.DamagePct+50)/100 {
			t.Fatal("normal damage scale", stage)
		}
		data, err := json.Marshal(hard)
		if err != nil {
			t.Fatal(err)
		}
		var resumed Rules
		if err = json.Unmarshal(data, &resumed); err != nil {
			t.Fatal(err)
		}
		after, err := resumed.RestoreStory(stage)
		if err != nil || !reflect.DeepEqual(after.Story, hard.Story) {
			t.Fatal("snapshot changed", stage, err)
		}
		if _, _, err = after.StartRematch(stage, r.Default); err == nil {
			t.Fatal("double scaling accepted")
		}
		again, err := r.StartStory(stage, r.Default)
		if err != nil || !reflect.DeepEqual(again, ordinary) {
			t.Fatal("ordinary changed", stage, err)
		}
	}
}
