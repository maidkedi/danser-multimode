package mania

import (
	"fmt"
	"testing"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/beatmap/objects"
)

func TestStdConvertKeyCount(t *testing.T) {
	tests := []struct {
		name        string
		circles, ss int
		cs, od      float64
		mods        difficulty.Modifier
		want        int
	}{
		{"pct<0.2->7K", 10, 1, 4, 5, difficulty.None, 7},
		{"pct<0.3,OD<=5->6K", 10, 3, 4, 5, difficulty.None, 6},
		{"pct<0.3,OD>5->7K", 10, 3, 4, 6, difficulty.None, 7},
		{"CS>=5,OD<=5->6K", 6, 4, 5, 5, difficulty.None, 6},
		{"pct>0.6,OD<=4->4K", 6, 10, 4, 4, difficulty.None, 4},
		{"pct>0.6,OD>4->5K", 6, 10, 4, 5, difficulty.None, 5},
		{"Key4 override", 10, 2, 5, 5, difficulty.Key4, 4},
		{"Key4|KeyCoop->8K", 10, 2, 5, 5, difficulty.Key4 | difficulty.KeyCoop, 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			objs := make([]objects.IHitObject, 0, tt.circles+tt.ss)
			for i := 0; i < tt.circles; i++ {
				objs = append(objs, objects.CreateObject([]string{"128", "192", fmt.Sprintf("%d", i*1000), "1", "0", "0:0:0:0:"}))
			}
			for i := 0; i < tt.ss; i++ {
				tMs := (tt.circles + i) * 1000
				objs = append(objs, objects.CreateObject([]string{"256", "192", fmt.Sprintf("%d", tMs), "8", "0", fmt.Sprintf("%d", tMs+500)}))
			}
			bm := beatmap.NewBeatMap()
			bm.Mode = 0
			bm.HitObjects = objs
			bm.Diff = difficulty.NewDifficulty(5, tt.cs, tt.od, 5)
			got := stdConvertKeyCount(bm, tt.mods)
			if got != tt.want {
				t.Errorf("stdConvertKeyCount = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestStdConvertDeterminismAndNoHoldOverlap(t *testing.T) {
	objs := make([]objects.IHitObject, 0, 21)
	for i := 0; i < 20; i++ {
		hs := 0
		if i%3 == 0 {
			hs = 4 // Finish
		} else if i%3 == 1 {
			hs = 8 // Clap
		}
		x := 64 + (i*97)%384
		objs = append(objs, objects.CreateObject([]string{fmt.Sprintf("%d", x), "192", fmt.Sprintf("%d", i*500), "1", fmt.Sprintf("%d", hs), "0:0:0:0:"}))
	}
	objs = append(objs, objects.CreateObject([]string{"256", "192", "2000", "8", "0", "3000"}))

	bm := beatmap.NewBeatMap()
	bm.Mode = 0
	bm.HitObjects = objs
	bm.Diff = difficulty.NewDifficulty(5, 5, 4, 8)

	n1, kc, _ := ConvertBeatmap(bm, difficulty.None)
	n2, _, _ := ConvertBeatmap(bm, difficulty.None)

	if len(n1) != len(n2) {
		t.Fatalf("note count mismatch: %d vs %d", len(n1), len(n2))
	}
	for i := range n1 {
		if *n1[i] != *n2[i] {
			t.Fatalf("non-deterministic at index %d", i)
		}
	}

	colTime := make(map[[2]int]bool)
	type hold struct{ col int; start, end float64 }
	var holds []hold

	for _, n := range n1 {
		if n.Column < 0 || n.Column >= kc {
			t.Fatalf("column %d out of [0,%d)", n.Column, kc)
		}
		key := [2]int{int(n.StartTime), n.Column}
		if colTime[key] {
			t.Fatalf("duplicate column/time: col=%d time=%.0f", n.Column, n.StartTime)
		}
		colTime[key] = true
		if n.IsHold {
			holds = append(holds, hold{n.Column, n.StartTime, n.EndTime})
		}
	}

	for _, h := range holds {
		for _, n := range n1 {
			if n.Column == h.col && !n.IsHold && n.StartTime > h.start && n.StartTime < h.end {
				t.Fatalf("tap note at col=%d time=%.0f inside hold [%.0f,%.0f]", n.Column, n.StartTime, h.start, h.end)
			}
		}
	}

	found := false
	for _, n := range n1 {
		if n.IsHold && n.StartTime == 2000 && n.EndTime == 3000 {
			found = true
		}
	}
	if !found {
		t.Error("spinner not converted to hold note spanning 2000..3000")
	}
}

func TestStdConvertWithMirrorMod(t *testing.T) {
	bm := beatmap.NewBeatMap()
	bm.Mode = 0
	bm.Diff = difficulty.NewDifficulty(5, 5, 4, 8)
	bm.HitObjects = []objects.IHitObject{
		objects.CreateObject([]string{"64", "192", "0", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"448", "192", "1000", "1", "4", "0:0:0:0:"}),
	}

	norm, kc, _ := ConvertBeatmap(bm, difficulty.None)
	mir, _, _ := ConvertBeatmap(bm, difficulty.Mirror)

	if len(norm) != len(mir) {
		t.Fatalf("length mismatch: %d vs %d", len(norm), len(mir))
	}
	// Because ConvertBeatmap sorts ties at the same timestamp by Column ascending,
	// compare per-timestamp mirrored column sets.
	for _, n := range norm {
		wantCol := kc - 1 - n.Column
		found := false
		for _, m := range mir {
			if m.StartTime == n.StartTime && m.Column == wantCol {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("mirrored note missing at t=%.0f wantCol=%d", n.StartTime, wantCol)
		}
	}
}

func TestStdConvertLowKeyCountNoDuplicates(t *testing.T) {
	bm := beatmap.NewBeatMap()
	bm.Mode = 0
	bm.Diff = difficulty.NewDifficulty(8, 5, 8, 8)
	// Include intervals in [80, 170) (doubles) and >= 170 with Finish hitsound (3-note chord).
	bm.HitObjects = []objects.IHitObject{
		objects.CreateObject([]string{"64", "192", "0", "1", "4", "0:0:0:0:"}),
		objects.CreateObject([]string{"128", "192", "120", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "400", "1", "4", "0:0:0:0:"}),
	}
	for _, mod := range []difficulty.Modifier{difficulty.Key1, difficulty.Key2} {
		notes, kc, _ := ConvertBeatmap(bm, mod)
		seen := make(map[[2]int]bool)
		for _, n := range notes {
			if n.Column < 0 || n.Column >= kc {
				t.Fatalf("mod %v: col %d out of range [0,%d)", mod, n.Column, kc)
			}
			key := [2]int{int(n.StartTime), n.Column}
			if seen[key] {
				t.Fatalf("mod %v: duplicate note at t=%.0f col=%d", mod, n.StartTime, n.Column)
			}
			seen[key] = true
		}
	}
}

func TestStdConvertDegenerateEdgeCases(t *testing.T) {
	// 1. Nil Diff must not panic.
	bmNilDiff := beatmap.NewBeatMap()
	bmNilDiff.Mode = 0
	bmNilDiff.Diff = nil
	bmNilDiff.HitObjects = []objects.IHitObject{
		objects.CreateObject([]string{"256", "192", "500", "1", "0", "0:0:0:0:"}),
	}
	notes, kc, _ := ConvertBeatmap(bmNilDiff, difficulty.None)
	if kc != 4 || len(notes) != 1 {
		t.Fatalf("nil Diff convert: kc=%d len=%d, want 4, 1", kc, len(notes))
	}

	// 2. Zero-length spinner becomes a tap note (not a zero-length hold) and 4K 3-note Finish chord
	// starting at right-edge col 3 never duplicates a column when wrapping around col 0.
	bm := beatmap.NewBeatMap()
	bm.Mode = 0
	bm.Diff = difficulty.NewDifficulty(8, 4, 8, 8)
	bm.HitObjects = []objects.IHitObject{
		objects.CreateObject([]string{"480", "192", "500", "1", "4", "0:0:0:0:"}),  // col 3, Finish -> 3-note chord
		objects.CreateObject([]string{"256", "192", "1000", "8", "0", "1000"}),     // zero-length spinner
	}
	got, kc, _ := ConvertBeatmap(bm, difficulty.Key4)
	if kc != 4 {
		t.Fatalf("expected 4K, got %d", kc)
	}
	seen500 := make(map[int]bool)
	for _, n := range got {
		if n.StartTime == 500 {
			if seen500[n.Column] {
				t.Fatalf("duplicate column %d in 4K Finish chord at t=500", n.Column)
			}
			seen500[n.Column] = true
		}
		if n.StartTime == 1000 && n.IsHold {
			t.Fatalf("zero-length spinner at t=1000 must convert to tap note, got IsHold=true")
		}
	}
	if len(seen500) != 3 {
		t.Fatalf("expected 3 distinct columns for 4K Finish chord, got %d (%v)", len(seen500), seen500)
	}
}
