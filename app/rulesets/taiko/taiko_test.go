package taiko

import (
	"math"
	"strconv"
	"testing"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/beatmap/objects"
	rplpa "github.com/wieku/rplpa"
)

// TestHitWindows checks the stable Taiko judgement windows for a few OD values.
func TestHitWindows(t *testing.T) {
	cases := []struct {
		od              float64
		great, good, miss float64
	}{
		{0, 50, 120, 135},
		{5, 35, 80, 95},
		{8, 26, 62, 80},
		{10, 20, 50, 70},
	}

	for _, c := range cases {
		great, good, miss := HitWindows(c.od)

		if great != c.great || good != c.good || miss != c.miss {
			t.Fatalf("OD %v: got (%v, %v, %v), want (%v, %v, %v)", c.od, great, good, miss, c.great, c.good, c.miss)
		}
		if great <= 0 || good <= 0 || miss <= 0 {
			t.Fatalf("OD %v: non-positive windows (%v, %v, %v)", c.od, great, good, miss)
		}
		if great > good || good > miss {
			t.Fatalf("OD %v: windows not ordered: (%v, %v, %v)", c.od, great, good, miss)
		}
	}
}

// TestHitWindowsMonotonic ensures higher OD tightens all judgement windows.
func TestHitWindowsMonotonic(t *testing.T) {
	prevGreat, prevGood, prevMiss := HitWindows(0)

	for od := 0.5; od <= 10.0; od++ {
		great, good, miss := HitWindows(od)

		if great > prevGreat || good > prevGood || miss > prevMiss {
			t.Fatalf("OD %v widened windows: (%v, %v, %v) after (%v, %v, %v)",
				od, great, good, miss, prevGreat, prevGood, prevMiss)
		}
		if great <= 0 || good <= 0 || miss <= 0 {
			t.Fatalf("OD %v: non-positive windows (%v, %v, %v)", od, great, good, miss)
		}

		prevGreat, prevGood, prevMiss = great, good, miss
	}
}

// TestHitWindowsBounds checks the extreme OD values stay within sane limits.
func TestHitWindowsBounds(t *testing.T) {
	for _, od := range []float64{0, 10} {
		great, good, miss := HitWindows(od)
		if great > 100 || good > 200 || miss > 300 {
			t.Fatalf("OD %v: implausible windows (%v, %v, %v)", od, great, good, miss)
		}
	}
}

func TestTaikoBigNoteDoubleHitBonus(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	// Big Don (Finish = 4) at t=1000ms.
	b.HitObjects = append(b.HitObjects, objects.CreateObject([]string{"256", "192", "1000", "1", "4", "0:0:0:0:"}))

	// Single hand hit -> 300 score, DoubleHit=false.
	singleFrames := []*rplpa.ReplayData{
		{Time: 1000, KeyPressed: &rplpa.KeyPressed{LeftClick: true}},
		{Time: 50, KeyPressed: &rplpa.KeyPressed{}},
	}
	pSingle := NewTaikoPlayer(b, singleFrames, "Single", difficulty.None)
	for tm := 0.0; tm <= 1200.0; tm += 10.0 {
		pSingle.Update(tm)
	}
	if pSingle.notes[0].DoubleHit {
		t.Fatal("single hand hit should not trigger DoubleHit")
	}

	// Double hand hit (LeftClick then Key1 within 10ms) -> 2x score, DoubleHit=true, 300k popup.
	doubleFrames := []*rplpa.ReplayData{
		{Time: 1000, KeyPressed: &rplpa.KeyPressed{LeftClick: true}},
		{Time: 10, KeyPressed: &rplpa.KeyPressed{LeftClick: true, Key1: true}},
		{Time: 50, KeyPressed: &rplpa.KeyPressed{}},
	}
	pDouble := NewTaikoPlayer(b, doubleFrames, "Double", difficulty.None)
	for tm := 0.0; tm <= 1200.0; tm += 10.0 {
		pDouble.Update(tm)
	}
	if !pDouble.notes[0].DoubleHit {
		t.Fatal("opposite-hand hit within 30ms should trigger DoubleHit")
	}
	if pDouble.score <= pSingle.score {
		t.Fatalf("expected DoubleHit score (%d) > single hit score (%d)", pDouble.score, pSingle.score)
	}
}

func TestTaikoSwellAlternatingAndEarlyComplete(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	// Short spinner 1000..1500ms -> requiredHits ~ 4.
	b.HitObjects = append(b.HitObjects, objects.CreateObject([]string{"256", "192", "1000", "8", "0", "1500"}))

	p := NewTaikoPlayer(b, nil, "Auto", difficulty.None)
	for tm := 0.0; tm <= 1600.0; tm += 10.0 {
		p.Update(tm)
	}
	if !p.notes[0].Judged || p.notes[0].Result != 300 {
		t.Fatalf("expected swell to complete with Result=300, got Judged=%v Result=%d Hits=%d/%d",
			p.notes[0].Judged, p.notes[0].Result, p.notes[0].Hits, p.notes[0].RequiredHits)
	}
	if p.combo != 0 || p.score < 1000 {
		t.Fatalf("expected swell completion combo=0 score>=1000, got combo=%d score=%d", p.combo, p.score)
	}
}

func TestTaikoStandardConvertAndMods(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 0 // osu!standard convert
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"100", "192", "500", "1", "0", "0:0:0:0:"}), // Don
		objects.CreateObject([]string{"200", "192", "800", "1", "2", "0:0:0:0:"}), // Kat (Whistle)
		objects.CreateObject([]string{"300", "192", "1100", "1", "12", "0:0:0:0:"}), // Big Kat (Clap+Finish)
		objects.CreateObject([]string{"256", "192", "2000", "8", "0", "3000"}),     // Swell
	)

	notes, _ := ConvertBeatmap(b, difficulty.None)
	if len(notes) != 4 {
		t.Fatalf("expected 4 converted Taiko notes, got %d", len(notes))
	}
	if notes[0].Type != NoteDon || notes[0].IsBig {
		t.Fatalf("note 0: got type=%v big=%v, want Don small", notes[0].Type, notes[0].IsBig)
	}
	if notes[1].Type != NoteKat || notes[1].IsBig {
		t.Fatalf("note 1: got type=%v big=%v, want Kat small", notes[1].Type, notes[1].IsBig)
	}
	if notes[2].Type != NoteKat || !notes[2].IsBig {
		t.Fatalf("note 2: got type=%v big=%v, want Kat big", notes[2].Type, notes[2].IsBig)
	}
	if notes[3].Type != NoteSwell || notes[3].RequiredHits < 1 {
		t.Fatalf("note 3: got type=%v req=%d, want Swell", notes[3].Type, notes[3].RequiredHits)
	}

	// SD fails on first miss; NF survives; RX accepts wrong-color hit.
	wrongColor := []*rplpa.ReplayData{
		{Time: 500, KeyPressed: &rplpa.KeyPressed{RightClick: true}}, // Kat on Don
		{Time: 50, KeyPressed: &rplpa.KeyPressed{}},
	}
	pSD := NewTaikoPlayer(b, wrongColor, "SD", difficulty.SuddenDeath)
	for tm := 0.0; tm <= 700.0; tm += 10.0 {
		pSD.Update(tm)
	}
	if !pSD.failed {
		t.Fatal("SD should fail on wrong-colour miss")
	}

	pRX := NewTaikoPlayer(b, wrongColor, "RX", difficulty.Relax)
	for tm := 0.0; tm <= 700.0; tm += 10.0 {
		pRX.Update(tm)
	}
	if pRX.count300 != 1 {
		t.Fatalf("RX should accept timing-accurate hit regardless of Don/Kat colour, got count300=%d", pRX.count300)
	}

	// HD fade & FL combo scaling.
	if hdFade(800, 100, 1280, true) != 1.0 || hdFade(150, 100, 1280, true) != 0.0 {
		t.Fatal("hdFade bounds mismatch")
	}
	if !(taikoFlashlightFraction(0) > taikoFlashlightFraction(150) && taikoFlashlightFraction(150) > taikoFlashlightFraction(250)) {
		t.Fatal("expected taikoFlashlightFraction to shrink at 100 and 200 combo")
	}
}

func TestTaikoFIFOFastStream(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 6, 5) // OD 6: great=32, good=74, miss=90
	// Fast 1/4 Kat stream 56ms apart: hitting 29ms late on note 0 is closer to note 1 (-27ms)
	// than note 0 (+29ms). osu!stable FIFO must still judge note 0 first!
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"256", "192", "1000", "1", "2", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "1056", "1", "2", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "1112", "1", "2", "0:0:0:0:"}),
	)
	frames := []*rplpa.ReplayData{
		{Time: 1029, KeyPressed: &rplpa.KeyPressed{RightClick: true}},
		{Time: 10, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 52, KeyPressed: &rplpa.KeyPressed{Key2: true}},      // t=1091 (+35ms on note 1)
		{Time: 10, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 36, KeyPressed: &rplpa.KeyPressed{RightClick: true}}, // t=1137 (+25ms on note 2)
		{Time: 10, KeyPressed: &rplpa.KeyPressed{}},
	}
	p := NewTaikoPlayer(b, frames, "FIFO", difficulty.None)
	for tm := 0.0; tm <= 1400.0; tm += 10.0 {
		p.Update(tm)
	}
	if p.countMiss != 0 || p.count300 != 2 || p.count100 != 1 || p.maxCombo != 3 {
		t.Fatalf("expected FIFO 300=2 100=1 Miss=0 MaxCombo=3, got 300=%d 100=%d Miss=%d MaxCombo=%d",
			p.count300, p.count100, p.countMiss, p.maxCombo)
	}
}

func TestTaikoDTHTHitWindowsBeatmapTime(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 8, 5) // OD 8: great=26 -> 25.5ms beatmap time
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"256", "192", "1000", "1", "0", "0:0:0:0:"}),
	)
	// Hit 30ms late in beatmap time: must be Good (100) even with DT (NOT Great!).
	frames := []*rplpa.ReplayData{
		{Time: 1030, KeyPressed: &rplpa.KeyPressed{LeftClick: true}},
		{Time: 20, KeyPressed: &rplpa.KeyPressed{}},
	}
	pDT := NewTaikoPlayer(b, frames, "DT", difficulty.DoubleTime)
	for tm := 0.0; tm <= 1200.0; tm += 10.0 {
		pDT.Update(tm)
	}
	if pDT.count100 != 1 || pDT.count300 != 0 {
		t.Fatalf("DT must evaluate hit windows in beatmap time: want 100=1 300=0, got 100=%d 300=%d", pDT.count100, pDT.count300)
	}

	// Hit 24ms late in beatmap time: must be Great (300) even with HT!
	framesHT := []*rplpa.ReplayData{
		{Time: 1024, KeyPressed: &rplpa.KeyPressed{LeftClick: true}},
		{Time: 20, KeyPressed: &rplpa.KeyPressed{}},
	}
	pHT := NewTaikoPlayer(b, framesHT, "HT", difficulty.HalfTime)
	for tm := 0.0; tm <= 1200.0; tm += 10.0 {
		pHT.Update(tm)
	}
	if pHT.count300 != 1 || pHT.count100 != 0 {
		t.Fatalf("HT must evaluate hit windows in beatmap time: want 300=1 100=0, got 300=%d 100=%d", pHT.count300, pHT.count100)
	}
}

func TestTaikoBigNoteDoubleHitReplacesPopup(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.HitObjects = append(b.HitObjects, objects.CreateObject([]string{"256", "192", "1000", "1", "4", "0:0:0:0:"}))

	frames := []*rplpa.ReplayData{
		{Time: 1000, KeyPressed: &rplpa.KeyPressed{LeftClick: true}},
		{Time: 10, KeyPressed: &rplpa.KeyPressed{LeftClick: true, Key1: true}},
		{Time: 50, KeyPressed: &rplpa.KeyPressed{}},
	}
	p := NewTaikoPlayer(b, frames, "BigPopup", difficulty.None)
	for tm := 0.0; tm <= 1200.0; tm += 10.0 {
		p.Update(tm)
	}
	if len(p.popups) != 1 || p.popups[0].text != "300k" {
		t.Fatalf("expected single upgraded 300k popup, got %+v", p.popups)
	}
}

func TestTaikoScoreV2AndModMultipliers(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"256", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "1000", "1", "2", "0:0:0:0:"}),
	)

	pV2 := NewTaikoPlayer(b, nil, "V2", difficulty.ScoreV2)
	for tm := 0.0; tm <= 1300.0; tm += 10.0 {
		pV2.Update(tm)
	}
	if pV2.score != 1000000 {
		t.Fatalf("expected ScoreV2 SS score 1000000, got %d", pV2.score)
	}

	pHD := NewTaikoPlayer(b, nil, "HD", difficulty.Hidden)
	pNM := NewTaikoPlayer(b, nil, "NM", difficulty.None)
	for tm := 0.0; tm <= 1300.0; tm += 10.0 {
		pHD.Update(tm)
		pNM.Update(tm)
	}
	if pHD.score <= pNM.score {
		t.Fatalf("expected HD score (%d) > NoMod score (%d)", pHD.score, pNM.score)
	}
}

func TestPippidonStatePriority(t *testing.T) {
	if got := pippidonState(true, true, 1.0); got != "pippidonfail" {
		t.Fatalf("fail priority: got %q", got)
	}
	if got := pippidonState(false, true, 1.0); got != "pippidonkiai" {
		t.Fatalf("kiai must beat clear: got %q", got)
	}
	if got := pippidonState(false, false, 0.85); got != "pippidonclear" {
		t.Fatalf("clear state: got %q", got)
	}
	if got := pippidonState(false, false, 0.5); got != "pippidonidle" {
		t.Fatalf("idle state: got %q", got)
	}
}

func TestTaikoRelaxSwellAndPopupNoStack(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"256", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "600", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "1000", "8", "0", "1300"}),
	)

	// Relax allows same-color hits on swell, and consecutive hits keep at most 1 active popup.
	frames := []*rplpa.ReplayData{
		{Time: 500, KeyPressed: &rplpa.KeyPressed{LeftClick: true}},
		{Time: 20, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 80, KeyPressed: &rplpa.KeyPressed{LeftClick: true}}, // t=600
		{Time: 20, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 400, KeyPressed: &rplpa.KeyPressed{LeftClick: true}}, // t=1020
		{Time: 20, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 30, KeyPressed: &rplpa.KeyPressed{LeftClick: true}}, // t=1070
		{Time: 20, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 30, KeyPressed: &rplpa.KeyPressed{LeftClick: true}}, // t=1120
		{Time: 20, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 30, KeyPressed: &rplpa.KeyPressed{LeftClick: true}}, // t=1170
		{Time: 20, KeyPressed: &rplpa.KeyPressed{}},
	}
	p := NewTaikoPlayer(b, frames, "RX", difficulty.Relax)
	for tm := 0.0; tm <= 1400.0; tm += 10.0 {
		p.Update(tm)
	}
	if len(p.popups) > 1 {
		t.Fatalf("expected at most 1 active popup (no vertical ladder), got %d", len(p.popups))
	}
	if !p.notes[2].Judged || p.notes[2].Result != 300 {
		t.Fatalf("expected Relax swell to complete with same-color hits, got Judged=%v Result=%d Hits=%d/%d",
			p.notes[2].Judged, p.notes[2].Result, p.notes[2].Hits, p.notes[2].RequiredHits)
	}
}

func TestTaikoDynamicSVScrollAndBarlineLock(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.Timings.SliderMult = 1.4
	// Red timing point at t=0 (120 BPM => 500ms/beat, 4/4 => barlines every 2000ms).
	b.Timings.AddPoint(0, 500, 1, 1, 1, 4, false, false, false)
	// Inherited 2.0x SV green line at t=1000 (-50 => ratio 0.5 => effBeatLen 250ms => 2x speed).
	b.Timings.AddPoint(1000, -50, 1, 1, 1, 4, true, false, false)
	b.Timings.FinalizePoints()

	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"256", "192", "2000", "1", "0", "0:0:0:0:"}), // Note on barline 1
	)

	p := NewTaikoPlayer(b, nil, "SV", difficulty.None)
	if len(p.notes) != 1 || len(p.barlines) < 2 {
		t.Fatalf("expected 1 note and >=2 barlines, got notes=%d barlines=%d", len(p.notes), len(p.barlines))
	}

	// Velocity in [0, 1000) is v1; in [1000, 2000) is 2*v1.
	// So scroll distance over [1000, 2000] must be exactly 2x the distance over [0, 1000]!
	d01 := p.ScrollPosAt(1000) - p.ScrollPosAt(0)
	d12 := p.ScrollPosAt(2000) - p.ScrollPosAt(1000)
	if d01 <= 0 || d12 < d01*1.99 || d12 > d01*2.01 {
		t.Fatalf("dynamic SV integral mismatch: d[0..1000]=%.4f d[1000..2000]=%.4f (want 2x)", d01, d12)
	}

	// Barline at t=2000 must have identical ScrollPos to the note at t=2000!
	if p.barlines[1].Time != 2000 || p.barlines[1].ScrollPos != p.notes[0].StartScroll {
		t.Fatalf("barline not locked to note across SV change: bl=(t=%.1f pos=%.4f) note=(t=%.1f pos=%.4f)",
			p.barlines[1].Time, p.barlines[1].ScrollPos, p.notes[0].StartTime, p.notes[0].StartScroll)
	}
}

func TestTaikoFlyOutArcPopulatedOnHitAndDrumroll(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.Timings.AddPoint(0, 500, 1, 1, 1, 4, false, false, false)
	b.Timings.FinalizePoints()
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"256", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "1000", "1", "2", "0:0:0:0:"}),
	)

	p := NewTaikoPlayer(b, nil, "Fly", difficulty.None)
	for tm := 0.0; tm <= 1100.0; tm += 10.0 {
		p.Update(tm)
	}
	if len(p.flyNotes) != 2 || p.flyNotes[0].isKat || !p.flyNotes[1].isKat {
		t.Fatalf("expected 2 flyNotes (Don then Kat), got %+v", p.flyNotes)
	}
}

func TestTaikoComboMilestoneAndBeatPulse(t *testing.T) {
	for _, c := range []struct {
		combo int64
		want  bool
	}{
		{0, false}, {10, false}, {49, false}, {50, true},
		{51, false}, {99, false}, {100, true}, {150, false}, {200, true}, {300, true},
	} {
		if got := isComboMilestone(c.combo); got != c.want {
			t.Fatalf("isComboMilestone(%d) = %v, want %v", c.combo, got, c.want)
		}
	}

	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.Timings.AddPoint(200, 500, 1, 1, 1, 4, false, false, false)
	b.Timings.FinalizePoints()
	for i := 0; i < 50; i++ {
		ts := 500 + i*100
		b.HitObjects = append(b.HitObjects,
			objects.CreateObject([]string{"256", "192", strconv.Itoa(ts), "1", "0", "0:0:0:0:"}))
	}

	p := NewTaikoPlayer(b, nil, "Mile", difficulty.None)
	if p.comboMilestoneTime > noDrumFlash+1 {
		t.Fatalf("expected unset comboMilestoneTime on init, got %v", p.comboMilestoneTime)
	}
	for tm := 0.0; tm <= 5600.0; tm += 10.0 {
		p.Update(tm)
	}
	if p.combo != 50 || p.comboMilestoneTime != 5400 {
		t.Fatalf("expected combo=50 milestone at t=5400, got combo=%d milestoneTime=%v", p.combo, p.comboMilestoneTime)
	}

	// beatPulseAt aligns to timing point offset (t=200, bl=500): downbeat=1, mid-beat=0.25, pre-offset wraps cleanly.
	if got := beatPulseAt(p, 200); got != 1.0 {
		t.Fatalf("beatPulseAt(200) = %v, want 1.0", got)
	}
	if got := beatPulseAt(p, 450); got < 0.249 || got > 0.251 {
		t.Fatalf("beatPulseAt(450) = %v, want 0.25", got)
	}
	if got := beatPulseAt(p, 75); got < 0 || got > 1 {
		t.Fatalf("beatPulseAt(75) out of [0,1]: %v", got)
	}

	p.Reset()
	if p.comboMilestoneTime > noDrumFlash+1 {
		t.Fatalf("expected comboMilestoneTime reset, got %v", p.comboMilestoneTime)
	}
}

func TestTaikoScoreV1ComboTiersAndGekiAccounting(t *testing.T) {
	b := beatmap.NewBeatMap()
	b.Mode = 1
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.Timings.AddPoint(0, 500, 1, 1, 1, 4, false, false, false)
	b.Timings.FinalizePoints()
	// 100 normal Don notes -> combo 1..100, verify exact osu!stable ScoreV1 tier steps (+80 per 10-combo tier).
	for i := 0; i < 100; i++ {
		ts := 500 + i*100
		b.HitObjects = append(b.HitObjects,
			objects.CreateObject([]string{"256", "192", strconv.Itoa(ts), "1", "0", "0:0:0:0:"}))
	}
	p := NewTaikoPlayer(b, nil, "ScoreV1", difficulty.None)
	for tm := 0.0; tm <= 11000.0; tm += 10.0 {
		p.Update(tm)
	}
	// Combo 1..9 (9 notes): 300 each; 10..19 (10 notes): 380; ... 90..99 (10 notes): 1020; combo 100 (1 note): 1100.
	wantScore := int64(9*300 + 10*(380+460+540+620+700+780+860+940+1020) + 1100)
	if p.score != wantScore {
		t.Fatalf("ScoreV1 100-combo sum = %d, want %d", p.score, wantScore)
	}

	// Same-frame Big Note double-hit increments CountGeki, staggered (+10ms) grants 2x score without CountGeki.
	bBig := beatmap.NewBeatMap()
	bBig.Mode = 1
	bBig.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	bBig.HitObjects = append(bBig.HitObjects,
		objects.CreateObject([]string{"256", "192", "500", "1", "4", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "1000", "1", "4", "0:0:0:0:"}),
	)
	frames := []*rplpa.ReplayData{
		{Time: 500, KeyPressed: &rplpa.KeyPressed{LeftClick: true, Key1: true}}, // dt=0 -> Geki++ & 2x score
		{Time: 50, KeyPressed: &rplpa.KeyPressed{}},
		{Time: 450, KeyPressed: &rplpa.KeyPressed{LeftClick: true}}, // t=1000
		{Time: 10, KeyPressed: &rplpa.KeyPressed{LeftClick: true, Key1: true}}, // dt=10ms -> 2x score, no Geki
		{Time: 50, KeyPressed: &rplpa.KeyPressed{}},
	}
	pBig := NewTaikoPlayer(bBig, frames, "Geki", difficulty.None)
	for tm := 0.0; tm <= 1200.0; tm += 10.0 {
		pBig.Update(tm)
	}
	if pBig.countGeki != 1 || pBig.count300 != 2 || pBig.score != 1200 {
		t.Fatalf("big note geki/score mismatch: geki=%d 300=%d score=%d (want 1, 2, 1200)",
			pBig.countGeki, pBig.count300, pBig.score)
	}
}

func TestTaikoDegenerateSVAndConvertHardening(t *testing.T) {
	if notes, barlines := ConvertBeatmap(nil, difficulty.None); notes != nil || barlines != nil {
		t.Fatalf("expected nil for nil beatmap, got %d notes %d barlines", len(notes), len(barlines))
	}

	b := beatmap.NewBeatMap()
	b.Mode = 0 // std convert
	b.Diff = difficulty.NewDifficulty(5, 5, 5, 5)
	b.Timings.SliderMult = 0 // degenerate 0 SM
	b.Timings.TickRate = 0   // degenerate 0 tick rate
	b.Timings.AddPoint(0, 500, 1, 1, 1, 0, false, false, false)      // 0 signature
	b.Timings.AddPoint(500, -10000, 1, 1, 1, 4, true, false, false)  // extreme slow SV
	b.Timings.AddPoint(1000, -0.01, 1, 1, 1, 4, true, false, false)  // extreme fast SV
	b.Timings.FinalizePoints()
	b.HitObjects = append(b.HitObjects,
		objects.CreateObject([]string{"100", "192", "500", "1", "0", "0:0:0:0:"}),
		objects.CreateObject([]string{"256", "192", "1500", "8", "0", "1200"}), // inverted spinner end < start
	)

	notes, barlines := ConvertBeatmap(b, difficulty.None)
	if len(notes) != 2 {
		t.Fatalf("expected 2 converted notes, got %d", len(notes))
	}
	for _, n := range notes {
		if math.IsNaN(n.ScrollSpeed) || math.IsInf(n.ScrollSpeed, 0) || n.ScrollSpeed <= 0 {
			t.Fatalf("invalid note ScrollSpeed: %v", n.ScrollSpeed)
		}
		if n.EndTime < n.StartTime {
			t.Fatalf("note EndTime (%v) < StartTime (%v)", n.EndTime, n.StartTime)
		}
	}
	if len(barlines) == 0 {
		t.Fatal("expected barlines to be generated despite 0 signature")
	}
	for _, bl := range barlines {
		if math.IsNaN(bl.ScrollSpeed) || math.IsInf(bl.ScrollSpeed, 0) || bl.ScrollSpeed <= 0 {
			t.Fatalf("invalid barline ScrollSpeed: %v", bl.ScrollSpeed)
		}
	}
}
