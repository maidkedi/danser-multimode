package catch

import (
	"fmt"
	"math"
	"testing"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/beatmap/objects"
	"github.com/wieku/danser-go/framework/math/vector"
	rplpa "github.com/wieku/rplpa"
)

func TestCatcherWidth(t *testing.T) {
	w4 := CatcherWidth(4)
	w7 := CatcherWidth(7)
	if w4 <= 0 {
		t.Fatalf("CatcherWidth(4) = %f, expected > 0", w4)
	}
	if w7 <= 0 {
		t.Fatalf("CatcherWidth(7) = %f, expected > 0", w7)
	}
	if w7 >= w4 {
		t.Fatalf("expected CatcherWidth(7) < CatcherWidth(4), got %f >= %f", w7, w4)
	}
}

func TestLegacyRandomDeterministic(t *testing.T) {
	r1 := NewLegacyRandom(1337)
	r2 := NewLegacyRandom(1337)
	for i := 0; i < 20; i++ {
		s1 := fmt.Sprintf("%v", r1)
		s2 := fmt.Sprintf("%v", r2)
		if s1 != s2 {
			t.Fatalf("step %d: state %q != state %q", i, s1, s2)
		}
	}
}

func TestCatchAutoplayAndReplay(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 2
	bMap.Diff = difficulty.NewDifficulty(5, 8, 4, 5)
	obj1 := objects.CreateObject([]string{"100", "192", "500", "1", "0", "0:0:0:0:"})
	obj2 := objects.CreateObject([]string{"420", "192", "1000", "1", "0", "0:0:0:0:"})
	bMap.HitObjects = append(bMap.HitObjects, obj1, obj2)

	// Autoplay
	p := NewCatchPlayer(bMap, nil, "Auto", difficulty.None)
	if !p.isAutoplay {
		t.Fatal("expected autoplay with nil replay")
	}
	for tm := 0.0; tm <= 1500.0; tm += 10.0 {
		p.Update(tm)
	}
	hud := p.GetHUDState()
	if hud.Count300 != 2 {
		t.Fatalf("autoplay Count300 = %d, expected 2", hud.Count300)
	}
	if hud.CountMiss != 0 {
		t.Fatalf("autoplay CountMiss = %d, expected 0", hud.CountMiss)
	}
	if hud.Accuracy != 1.0 {
		t.Fatalf("autoplay Accuracy = %f, expected 1.0", hud.Accuracy)
	}
	if hud.Grade != "SS" {
		t.Fatalf("autoplay Grade = %v, expected SS", hud.Grade)
	}

	// Replay holding X=100
	frames := []*rplpa.ReplayData{
		{Time: 0, MouseX: 100},
		{Time: 1500, MouseX: 100},
	}
	p2 := NewCatchPlayer(bMap, frames, "Replay", difficulty.None)
	if p2.isAutoplay {
		t.Fatal("replay should disable autoplay")
	}
	for tm := 0.0; tm <= 1500.0; tm += 10.0 {
		p2.Update(tm)
	}
	hud2 := p2.GetHUDState()
	if hud2.Count300 != 1 {
		t.Fatalf("replay Count300 = %d, expected 1", hud2.Count300)
	}
	if hud2.CountMiss != 1 {
		t.Fatalf("replay CountMiss = %d, expected 1", hud2.CountMiss)
	}
}

func TestCatchCSARModScaling(t *testing.T) {
	bMap := beatmap.NewBeatMap()
	bMap.Mode = 2
	bMap.Diff = difficulty.NewDifficulty(2, 5, 5, 8) // HP=2, CS/OD=5, AR=8

	csNM := effectiveCS(bMap, difficulty.None)
	csEZ := effectiveCS(bMap, difficulty.Easy)
	csHR := effectiveCS(bMap, difficulty.HardRock)
	if csNM != 5 || csEZ != 2.5 || csHR != 6.5 {
		t.Fatalf("effectiveCS NM/EZ/HR = %v/%v/%v, expected 5/2.5/6.5", csNM, csEZ, csHR)
	}

	bHigh := beatmap.NewBeatMap()
	bHigh.Diff = difficulty.NewDifficulty(2, 9, 9, 9)
	if got := effectiveCS(bHigh, difficulty.HardRock); got != 10 {
		t.Fatalf("HR effectiveCS clamp = %v, expected 10", got)
	}
	pNM := NewCatchPlayer(bMap, nil, "NM", difficulty.None)
	pEZ := NewCatchPlayer(bMap, nil, "EZ", difficulty.Easy)
	pHR := NewCatchPlayer(bMap, nil, "HR", difficulty.HardRock)
	if !(pEZ.preempt > pNM.preempt && pNM.preempt > pHR.preempt) {
		t.Fatalf("expected preempt EZ > NM > HR, got %v, %v, %v", pEZ.preempt, pNM.preempt, pHR.preempt)
	}
	pHighHR := NewCatchPlayer(bHigh, nil, "HR", difficulty.HardRock)
	if pHighHR.preempt != stablePreempt(10) {
		t.Fatalf("HR preempt clamp = %v, expected %v", pHighHR.preempt, stablePreempt(10))
	}

	wEZ := CatcherWidth(csEZ)
	wNM := CatcherWidth(csNM)
	wHR := CatcherWidth(csHR)
	if !(wEZ > wNM && wNM > wHR) {
		t.Fatalf("expected CatcherWidth EZ > NM > HR, got %v, %v, %v", wEZ, wNM, wHR)
	}
}

func TestCatchHRHorizontalWalkDeterminismAndBounds(t *testing.T) {
	makeMap := func() *beatmap.BeatMap {
		b := beatmap.NewBeatMap()
		b.Mode = 2
		b.Diff = difficulty.NewDifficulty(2, 5, 5, 8)
		for i := 0; i < 12; i++ {
			tMs := 500 + i*250
			x := 50 + (i%5)*100
			b.HitObjects = append(b.HitObjects,
				objects.CreateObject([]string{fmt.Sprintf("%d", x), "192", fmt.Sprintf("%d", tMs), "1", "0", "0:0:0:0:"}))
		}
		return b
	}

	nm := ConvertBeatmap(makeMap(), difficulty.None)
	hr1 := ConvertBeatmap(makeMap(), difficulty.HardRock)
	hr2 := ConvertBeatmap(makeMap(), difficulty.HardRock)

	if len(hr1) != len(nm) || len(hr2) != len(nm) {
		t.Fatalf("object count mismatch: nm=%d hr1=%d hr2=%d", len(nm), len(hr1), len(hr2))
	}

	shifted := 0
	for i := range hr1 {
		if hr1[i].X != hr2[i].X {
			t.Fatalf("HR walk not deterministic at %d: %v != %v", i, hr1[i].X, hr2[i].X)
		}
		if hr1[i].X < 0 || hr1[i].X > 512 {
			t.Fatalf("HR fruit X out of bounds at %d: %v", i, hr1[i].X)
		}
		if hr1[i].X != nm[i].X {
			shifted++
		}
	}
	if shifted == 0 {
		t.Fatal("expected HR horizontal walk to shift at least one fruit X")
	}
}

func TestCatchRelaxSDPFNF(t *testing.T) {
	makeTwoFruitMap := func() *beatmap.BeatMap {
		b := beatmap.NewBeatMap()
		b.Mode = 2
		b.Diff = difficulty.NewDifficulty(1, 4, 4, 8)
		b.HitObjects = append(b.HitObjects,
			objects.CreateObject([]string{"100", "192", "500", "1", "0", "0:0:0:0:"}),
			objects.CreateObject([]string{"400", "192", "1000", "1", "0", "0:0:0:0:"}),
		)
		return b
	}

	// Relax (RX): follows replay cursor X directly to catch both fruits.
	rxFrames := []*rplpa.ReplayData{
		{Time: 0, MouseX: 100},
		{Time: 500, MouseX: 100},
		{Time: 500, MouseX: 400},
		{Time: 500, MouseX: 400},
	}
	pRX := NewCatchPlayer(makeTwoFruitMap(), rxFrames, "RX", difficulty.Relax)
	for tm := 0.0; tm <= 1500.0; tm += 10.0 {
		pRX.Update(tm)
	}
	if pRX.GetHUDState().Count300 != 2 {
		t.Fatalf("RX expected 2 caught fruits, got %d", pRX.GetHUDState().Count300)
	}

	// SuddenDeath (SD): fails on fruit miss.
	missFrames := []*rplpa.ReplayData{
		{Time: 0, MouseX: 10},
		{Time: 1500, MouseX: 10},
	}
	pSD := NewCatchPlayer(makeTwoFruitMap(), missFrames, "SD", difficulty.SuddenDeath)
	for tm := 0.0; tm <= 1200.0; tm += 10.0 {
		pSD.Update(tm)
	}
	if !pSD.failed {
		t.Fatal("SD should fail on fruit miss")
	}

	// NoFail (NF): survives all misses.
	pNF := NewCatchPlayer(makeTwoFruitMap(), missFrames, "NF", difficulty.NoFail)
	for tm := 0.0; tm <= 1200.0; tm += 10.0 {
		pNF.Update(tm)
	}
	if pNF.failed {
		t.Fatal("NF should never fail")
	}
}

func TestCatchHiddenAndFlashlightVisuals(t *testing.T) {
	if a := catchHiddenAlpha(0.2); a != 1.0 {
		t.Fatalf("catchHiddenAlpha(0.2) = %v, expected 1.0", a)
	}
	if a := catchHiddenAlpha(0.9); a != 0.0 {
		t.Fatalf("catchHiddenAlpha(0.9) = %v, expected 0.0", a)
	}
	mid1 := catchHiddenAlpha(0.50)
	mid2 := catchHiddenAlpha(0.62)
	if !(mid1 < 1.0 && mid1 > mid2 && mid2 > 0.0) {
		t.Fatalf("expected strictly decreasing HD fade, got mid1=%v mid2=%v", mid1, mid2)
	}

	r0 := catchFlashlightRadius(0)
	r100 := catchFlashlightRadius(150)
	r200 := catchFlashlightRadius(250)
	if r0 != flFullRadius || r100 != flMediumRadius || r200 != flNarrowRadius {
		t.Fatalf("catchFlashlightRadius(0/150/250) = %v/%v/%v, expected %v/%v/%v",
			r0, r100, r200, flFullRadius, flMediumRadius, flNarrowRadius)
	}
}

func TestCatchPileDropOffOnMiss(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 2
	b.Diff = difficulty.NewDifficulty(1, 4, 4, 8)
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"100", "192", "400", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"480", "192", "800", "1", "0", "0:0:0:0:"}),
	)
	frames := []*rplpa.ReplayData{
		{Time: 0, MouseX: 100},
		{Time: 1000, MouseX: 100},
	}
	p := NewCatchPlayer(b, frames, "PileTest", difficulty.NoFail)
	for tm := 0.0; tm <= 500.0; tm += 10.0 {
		p.Update(tm)
	}
	if p.GetHUDState().Count300 != 1 {
		t.Fatalf("expected 1 caught fruit after catching first fruit, got %d", p.GetHUDState().Count300)
	}
	for tm := 510.0; tm <= 900.0; tm += 10.0 {
		p.Update(tm)
	}
	if len(p.particles) == 0 {
		t.Fatal("expected drop-off/explosion particles after missing second fruit")
	}
}

func TestCatchConvertStandardEZTimingAndHyperDash(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 0 // osu!standard convert
	b.Diff = difficulty.NewDifficulty(4, 5, 4, 8)
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"40", "192", "1000", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"480", "192", "1200", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "2000", "8", "0", "3000"}),
	)

	nm := ConvertBeatmap(b, difficulty.None)
	ez := ConvertBeatmap(b, difficulty.Easy)

	// Easy must NEVER halve object timestamps (it only halves CS/AR/OD/HP).
	if len(nm) != len(ez) || len(nm) < 3 {
		t.Fatalf("unexpected converted count nm=%d ez=%d", len(nm), len(ez))
	}
	if nm[0].Time != 1000 || ez[0].Time != 1000 {
		t.Fatalf("EZ altered timestamp: nm=%v ez=%v, want 1000", nm[0].Time, ez[0].Time)
	}

	// 40 -> 480 in 200ms is 440px > dash reach (~250px) -> must trigger HyperDash on fruit 0.
	if !nm[0].HyperDash {
		t.Fatalf("expected fruit 0 to be HyperDash (dist=440 in 200ms)")
	}

	// Spinner at 2000..3000 must produce ObjBanana objects, none marked HyperDash.
	bananas := 0
	for _, o := range nm {
		if o.Type == ObjBanana {
			bananas++
			if o.HyperDash {
				t.Fatal("bananas must never be marked HyperDash")
			}
		}
	}
	if bananas == 0 {
		t.Fatal("expected standard spinner to convert into BananaShower")
	}
}

func TestCatchDTHTReplaySync(t *testing.T) {
	makeMap := func() *beatmap.BeatMap {
		b := beatmap.NewBeatMap()
		b.Mode = 2
		b.Diff = difficulty.NewDifficulty(4, 5, 4, 8)
		b.HitObjects = append(b.HitObjects,
			objects.CreateObject([]string{"100", "192", "1000", "1", "0", "0:0:0:0:"}),
			objects.CreateObject([]string{"420", "192", "2000", "1", "0", "0:0:0:0:"}),
		)
		return b
	}
	frames := []*rplpa.ReplayData{
		{Time: 0, MouseX: 100},
		{Time: 1000, MouseX: 100},
		{Time: 1000, MouseX: 420},
		{Time: 500, MouseX: 420},
	}

	for _, tc := range []struct {
		name string
		mod  difficulty.Modifier
	}{
		{"DT", difficulty.DoubleTime},
		{"NC", difficulty.Nightcore},
		{"HT", difficulty.HalfTime},
	} {
		p := NewCatchPlayer(makeMap(), frames, tc.name, tc.mod)
		for tm := 0.0; tm <= 2500.0; tm += 10.0 {
			p.Update(tm)
		}
		hud := p.GetHUDState()
		if hud.Count300 != 2 || hud.CountMiss != 0 {
			t.Fatalf("%s replay desync: Count300=%d CountMiss=%d, want 2/0", tc.name, hud.Count300, hud.CountMiss)
		}
		if hud.Accuracy != 1.0 {
			t.Fatalf("%s accuracy=%v, want 1.0", tc.name, hud.Accuracy)
		}
	}
}

func TestCatchRelaxReplayAndLiveCursor(t *testing.T) {
	makeMap := func() *beatmap.BeatMap {
		b := beatmap.NewBeatMap()
		b.Mode = 2
		b.Diff = difficulty.NewDifficulty(2, 4, 4, 8)
		b.HitObjects = append(b.HitObjects,
			objects.CreateObject([]string{"90", "192", "500", "1", "0", "0:0:0:0:"}),
			objects.CreateObject([]string{"430", "192", "1000", "1", "0", "0:0:0:0:"}),
		)
		return b
	}

	// RX replay: catcherX must follow replay X (not stay stuck at 256).
	rxFrames := []*rplpa.ReplayData{
		{Time: 0, MouseX: 90},
		{Time: 500, MouseX: 90},
		{Time: 500, MouseX: 430},
		{Time: 500, MouseX: 430},
	}
	pReplay := NewCatchPlayer(makeMap(), rxFrames, "RXReplay", difficulty.Relax)
	pReplay.Update(500)
	if pReplay.catcherX != 90 {
		t.Fatalf("RX replay catcherX at 500ms = %v, want 90", pReplay.catcherX)
	}
	pReplay.Update(1000)
	if pReplay.catcherX != 430 {
		t.Fatalf("RX replay catcherX at 1000ms = %v, want 430", pReplay.catcherX)
	}
	if pReplay.GetHUDState().Count300 != 2 {
		t.Fatalf("RX replay Count300 = %d, want 2", pReplay.GetHUDState().Count300)
	}

	// Live RX cursor: UpdateRelaxCursor overrides position and catches both fruits.
	pLive := NewCatchPlayer(makeMap(), nil, "RXLive", difficulty.Relax)
	pLive.UpdateRelaxCursor(90)
	pLive.Update(500)
	pLive.UpdateRelaxCursor(430)
	pLive.Update(1000)
	if pLive.GetHUDState().Count300 != 2 {
		t.Fatalf("RX live cursor Count300 = %d, want 2", pLive.GetHUDState().Count300)
	}
}

func TestCatchPerfectDropletMissAndBananaPhysics(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 2
	b.Diff = difficulty.NewDifficulty(2, 4, 4, 8)
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"100", "192", "500", "1", "0", "0:0:0:0:"}),
	)

	// PF must fail on large droplet miss.
	p := NewCatchPlayer(b, []*rplpa.ReplayData{{Time: 0, MouseX: 480}, {Time: 1000, MouseX: 480}}, "PF", difficulty.Perfect)
	p.judgeDroplet(&CatchObject{Type: ObjDroplet, Time: 600, X: 100}, 480, false)
	if !p.failed {
		t.Fatal("Perfect (PF) must fail on droplet miss")
	}

	// Banana shower end must pop particles upward near catcherX with sane angular velocity.
	p.catcherX = 320
	p.particles = p.particles[:0]
	p.bananaShowerEnd(1000)
	if len(p.particles) != bananaShowerPops {
		t.Fatalf("expected %d banana particles, got %d", bananaShowerPops, len(p.particles))
	}
	for i, pt := range p.particles {
		if pt.vy <= 0 {
			t.Fatalf("banana particle %d vy = %v, expected > 0 (upward)", i, pt.vy)
		}
		if pt.vrot > 0.05 || pt.vrot < -0.05 {
			t.Fatalf("banana particle %d vrot = %v rad/ms, expected sane angular speed", i, pt.vrot)
		}
	}
}

func TestCatchDashAtBinarySearch(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 2
	b.Diff = difficulty.NewDifficulty(2, 4, 4, 8)
	b.HitObjects = append(b.HitObjects, objects.CreateObject([]string{"256", "192", "500", "1", "0", "0:0:0:0:"}))

	frames := []*rplpa.ReplayData{
		{Time: 100, MouseX: 100, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 200, MouseX: 200, KeyPressed: &rplpa.KeyPressed{LeftClick: true}},
		{Time: 200, MouseX: 300, KeyPressed: &rplpa.KeyPressed{}},
	}
	p := NewCatchPlayer(b, frames, "DashTest", difficulty.None)
	if p.dashAt(50) {
		t.Fatal("dashAt(50) before first frame should be false")
	}
	if p.dashAt(150) {
		t.Fatal("dashAt(150) should be false")
	}
	if !p.dashAt(300) || !p.dashAt(450) {
		t.Fatal("dashAt(300..450) should be true")
	}
	if p.dashAt(500) || p.dashAt(900) {
		t.Fatal("dashAt(500+) should be false")
	}
}

func TestCatchJuiceStreamLegacyLastTick(t *testing.T) {
	// Short 110ms slider: LegacyLastTick = endTime - 36 = start + 74 <= 80ms -> 0 tiny droplets.
	bShort := beatmap.NewBeatMap()
	bShort.Mode = 2
	bShort.Diff = difficulty.NewDifficulty(4, 5, 4, 8)
	bShort.Timings.TickRate = 1
	sShort := &objects.Slider{
		HitObject:   &objects.HitObject{StartTime: 1000, EndTime: 1110},
		RepeatCount: 1,
		ScorePoints: []objects.TickPoint{{Time: 1110, LastPoint: true}},
	}
	sShort.PositionDelegate = func(tm float64) vector.Vector2f { return vector.NewVec2f(200, 192) }
	bShort.HitObjects = append(bShort.HitObjects, sShort)

	shortObjs := ConvertBeatmap(bShort, difficulty.None)
	tinyShort := 0
	for _, o := range shortObjs {
		if o.Type == ObjTinyDroplet {
			tinyShort++
		}
	}
	if tinyShort != 0 {
		t.Fatalf("110ms slider expected 0 tiny droplets (74ms <= 80ms after -36ms LegacyLastTick), got %d", tinyShort)
	}

	// 300ms slider with 1 tick at 1125ms: ScorePoints tick -> 1 ObjDroplet;
	// 1000->1125 (125ms) yields 1 tiny, 1125->1264 (LegacyLastTick=1300-36, 139ms) yields 1 tiny, 0 after 1264.
	bLong := beatmap.NewBeatMap()
	bLong.Mode = 2
	bLong.Diff = difficulty.NewDifficulty(4, 5, 4, 8)
	bLong.Timings.TickRate = 1
	sLong := &objects.Slider{
		HitObject:   &objects.HitObject{StartTime: 1000, EndTime: 1300},
		RepeatCount: 1,
		ScorePoints: []objects.TickPoint{
			{Time: 1125},
			{Time: 1300, LastPoint: true},
		},
	}
	sLong.PositionDelegate = func(tm float64) vector.Vector2f { return vector.NewVec2f(200, 192) }
	bLong.HitObjects = append(bLong.HitObjects, sLong)

	longObjs := ConvertBeatmap(bLong, difficulty.None)
	var fruits, droplets, tinys int
	for _, o := range longObjs {
		switch o.Type {
		case ObjFruit:
			fruits++
		case ObjDroplet:
			droplets++
		case ObjTinyDroplet:
			tinys++
			if o.Time >= 1264 {
				t.Fatalf("tiny droplet at %.1f must not spawn after LegacyLastTick (1264)", o.Time)
			}
		}
	}
	if fruits != 2 || droplets != 1 || tinys != 2 {
		t.Fatalf("300ms slider got fruits=%d droplets=%d tinys=%d, want 2/1/2", fruits, droplets, tinys)
	}
}

func TestCatchBeamComboAndKiaiScaling(t *testing.T) {
	hLow, wLow, aLow := catchBeamMetrics(5, false)
	hMid, wMid, aMid := catchBeamMetrics(100, false)
	hHigh, wHigh, aHigh := catchBeamMetrics(250, false)
	if !(hLow < hMid && hMid < hHigh) {
		t.Fatalf("expected beam height to scale monotonically with combo: low=%v mid=%v high=%v", hLow, hMid, hHigh)
	}
	if !(wLow < wMid && wMid < wHigh) {
		t.Fatalf("expected beam width to scale monotonically with combo: low=%v mid=%v high=%v", wLow, wMid, wHigh)
	}
	if !(aLow < aMid && aMid < aHigh) {
		t.Fatalf("expected beam alpha to scale monotonically with combo: low=%v mid=%v high=%v", aLow, aMid, aHigh)
	}

	hKiai, wKiai, aKiai := catchBeamMetrics(100, true)
	if !(hKiai > hMid && wKiai > wMid && aKiai > aMid) {
		t.Fatalf("expected Kiai to boost beam height/width/alpha: normal=(%v,%v,%v) kiai=(%v,%v,%v)",
			hMid, wMid, aMid, hKiai, wKiai, aKiai)
	}
}

func TestCatchPlateStackAndNewComboThrow(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 2
	b.Diff = difficulty.NewDifficulty(2, 4, 4, 8)
	// Two normal fruits at same X (should stack), followed by a NewCombo fruit (type bit 4 -> 1|4 = 5).
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"256", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "700", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "900", "5", "0", "0:0:0:0:"}),
	)

	p := NewCatchPlayer(b, nil, "PileThrow", difficulty.None)
	for tm := 0.0; tm <= 750.0; tm += 10.0 {
		p.Update(tm)
	}
	if len(p.pile) != 2 {
		t.Fatalf("expected 2 fruits stacked on plate before NewCombo, got %d", len(p.pile))
	}
	if p.pile[1].CatchOffsetY <= p.pile[0].CatchOffsetY {
		t.Fatalf("expected overlapping plate fruits to stack upward: y0=%v y1=%v", p.pile[0].CatchOffsetY, p.pile[1].CatchOffsetY)
	}

	// Advance past NewCombo fruit at 900ms: previous 2 fruits must launch upward in parabolic arc!
	for tm := 760.0; tm <= 950.0; tm += 10.0 {
		p.Update(tm)
	}
	if len(p.pile) != 1 {
		t.Fatalf("expected 1 fruit on plate after NewCombo throw, got %d", len(p.pile))
	}
	if len(p.particles) != 2 {
		t.Fatalf("expected 2 thrown particles from NewCombo, got %d", len(p.particles))
	}
	for i, pt := range p.particles {
		if pt.y <= 14.0 {
			t.Fatalf("thrown particle %d did not rise above plate (y=%v)", i, pt.y)
		}
	}
}

func TestCatchBananaShowerGrowthAndSpin(t *testing.T) {
	s0 := bananaFallScale(0.0, 1.0)
	sMid := bananaFallScale(0.19, 1.0)
	sFull := bananaFallScale(0.50, 1.0)
	if !(s0 < sMid && sMid < sFull && sFull == 1.0) {
		t.Fatalf("expected banana scale-in growth 0.25 -> 1.0, got s0=%v sMid=%v sFull=%v", s0, sMid, sFull)
	}

	b := beatmap.NewBeatMap()
	b.Mode = 2
	b.Diff = difficulty.NewDifficulty(2, 4, 4, 8)
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"256", "192", "500", "8", "0", "1200"}),
	)
	objs := ConvertBeatmap(b, difficulty.None)
	if len(objs) == 0 {
		t.Fatal("expected spinner to convert to banana shower")
	}
	for i, o := range objs {
		if o.Type != ObjBanana {
			t.Fatalf("obj %d expected ObjBanana, got %v", i, o.Type)
		}
		if o.SpinRate == 0 || o.ScaleMult <= 0 {
			t.Fatalf("banana %d missing SpinRate (%v) or ScaleMult (%v)", i, o.SpinRate, o.ScaleMult)
		}
	}
}

func TestCatchComboMilestonePopMetrics(t *testing.T) {
	popNorm, echoNorm, alphaNorm, glowNorm := comboPopMetrics(23, 20.0)
	pop50, echo50, alpha50, glow50 := comboPopMetrics(50, 20.0)
	pop100, echo100, alpha100, glow100 := comboPopMetrics(100, 20.0)

	if !(popNorm > 1.0 && pop50 > popNorm && pop100 > pop50) {
		t.Fatalf("expected milestone pop boost 1 < norm < 50 < 100, got %v / %v / %v", popNorm, pop50, pop100)
	}
	if !(echoNorm > 1.0 && echo50 > echoNorm && echo100 > echo50) {
		t.Fatalf("expected milestone echo scale norm < 50 < 100, got %v / %v / %v", echoNorm, echo50, echo100)
	}
	if !(alphaNorm > 0 && alpha50 > alphaNorm && alpha100 > alpha50) {
		t.Fatalf("expected milestone echo alpha norm < 50 < 100, got %v / %v / %v", alphaNorm, alpha50, alpha100)
	}
	if glowNorm != 0 || !(glow50 > 0 && glow100 > glow50) {
		t.Fatalf("expected milestone glow 0 / >0 / >50, got %v / %v / %v", glowNorm, glow50, glow100)
	}

	// Expired age returns neutral values.
	pExp, eExp, aExp, gExp := comboPopMetrics(100, 600.0)
	if pExp != 1.0 || eExp != 1.0 || aExp != 0.0 || gExp != 0.0 {
		t.Fatalf("expired comboPopMetrics = (%v,%v,%v,%v), want (1,1,0,0)", pExp, eExp, aExp, gExp)
	}
}

func TestCatchMissedFruitVisuals(t *testing.T) {
	y1, r1, a1, d1 := missedFruitVisuals(50.0, 1)
	y2, r2, a2, d2 := missedFruitVisuals(180.0, 1)
	_, rEven, _, _ := missedFruitVisuals(100.0, 2)
	_, rOdd, _, _ := missedFruitVisuals(100.0, 3)

	if !(y1 > 0 && y2 > y1) {
		t.Fatalf("expected monotonic missed drop: y1=%v y2=%v", y1, y2)
	}
	if !(r1 > 0 && r2 > r1) {
		t.Fatalf("expected accelerating missed spin: r1=%v r2=%v", r1, r2)
	}
	if !(rEven < 0 && rOdd > 0) {
		t.Fatalf("expected opposite spin directions by index parity: even=%v odd=%v", rEven, rOdd)
	}
	if !(a1 < 1.0 && a1 > a2 && a2 > 0) {
		t.Fatalf("expected smooth alpha fade: a1=%v a2=%v", a1, a2)
	}
	if !(d1 < 1.0 && d1 > d2 && d2 >= 0.35) {
		t.Fatalf("expected smooth darken curve: d1=%v d2=%v", d1, d2)
	}
}

func TestCatchMovementTiltHyperGlowAndBananaSparks(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 2
	b.Diff = difficulty.NewDifficulty(4, 5, 4, 8)
	// HyperDash fruit at 500ms (X=40 -> 480 in 200ms) followed by banana shower at 1000..1500ms.
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"40", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"480", "192", "700", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "1000", "8", "0", "1500"}),
	)

	p := NewCatchPlayer(b, nil, "AnimTest", difficulty.None)
	maxAbsTilt := 0.0
	sawHyperGlow := false
	for tm := 0.0; tm <= 900.0; tm += 16.0 {
		p.Update(tm)
		if mathAbs := p.catcherTilt; mathAbs < 0 {
			if -mathAbs > maxAbsTilt {
				maxAbsTilt = -mathAbs
			}
		} else if mathAbs > maxAbsTilt {
			maxAbsTilt = mathAbs
		}
		if p.hyperGlow > 0.2 {
			sawHyperGlow = true
		}
	}
	if maxAbsTilt <= 0 || maxAbsTilt > 0.05 {
		t.Fatalf("expected subtle bounded catcherTilt in (0, 0.05], got max=%v", maxAbsTilt)
	}
	if !sawHyperGlow {
		t.Fatal("expected hyperGlow to activate during HyperDash")
	}

	// Advance through banana shower and verify golden sparkles spawn even without Kiai.
	sawBananaSpark := false
	for tm := 916.0; tm <= 1600.0; tm += 16.0 {
		p.Update(tm)
		for _, s := range p.sparks {
			if s.isBanana {
				sawBananaSpark = true
				break
			}
		}
	}
	if !sawBananaSpark {
		t.Fatal("expected banana shower to emit golden sparkles")
	}
}

func TestCatchConverterDegenerateEdgeCases(t *testing.T) {
	if objs := ConvertBeatmap(nil, difficulty.None); objs != nil {
		t.Fatalf("ConvertBeatmap(nil) = %v, want nil", objs)
	}

	b := beatmap.NewBeatMap()
	b.Mode = 0 // standard -> catch convert
	b.Diff = difficulty.NewDifficulty(4, 5, 4, 8)
	b.Timings.TickRate = 0 // degenerate tick rate

	// Zero-length slider -> single ObjFruit, no panic.
	sZero := &objects.Slider{
		HitObject:   &objects.HitObject{StartTime: 500, EndTime: 500, StartPosRaw: vector.NewVec2f(200, 192)},
		RepeatCount: 1,
	}
	sZero.PositionDelegate = func(tm float64) vector.Vector2f { return vector.NewVec2f(200, 192) }

	// Slider with NaN position delegate -> sanitized finite X in [0, 512].
	sNaN := &objects.Slider{
		HitObject:   &objects.HitObject{StartTime: 1000, EndTime: 1400, StartPosRaw: vector.NewVec2f(150, 192)},
		RepeatCount: 1,
	}
	sNaN.PositionDelegate = func(tm float64) vector.Vector2f { return vector.NewVec2f(float32(math.NaN()), 192) }

	// Zero-length / inverted spinners -> 0 bananas, no infinite loop.
	spZero := &objects.Spinner{HitObject: &objects.HitObject{StartTime: 2000, EndTime: 2000}}
	spNeg := &objects.Spinner{HitObject: &objects.HitObject{StartTime: 2500, EndTime: 2400}}

	b.HitObjects = append(b.HitObjects, sZero, sNaN, spZero, spNeg)

	objs := ConvertBeatmap(b, difficulty.HardRock)
	if len(objs) < 2 {
		t.Fatalf("expected converted objects from valid sliders, got %d", len(objs))
	}
	for i, o := range objs {
		if math.IsNaN(o.X) || math.IsInf(o.X, 0) || o.X < 0 || o.X > playfieldWidth {
			t.Fatalf("obj %d has invalid X=%v", i, o.X)
		}
		if o.Type == ObjBanana {
			t.Fatalf("degenerate zero/negative spinner should emit 0 bananas, got banana at idx %d", i)
		}
	}
}

func TestCatchFruitOverlayNameZeroAlloc(t *testing.T) {
	names := []string{
		"fruit-apple", "fruit-grapes", "fruit-orange", "fruit-pear",
		"fruit-drop", "fruit-bananas", "fruit-ryuuta",
	}
	for _, n := range names {
		if got, want := fruitOverlayName(n), n+"-overlay"; got != want {
			t.Fatalf("fruitOverlayName(%q) = %q, want %q", n, got, want)
		}
	}
	allocs := testing.AllocsPerRun(100, func() {
		for _, n := range names {
			_ = fruitOverlayName(n)
		}
	})
	if allocs != 0 {
		t.Fatalf("fruitOverlayName allocated %v times per run, want 0", allocs)
	}
}
