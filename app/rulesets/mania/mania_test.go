package mania

import (
	"fmt"
	"math"
	"testing"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/beatmap/objects"
	"github.com/wieku/danser-go/app/rulesets/multimode"
	"github.com/wieku/danser-go/app/skin"
	rplpa "github.com/wieku/rplpa"
)

func TestManiaHitWindows(t *testing.T) {
	wMax, w300, w200, w100, w50, wMiss := HitWindows(8, difficulty.None)
	if wMax != 16 {
		t.Fatalf("expected wMax 16, got %v", wMax)
	}
	if w300 != 40 {
		t.Fatalf("expected w300 40 at OD 8, got %v", w300)
	}
	if wMiss <= w300 {
		t.Fatalf("expected wMiss (%v) > w300 (%v)", wMiss, w300)
	}

	_, hr300, hr200, hr100, hr50, hrMiss := HitWindows(8, difficulty.HardRock)
	_, ez300, ez200, ez100, ez50, ezMiss := HitWindows(8, difficulty.Easy)

	if !(hr300 < w300 && hr200 < w200 && hr100 < w100 && hr50 < w50 && hrMiss < wMiss) {
		t.Fatalf("HR should tighten all windows: hr=%v", []float64{hr300, hr200, hr100, hr50, hrMiss})
	}
	if !(ez300 > w300 && ez200 > w200 && ez100 > w100 && ez50 > w50 && ezMiss > wMiss) {
		t.Fatalf("EZ should widen all windows: ez=%v", []float64{ez300, ez200, ez100, ez50, ezMiss})
	}
}

func TestManiaAutoplayAndHoldNote(t *testing.T) {
	build := func() *beatmap.BeatMap {
		bMap := beatmap.NewBeatMap()
		bMap.Mode = 3
		bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),
			objects.CreateObject([]string{"192", "192", "1000", "128", "0", "1500:0:0:0:0:"}),
		)
		return bMap
	}

	bMap := build()
	p := NewManiaPlayer(bMap, nil, "Auto", difficulty.None)
	if !p.isAutoplay {
		t.Fatal("expected autoplay player for empty replay")
	}
	if p.GetHUDState().Accuracy != 1.0 {
		t.Fatalf("expected initial accuracy 1.0 after Reset, got %v", p.GetHUDState().Accuracy)
	}

	for tms := 0; tms <= 2000; tms += 10 {
		p.Update(float64(tms))
	}

	hud := p.GetHUDState()
	if hud.Accuracy != 1.0 {
		t.Fatalf("expected accuracy 1.0, got %v", hud.Accuracy)
	}
	if hud.Grade != "SS" {
		t.Fatalf("expected grade SS, got %s", hud.Grade)
	}
	if hud.CountMiss != 0 {
		t.Fatalf("expected no misses, got %d", hud.CountMiss)
	}
	if hud.Score <= 0 {
		t.Fatalf("expected positive score, got %d", hud.Score)
	}
	if !hud.IsAutoplay {
		t.Fatal("expected HUD to report autoplay")
	}

	rp := build()
	q := NewManiaPlayer(rp, []*rplpa.ReplayData{
		{Time: 500, MouseX: 1},
		{Time: 50, MouseX: 0},
	}, "Replay", difficulty.None)

	for tms := 0; tms <= 2000; tms += 10 {
		q.Update(float64(tms))
	}

	hud = q.GetHUDState()
	if hud.CountGeki < 1 {
		t.Fatalf("expected at least one GEKI from the t=500 hit, got %d", hud.CountGeki)
	}
	if hud.CountMiss < 1 {
		t.Fatalf("expected at least one miss for the unplayed hold note, got %d", hud.CountMiss)
	}
}

func TestManiaKeyCountAndMods(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 18, 8, 8)
	if k := KeyCount(bMap, difficulty.None); k != 18 {
		t.Fatalf("expected Mode 3 CS 18 -> 18K, got %d", k)
	}
	if k := KeyCount(bMap, difficulty.Key5); k != 5 {
		t.Fatalf("expected Key5 mod to force 5K, got %d", k)
	}

	bMap.Mode = 0
	bMap.Diff = difficulty.NewDifficulty(5, 2, 8, 8)
	if k := KeyCount(bMap, difficulty.None); k != 4 {
		t.Fatalf("expected Mode 0 CS 2 clamped to 4K, got %d", k)
	}
	if k := KeyCount(bMap, difficulty.Key8); k != 8 {
		t.Fatalf("expected Key8 mod on Mode 0 to give 8K, got %d", k)
	}

	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "500", "1", "8", "0:0:0:0:"}),  // col 0 -> 3 under Mirror, HitSound=8
		objects.CreateObject([]string{"192", "192", "800", "1", "2", "0:0:0:0:"}), // col 1 -> 2 under Mirror, HitSound=2
	)
	notes, kc, _ := ConvertBeatmap(bMap, difficulty.Mirror)
	if kc != 4 || len(notes) != 2 {
		t.Fatalf("unexpected conversion result: kc=%d len=%d", kc, len(notes))
	}
	if notes[0].Column != 3 || notes[0].HitSound != 8 {
		t.Fatalf("expected col 3 and HitSound 8 under Mirror, got col=%d hs=%d", notes[0].Column, notes[0].HitSound)
	}
	if notes[1].Column != 2 || notes[1].HitSound != 2 {
		t.Fatalf("expected col 2 and HitSound 2 under Mirror, got col=%d hs=%d", notes[1].Column, notes[1].HitSound)
	}
}

func TestManiaSVMostCommonBeatLengthAndMidInterval(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	// Intro 0..1000 at 600ms (100 BPM), main 1000..10000 at 300ms (200 BPM), green SV 2.0x at 2500
	bMap.ParsePoint("0,600,4,1,0,100,1,0")
	bMap.ParsePoint("1000,300,4,1,0,100,1,0")
	bMap.ParsePoint("2500,-50,4,1,0,100,0,0") // inherited 2.0x SV
	bMap.FinalizePoints()

	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "2000", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"64", "192", "3000", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"64", "192", "10000", "1", "0", "0:0:0:0:"}),
	)

	notes, _, segs := ConvertBeatmap(bMap, difficulty.None)
	ref := MostCommonBeatLength(bMap, notes)
	if math.Abs(ref-300.0) > 1e-6 {
		t.Fatalf("expected MostCommonBeatLength 300.0, got %v", ref)
	}

	// Verify mid-interval SV breakpoint at t=2500 is present in segs:
	// Between t=2000 and t=2500: vel = 300/300 = 1.0 -> delta 500
	// Between t=2500 and t=3000: vel = 300/(300*0.5) = 2.0 -> delta 1000
	// Total scroll delta between 2000 and 3000 must be 1500.
	p2000 := ScrollPosAt(segs, 2000)
	p2500 := ScrollPosAt(segs, 2500)
	p3000 := ScrollPosAt(segs, 3000)
	if math.Abs((p2500-p2000)-500.0) > 1e-6 {
		t.Fatalf("expected scroll delta [2000..2500] = 500, got %v", p2500-p2000)
	}
	if math.Abs((p3000-p2500)-1000.0) > 1e-6 {
		t.Fatalf("expected scroll delta [2500..3000] = 1000, got %v", p3000-p2500)
	}

	// Verify pre-segs[0] and post-segs[last] linear extrapolation.
	pNeg := ScrollPosAt(segs, -500)
	expectedPre := segs[0].Position + (-500-segs[0].Time)*segs[0].Velocity
	if math.Abs(pNeg-expectedPre) > 1e-6 {
		t.Fatalf("expected pre-extrapolated scroll %v, got %v", expectedPre, pNeg)
	}
	last := segs[len(segs)-1]
	pPost := ScrollPosAt(segs, last.Time+400)
	expectedPost := last.Position + 400*last.Velocity
	if math.Abs(pPost-expectedPost) > 1e-6 {
		t.Fatalf("expected post-extrapolated scroll %v, got %v", expectedPost, pPost)
	}
}

func TestManiaBarLinesGeneration(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	// 500ms beat, 4/4 -> 2000ms measure; second section at 4000ms omits first barline
	bMap.ParsePoint("0,500,4,1,0,100,1,0")
	bMap.ParsePoint("4000,500,4,1,0,100,1,8") // OmitFirstBarLine
	bMap.FinalizePoints()
	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "6500", "1", "0", "0:0:0:0:"}),
	)

	notes, _, _ := ConvertBeatmap(bMap, difficulty.None)
	bars := BuildBarLines(bMap, notes)
	// Section 0: 0, 2000 (4000 excluded because next section starts at 4000)
	// Section 1: 4000 omitted, 6000 included
	want := []float64{0, 2000, 6000}
	if len(bars) != len(want) {
		t.Fatalf("expected barlines %v, got %v", want, bars)
	}
	for i := range want {
		if math.Abs(bars[i]-want[i]) > 1e-6 {
			t.Fatalf("barline[%d]: expected %v, got %v", i, want[i], bars[i])
		}
	}
}

func TestManiaMissJudgeAndEarlyLNRelease(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8) // OD8: wMiss = 164ms
	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),          // col 0 tap at 500
		objects.CreateObject([]string{"192", "192", "1000", "128", "0", "2000:0:0:0:0:"}), // col 1 LN 1000..2000
	)

	// Replay: miss col 0 tap; hit col 1 LN head at 1010ms and release early at 1200ms (< 2000 - 164*1.5 = 1754)
	q := NewManiaPlayer(bMap, []*rplpa.ReplayData{
		{Time: 1010, MouseX: 2},
		{Time: 190, MouseX: 0},
	}, "Replay", difficulty.None)

	// Before t=500 + 164 = 664, tap not missed yet; after 670, tap is missed at actual time ~670.
	q.Update(650)
	if q.lastJudgeText != "" {
		t.Fatalf("expected no judgement before miss window, got %q", q.lastJudgeText)
	}
	q.Update(670)
	if q.lastJudgeText != "MISS" {
		t.Fatalf("expected lastJudgeText == \"MISS\", got %q", q.lastJudgeText)
	}
	if math.Abs(q.lastJudgeTime-670.0) > 1e-6 {
		t.Fatalf("expected lastJudgeTime at actual miss time 670, got %v", q.lastJudgeTime)
	}

	// Hit LN head at 1010
	q.Update(1010)
	if !q.notes[1].Holding {
		t.Fatal("expected LN to be holding at 1010")
	}
	if math.Abs(q.lastJudgeTime-1010.0) > 1e-6 {
		t.Fatalf("expected lastJudgeTime == 1010, got %v", q.lastJudgeTime)
	}
	if math.Abs(q.burstTimes[1]-1010.0) > 1e-6 {
		t.Fatalf("expected burstTimes[1] == 1010 on non-miss hit, got %v", q.burstTimes[1])
	}

	// Advance past 1100 tick so combo > 1, then release early at 1200
	q.Update(1150)
	if q.combo < 2 {
		t.Fatalf("expected hold tick to build combo >= 2, got %d", q.combo)
	}
	q.Update(1200)
	if !q.notes[1].Dropped || q.notes[1].Holding {
		t.Fatalf("expected LN dropped=true and holding=false on early release, got dropped=%v holding=%v", q.notes[1].Dropped, q.notes[1].Holding)
	}
	if q.combo != 0 {
		t.Fatalf("expected combo broken to 0 on early LN release, got %d", q.combo)
	}
	if q.Count50 != 1 {
		t.Fatalf("expected Count50 == 1 from early LN release, got %d", q.Count50)
	}
	if q.lastJudgeText != "50" || math.Abs(q.lastJudgeTime-1200.0) > 1e-6 {
		t.Fatalf("expected judge 50 at t=1200, got %q at %v", q.lastJudgeText, q.lastJudgeTime)
	}
}

func TestManiaScrollSpeedDecoupledFromHitPositionAndPickTexCol(t *testing.T) {
	scrollWin := computeScrollWindowMs(26.0, difficulty.None, false, 500.0)
	scrollWinDT := computeScrollWindowMs(26.0, difficulty.DoubleTime, false, 500.0)
	if math.Abs(scrollWinDT-scrollWin*multimode.ClockRate(difficulty.DoubleTime)) > 1e-6 {
		t.Fatalf("expected DT scrollWindowMs scaled by ClockRate: base=%v dt=%v", scrollWin, scrollWinDT)
	}

	// Compare displacement from hitY when HitPosition=402 vs HitPosition=480 (1080p: s480 = 1080/480 = 2.25)
	s480 := 1080.0 / 480.0
	scrollDist := 402.0 * s480
	dy402 := noteYAt(402*s480, -1, 1000, 800, scrollWin, scrollDist) - 402*s480
	dy480 := noteYAt(480*s480, -1, 1000, 800, scrollWin, scrollDist) - 480*s480
	if math.Abs(dy402-dy480) > 1e-6 {
		t.Fatalf("scroll velocity must be independent of HitPosition: dy402=%v dy480=%v", dy402, dy480)
	}

	// pickTexCol must NOT steal another column's texture
	list := []string{"", "", "mania-noteS", "", ""}
	if got := pickTexCol(list, 0, "mania-note1"); got != "mania-note1" {
		t.Fatalf("expected fallback \"mania-note1\", got %q", got)
	}
	if got := pickTexCol(list, 2, "mania-noteS-fallback"); got != "mania-noteS" {
		t.Fatalf("expected column 2 texture \"mania-noteS\", got %q", got)
	}
}

func TestManiaOrderedHitPolicy(t *testing.T) {
	buildTwoNotes := func() *beatmap.BeatMap {
		bMap := beatmap.NewBeatMap()
		bMap.Mode = 3
		bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8) // OD8: wMax=16.5, w300=40, wMiss=164
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{"64", "192", "1000", "1", "0", "0:0:0:0:"}),
			objects.CreateObject([]string{"64", "192", "1060", "1", "0", "0:0:0:0:"}),
		)
		return bMap
	}

	// Case 1: Late hit at t=1035 (< 1060) is closer to 1060 (25ms) than 1000 (35ms),
	// but OrderedHitPolicy must NOT skip 1000 because 1035 < 1060.
	p := NewManiaPlayer(buildTwoNotes(), []*rplpa.ReplayData{
		{Time: 1035, MouseX: 1},
		{Time: 10, MouseX: 0},
		{Time: 20, MouseX: 1},
		{Time: 10, MouseX: 0},
	}, "Ordered", difficulty.None)
	for tms := 0; tms <= 1500; tms += 10 {
		p.Update(float64(tms))
	}
	hud := p.GetHUDState()
	if hud.CountMiss != 0 || hud.Count300 != 1 || hud.CountGeki != 1 || hud.MaxCombo != 2 {
		t.Fatalf("expected 300g=1 300=1 Miss=0 MaxCombo=2, got 300g=%d 300=%d Miss=%d MaxCombo=%d",
			hud.CountGeki, hud.Count300, hud.CountMiss, hud.MaxCombo)
	}

	// Case 2: Pressing at t=1065 (>= 1060) hits the 1060 note and force-misses the 1000 note.
	q := NewManiaPlayer(buildTwoNotes(), []*rplpa.ReplayData{
		{Time: 1065, MouseX: 1},
		{Time: 20, MouseX: 0},
	}, "ForceMiss", difficulty.None)
	for tms := 0; tms <= 1500; tms += 10 {
		q.Update(float64(tms))
	}
	qHud := q.GetHUDState()
	if qHud.CountGeki != 1 || qHud.CountMiss != 1 {
		t.Fatalf("expected 300g=1 Miss=1, got 300g=%d Miss=%d", qHud.CountGeki, qHud.CountMiss)
	}
}

func TestManiaSimultaneousTimingPointsAndPostObjectClamp(t *testing.T) {
	makeMap := func(lines []string) *beatmap.BeatMap {
		bMap := beatmap.NewBeatMap()
		bMap.Mode = 3
		bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
		for _, ln := range lines {
			bMap.ParsePoint(ln)
		}
		bMap.FinalizePoints()
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),
			objects.CreateObject([]string{"64", "192", "2000", "1", "0", "0:0:0:0:"}),
		)
		return bMap
	}

	m1 := makeMap([]string{
		"0,500,4,1,0,100,1,0",
		"1000,-50,4,1,0,100,0,0",
		"1000,250,4,1,0,100,1,0",
	})
	m2 := makeMap([]string{
		"0,500,4,1,0,100,1,0",
		"1000,250,4,1,0,100,1,0",
		"1000,-50,4,1,0,100,0,0",
	})

	_, _, s1 := ConvertBeatmap(m1, difficulty.None)
	_, _, s2 := ConvertBeatmap(m2, difficulty.None)

	for _, tm := range []float64{0, 500, 1000, 1500, 2000, 2500} {
		p1 := ScrollPosAt(s1, tm)
		p2 := ScrollPosAt(s2, tm)
		if math.Abs(p1-p2) > 1e-6 {
			t.Fatalf("simultaneous timing point order changed scroll at t=%v: %v vs %v", tm, p1, p2)
		}
	}

	// Verify t=1000..2000 uses red 250ms * green 2.0x = refBase(500)/125 = 4.0x velocity
	if got := ScrollPosAt(s1, 2000) - ScrollPosAt(s1, 1000); math.Abs(got-4000.0) > 1e-6 {
		t.Fatalf("expected scroll delta [1000..2000] = 4000, got %v", got)
	}

	// Inherited point preceding first uninherited point must use clamp(-100/beatLen, 0.1, 10.0)
	mPre := beatmap.NewBeatMap()
	mPre.Mode = 3
	mPre.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	mPre.ParsePoint("0,-50,4,1,0,100,0,0")  // 2.0x before first red line
	mPre.ParsePoint("500,-5,4,1,0,100,0,0")  // clamped to 10.0x before first red line
	mPre.ParsePoint("1000,500,4,1,0,100,1,0")
	mPre.FinalizePoints()
	mPre.HitObjects = append(mPre.HitObjects,
		objects.CreateObject([]string{"64", "192", "0", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"64", "192", "2000", "1", "0", "0:0:0:0:"}),
	)
	_, _, sPre := ConvertBeatmap(mPre, difficulty.None)
	if got := ScrollPosAt(sPre, 500) - ScrollPosAt(sPre, 0); math.Abs(got-1000.0) > 1e-6 {
		t.Fatalf("expected pre-uninherited inherited SV delta [0..500] = 1000, got %v", got)
	}
	if got := ScrollPosAt(sPre, 1000) - ScrollPosAt(sPre, 500); math.Abs(got-5000.0) > 1e-3 {
		t.Fatalf("expected clamped pre-uninherited SV delta [500..1000] = 5000, got %v", got)
	}

	// MostCommonBeatLength must clamp endT to lastTime so post-object timing points cannot skew it
	mClamp := beatmap.NewBeatMap()
	mClamp.Mode = 3
	mClamp.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	mClamp.ParsePoint("0,500,4,1,0,100,1,0")
	mClamp.ParsePoint("4000,200,4,1,0,100,1,0")
	mClamp.ParsePoint("5000,200,4,1,0,100,1,0")
	mClamp.ParsePoint("100000,200,4,1,0,100,1,0")
	mClamp.FinalizePoints()
	mClamp.HitObjects = append(mClamp.HitObjects,
		objects.CreateObject([]string{"64", "192", "4500", "1", "0", "0:0:0:0:"}),
	)
	notes, _, _ := ConvertBeatmap(mClamp, difficulty.None)
	if bl := MostCommonBeatLength(mClamp, notes); math.Abs(bl-500.0) > 1e-6 {
		t.Fatalf("expected MostCommonBeatLength 500.0 with endT clamped to lastTime=4500, got %v", bl)
	}
}

func TestManiaRandomPermutationBijective(t *testing.T) {
	for kc := 1; kc <= 18; kc++ {
		perm := RandomColumns(kc)
		if len(perm) != kc {
			t.Fatalf("keyCount %d: expected len %d, got %d", kc, kc, len(perm))
		}
		seen := make([]bool, kc)
		for _, c := range perm {
			if c < 0 || c >= kc || seen[c] {
				t.Fatalf("keyCount %d: permutation not bijective: %v", kc, perm)
			}
			seen[c] = true
		}
		// Deterministic: same seed every run.
		again := RandomColumns(kc)
		for i := range perm {
			if perm[i] != again[i] {
				t.Fatalf("keyCount %d: RandomColumns not deterministic", kc)
			}
		}
	}

	// Conversion under Random preserves note count exactly.
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	for i := 0; i < 20; i++ {
		x := float64((i % 4) * 128)
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{fmt.Sprintf("%.0f", x), "192", fmt.Sprintf("%d", 500+i*100), "1", "0", "0:0:0:0:"}))
	}
	plain, _, _ := ConvertBeatmap(bMap, difficulty.None)
	randNotes, kc, _ := ConvertBeatmap(bMap, difficulty.Random)
	if kc != 4 || len(randNotes) != len(plain) {
		t.Fatalf("expected same note count under Random, got %d vs %d (kc=%d)", len(randNotes), len(plain), kc)
	}
	perm := RandomColumns(kc)
	for i := range plain {
		if randNotes[i].Column != perm[plain[i].Column] {
			t.Fatalf("note %d: expected column %d under Random perm, got %d", i, perm[plain[i].Column], randNotes[i].Column)
		}
	}
}

func TestManiaMirror7KMiddleColumnFixed(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 7, 8, 8)
	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"0", "192", "500", "1", "0", "0:0:0:0:"}),    // col 0 -> 6
		objects.CreateObject([]string{"256", "192", "600", "1", "0", "0:0:0:0:"}),  // middle col 3 -> 3 (fixed)
		objects.CreateObject([]string{"384", "192", "700", "1", "0", "0:0:0:0:"}),  // col 3? 384*7/512=5.25 -> col 5 -> 1
	)
	notes, kc, _ := ConvertBeatmap(bMap, difficulty.Mirror)
	if kc != 7 {
		t.Fatalf("expected 7K, got %d", kc)
	}
	if notes[0].Column != 6 {
		t.Fatalf("expected col 0 -> 6 under Mirror 7K, got %d", notes[0].Column)
	}
	if notes[1].Column != 3 {
		t.Fatalf("expected middle column to stay fixed under Mirror 7K, got %d", notes[1].Column)
	}
	if notes[2].Column != 1 {
		t.Fatalf("expected col 5 -> 1 under Mirror 7K, got %d", notes[2].Column)
	}
}

func TestManiaCoverCalculations(t *testing.T) {
	const H = 480.0

	// HD/FI base coverage: 160px at combo 0, growing to 0.56*H at combo >= 1000.
	if got := maniaHideCoverHeight(0, H); math.Abs(got-160.0) > 1e-6 {
		t.Fatalf("expected base cover 160 at combo 0, got %v", got)
	}
	if got := maniaHideCoverHeight(500, H); math.Abs(got-(160.0+(0.56*480.0-160.0)*0.5)) > 1e-6 {
		t.Fatalf("expected linear ramp at combo 500, got %v", got)
	}
	if got := maniaHideCoverHeight(2000, H); math.Abs(got-0.56*H) > 1e-6 {
		t.Fatalf("expected max cover 0.56*H at combo >= ramp, got %v", got)
	}
	// FadeIn shares the same scaling as HD.
	if maniaHideCoverHeight(37, H) != maniaHideCoverHeight(37, H) {
		t.Fatal("cover height must be deterministic")
	}

	// FL: symmetric window, narrows with combo, stays within playfield.
	cy0, half0 := maniaFlashlightWindow(0, H)
	cy1, half1 := maniaFlashlightWindow(2000, H)
	if math.Abs(cy0-cy1) > 1e-6 {
		t.Fatalf("FL centerY must not move with combo: %v vs %v", cy0, cy1)
	}
	if !(half1 < half0 && half0 > 0 && half1 >= 0) {
		t.Fatalf("FL window must narrow with combo: half0=%v half1=%v", half0, half1)
	}
	for _, combo := range []float64{0, 250, 1000, 5000} {
		cy, hw := maniaFlashlightWindow(combo, H)
		if cy-hw < 0 || cy+hw > H {
			t.Fatalf("FL window out of bounds at combo %v: cy=%v half=%v", combo, cy, hw)
		}
	}
}

func TestManiaScoreV2Perfect(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8) // OD 8
	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"192", "192", "1000", "1", "0", "0:0:0:0:"}),
	)

	p := NewManiaPlayer(bMap, []*rplpa.ReplayData{
		{Time: 500, MouseX: 1},
		{Time: 10, MouseX: 0},
		{Time: 500, MouseX: 2},
	}, "SV2", difficulty.ScoreV2)
	for tms := 0; tms <= 1500; tms += 10 {
		p.Update(float64(tms))
	}

	hud := p.GetHUDState()
	if hud.CountGeki != 2 || hud.CountMiss != 0 {
		t.Fatalf("expected 2 GEKI 0 Miss under SV2, got geki=%d miss=%d", hud.CountGeki, hud.CountMiss)
	}
	// Perfect run: bonus stays 100, each note contributes 320 + 32*sqrt(100) = 640.
	// score = round(1e6 * 2*640 / (640*2)) = 1000000.
	want := int64(1000000)
	if p.score != want {
		t.Fatalf("expected ScoreV2 perfect score %d, got %d", want, p.score)
	}
}

func TestManiaHitWindowsEZHRValues(t *testing.T) {
	wMax, w300, w200, w100, w50, wMiss := HitWindows(8, difficulty.None)
	_, ez300, ez200, ez100, ez50, ezMiss := HitWindows(8, difficulty.Easy)
	_, hr300, hr200, hr100, hr50, hrMiss := HitWindows(8, difficulty.HardRock)
	dtMax, dt300, _, _, _, _ := HitWindows(8, difficulty.DoubleTime)
	htMax, ht300, _, _, _, _ := HitWindows(8, difficulty.HalfTime)

	// Base (OD 8): MAX=16, 300=64-24=40, 200=97-24=73, 100=127-24=103, 50=151-24=127, Miss=188-24=164.
	if wMax != 16 || w300 != 40 || math.Abs(w200-73) > 1e-9 || math.Abs(w100-103) > 1e-9 || math.Abs(w50-127) > 1e-9 || math.Abs(wMiss-164) > 1e-9 {
		t.Fatalf("unexpected base windows: %v %v %v %v %v %v", wMax, w300, w200, w100, w50, wMiss)
	}
	// EZ: floor(*1.4), HR: floor(/1.4).
	if ez200 != math.Floor(73*1.4) || ez100 != math.Floor(103*1.4) || ez300 != math.Floor(40*1.4) || ez50 != math.Floor(127*1.4) || ezMiss != math.Floor(164*1.4) {
		t.Fatalf("unexpected EZ windows: %v %v %v", ez300, ez50, ezMiss)
	}
	if hr100 != math.Floor(103/1.4) || hr300 != math.Floor(40/1.4) || hr200 != math.Floor(73/1.4) || hr50 != math.Floor(127/1.4) || hrMiss != math.Floor(164/1.4) {
		t.Fatalf("unexpected HR windows: %v %v %v %v", hr300, hr200, hr50, hrMiss)
	}
	// DT/HT change clock rate (real time), not the judgement windows themselves.
	if dtMax != wMax || dt300 != w300 || htMax != wMax || ht300 != w300 {
		t.Fatalf("DT/HT must not alter OD windows: dt=%v/%v ht=%v/%v", dtMax, dt300, htMax, ht300)
	}
}

func TestManiaScrollUpscrollDownscrollSymmetry(t *testing.T) {
	scrollWin := computeScrollWindowMs(26.0, difficulty.None, false, 500.0)
	dist := 402.0

	// Same |noteScroll - nowScroll| offset must produce mirrored displacement
	// for upscroll (+1) and downscroll (-1).
	for _, delta := range []float64{100, 500, 1200} {
		down := noteYAt(402, -1, 800+delta, 800, scrollWin, dist) - 402
		up := noteYAt(402, +1, 800+delta, 800, scrollWin, dist) - 402
		if math.Abs(down+up) > 1e-9 {
			t.Fatalf("upscroll/downscroll not symmetric at delta %v: down=%v up=%v", delta, down, up)
		}
	}
}

func TestManiaLNTailAnchorAndBounds(t *testing.T) {
	// Downscroll with visible tail (tailH > 0): tail sits in [y2 - tailH, y2], flipped vertically, body meets tail center y2 - tailH/2
	topY, botY, tailY, tailFlipY := computeLNVerticalBounds(800, 300, 60, 40, false)
	if topY != 280 || botY != 770 || tailY != 260 || !tailFlipY {
		t.Fatalf("downscroll tailH>0 mismatch: got topY=%v botY=%v tailY=%v flip=%v, want 280, 770, 260, true", topY, botY, tailY, tailFlipY)
	}

	// Downscroll with placeholder tail (tailH == 0): body ends at y2
	topY, botY, _, tailFlipY = computeLNVerticalBounds(800, 300, 60, 0, false)
	if topY != 300 || botY != 770 || !tailFlipY {
		t.Fatalf("downscroll tailH==0 mismatch: got topY=%v botY=%v flip=%v, want 300, 770, true", topY, botY, tailFlipY)
	}

	// Upscroll with visible tail (tailH > 0): tail sits in [y2, y2 + tailH], unflipped, body meets tail center y2 + tailH/2
	topY, botY, tailY, tailFlipY = computeLNVerticalBounds(200, 700, 60, 40, true)
	if topY != 230 || botY != 720 || tailY != 700 || tailFlipY {
		t.Fatalf("upscroll tailH>0 mismatch: got topY=%v botY=%v tailY=%v flip=%v, want 230, 720, 700, false", topY, botY, tailY, tailFlipY)
	}

	// Upscroll with placeholder tail (tailH == 0): body ends at y2
	topY, botY, _, tailFlipY = computeLNVerticalBounds(200, 700, 60, 0, true)
	if topY != 230 || botY != 700 || tailFlipY {
		t.Fatalf("upscroll tailH==0 mismatch: got topY=%v botY=%v flip=%v, want 230, 700, false", topY, botY, tailFlipY)
	}
}

func TestManiaHoldTicksFrameStepIndependent(t *testing.T) {
	runSteps := func(bMap *beatmap.BeatMap, frames []*rplpa.ReplayData, start, end, step int) multimode.HUDState {
		p := NewManiaPlayer(bMap, frames, "StepTest", difficulty.None)
		for tms := start; tms <= end; tms += step {
			p.Update(float64(tms))
		}
		p.Update(float64(end))
		return p.GetHUDState()
	}

	assertSameHUD := func(label string, a, b multimode.HUDState) {
		t.Helper()
		if a.Combo != b.Combo || a.MaxCombo != b.MaxCombo ||
			a.CountGeki != b.CountGeki || a.Count300 != b.Count300 ||
			a.Count50 != b.Count50 || a.Score != b.Score {
			t.Fatalf("%s mismatch between 1ms and 16ms steps:\n  1ms:  combo=%d max=%d geki=%d 300=%d 50=%d score=%d\n  16ms: combo=%d max=%d geki=%d 300=%d 50=%d score=%d",
				label,
				a.Combo, a.MaxCombo, a.CountGeki, a.Count300, a.Count50, a.Score,
				b.Combo, b.MaxCombo, b.CountGeki, b.Count300, b.Count50, b.Score)
		}
	}

	// Case 1: 2005ms LN held across 20 ticks (1100..3000) with release at 3005ms mid-frame (2992 -> 3008).
	makeFullHoldMap := func() *beatmap.BeatMap {
		bMap := beatmap.NewBeatMap()
		bMap.Mode = 3
		bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{"64", "192", "1000", "128", "0", "3005:0:0:0:0:"}),
		)
		return bMap
	}
	fullReplay := []*rplpa.ReplayData{
		{Time: 1000, MouseX: 1},
		{Time: 2005, MouseX: 0},
	}
	full1ms := runSteps(makeFullHoldMap(), fullReplay, 0, 3500, 1)
	full16ms := runSteps(makeFullHoldMap(), fullReplay, 0, 3500, 16)
	assertSameHUD("full-hold mid-frame release", full1ms, full16ms)
	if full1ms.Combo != 21 {
		t.Fatalf("expected ScoreV1 full hold combo 21 (head + 20 ticks), got %d", full1ms.Combo)
	}
	if full1ms.CountGeki != 1 {
		t.Fatalf("expected ScoreV1 full hold to record 1 combined MAX judgement, got %d", full1ms.CountGeki)
	}

	// Case 2: 2000ms LN (1000..3000) released early mid-frame at 1205ms (1194 -> 1210 straddles 1200 tick and 1205 release).
	makeEarlyMap := func() *beatmap.BeatMap {
		bMap := beatmap.NewBeatMap()
		bMap.Mode = 3
		bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{"64", "192", "1000", "128", "0", "3000:0:0:0:0:"}),
		)
		return bMap
	}
	earlyReplay := []*rplpa.ReplayData{
		{Time: 1000, MouseX: 1},
		{Time: 205, MouseX: 0},
	}
	early1ms := runSteps(makeEarlyMap(), earlyReplay, 10, 3500, 1)
	early16ms := runSteps(makeEarlyMap(), earlyReplay, 10, 3500, 16)
	assertSameHUD("early release mid-frame", early1ms, early16ms)
	if early1ms.MaxCombo != 3 || early1ms.Combo != 0 || early1ms.Count50 != 1 {
		t.Fatalf("expected MaxCombo=3 Combo=0 Count50=1, got MaxCombo=%d Combo=%d Count50=%d",
			early1ms.MaxCombo, early1ms.Combo, early1ms.Count50)
	}

	// Case 3: Autoplay on 2005ms LN must also stay step-independent.
	auto1ms := runSteps(makeFullHoldMap(), nil, 0, 3500, 1)
	auto16ms := runSteps(makeFullHoldMap(), nil, 0, 3500, 16)
	assertSameHUD("autoplay full hold", auto1ms, auto16ms)
	if auto1ms.Combo != 21 {
		t.Fatalf("expected ScoreV1 autoplay combo 21, got %d", auto1ms.Combo)
	}

	// Case 4: ScoreV2 judges head and tail separately with no 100ms body combo ticks (combo 2, 2 MAX judgements).
	sv2 := NewManiaPlayer(makeFullHoldMap(), fullReplay, "SV2Hold", difficulty.ScoreV2)
	for tms := 0; tms <= 3500; tms += 10 {
		sv2.Update(float64(tms))
	}
	sv2Hud := sv2.GetHUDState()
	if sv2Hud.Combo != 2 || sv2Hud.CountGeki != 2 {
		t.Fatalf("expected ScoreV2 full hold combo 2 and 2 MAX judgements, got combo=%d geki=%d", sv2Hud.Combo, sv2Hud.CountGeki)
	}
}

func TestManiaParseModsAndRaw(t *testing.T) {
	cases := []struct {
		raw  string
		want difficulty.Modifier
	}{
		{"MR", difficulty.Mirror},
		{"RD", difficulty.Random},
		{"FI", difficulty.FadeIn},
		{"HD", difficulty.Hidden},
		{"FL", difficulty.Flashlight},
		{"DT", difficulty.DoubleTime},
		{"NC", difficulty.Nightcore | difficulty.DoubleTime},
		{"HT", difficulty.HalfTime},
		{"EZ", difficulty.Easy},
		{"HR", difficulty.HardRock},
		{"NF", difficulty.NoFail},
		{"SD", difficulty.SuddenDeath},
		{"PF", difficulty.Perfect | difficulty.SuddenDeath},
		{"AT", difficulty.Autoplay},
		{"V2", difficulty.ScoreV2},
		{"DTMR", difficulty.DoubleTime | difficulty.Mirror},
		{"hd, fi + mr", difficulty.Hidden | difficulty.FadeIn | difficulty.Mirror},
		{"1073741824", difficulty.LastMod},
		{"34359738368", difficulty.Mirror},
	}
	for _, tc := range cases {
		got := difficulty.ParseModsRaw(tc.raw)
		if got != tc.want {
			t.Errorf("ParseModsRaw(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
	if got := difficulty.ParseMods("DTMR"); got != (difficulty.DoubleTime | difficulty.Mirror) {
		t.Errorf("ParseMods(\"DTMR\") = %d, want %d", got, difficulty.DoubleTime|difficulty.Mirror)
	}
}

func TestSplitStagesColumnX(t *testing.T) {
	ini := &skin.ManiaKeyInfo{SplitStages: true, StageSeparation: 50}
	gap, left := computeStageSplit(4, ini, 2.0)
	if gap != 100 || left != 2 {
		t.Fatalf("computeStageSplit(4, SplitStages=true, sep=50, s480=2) = (%v, %d), want (100, 2)", gap, left)
	}
	colW := []float64{30, 30, 30, 30}
	colX := computeColumnX(4, colW, nil, 100, gap, left, nil)
	want := []float64{100, 130, 260, 290}
	for i := range want {
		if colX[i] != want[i] {
			t.Errorf("colX[%d] = %v, want %v", i, colX[i], want[i])
		}
	}

	noGap, noLeft := computeStageSplit(4, &skin.ManiaKeyInfo{SplitStages: false}, 2.0)
	if noGap != 0 || noLeft != 0 {
		t.Fatalf("expected no split when SplitStages=false, got (%v, %d)", noGap, noLeft)
	}
	defGap, defLeft := computeStageSplit(10, nil, 1.0)
	if defGap != 40 || defLeft != 5 {
		t.Fatalf("expected default 10K split (40, 5), got (%v, %d)", defGap, defLeft)
	}
}

func TestManiaCoverGradientDirection(t *testing.T) {
	const steps = 12
	// edgeAtBottom=true (top cover: FI downscroll, HD upscroll, FL top):
	// strip 0 touches solid block (highest alpha), strip steps-1 faces playfield (lowest alpha).
	for i := 1; i < steps; i++ {
		prev := coverStripAlpha(i-1, steps, true, 1.0)
		curr := coverStripAlpha(i, steps, true, 1.0)
		if !(curr < prev) {
			t.Fatalf("edgeAtBottom=true must decrease downward: strip %d (%v) >= strip %d (%v)", i, curr, i-1, prev)
		}
	}
	// edgeAtBottom=false (bottom cover: HD downscroll, FI upscroll, FL bottom):
	// strip 0 faces playfield (lowest alpha), strip steps-1 touches solid block (highest alpha).
	for i := 1; i < steps; i++ {
		prev := coverStripAlpha(i-1, steps, false, 1.0)
		curr := coverStripAlpha(i, steps, false, 1.0)
		if !(curr > prev) {
			t.Fatalf("edgeAtBottom=false must increase downward: strip %d (%v) <= strip %d (%v)", i, curr, i-1, prev)
		}
	}
}

func TestManiaTexKindSpecialStyleAndSplitStages(t *testing.T) {
	// 8K with SpecialStyle=1 (left scratch lane, e.g. 7K+1 BMS).
	wantLeft := []string{"S", "1", "2", "1", "2", "1", "2", "1"}
	for c, w := range wantLeft {
		if got := maniaTexKindStyled(c, 8, 0, 1); got != w {
			t.Errorf("8K SpecialStyle=1 col %d = %q, want %q", c, got, w)
		}
	}
	// 8K with SpecialStyle=2 (right scratch lane).
	wantRight := []string{"1", "2", "1", "2", "1", "2", "1", "S"}
	for c, w := range wantRight {
		if got := maniaTexKindStyled(c, 8, 0, 2); got != w {
			t.Errorf("8K SpecialStyle=2 col %d = %q, want %q", c, got, w)
		}
	}
	// 10K SplitStages (5K + 5K): each half has its own center S column (cols 2 and 7).
	want10K := []string{"1", "2", "S", "2", "1", "1", "2", "S", "2", "1"}
	for c, w := range want10K {
		if got := maniaTexKindStyled(c, 10, 5, 0); got != w {
			t.Errorf("10K split col %d = %q, want %q", c, got, w)
		}
	}
}

func TestManiaAutoplayShortLNAndFastTapIntoLN(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 10, 10) // OD10 strict
	bMap.HitObjects = append(bMap.HitObjects,
		// Tap at 500 followed 20ms later by LN 520..1000 in same column 0.
		objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"64", "192", "520", "128", "0", "1000:0:0:0:0:"}),
		// Very short 10ms LN 1200..1210 in column 1.
		objects.CreateObject([]string{"192", "192", "1200", "128", "0", "1210:0:0:0:0:"}),
	)

	p := NewManiaPlayer(bMap, nil, "Auto", difficulty.HardRock)
	for tms := 0; tms <= 1600; tms += 5 {
		p.Update(float64(tms))
	}
	hud := p.GetHUDState()
	// 1 tap + 2 LNs = 3 ScoreV1 MAX judgements, 0 misses, 0 drops.
	if hud.CountGeki != 3 || hud.CountMiss != 0 || hud.Count50 != 0 || hud.Accuracy != 1.0 {
		t.Fatalf("expected 3 ScoreV1 MAX / 0 miss / 0 drops / 100%% acc, got geki=%d 300=%d 50=%d miss=%d acc=%v",
			hud.CountGeki, hud.Count300, hud.Count50, hud.CountMiss, hud.Accuracy)
	}
}

func TestManiaSuddenDeathAndPerfectPassiveMissAndDrop(t *testing.T) {
	makeMap := func() *beatmap.BeatMap {
		bMap := beatmap.NewBeatMap()
		bMap.Mode = 3
		bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),
		)
		return bMap
	}

	// Passive miss (empty input frame far away) must fail SuddenDeath.
	sd := NewManiaPlayer(makeMap(), []*rplpa.ReplayData{{Time: 100, MouseX: 0}}, "SD", difficulty.SuddenDeath)
	for tms := 0; tms <= 1000; tms += 10 {
		sd.Update(float64(tms))
	}
	if !sd.IsFailed() {
		t.Fatal("expected SuddenDeath to fail on passive miss")
	}

	// Passive miss must fail Perfect.
	pf := NewManiaPlayer(makeMap(), []*rplpa.ReplayData{{Time: 100, MouseX: 0}}, "PF", difficulty.Perfect|difficulty.SuddenDeath)
	for tms := 0; tms <= 1000; tms += 10 {
		pf.Update(float64(tms))
	}
	if !pf.IsFailed() {
		t.Fatal("expected Perfect to fail on passive miss")
	}

	// Early LN drop (combo break) must fail SuddenDeath.
	lnMap := beatmap.NewBeatMap()
	lnMap.Mode = 3
	lnMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	lnMap.HitObjects = append(lnMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "500", "128", "0", "1500:0:0:0:0:"}),
	)
	sdDrop := NewManiaPlayer(lnMap, []*rplpa.ReplayData{
		{Time: 500, MouseX: 1},
		{Time: 150, MouseX: 0},
	}, "SDDrop", difficulty.SuddenDeath)
	for tms := 0; tms <= 1000; tms += 10 {
		sdDrop.Update(float64(tms))
	}
	if !sdDrop.IsFailed() {
		t.Fatal("expected SuddenDeath to fail on early LN drop combo break")
	}
}

func TestManiaScoreV2AccuracyWeighting(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8) // OD8: wMax=16.5, w300=40
	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"192", "192", "1000", "1", "0", "0:0:0:0:"}),
	)
	// Hit 1: exact (MAX=305), Hit 2: +25ms (300=300).
	p := NewManiaPlayer(bMap, []*rplpa.ReplayData{
		{Time: 500, MouseX: 1},
		{Time: 10, MouseX: 0},
		{Time: 515, MouseX: 2},
		{Time: 10, MouseX: 0},
	}, "SV2Acc", difficulty.ScoreV2)
	for tms := 0; tms <= 1300; tms += 10 {
		p.Update(float64(tms))
	}
	hud := p.GetHUDState()
	wantAcc := (305.0 + 300.0) / (2.0 * 305.0)
	if math.Abs(hud.Accuracy-wantAcc) > 1e-6 {
		t.Fatalf("expected ScoreV2 acc %.6f (305/300 weighting), got %.6f", wantAcc, hud.Accuracy)
	}
}

func TestManiaSVStopTeleportAndNegativeBPM(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	// Reference BPM: 120 BPM (500ms) for 0..10000ms.
	// 1000..2000: Stop SV (beatLen = 500000ms -> vel = 0.001, NOT clamped to 0.1)
	// 2000..2010: Teleport SV (beatLen = 1ms -> vel = 500.0, NOT clamped to 10.0)
	// 2010..3010: Negative SV (beatLen = -500ms -> vel = -1.0, reverse scroll)
	// 3010..15000: Normal 120 BPM (500ms -> vel = 1.0, dominates MostCommonBeatLength)
	bMap.ParsePoint("0,500,4,1,0,100,1,0")
	bMap.ParsePoint("1000,500000,4,1,0,100,1,0")
	bMap.ParsePoint("2000,1,4,1,0,100,1,0")
	bMap.ParsePoint("2010,-500,4,1,0,100,1,0")
	bMap.ParsePoint("3010,500,4,1,0,100,1,0")
	bMap.FinalizePoints()
	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"64", "192", "15000", "1", "0", "0:0:0:0:"}),
	)

	_, _, segs := ConvertBeatmap(bMap, difficulty.None)

	// Stop SV [1000..2000]: delta should be 1000 * 0.001 = 1.0 (not 100.0!)
	stopDelta := ScrollPosAt(segs, 2000) - ScrollPosAt(segs, 1000)
	if math.Abs(stopDelta-1.0) > 1e-3 {
		t.Fatalf("expected stop SV delta ~1.0, got %v", stopDelta)
	}

	// Teleport SV [2000..2010]: delta should be 10 * 500 = 5000.0 (not 100.0!)
	tpDelta := ScrollPosAt(segs, 2010) - ScrollPosAt(segs, 2000)
	if math.Abs(tpDelta-5000.0) > 1e-2 {
		t.Fatalf("expected teleport SV delta ~5000.0, got %v", tpDelta)
	}

	// Negative SV [2010..3010]: delta should be 1000 * -1.0 = -1000.0 (reverse scroll!)
	negDelta := ScrollPosAt(segs, 3010) - ScrollPosAt(segs, 2010)
	if math.Abs(negDelta-(-1000.0)) > 1e-2 {
		t.Fatalf("expected negative SV delta ~-1000.0, got %v", negDelta)
	}
}

func TestManiaLivePPSmoothAndExactAtEnd(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	// Build a realistic 120-note stream across 12 seconds with a mid-map diffspike.
	for i := 0; i < 120; i++ {
		tMs := 1000 + i*100
		if i >= 40 && i < 80 {
			tMs = 5000 + (i-40)*45
		} else if i >= 80 {
			tMs = 7000 + (i-80)*100
		}
		x := (i%4)*128 + 64
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{fmt.Sprintf("%d", x), "192", fmt.Sprintf("%d", tMs), "1", "0", "0:0:0:0:"}))
	}

	p := NewManiaPlayer(bMap, nil, "SmoothPP", difficulty.None)
	prevPP := 0.0
	maxJump := 0.0
	for tms := 0; tms <= 13000; tms += 16 {
		p.Update(float64(tms))
		pp := p.GetHUDState().PP
		if math.IsNaN(pp) || math.IsInf(pp, 0) || pp < 0 {
			t.Fatalf("invalid live PP %v at t=%d", pp, tms)
		}
		if d := pp - prevPP; d > maxJump {
			maxJump = d
		}
		prevPP = pp
	}
	hud := p.GetHUDState()
	if math.Abs(hud.PP-hud.SSPP) > 1e-6 {
		t.Fatalf("expected final SS Live PP (%v) == SSPP (%v)", hud.PP, hud.SSPP)
	}
	if maxJump > hud.SSPP*0.15 {
		t.Fatalf("expected smooth live PP climb, got single-frame jump %.2fpp (ssPP=%.2fpp)", maxJump, hud.SSPP)
	}
}

func TestManiaAnimationPolishHoldBlendAndHPInterp(t *testing.T) {
	// Test ColourHold ~80ms smooth blend in/out under NM, DT, and HT.
	for _, tc := range []struct {
		name string
		mods difficulty.Modifier
	}{
		{"NM", difficulty.None},
		{"DT", difficulty.DoubleTime},
		{"HT", difficulty.HalfTime},
	} {
		bMap := beatmap.NewBeatMap()
		bMap.Mode = 3
		bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{"64", "192", "1000", "128", "0", "2000:0:0:0:0:"}),
		)
		p := NewManiaPlayer(bMap, nil, "Anim"+tc.name, tc.mods)
		rate := multimode.ClockRate(tc.mods)
		stepSongMs := 16.0 * rate // 16ms real-time frame step

		// Advance to just before LN start.
		for tm := 0.0; tm < 999.0; tm += stepSongMs {
			p.Update(tm)
		}
		p.Update(999.0)
		if p.holdComboBlend != 0 {
			t.Fatalf("%s: expected holdComboBlend 0 before LN, got %v", tc.name, p.holdComboBlend)
		}

		// Step ~40ms real time into LN: blend should be mid-transition (0 < b < 1).
		p.Update(1000.0)
		p.Update(1000.0 + 40.0*rate)
		if !(p.holdComboBlend > 0.25 && p.holdComboBlend < 0.85) {
			t.Fatalf("%s: expected smooth mid holdComboBlend at +40ms real time, got %v", tc.name, p.holdComboBlend)
		}
		// Another +60ms real time: blend reaches 1.0.
		p.Update(1000.0 + 100.0*rate)
		if p.holdComboBlend != 1.0 {
			t.Fatalf("%s: expected holdComboBlend == 1.0 after >80ms hold, got %v", tc.name, p.holdComboBlend)
		}

		// Advance to end of LN and release, then check smooth fade-out over ~80ms real time.
		for tm := 1000.0 + 100.0*rate; tm < 1999.0; tm += stepSongMs {
			p.Update(tm)
		}
		p.Update(1999.0)
		p.Update(2000.0)
		p.Update(2000.0 + 40.0*rate)
		if !(p.holdComboBlend > 0.15 && p.holdComboBlend < 0.85) {
			t.Fatalf("%s: expected smooth release holdComboBlend at +40ms real time, got %v", tc.name, p.holdComboBlend)
		}
		p.Update(2000.0 + 100.0*rate)
		if p.holdComboBlend != 0.0 {
			t.Fatalf("%s: expected holdComboBlend == 0.0 after >80ms release, got %v", tc.name, p.holdComboBlend)
		}
	}

	// Test vertical HP bar smooth visual interpolation vs mechanical p.hp.
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	// Four missed notes to drop HP from 1.0 -> 0.80.
	for i := 0; i < 4; i++ {
		bMap.HitObjects = append(bMap.HitObjects,
			objects.CreateObject([]string{"64", "192", fmt.Sprintf("%d", 500+i*10), "1", "0", "0:0:0:0:"}))
	}
	p := NewManiaPlayer(bMap, []*rplpa.ReplayData{{Time: 10, MouseX: 0}}, "HPInterp", difficulty.None)
	for tm := 0.0; tm <= 704.0; tm += 16.0 {
		p.Update(tm)
	}
	// Right after misses at ~664..694ms, mechanical hp is 0.80 while displayHP is still gliding smoothly above 0.80.
	if math.Abs(p.hp-0.80) > 1e-6 {
		t.Fatalf("expected mechanical hp == 0.80, got %v", p.hp)
	}
	if p.GetHUDState().HP != p.hp {
		t.Fatalf("HUD HP must reflect exact mechanical hp (%v), got %v", p.hp, p.GetHUDState().HP)
	}
	if !(p.displayHP > p.hp && p.displayHP < 1.0) {
		t.Fatalf("expected displayHP smoothly interpolating in (0.80, 1.0), got %v", p.displayHP)
	}
	// After ~800ms of 16ms frames, displayHP converges to mechanical hp.
	for tm := 720.0; tm <= 1600.0; tm += 16.0 {
		p.Update(tm)
	}
	if math.Abs(p.displayHP-p.hp) > 1e-3 {
		t.Fatalf("expected displayHP to converge to hp (%v), got %v", p.hp, p.displayHP)
	}
}

func TestManiaAnimationPolishHelpers(t *testing.T) {
	// Head-hit LightingN -> LightingL transition over 65ms.
	n0, lA0, lS0 := computeLightingTransition(0)
	nMid, lAMid, lSMid := computeLightingTransition(32.5)
	nEnd, lAEnd, lSEnd := computeLightingTransition(65.0)
	if n0 != 1.0 || lA0 != 0.0 || !(lS0 < 1.0) {
		t.Fatalf("t=0 transition mismatch: n=%v lA=%v lS=%v", n0, lA0, lS0)
	}
	if !(nMid < n0 && nMid > nEnd && lAMid > 0 && lAMid < 1 && lSMid > lS0 && lSMid < 1) {
		t.Fatalf("t=mid transition not monotonic: n=%v lA=%v lS=%v", nMid, lAMid, lSMid)
	}
	if nEnd != 0.50 || lAEnd != 1.0 || lSEnd != 1.0 {
		t.Fatalf("t=end transition mismatch: n=%v lA=%v lS=%v", nEnd, lAEnd, lSEnd)
	}

	// Held LN body glow ramps smoothly from 0 and stays subtle (< 0.25).
	if g0 := holdBodyGlowAlpha(0); g0 != 0 {
		t.Fatalf("expected 0 glow at t=0, got %v", g0)
	}
	if g60 := holdBodyGlowAlpha(60); !(g60 > 0.10 && g60 < 0.25) {
		t.Fatalf("expected subtle hold body glow in (0.10, 0.25) at 60ms, got %v", g60)
	}

	// Low-HP warning pulse inactive at >= 20%, active below 20%.
	rHi, gHi, bHi, glowHi := computeLowHPPulse(0.20, 100.0)
	if rHi != 1 || gHi != 1 || bHi != 1 || glowHi != 0 {
		t.Fatalf("expected no low-HP pulse at 20%%, got (%v,%v,%v,%v)", rHi, gHi, bHi, glowHi)
	}
	// Peak of sin(t*0.015) occurs at t = (pi/2)/0.015 ~= 104.72ms.
	rLo, gLo, bLo, glowLo := computeLowHPPulse(0.10, math.Pi/(2*0.015))
	if !(rLo == 1 && gLo < 1 && bLo < 1 && glowLo > 0.10) {
		t.Fatalf("expected active red low-HP warning pulse at 10%%, got (%v,%v,%v,%v)", rLo, gLo, bLo, glowLo)
	}

	// Combo break fades out, shrinks slightly, and drops downward over 240ms.
	a1, s1, y1, ok1 := computeComboBreakState(120, 1.0)
	if !ok1 || !(a1 > 0 && a1 < 1) || !(s1 < 1 && s1 > 0.8) || !(y1 > 0) {
		t.Fatalf("unexpected combo break mid-state: a=%v s=%v y=%v ok=%v", a1, s1, y1, ok1)
	}
	if _, _, _, okEnd := computeComboBreakState(240, 1.0); okEnd {
		t.Fatal("expected combo break invisible at >= 240ms")
	}
}

func TestManiaBarLinesAndZeroLengthTimingSegments(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 4, 8, 8)
	// 0..2000: 500ms (4/4 -> 2000ms measure)
	// 2000: zero-length overridden red line (1000ms) followed immediately by effective red line (250ms, 4/4 -> 1000ms measure)
	// 3000..3500: negative BPM (-500ms) SV section
	// 3500..4500: normal 500ms
	// 100000: post-object red line far past last note (4500ms)
	bMap.ParsePoint("0,500,4,1,0,100,1,0")
	bMap.ParsePoint("2000,1000,4,1,0,100,1,0")
	bMap.ParsePoint("2000,250,4,1,0,100,1,0")
	bMap.ParsePoint("3000,-500,4,1,0,100,1,0")
	bMap.ParsePoint("3500,500,4,1,0,100,1,0")
	bMap.ParsePoint("100000,500,4,1,0,100,1,0")
	bMap.FinalizePoints()

	bMap.HitObjects = append(bMap.HitObjects,
		objects.CreateObject([]string{"64", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"64", "192", "4500", "1", "0", "0:0:0:0:"}),
	)

	notes, _, segs := ConvertBeatmap(bMap, difficulty.None)
	for i := 1; i < len(segs); i++ {
		if !(segs[i].Time > segs[i-1].Time) {
			t.Fatalf("scroll segments not strictly increasing at %d: %v <= %v", i, segs[i].Time, segs[i-1].Time)
		}
	}
	// Effective BPM at [2000..3000] is 250ms (2.0x relative to refBase 500ms) -> delta 2000.
	if got := ScrollPosAt(segs, 3000) - ScrollPosAt(segs, 2000); math.Abs(got-2000.0) > 1e-6 {
		t.Fatalf("expected scroll delta [2000..3000] = 2000 after zero-length segment, got %v", got)
	}

	bars := BuildBarLines(bMap, notes)
	for _, bt := range bars {
		if bt > 4500.0 {
			t.Fatalf("barline %v generated past last object 4500 (post-object timing point leaked)", bt)
		}
	}
	// Expected barlines: 0 (from 0..2000), 2000 (from effective 2000..3000), 3500 (from 3500..4500).
	want := []float64{0, 2000, 3500}
	if len(bars) != len(want) {
		t.Fatalf("expected barlines %v, got %v", want, bars)
	}
	for i := range want {
		if math.Abs(bars[i]-want[i]) > 1e-6 {
			t.Fatalf("barline[%d] = %v, want %v", i, bars[i], want[i])
		}
	}
}

func TestManiaLNBodyStyleClippingDownAndUpscroll(t *testing.T) {
	type slice struct{ y, h, v0, v1 float64 }
	collect := func(topY, bodyH, unitH, screenH float64, style int, upscroll bool) []slice {
		var out []slice
		emitLNBodySlices(topY, bodyH, unitH, screenH, style, upscroll, func(y, h, v0, v1 float64) {
			out = append(out, slice{y, h, v0, v1})
		})
		return out
	}

	// Style 0 (Stretch): clipped to [0, 1000] when topY=-500, bodyH=1000 (visible [0, 500] = bottom half).
	sDown := collect(-500, 1000, 50, 1000, 0, false)
	if len(sDown) != 1 || sDown[0].y != 0 || sDown[0].h != 500 || math.Abs(sDown[0].v0-0.5) > 1e-6 || math.Abs(sDown[0].v1-1.0) > 1e-6 {
		t.Fatalf("downscroll stretch clip mismatch: %+v", sDown)
	}
	sUp := collect(-500, 1000, 50, 1000, 0, true)
	if len(sUp) != 1 || sUp[0].y != 0 || sUp[0].h != 500 || math.Abs(sUp[0].v0-0.0) > 1e-6 || math.Abs(sUp[0].v1-0.5) > 1e-6 {
		t.Fatalf("upscroll stretch clip mismatch: %+v", sUp)
	}
	// Completely off-screen produces zero slices.
	if got := collect(-200, 100, 50, 1000, 0, false); len(got) != 0 {
		t.Fatalf("expected 0 slices when off-screen, got %+v", got)
	}

	// Styles 2 (RepeatTop), 3 (RepeatBottom), 4 (RepeatTopAndBottom) across both scroll directions:
	// total rendered height on-screen [100, 350] (bodyH=250, unitH=100) must equal 250 with valid [0,1] UVs.
	for _, upscroll := range []bool{false, true} {
		for _, style := range []int{2, 3, 4} {
			sl := collect(100, 250, 100, 1000, style, upscroll)
			if len(sl) == 0 {
				t.Fatalf("style=%d upscroll=%v produced 0 slices", style, upscroll)
			}
			totalH := 0.0
			for _, s := range sl {
				if s.h <= 0 || s.v0 < -1e-6 || s.v1 > 1+1e-6 || s.v0 >= s.v1 {
					t.Fatalf("style=%d upscroll=%v invalid slice: %+v", style, upscroll, s)
				}
				totalH += s.h
			}
			if math.Abs(totalH-250.0) > 1e-4 {
				t.Fatalf("style=%d upscroll=%v totalH=%v, want 250", style, upscroll, totalH)
			}
		}
	}

	// Degenerate tiny unitH (< 0.5) falls back to single clipped stretch slice instead of spinning.
	if got := collect(0, 10000, 0.001, 1000, 2, false); len(got) != 1 || got[0].h != 1000 {
		t.Fatalf("expected single fallback slice for tiny unitH, got %+v", got)
	}
}
