package multimode

import (
	"math"
	"testing"

	"github.com/wieku/danser-go/app/beatmap/difficulty"
)

func makeChart(count int, spacing float64, keys int, withHolds bool) []ManiaObjectInfo {
	objs := make([]ManiaObjectInfo, 0, count)
	for i := 0; i < count; i++ {
		t := float64(i) * spacing
		o := ManiaObjectInfo{Time: t, EndTime: t, Column: i % keys}
		if withHolds && i%8 == 0 {
			o.IsHold = true
			o.EndTime = t + spacing*3
		}
		objs = append(objs, o)
	}
	return objs
}

func TestManiaStarRatingMonotonicity(t *testing.T) {
	dense4K := makeChart(600, 100, 4, false)
	sparse4K := makeChart(600, 400, 4, false)
	dense7K := makeChart(800, 80, 7, false)
	hold4K := makeChart(600, 100, 4, true)

	dt := CalculateManiaStars(dense4K, 4, 1.5)
	nm := CalculateManiaStars(dense4K, 4, 1.0)
	ht := CalculateManiaStars(dense4K, 4, 0.75)
	if !(dt > nm && nm > ht) {
		t.Fatalf("expected DT(%.3f) > NM(%.3f) > HT(%.3f)", dt, nm, ht)
	}

	if d, s := CalculateManiaStars(dense4K, 4, 1.0), CalculateManiaStars(sparse4K, 4, 1.0); d <= s {
		t.Fatalf("dense stars %.3f should exceed sparse stars %.3f", d, s)
	}

	if d, s := CalculateManiaStars(dense7K, 7, 1.0), CalculateManiaStars(dense4K, 4, 1.0); d <= s {
		t.Fatalf("7K dense stars %.3f should exceed 4K dense stars %.3f", d, s)
	}

	if withHold, without := CalculateManiaStars(hold4K, 4, 1.0), CalculateManiaStars(dense4K, 4, 1.0); withHold <= without {
		t.Fatalf("hold notes should add strain: %.3f vs %.3f", withHold, without)
	}

	peaks := CalculateManiaStrainPeaks(dense4K, 4, 1.0)
	if len(peaks) == 0 {
		t.Fatal("strain peaks should be non-empty")
	}
}

func maniaCounts(total int64, pct float64) ManiaHitCounts {
	g := int64(math.Round(float64(total) * pct))
	return ManiaHitCounts{N300G: g, NMiss: total - g}
}

func TestManiaPPAccuracyAndMods(t *testing.T) {
	ss := ManiaHitCounts{N300G: 1000}
	if acc := ss.CustomAccuracy(); math.Abs(acc-1.0) > 1e-9 {
		t.Fatalf("SS custom accuracy = %f, want 1.0", acc)
	}
	mixed := ManiaHitCounts{N300G: 700, N300: 200, N200: 100}
	want := (320*700 + 300*200 + 200*100) / float64(320*1000)
	if acc := mixed.CustomAccuracy(); math.Abs(acc-want) > 1e-9 {
		t.Fatalf("custom accuracy = %f, want %f", acc, want)
	}

	stars := CalculateManiaStars(makeChart(600, 120, 4, false), 4, 1.0)

	ssPP := CalculateManiaPP(stars, ss, difficulty.None)
	c99 := CalculateManiaPP(stars, maniaCounts(1000, 0.99), difficulty.None)
	c95 := CalculateManiaPP(stars, maniaCounts(1000, 0.95), difficulty.None)
	c80 := CalculateManiaPP(stars, maniaCounts(1000, 0.80), difficulty.None)
	if !(ssPP > c99 && c99 > c95 && c95 > c80) {
		t.Fatalf("expected SS(%.1f) > 99%%(%.1f) > 95%%(%.1f) > 80%%(%.1f)", ssPP, c99, c95, c80)
	}

	if ez, nm := CalculateManiaPP(stars, ss, difficulty.Easy), ssPP; ez >= nm {
		t.Fatalf("EZ %.1f should be below NM %.1f", ez, nm)
	}
	nf := CalculateManiaPP(stars, ManiaHitCounts{N300G: 990, NMiss: 10}, difficulty.NoFail)
	if nf >= ssPP {
		t.Fatalf("NF %.1f should be below NM %.1f", nf, ssPP)
	}
	mr := CalculateManiaPP(stars, ss, difficulty.Mirror)
	if math.Abs(mr-ssPP) > 1e-9 {
		t.Fatalf("MR %.1f should equal NM %.1f", mr, ssPP)
	}

	dtStars := CalculateManiaStars(makeChart(600, 120, 4, false), 4, 1.5)
	htStars := CalculateManiaStars(makeChart(600, 120, 4, false), 4, 0.75)
	dtPP := CalculateManiaPP(dtStars, ss, difficulty.DoubleTime)
	htPP := CalculateManiaPP(htStars, ss, difficulty.HalfTime)
	if !(dtPP > ssPP && ssPP > htPP) {
		t.Fatalf("expected DT(%.1f) > NM(%.1f) > HT(%.1f)", dtPP, ssPP, htPP)
	}

	if pp := CalculateManiaPP(stars, ManiaHitCounts{}, difficulty.None); pp != 0 {
		t.Fatalf("PP with zero hits = %f, want 0", pp)
	}
}

func TestManiaProgressiveLivePPEqualsFinal(t *testing.T) {
	objs := makeChart(500, 150, 4, true)
	end := objs[len(objs)-1].EndTime

	calc := NewManiaStarCalculator(objs, 4, 1.0)
	for at := 0.0; at < end; at += 500 {
		calc.ProcessUpTo(at)
	}
	calc.ProcessUpTo(end)

	want := CalculateManiaStars(objs, 4, 1.0)
	if got := calc.Stars(); math.Abs(got-want) > 1e-6 {
		t.Fatalf("progressive stars %.9f != final %.9f", got, want)
	}

	counts := ManiaHitCounts{N300G: 500}
	livePP := CalculateManiaPP(calc.Stars(), counts, difficulty.None)
	finalPP := CalculateManiaPP(want, counts, difficulty.None)
	if math.Abs(livePP-finalPP) > 1e-6 {
		t.Fatalf("live PP %.9f != final PP %.9f", livePP, finalPP)
	}
}

func makeCatchChart(count int, spacing float64, withHyper bool) []CatchObjectInfo {
	objs := make([]CatchObjectInfo, 0, count)
	for i := 0; i < count; i++ {
		t := float64(i) * spacing
		x := 64.0 + float64((i*173)%384)
		o := CatchObjectInfo{Time: t, X: x}
		if withHyper && i%12 == 0 {
			o.HyperDash = true
		}
		objs = append(objs, o)
	}
	return objs
}

func TestCatchStarRatingMonotonicity(t *testing.T) {
	chart := makeCatchChart(400, 150, true)

	// Catcher width decreases with HR (smaller catcher -> higher SR) and increases with EZ.
	wEZ := 106.75 * (1 - 0.7*(2.0-5)/5) * 0.8
	wNM := 106.75 * (1 - 0.7*(4.0-5)/5) * 0.8
	wHR := 106.75 * (1 - 0.7*(5.2-5)/5) * 0.8

	srDT := CalculateCatchStars(chart, wNM, 1.5)
	srNM := CalculateCatchStars(chart, wNM, 1.0)
	srHT := CalculateCatchStars(chart, wNM, 0.75)
	srHR := CalculateCatchStars(chart, wHR, 1.0)
	srEZ := CalculateCatchStars(chart, wEZ, 1.0)

	if !(srDT > srNM && srNM > srHT) {
		t.Fatalf("expected Catch SR DT > NM > HT, got %.4f / %.4f / %.4f", srDT, srNM, srHT)
	}
	if !(srHR > srNM && srNM > srEZ) {
		t.Fatalf("expected Catch SR HR > NM > EZ, got %.4f / %.4f / %.4f", srHR, srNM, srEZ)
	}
	peaks := CalculateCatchStrainPeaks(chart, wNM, 1.0)
	if len(peaks) == 0 {
		t.Fatal("expected non-empty Catch StrainPeaks")
	}
}

func TestCatchPPAccuracyAndMods(t *testing.T) {
	chart := makeCatchChart(400, 150, true)
	wNM := 106.75 * (1 - 0.7*(4.0-5)/5) * 0.8
	sr := CalculateCatchStars(chart, wNM, 1.0)

	ppSS := CalculateCatchPP(sr, 9.0, 1.0, 400, 400, 0, difficulty.None)
	pp99 := CalculateCatchPP(sr, 9.0, 0.99, 400, 400, 0, difficulty.None)
	pp95 := CalculateCatchPP(sr, 9.0, 0.95, 350, 400, 2, difficulty.None)
	if !(ppSS > pp99 && pp99 > pp95 && pp95 > 0) {
		t.Fatalf("expected Catch PP SS > 99%% > 95%% > 0, got %.2f / %.2f / %.2f", ppSS, pp99, pp95)
	}

	wEZ := 106.75 * (1 - 0.7*(2.0-5)/5) * 0.8
	srEZ := CalculateCatchStars(chart, wEZ, 1.0)
	ppHD := CalculateCatchPP(sr, 9.0, 1.0, 400, 400, 0, difficulty.Hidden)
	ppFL := CalculateCatchPP(sr, 9.0, 1.0, 400, 400, 0, difficulty.Flashlight)
	ppMissNM := CalculateCatchPP(sr, 9.0, 0.98, 350, 400, 5, difficulty.None)
	ppMissNF := CalculateCatchPP(sr, 9.0, 0.98, 350, 400, 5, difficulty.NoFail)
	ppEZ := CalculateCatchPP(srEZ, 4.5, 1.0, 400, 400, 0, difficulty.Easy)
	if !(ppHD > ppSS) {
		t.Fatalf("expected HD PP > NM PP, got %.2f <= %.2f", ppHD, ppSS)
	}
	if !(ppFL > ppSS) {
		t.Fatalf("expected FL PP > NM PP, got %.2f <= %.2f", ppFL, ppSS)
	}
	if !(ppMissNF < ppMissNM && ppEZ < ppSS) {
		t.Fatalf("expected NF(miss) < NM(miss) and EZ < NM, got NF=%.2f NM(miss)=%.2f EZ=%.2f NM=%.2f", ppMissNF, ppMissNM, ppEZ, ppSS)
	}

	// Progressive Live PP == Final PP.
	end := chart[len(chart)-1].Time
	calc := NewCatchStarCalculator(chart, wNM, 1.0)
	for at := 0.0; at < end; at += 500 {
		calc.ProcessUpTo(at)
	}
	calc.ProcessUpTo(end)
	if math.Abs(calc.Stars()-sr) > 1e-6 {
		t.Fatalf("progressive Catch stars %.9f != final %.9f", calc.Stars(), sr)
	}
	livePP := CalculateCatchPP(calc.Stars(), 9.0, 1.0, 400, 400, 0, difficulty.None)
	if math.Abs(livePP-ppSS) > 1e-6 {
		t.Fatalf("progressive Catch live PP %.9f != final %.9f", livePP, ppSS)
	}
}

func TestCatchGradeRules(t *testing.T) {
	cases := []struct {
		acc    float64
		silver bool
		want   string
	}{
		{1.0, false, "SS"},
		{1.0, true, "Silver SS"},
		{0.985, false, "S"},
		{0.985, true, "Silver S"},
		{0.95, false, "A"},
		{0.91, false, "B"},
		{0.86, false, "C"},
		{0.85, false, "D"},
	}
	for _, tc := range cases {
		got := GradeFromAcc(tc.acc, 0, tc.silver, ModeCatch)
		if got != tc.want {
			t.Errorf("GradeFromAcc(%.3f, silver=%v, ModeCatch) = %q, want %q", tc.acc, tc.silver, got, tc.want)
		}
	}
}

func makeTaikoChart(count int, spacing float64, complexPattern bool) []TaikoObjectInfo {
	objs := make([]TaikoObjectInfo, 0, count)
	t := 0.0
	for i := 0; i < count; i++ {
		dt := spacing
		isKat := false
		if complexPattern {
			// Alternating colour + changing mono runs + rhythm ratio shifts.
			if i%5 == 0 || i%5 == 2 || i%7 == 0 {
				isKat = true
			}
			if i%6 == 3 {
				dt = spacing * 0.75
			} else if i%6 == 4 {
				dt = spacing * 1.25
			}
		}
		t += dt
		objs = append(objs, TaikoObjectInfo{Time: t, IsKat: isKat, IsBig: i%16 == 0})
	}
	return objs
}

func TestTaikoStarRatingMonotonicity(t *testing.T) {
	complexChart := makeTaikoChart(400, 120, true)
	monoChart := makeTaikoChart(400, 120, false)

	srDT := CalculateTaikoStars(complexChart, 1.5)
	srNM := CalculateTaikoStars(complexChart, 1.0)
	srHT := CalculateTaikoStars(complexChart, 0.75)
	srMono := CalculateTaikoStars(monoChart, 1.0)

	if !(srDT > srNM && srNM > srHT) {
		t.Fatalf("expected Taiko SR DT > NM > HT, got %.4f / %.4f / %.4f", srDT, srNM, srHT)
	}
	if !(srNM > srMono) {
		t.Fatalf("expected complex colour/rhythm Taiko SR (%.4f) > mono SR (%.4f)", srNM, srMono)
	}
	peaks := CalculateTaikoStrainPeaks(complexChart, 1.0)
	if len(peaks) == 0 {
		t.Fatal("expected non-empty Taiko StrainPeaks")
	}
}

func TestTaikoPPAccuracyAndMods(t *testing.T) {
	chart := makeTaikoChart(400, 120, true)
	sr := CalculateTaikoStars(chart, 1.0)

	ppSS := CalculateTaikoPP(sr, 35, 1.0, 400, 0, difficulty.None)
	pp98 := CalculateTaikoPP(sr, 35, 0.98, 400, 0, difficulty.None)
	pp92 := CalculateTaikoPP(sr, 35, 0.92, 400, 5, difficulty.None)
	if !(ppSS > pp98 && pp98 > pp92 && pp92 > 0) {
		t.Fatalf("expected Taiko PP SS > 98%% > 92%% > 0, got %.2f / %.2f / %.2f", ppSS, pp98, pp92)
	}

	ppHD := CalculateTaikoPP(sr, 35, 1.0, 400, 0, difficulty.Hidden)
	ppFL := CalculateTaikoPP(sr, 35, 1.0, 400, 0, difficulty.Flashlight)
	ppEZ := CalculateTaikoPP(sr, 42, 1.0, 400, 0, difficulty.Easy)
	if !(ppHD > ppSS && ppFL > ppSS) {
		t.Fatalf("expected HD/FL Taiko PP > NM PP, got HD=%.2f FL=%.2f NM=%.2f", ppHD, ppFL, ppSS)
	}
	if !(ppEZ < ppSS) {
		t.Fatalf("expected EZ Taiko PP < NM PP, got EZ=%.2f NM=%.2f", ppEZ, ppSS)
	}

	// Progressive Live PP == Final PP.
	end := chart[len(chart)-1].Time
	calc := NewTaikoStarCalculator(chart, 1.0)
	for at := 0.0; at < end; at += 500 {
		calc.ProcessUpTo(at)
	}
	calc.ProcessUpTo(end)
	if math.Abs(calc.Stars()-sr) > 1e-6 {
		t.Fatalf("progressive Taiko stars %.9f != final %.9f", calc.Stars(), sr)
	}
	livePP := CalculateTaikoPP(calc.Stars(), 35, 1.0, 400, 0, difficulty.None)
	if math.Abs(livePP-ppSS) > 1e-6 {
		t.Fatalf("progressive Taiko live PP %.9f != final %.9f", livePP, ppSS)
	}
}

func TestTaikoGradeRules(t *testing.T) {
	cases := []struct {
		acc    float64
		misses int64
		silver bool
		want   string
	}{
		{1.0, 0, false, "SS"},
		{1.0, 0, true, "Silver SS"},
		{0.92, 0, false, "S"},
		{0.92, 0, true, "Silver S"},
		{0.92, 1, false, "A"},
		{0.82, 0, false, "A"},
		{0.82, 1, false, "B"},
		{0.72, 0, false, "B"},
		{0.65, 3, false, "C"},
		{0.55, 10, false, "D"},
	}
	for _, tc := range cases {
		got := GradeFromAcc(tc.acc, tc.misses, tc.silver, ModeTaiko)
		if got != tc.want {
			t.Errorf("GradeFromAcc(%.2f, misses=%d, silver=%v, ModeTaiko) = %q, want %q",
				tc.acc, tc.misses, tc.silver, got, tc.want)
		}
	}
}

func TestKnownReplayPPRegression(t *testing.T) {
	// Mania 800pp-class known replay hit distribution: 1900 MAX / 210 300 / 3 200 / 0 100 / 0 50 / 0 Miss.
	counts := ManiaHitCounts{N300G: 1900, N300: 210, N200: 3}
	if counts.Total() != 2113 {
		t.Fatalf("total = %d, want 2113", counts.Total())
	}
	wantAcc := float64(320*1900+300*210+200*3) / float64(320*2113)
	if math.Abs(counts.CustomAccuracy()-wantAcc) > 1e-12 {
		t.Fatalf("CustomAccuracy = %.12f, want %.12f", counts.CustomAccuracy(), wantAcc)
	}
	// Verify exact official v20241007 Mania PP formula at 8.04 SR (~800pp).
	stars := 8.04
	wantPP := 8.0 * math.Pow(stars-0.15, 2.2) * (5.0*wantAcc - 4.0) * 1.1
	gotPP := CalculateManiaPP(stars, counts, difficulty.None)
	if math.Abs(gotPP-wantPP) > 1e-6 || gotPP < 795 || gotPP > 805 {
		t.Fatalf("CalculateManiaPP(%.2f, 1900/210/3/0/0/0) = %.4f, want %.4f (~800pp)", stars, gotPP, wantPP)
	}

	// Taiko NoFail penalty must reduce PP when misses occur and cap at 0.90x.
	chart := makeTaikoChart(400, 120, true)
	calc := NewTaikoStarCalculator(chart, 1.0)
	calc.ProcessUpTo(math.Inf(1))
	attrs := calc.Attributes()
	nmMiss := CalculateTaikoPPFromAttrs(attrs, 34.5, 380, 15, 5, difficulty.None, false)
	nfMiss := CalculateTaikoPPFromAttrs(attrs, 34.5, 380, 15, 5, difficulty.NoFail, false)
	if math.Abs(nfMiss-nmMiss*0.90) > 1e-6 {
		t.Fatalf("expected Taiko NF(5 misses) == 0.90*NM, got NF=%.4f NM=%.4f", nfMiss, nmMiss)
	}

	// Progressive Taiko Attributes() must match one-shot final Attributes() across all fields.
	prog := NewTaikoStarCalculator(chart, 1.0)
	end := chart[len(chart)-1].Time
	for at := 0.0; at < end; at += 600 {
		prog.ProcessUpTo(at)
	}
	prog.ProcessUpTo(end)
	pAttrs := prog.Attributes()
	if math.Abs(pAttrs.StarRating-attrs.StarRating) > 1e-9 ||
		math.Abs(pAttrs.RhythmDifficulty-attrs.RhythmDifficulty) > 1e-9 ||
		math.Abs(pAttrs.ColourDifficulty-attrs.ColourDifficulty) > 1e-9 ||
		math.Abs(pAttrs.StaminaDifficulty-attrs.StaminaDifficulty) > 1e-9 ||
		math.Abs(pAttrs.ConsistencyFactor-attrs.ConsistencyFactor) > 1e-9 {
		t.Fatalf("progressive Taiko attrs %+v != final %+v", pAttrs, attrs)
	}

	// StrainPeaks sync: progressive StrainPeaks at map end must equal one-shot peaks and be non-negative.
	if got, want := prog.StrainPeaks(), calc.StrainPeaks(); len(got) != len(want) {
		t.Fatalf("Taiko progressive StrainPeaks len %d != %d", len(got), len(want))
	} else {
		for i := range want {
			if math.Abs(got[i]-want[i]) > 1e-9 || got[i] < 0 {
				t.Fatalf("Taiko StrainPeaks[%d] = %v, want %v", i, got[i], want[i])
			}
		}
	}
}

func TestTaikoConsistentRatioPenaltyLoop(t *testing.T) {
	// Distinct rhythm ratios across all objects: must NOT falsely trigger consistentCount on iteration 1.
	dhos := make([]*taikoDiffObj, 8)
	ratios := []float64{1.0, 2.0, 0.5, 3.0, 0.333, 1.5, 0.667, 1.25}
	for i, r := range ratios {
		dhos[i] = &taikoDiffObj{index: i, rhythmRatio: r}
	}
	pen := taikoConsistentRatioPenalty(dhos, 7)
	// When no consecutive Previous(1) pair matches, penalty comes from maxDev in [0.7, 1.0].
	if pen < 0.7 || pen > 1.0 {
		t.Fatalf("expected non-matching ratio penalty in [0.7, 1.0], got %.4f", pen)
	}
	// If all ratios are identical (1.0), consistentCount triggers and returns 1.0 - 1.0/2*0.80 = 0.60.
	same := make([]*taikoDiffObj, 8)
	for i := range same {
		same[i] = &taikoDiffObj{index: i, rhythmRatio: 1.0}
	}
	samePen := taikoConsistentRatioPenalty(same, 7)
	if math.Abs(samePen-0.60) > 1e-9 {
		t.Fatalf("expected uniform ratio penalty 0.60, got %.6f", samePen)
	}
}

func TestGradeFromAccModsSilverAndH(t *testing.T) {
	// Mania HD/FI/FL silver grades.
	if g := GradeFromAccMods(1.0, 0, true, difficulty.Hidden, ModeMania); g != "Silver SS" {
		t.Fatalf("Mania HD 100%% = %q, want Silver SS", g)
	}
	if g := GradeFromAccMods(0.97, 0, true, difficulty.FadeIn, ModeMania); g != "Silver S" {
		t.Fatalf("Mania FI 97%% = %q, want Silver S", g)
	}
	// Non-silver flag with HD+FC produces SSH / SH.
	if g := GradeFromAccMods(1.0, 0, false, difficulty.Hidden, ModeTaiko); g != "SSH" {
		t.Fatalf("Taiko HD FC 100%% = %q, want SSH", g)
	}
	if g := GradeFromAccMods(0.985, 0, false, difficulty.Flashlight, ModeCatch); g != "SH" {
		t.Fatalf("Catch FL FC 98.5%% = %q, want SH", g)
	}
}

func TestShortMapsAndZeroSafety(t *testing.T) {
	// 0, 1, 2 objects must never panic or produce NaN/Inf across all 3 modes.
	for n := 0; n <= 2; n++ {
		mStars := CalculateManiaStars(makeChart(n, 100, 4, false), 4, 1.0)
		cStars := CalculateCatchStars(makeCatchChart(n, 150, false), 85.4, 1.0)
		tStars := CalculateTaikoStars(makeTaikoChart(n, 120, false), 1.0)
		if math.IsNaN(mStars) || math.IsInf(mStars, 0) || mStars < 0 {
			t.Fatalf("Mania %d-obj stars invalid: %v", n, mStars)
		}
		if math.IsNaN(cStars) || math.IsInf(cStars, 0) || cStars < 0 {
			t.Fatalf("Catch %d-obj stars invalid: %v", n, cStars)
		}
		if math.IsNaN(tStars) || math.IsInf(tStars, 0) || tStars < 0 {
			t.Fatalf("Taiko %d-obj stars invalid: %v", n, tStars)
		}
	}

	// Zero accuracy / zero hits must cleanly return 0 PP (no NaN/Inf).
	if pp := CalculateCatchPP(5.0, 9.0, 0, 0, 100, 100, difficulty.None); pp != 0 {
		t.Fatalf("Catch 0%% acc PP = %v, want 0", pp)
	}
	if pp := CalculateTaikoPP(5.0, 35, 0, 100, 100, difficulty.None); pp != 0 {
		t.Fatalf("Taiko 0%% acc PP = %v, want 0", pp)
	}

	// ModAcronym sanity for all key/mode mods.
	checks := map[string]string{
		"Autoplay": "AT", "AutoPilot": "AP", "Mirror": "MR",
		"FadeIn": "FI", "Random": "RD", "KeyCoop": "CP",
		"Key4": "K4", "Key7": "K7", "ScoreV2": "V2",
	}
	for full, want := range checks {
		if got := ModAcronym(full); got != want {
			t.Errorf("ModAcronym(%q) = %q, want %q", full, got, want)
		}
	}
}
