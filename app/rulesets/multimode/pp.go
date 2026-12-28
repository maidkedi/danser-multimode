package multimode

import (
	"math"
	"sort"

	"github.com/wieku/danser-go/app/beatmap/difficulty"
)

// ClockRate returns the timing rate implied by the active rate-changing mods.
func ClockRate(mods difficulty.Modifier) float64 {
	switch {
	case mods.Active(difficulty.DoubleTime), mods.Active(difficulty.Nightcore):
		return 1.5
	case mods.Active(difficulty.HalfTime):
		return 0.75
	default:
		return 1.0
	}
}

// DiffUtils math helpers matching ppy/osu's osu.Game/Rulesets/Difficulty/Utils/DiffUtils.cs.

const diffSqrt2 = 1.4142135623730950

func diffClamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func diffRange(diff, minVal, mid, maxVal float64) float64 {
	if diff > 5 {
		return mid + (maxVal-mid)*(diff-5)/5
	}
	if diff < 5 {
		return mid - (mid-minVal)*(5-diff)/5
	}
	return mid
}

func diffLogistic(x, midpointOffset, multiplier, maxValue float64) float64 {
	return maxValue / (1.0 + math.Exp(multiplier*(midpointOffset-x)))
}

func diffLogisticExp(exponent, maxValue float64) float64 {
	return maxValue / (1.0 + math.Exp(exponent))
}

func diffNorm(p float64, values ...float64) float64 {
	sum := 0.0
	for _, x := range values {
		sum += math.Pow(x, p)
	}
	return math.Pow(sum, 1.0/p)
}

func diffBellCurve(x, mean, width float64) float64 {
	d := x - mean
	return math.Exp(math.E * -(d * d / (width * width)))
}

func diffSmootherstep(x, start, end float64) float64 {
	x = diffClamp((x-start)/(end-start), 0.0, 1.0)
	return x * x * x * (x*(6.0*x-15.0) + 10.0)
}

func diffReverseLerp(x, start, end float64) float64 {
	return diffClamp((x-start)/(end-start), 0.0, 1.0)
}

func diffErf(x float64) float64 {
	if x == 0 {
		return 0
	}
	if math.IsInf(x, 1) {
		return 1
	}
	if math.IsInf(x, -1) {
		return -1
	}
	if math.IsNaN(x) {
		return math.NaN()
	}
	t := 1.0 / (1.0 + 0.3275911*math.Abs(x))
	tau := t * (0.254829592 +
		t*(-0.284496736+
			t*(1.421413741+
				t*(-1.453152027+
					t*1.061405429))))
	erf := 1.0 - tau*math.Exp(-x*x)
	if x >= 0 {
		return erf
	}
	return -erf
}

func diffErfInv(x float64) float64 {
	if x <= -1 {
		return math.Inf(-1)
	}
	if x >= 1 {
		return math.Inf(1)
	}
	if x == 0 {
		return 0
	}
	const a = 0.147
	sgn := 1.0
	if x < 0 {
		sgn = -1.0
		x = -x
	}
	ln := math.Log(1.0 - x*x)
	t1 := 2.0/(math.Pi*a) + ln/2.0
	t2 := ln / a
	baseApprox := math.Sqrt(t1*t1-t2) - t1
	c := 0.0
	if x >= 0.85 {
		c = math.Pow((x-0.85)/0.293, 8)
	}
	return sgn * (math.Sqrt(baseApprox) + c)
}

// TaikoObjectInfo describes a single taiko hit object.
type TaikoObjectInfo struct {
	Time         float64
	IsKat        bool
	IsBig        bool
	IsNonHit     bool    // true for Drumroll / Swell (exempt from hit skills)
	EffectiveBPM float64 // BPM * SliderMultiplier * ScrollSpeed * ClockRate (optional; defaults to 120*clockRate)
}

// TaikoDifficultyAttrs holds the official ppy/osu (v20260706) Taiko difficulty
// attributes required by TaikoPerformanceCalculator.
type TaikoDifficultyAttrs struct {
	StarRating        float64
	RhythmDifficulty  float64
	ReadingDifficulty float64
	ColourDifficulty  float64
	StaminaDifficulty float64
	MonoStaminaFactor float64
	StaminaTopStrains float64
	ConsistencyFactor float64
}

const (
	// Official ppy/osu TaikoDifficultyCalculator constants (v20260706).
	taikoDifficultyMultiplier   = 0.084375
	taikoRhythmSkillMultiplier  = 0.770 * taikoDifficultyMultiplier
	taikoReadingSkillMultiplier = 0.100 * taikoDifficultyMultiplier
	taikoColourSkillMultiplier  = 0.375 * taikoDifficultyMultiplier
	taikoStaminaSkillMultiplier = 0.445 * taikoDifficultyMultiplier
	taikoStrainSectionLength    = 400.0
	taikoDecayWeight            = 0.90
	taikoIntervalMarginOfError  = 5.0
	taikoStrainDisplayScale     = 0.25
)

var taikoCommonRatios = [...]float64{
	1.0 / 1.0,
	2.0 / 1.0,
	1.0 / 2.0,
	3.0 / 1.0,
	1.0 / 3.0,
	3.0 / 2.0,
	2.0 / 3.0,
	5.0 / 4.0,
	4.0 / 5.0,
}

type taikoMonoStreak struct {
	hitObjects []*taikoDiffObj
	parent     *taikoAltMonoPattern
	index      int
}

func (m *taikoMonoStreak) isKat() bool { return m.hitObjects[0].isKat }
func (m *taikoMonoStreak) isHit() bool { return m.hitObjects[0].isHit }

type taikoAltMonoPattern struct {
	monoStreaks []*taikoMonoStreak
	parent      *taikoRepeatingPatterns
	index       int
}

func (a *taikoAltMonoPattern) hasIdenticalMonoLength(other *taikoAltMonoPattern) bool {
	return len(other.monoStreaks[0].hitObjects) == len(a.monoStreaks[0].hitObjects)
}

func (a *taikoAltMonoPattern) isRepetitionOf(other *taikoAltMonoPattern) bool {
	return a.hasIdenticalMonoLength(other) &&
		len(other.monoStreaks) == len(a.monoStreaks) &&
		other.monoStreaks[0].isHit() == a.monoStreaks[0].isHit() &&
		other.monoStreaks[0].isKat() == a.monoStreaks[0].isKat()
}

type taikoRepeatingPatterns struct {
	altPatterns        []*taikoAltMonoPattern
	previous           *taikoRepeatingPatterns
	repetitionInterval int
}

func (r *taikoRepeatingPatterns) isRepetitionOf(other *taikoRepeatingPatterns) bool {
	if len(r.altPatterns) != len(other.altPatterns) {
		return false
	}
	n := len(r.altPatterns)
	if n > 2 {
		n = 2
	}
	for i := 0; i < n; i++ {
		if !r.altPatterns[i].hasIdenticalMonoLength(other.altPatterns[i]) {
			return false
		}
	}
	return true
}

func (r *taikoRepeatingPatterns) findRepetitionInterval() {
	const maxRep = 16
	if r.previous == nil {
		r.repetitionInterval = maxRep + 1
		return
	}
	other := r.previous
	interval := 1
	for interval < maxRep {
		if r.isRepetitionOf(other) {
			if interval > maxRep {
				interval = maxRep
			}
			r.repetitionInterval = interval
			return
		}
		other = other.previous
		if other == nil {
			break
		}
		interval++
	}
	r.repetitionInterval = maxRep + 1
}

type taikoSameRhythmGroup struct {
	hitObjects             []*taikoDiffObj
	previous               *taikoSameRhythmGroup
	hasHitObjectInterval   bool
	hitObjectInterval      float64
	hitObjectIntervalRatio float64
	interval               float64
}

func (g *taikoSameRhythmGroup) startTime() float64 { return g.hitObjects[0].startTime }
func (g *taikoSameRhythmGroup) duration() float64 {
	return g.hitObjects[len(g.hitObjects)-1].startTime - g.hitObjects[0].startTime
}

type taikoSamePatternGroup struct {
	groups   []*taikoSameRhythmGroup
	previous *taikoSamePatternGroup
}

func (p *taikoSamePatternGroup) groupInterval() float64 {
	if len(p.groups) > 1 {
		return p.groups[1].interval
	}
	return p.groups[0].interval
}

func (p *taikoSamePatternGroup) intervalRatio() float64 {
	if p.previous == nil {
		return 1.0
	}
	return p.groupInterval() / p.previous.groupInterval()
}

type taikoDiffObj struct {
	index          int
	startTime      float64 // scaled ms
	deltaTime      float64 // scaled ms
	hitWindowGreat float64 // full rate-adjusted great window (2 * rawGreat / clockRate)
	isHit          bool
	isKat          bool
	effectiveBPM   float64

	monoList  []*taikoDiffObj
	monoIndex int
	noteList  []*taikoDiffObj
	noteIndex int

	// Colour preprocessing data.
	monoStreak      *taikoMonoStreak
	monoStreakIndex int
	altPattern      *taikoAltMonoPattern
	repPattern      *taikoRepeatingPatterns

	// Rhythm preprocessing data.
	rhythmRatio      float64
	sameRhythmGroup  *taikoSameRhythmGroup
	samePatternGroup *taikoSamePatternGroup
}

func (d *taikoDiffObj) prevMono(back int) *taikoDiffObj {
	if d.monoList == nil {
		return nil
	}
	idx := d.monoIndex - (back + 1)
	if idx < 0 || idx >= len(d.monoList) {
		return nil
	}
	return d.monoList[idx]
}

func (d *taikoDiffObj) prevNote(back int) *taikoDiffObj {
	idx := d.noteIndex - (back + 1)
	if !d.isHit || idx < 0 || idx >= len(d.noteList) {
		return nil
	}
	return d.noteList[idx]
}

func (d *taikoDiffObj) nextNote(fwd int) *taikoDiffObj {
	idx := d.noteIndex + (fwd + 1)
	if !d.isHit || idx < 0 || idx >= len(d.noteList) {
		return nil
	}
	return d.noteList[idx]
}

func (d *taikoDiffObj) prevColourChange() *taikoDiffObj {
	if d.monoStreak == nil {
		return nil
	}
	return d.monoStreak.hitObjects[0].prevNote(0)
}

func (d *taikoDiffObj) nextColourChange() *taikoDiffObj {
	if d.monoStreak == nil {
		return nil
	}
	return d.monoStreak.hitObjects[len(d.monoStreak.hitObjects)-1].nextNote(0)
}

func taikoGroupIntervals[T any](items []T, getInterval func(T) float64) [][]T {
	var groups [][]T
	i := 0
	for i < len(items) {
		grouped := []T{items[i]}
		i++
		returned := false
		for ; i < len(items)-1; i++ {
			curInt := getInterval(items[i])
			nextInt := getInterval(items[i+1])
			if math.Abs(curInt-nextInt) > taikoIntervalMarginOfError {
				if nextInt > curInt+taikoIntervalMarginOfError {
					grouped = append(grouped, items[i])
					i++
				}
				groups = append(groups, grouped)
				returned = true
				break
			}
			grouped = append(grouped, items[i])
		}
		if !returned {
			if len(items) > 2 && i < len(items) &&
				math.Abs(getInterval(items[len(items)-1])-getInterval(items[len(items)-2])) <= taikoIntervalMarginOfError {
				grouped = append(grouped, items[i])
				i++
			}
			groups = append(groups, grouped)
		}
	}
	return groups
}

func taikoNormaliseDeltaTimes(objs []*taikoDiffObj) map[*taikoDiffObj]float64 {
	seen := make(map[float64]struct{}, len(objs))
	unique := make([]float64, 0, len(objs))
	for _, h := range objs {
		if _, ok := seen[h.deltaTime]; !ok {
			seen[h.deltaTime] = struct{}{}
			unique = append(unique, h.deltaTime)
		}
	}
	sort.Float64s(unique)

	var sets [][]float64
	var cur []float64
	for _, v := range unique {
		if len(cur) > 0 && math.Abs(v-cur[0]) <= taikoIntervalMarginOfError {
			cur = append(cur, v)
			sets[len(sets)-1] = cur
			continue
		}
		cur = []float64{v}
		sets = append(sets, cur)
	}

	medianLookup := make(map[float64]float64, len(unique))
	for _, set := range sets {
		mid := len(set) / 2
		var med float64
		if len(set)%2 == 1 {
			med = set[mid]
		} else {
			med = (set[mid-1] + set[mid]) / 2.0
		}
		for _, v := range set {
			medianLookup[v] = med
		}
	}

	out := make(map[*taikoDiffObj]float64, len(objs))
	for _, h := range objs {
		if med, ok := medianLookup[h.deltaTime]; ok {
			out[h] = med
		} else {
			out[h] = h.deltaTime
		}
	}
	return out
}

func taikoPreprocessColour(dhos []*taikoDiffObj) {
	if len(dhos) == 0 {
		return
	}
	var monoStreaks []*taikoMonoStreak
	var curStreak *taikoMonoStreak
	for _, obj := range dhos {
		prev := obj.prevNote(0)
		sameType := prev != nil && obj.isHit == prev.isHit && obj.isKat == prev.isKat
		if curStreak == nil || !sameType {
			curStreak = &taikoMonoStreak{}
			monoStreaks = append(monoStreaks, curStreak)
		}
		curStreak.hitObjects = append(curStreak.hitObjects, obj)
	}

	var altPatterns []*taikoAltMonoPattern
	var curAlt *taikoAltMonoPattern
	for i, ms := range monoStreaks {
		if curAlt == nil || len(ms.hitObjects) != len(monoStreaks[i-1].hitObjects) {
			curAlt = &taikoAltMonoPattern{}
			altPatterns = append(altPatterns, curAlt)
		}
		curAlt.monoStreaks = append(curAlt.monoStreaks, ms)
	}

	var repPatterns []*taikoRepeatingPatterns
	var curRep *taikoRepeatingPatterns
	for i := 0; i < len(altPatterns); i++ {
		curRep = &taikoRepeatingPatterns{previous: curRep, repetitionInterval: 17}
		isCoupled := i < len(altPatterns)-2 && altPatterns[i].isRepetitionOf(altPatterns[i+2])
		if !isCoupled {
			curRep.altPatterns = append(curRep.altPatterns, altPatterns[i])
		} else {
			for isCoupled {
				curRep.altPatterns = append(curRep.altPatterns, altPatterns[i])
				i++
				isCoupled = i < len(altPatterns)-2 && altPatterns[i].isRepetitionOf(altPatterns[i+2])
			}
			curRep.altPatterns = append(curRep.altPatterns, altPatterns[i], altPatterns[i+1])
			i++
		}
		repPatterns = append(repPatterns, curRep)
	}
	for _, rp := range repPatterns {
		rp.findRepetitionInterval()
	}

	for _, rp := range repPatterns {
		for i, ap := range rp.altPatterns {
			ap.parent = rp
			ap.index = i
			for j, ms := range ap.monoStreaks {
				ms.parent = ap
				ms.index = j
				for k, ho := range ms.hitObjects {
					ho.repPattern = rp
					ho.altPattern = ap
					ho.monoStreak = ms
					ho.monoStreakIndex = k
				}
			}
		}
	}
}

func taikoPreprocessRhythm(noteObjs []*taikoDiffObj) {
	if len(noteObjs) == 0 {
		return
	}
	rawRhythmGroups := taikoGroupIntervals(noteObjs, func(h *taikoDiffObj) float64 { return h.deltaTime })
	rhythmGroups := make([]*taikoSameRhythmGroup, 0, len(rawRhythmGroups))
	for _, grp := range rawRhythmGroups {
		var prev *taikoSameRhythmGroup
		if len(rhythmGroups) > 0 {
			prev = rhythmGroups[len(rhythmGroups)-1]
		}
		g := &taikoSameRhythmGroup{
			hitObjects:             grp,
			previous:               prev,
			hitObjectIntervalRatio: 1.0,
			interval:               math.Inf(1),
		}
		norm := taikoNormaliseDeltaTimes(grp)
		if len(grp) > 1 {
			modalDelta := math.Round(norm[grp[1]])
			if prev != nil && prev.hasHitObjectInterval && math.Abs(modalDelta-prev.hitObjectInterval) <= taikoIntervalMarginOfError {
				g.hitObjectInterval = prev.hitObjectInterval
			} else {
				g.hitObjectInterval = modalDelta
			}
			g.hasHitObjectInterval = true
		}
		if prev != nil && prev.hasHitObjectInterval && g.hasHitObjectInterval && prev.hitObjectInterval != 0 {
			g.hitObjectIntervalRatio = g.hitObjectInterval / prev.hitObjectInterval
		}
		if prev != nil {
			diff := g.startTime() - prev.startTime()
			if math.Abs(diff) <= taikoIntervalMarginOfError {
				g.interval = 0
			} else {
				g.interval = diff
			}
		}
		for _, ho := range grp {
			ho.sameRhythmGroup = g
		}
		rhythmGroups = append(rhythmGroups, g)
	}

	rawPatternGroups := taikoGroupIntervals(rhythmGroups, func(g *taikoSameRhythmGroup) float64 { return g.interval })
	var prevPat *taikoSamePatternGroup
	for _, grp := range rawPatternGroups {
		pg := &taikoSamePatternGroup{groups: grp, previous: prevPat}
		for _, rg := range grp {
			for _, ho := range rg.hitObjects {
				ho.samePatternGroup = pg
			}
		}
		prevPat = pg
	}
}

func taikoEvalStamina(dhos []*taikoDiffObj, idx int) float64 {
	cur := dhos[idx]
	if !cur.isHit {
		return 0
	}
	objectStrain := 0.5
	if idx < 2 {
		return objectStrain
	}
	prev := dhos[idx-2] // Previous(1)
	fingers := 8
	if pcc := cur.prevColourChange(); pcc != nil && cur.startTime-pcc.startTime < 300.0 {
		fingers = 2
	} else if ncc := cur.nextColourChange(); ncc != nil && ncc.startTime-cur.startTime < 300.0 {
		fingers = 2
	}
	if prevMono := cur.prevMono(fingers - 1); prevMono != nil {
		i1 := math.Max(cur.startTime-prevMono.startTime, 1.0)
		i2 := math.Max(cur.startTime-prev.startTime, 1.0)
		objectStrain += 20.0/i1 + 0.5*(20.0/i2)
	}
	return objectStrain
}

func taikoEvalReading(cur *taikoDiffObj) float64 {
	effBPM := math.Max(1.0, cur.effectiveBPM)
	midVel := 0.5 * diffLogistic(effBPM, 420.0, 1.0/12.0, 1.0)
	expectedDT := 21000.0 / effBPM
	density := expectedDT / math.Max(1.0, cur.deltaTime)
	densityPen := diffLogistic(density, 0.925, 15.0, 1.0)
	highVel := (1.0 - 0.33*densityPen) *
		diffLogistic(effBPM, 560.0+8.0*densityPen, (1.0+0.5*densityPen)/16.0, 1.0)
	return midVel + highVel
}

func taikoEvalRepeating(rp *taikoRepeatingPatterns) float64 {
	return 2.0 * (1.0 - diffLogisticExp(math.E*float64(rp.repetitionInterval)-2.0*math.E, 1.0))
}

func taikoEvalAltMono(ap *taikoAltMonoPattern) float64 {
	return diffLogisticExp(math.E*float64(ap.index)-2.0*math.E, 1.0) * taikoEvalRepeating(ap.parent)
}

func taikoEvalMonoStreak(ms *taikoMonoStreak) float64 {
	return diffLogisticExp(math.E*float64(ms.index)-2.0*math.E, 1.0) * taikoEvalAltMono(ms.parent) * 0.5
}

func taikoConsistentRatioPenalty(dhos []*taikoDiffObj, idx int) float64 {
	const threshold = 0.01
	const maxCheck = 64
	consistentCount := 0
	totalRatio := 0.0
	var recent []float64
	curIdx := idx
	if curIdx < 2 {
		return 1.0
	}
	for i := 0; i < maxCheck; i++ {
		if curIdx < 2 {
			break
		}
		prevObj := dhos[curIdx-2] // Previous(1)
		curRatio := dhos[curIdx].rhythmRatio
		prevRatio := prevObj.rhythmRatio
		recent = append(recent, curRatio)
		if prevRatio != 0 && math.Abs(1.0-curRatio/prevRatio) <= threshold {
			consistentCount++
			totalRatio += curRatio
			break
		}
		curIdx = prevObj.index
	}
	if consistentCount > 0 {
		return 1.0 - totalRatio/float64(consistentCount+1)*0.80
	}
	if len(recent) <= 1 {
		return 1.0
	}
	sum := 0.0
	for _, r := range recent {
		sum += r
	}
	avg := sum / float64(len(recent))
	maxDev := 0.0
	for _, r := range recent {
		if d := math.Abs(r - avg); d > maxDev {
			maxDev = d
		}
	}
	return 0.7 + 0.3*diffSmootherstep(maxDev, 0.0, 1.0)
}

func taikoEvalColour(dhos []*taikoDiffObj, idx int) float64 {
	cur := dhos[idx]
	diff := 0.0
	if cur.monoStreak != nil && cur.monoStreak.hitObjects[0] == cur {
		diff += taikoEvalMonoStreak(cur.monoStreak)
	}
	if cur.altPattern != nil && cur.altPattern.monoStreaks[0].hitObjects[0] == cur {
		diff += taikoEvalAltMono(cur.altPattern)
	}
	if cur.repPattern != nil && cur.repPattern.altPatterns[0].monoStreaks[0].hitObjects[0] == cur {
		diff += taikoEvalRepeating(cur.repPattern)
	}
	return diff * taikoConsistentRatioPenalty(dhos, idx)
}

func taikoRatioDifficulty(ratio float64) float64 {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio == 0 {
		ratio = 0
	}
	const terms = 8
	diff := 0.0
	for i := 1; i <= terms; i++ {
		c := math.Cos(float64(i) * math.Pi * ratio)
		diff -= c * c * c * c
	}
	diff += float64(terms) / (1.0 + ratio)
	diff += diffBellCurve(ratio, 1.0, 0.5)
	diff -= diffBellCurve(ratio, 1.0, 0.3)
	if diff < 0 {
		diff = 0
	}
	return diff / math.Sqrt(8.0)
}

func taikoSameIntervalCheck(start *taikoSameRhythmGroup, count int) float64 {
	var intervals []float64
	cur := start
	for i := 0; i < count && cur != nil; i++ {
		if cur.hasHitObjectInterval {
			intervals = append(intervals, cur.hitObjectInterval)
		}
		cur = cur.previous
	}
	if len(intervals) < count {
		return 1.0
	}
	for i := 0; i < len(intervals); i++ {
		for j := i + 1; j < len(intervals); j++ {
			if intervals[j] != 0 && math.Abs(1.0-intervals[i]/intervals[j]) <= 0.1 {
				return 0.80
			}
		}
	}
	return 1.0
}

func taikoRepeatedIntervalPenalty(g *taikoSameRhythmGroup, hitWindow float64) float64 {
	longPen := taikoSameIntervalCheck(g, 3)
	shortPen := 1.0
	if len(g.hitObjects) < 6 {
		shortPen = taikoSameIntervalCheck(g, 4)
	}
	durPen := 0.5
	if hitWindow > 0 {
		durPen = math.Max(1.0-g.duration()*2.0/hitWindow, 0.5)
	}
	return math.Min(longPen, shortPen) * durPen
}

func taikoLongGapPenalty(prev *taikoSameRhythmGroup) float64 {
	if prev == nil {
		return 1.0
	}
	gapInterval := prev.hitObjects[0].deltaTime
	rhythmInterval := gapInterval
	if prev.hasHitObjectInterval {
		rhythmInterval = prev.hitObjectInterval
	}
	gapRatio := gapInterval / math.Max(rhythmInterval, 1.0)
	gapFactor := diffLogistic(gapRatio, 1.75, 20.0, 1.0)
	lenFactor := diffReverseLerp(float64(len(prev.hitObjects)), 8.0, 2.0)
	return 1.0 - 0.75*gapFactor*lenFactor
}

func taikoEvalRhythm(cur *taikoDiffObj) float64 {
	if !cur.isHit {
		return 0
	}
	hw := cur.hitWindowGreat
	if hw <= 0 {
		hw = 70.0
	}
	sameRhythm := 0.0
	samePattern := 0.0
	intervalPen := 1.0
	gapPen := 1.0

	if g := cur.sameRhythmGroup; g != nil && g.hitObjects[0] == cur {
		intDiff := taikoRatioDifficulty(g.hitObjectIntervalRatio)
		intDiff *= taikoRepeatedIntervalPenalty(g, hw)
		if g.previous != nil && g.previous.hasHitObjectInterval && len(g.hitObjects) > 1 {
			expectedDur := g.previous.hitObjectInterval * float64(len(g.hitObjects))
			durDiff := g.duration() - expectedDur
			if durDiff > 0 {
				intDiff *= diffLogistic(durDiff/hw, 0.35, 2.0, 1.0)
			}
		}
		intDiff *= diffLogistic(g.duration()/hw, 0.3, 2.0, 1.0)
		sameRhythm += 10.0 * math.Pow(math.Max(0, intDiff), 0.75)
		intervalPen = taikoRepeatedIntervalPenalty(g, hw)
		gapPen = taikoLongGapPenalty(g.previous)
	}
	if pg := cur.samePatternGroup; pg != nil && pg.groups[0].hitObjects[0] == cur {
		samePattern += 1.15 * taikoRatioDifficulty(pg.intervalRatio())
	}
	return math.Max(sameRhythm, samePattern) * intervalPen * gapPen
}

type taikoStrainSkillState struct {
	curStrain      float64
	curSectionPeak float64
	sectionEnd     float64
	peaks          []float64
	objDiffs       []float64
}

func (s *taikoStrainSkillState) reset() {
	s.curStrain = 0
	s.curSectionPeak = 0
	s.sectionEnd = 0
	s.peaks = s.peaks[:0]
	s.objDiffs = s.objDiffs[:0]
}

func (s *taikoStrainSkillState) process(cur *taikoDiffObj, prevStart float64, strainVal float64, initStrain func(time float64) float64) {
	if cur.index == 0 {
		s.sectionEnd = math.Ceil(cur.startTime/taikoStrainSectionLength) * taikoStrainSectionLength
	}
	for cur.startTime > s.sectionEnd {
		s.peaks = append(s.peaks, s.curSectionPeak)
		if cur.index > 0 {
			s.curSectionPeak = initStrain(s.sectionEnd - prevStart)
		} else {
			s.curSectionPeak = 0
		}
		s.sectionEnd += taikoStrainSectionLength
	}
	if strainVal > s.curSectionPeak {
		s.curSectionPeak = strainVal
	}
	s.objDiffs = append(s.objDiffs, strainVal)
}

func (s *taikoStrainSkillState) allPeaks() []float64 {
	out := make([]float64, len(s.peaks), len(s.peaks)+1)
	copy(out, s.peaks)
	return append(out, s.curSectionPeak)
}

func (s *taikoStrainSkillState) difficultyValue() float64 {
	var pos []float64
	for _, p := range s.peaks {
		if p > 0 {
			pos = append(pos, p)
		}
	}
	if s.curSectionPeak > 0 {
		pos = append(pos, s.curSectionPeak)
	}
	sort.Slice(pos, func(i, j int) bool { return pos[i] > pos[j] })
	total := 0.0
	w := 1.0
	for _, p := range pos {
		total += p * w
		w *= taikoDecayWeight
	}
	return total
}

func (s *taikoStrainSkillState) countTopWeightedStrains(diffVal float64) float64 {
	if len(s.objDiffs) == 0 {
		return 0
	}
	consistentTop := diffVal * (1.0 - taikoDecayWeight)
	if consistentTop == 0 {
		return float64(len(s.objDiffs))
	}
	sum := 0.0
	for _, v := range s.objDiffs {
		sum += diffLogistic(v/consistentTop, 0.88, 10.0, 1.1)
	}
	return sum
}

// TaikoStarCalculator is a 1:1 port of ppy/osu's official osu!taiko difficulty
// calculator (v20260706: Rhythm, Reading, Colour, Stamina, SingleColourStamina).
// It runs progressively via ProcessUpTo so Live PP, StrainGraph and Results PP
// share one exact source of truth.
type TaikoStarCalculator struct {
	dhos      []*taikoDiffObj
	clockRate float64
	isConvert bool
	isRelax   bool

	idx          int
	started      bool
	readingInner float64
	rhythm       taikoStrainSkillState
	reading      taikoStrainSkillState
	colour       taikoStrainSkillState
	stamina      taikoStrainSkillState
	singleStam   taikoStrainSkillState
}

// NewTaikoStarCalculator prepares a progressive osu!taiko strain calculator
// with default OD=5 (rawGreat=34.5ms), non-convert, non-relax.
func NewTaikoStarCalculator(objs []TaikoObjectInfo, clockRate float64) *TaikoStarCalculator {
	return NewTaikoStarCalculatorWithOptions(objs, clockRate, 34.5, false, false)
}

// NewTaikoStarCalculatorWithOptions prepares a progressive osu!taiko strain
// calculator matching ppy/osu TaikoDifficultyCalculator (v20260706).
// rawGreatWindow is math.Floor(diffRange(od, 50, 35, 20)) - 0.5 (beatmap-time ms).
func NewTaikoStarCalculatorWithOptions(objs []TaikoObjectInfo, clockRate, rawGreatWindow float64, isConvert, isRelax bool) *TaikoStarCalculator {
	if clockRate <= 0 {
		clockRate = 1
	}
	if rawGreatWindow <= 0 {
		rawGreatWindow = 34.5
	}

	sorted := make([]TaikoObjectInfo, len(objs))
	copy(sorted, objs)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Time < sorted[j].Time
	})

	var dhos []*taikoDiffObj
	if len(sorted) >= 3 {
		dhos = make([]*taikoDiffObj, 0, len(sorted)-2)
		var centreObjs, rimObjs, noteObjs []*taikoDiffObj
		hwGreat := 2.0 * rawGreatWindow / clockRate

		for i := 2; i < len(sorted); i++ {
			cur := sorted[i]
			prev := sorted[i-1]
			effBPM := cur.EffectiveBPM
			if effBPM <= 0 {
				effBPM = 120.0 * clockRate
			}
			d := &taikoDiffObj{
				index:          len(dhos),
				startTime:      cur.Time / clockRate,
				deltaTime:      (cur.Time - prev.Time) / clockRate,
				hitWindowGreat: hwGreat,
				isHit:          !cur.IsNonHit,
				isKat:          cur.IsKat,
				effectiveBPM:   effBPM,
				rhythmRatio:    1.0,
			}
			if d.index > 0 {
				prevDHO := dhos[d.index-1]
				if prevDHO.deltaTime != 0 {
					actual := d.deltaTime / prevDHO.deltaTime
					best := taikoCommonRatios[0]
					bestDiff := math.Abs(best - actual)
					for _, r := range taikoCommonRatios[1:] {
						if dd := math.Abs(r - actual); dd < bestDiff {
							bestDiff = dd
							best = r
						}
					}
					d.rhythmRatio = best
				}
			}
			if d.isHit {
				if d.isKat {
					d.monoIndex = len(rimObjs)
					rimObjs = append(rimObjs, d)
				} else {
					d.monoIndex = len(centreObjs)
					centreObjs = append(centreObjs, d)
				}
				d.noteIndex = len(noteObjs)
				noteObjs = append(noteObjs, d)
			}
			dhos = append(dhos, d)
		}
		for _, d := range dhos {
			if d.isHit {
				d.noteList = noteObjs
				if d.isKat {
					d.monoList = rimObjs
				} else {
					d.monoList = centreObjs
				}
			}
		}

		taikoPreprocessColour(dhos)
		taikoPreprocessRhythm(noteObjs)
	}

	return &TaikoStarCalculator{
		dhos:      dhos,
		clockRate: clockRate,
		isConvert: isConvert,
		isRelax:   isRelax,
	}
}

// ProcessUpTo advances the Taiko Rhythm/Reading/Colour/Stamina simulation
// through beatmap timestamp t (pass math.Inf(1) for the full map).
func (c *TaikoStarCalculator) ProcessUpTo(t float64) {
	if len(c.dhos) == 0 {
		return
	}
	threshold := t / c.clockRate
	for c.idx < len(c.dhos) && c.dhos[c.idx].startTime <= threshold {
		cur := c.dhos[c.idx]
		c.started = true
		prevStart := 0.0
		if c.idx > 0 {
			prevStart = c.dhos[c.idx-1].startTime
		}

		// Precompute StaminaEvaluator once for Rhythm + Stamina skills.
		staminaEval := taikoEvalStamina(c.dhos, c.idx)

		// 1. Rhythm skill (StrainDecaySkill: mult=1.0, base=0.4).
		rhyDecay := math.Pow(0.4, cur.deltaTime/1000.0)
		rhyVal := taikoEvalRhythm(cur) * diffLogistic(staminaEval-0.5, 1.0/15.0, 50.0, 1.0)
		prevRhy := c.rhythm.curStrain
		c.rhythm.curStrain = prevRhy*rhyDecay + rhyVal
		c.rhythm.process(cur, prevStart, c.rhythm.curStrain, func(dt float64) float64 {
			return prevRhy * math.Pow(0.4, dt/1000.0)
		})

		// 2. Reading skill (StrainDecaySkill: mult=1.0, base=0.4, with inner decay).
		readDecay := math.Pow(0.4, cur.deltaTime/1000.0)
		readVal := 0.0
		if cur.isHit {
			c.readingInner *= diffLogistic(float64(cur.monoStreakIndex), 4.0, -1.0/25.0, 0.5) + 0.5
			c.readingInner *= 0.4
			c.readingInner += taikoEvalReading(cur)
			readVal = c.readingInner
		}
		prevRead := c.reading.curStrain
		c.reading.curStrain = prevRead*readDecay + readVal
		c.reading.process(cur, prevStart, c.reading.curStrain, func(dt float64) float64 {
			return prevRead * math.Pow(0.4, dt/1000.0)
		})

		// 3. Colour skill (StrainDecaySkill: mult=0.12, base=0.8).
		colDecay := math.Pow(0.8, cur.deltaTime/1000.0)
		colVal := taikoEvalColour(c.dhos, c.idx) * 0.12
		prevCol := c.colour.curStrain
		c.colour.curStrain = prevCol*colDecay + colVal
		c.colour.process(cur, prevStart, c.colour.curStrain, func(dt float64) float64 {
			return prevCol * math.Pow(0.8, dt/1000.0)
		})

		// 4. Stamina skill (mult=1.1, base=0.4, monoLengthBonus if !isConvert).
		stamDecay := math.Pow(0.4, cur.deltaTime/1000.0)
		stamDiff := staminaEval * 1.1
		monoBonus := 1.0
		if !c.isConvert {
			monoBonus = 1.0 + 0.5*diffReverseLerp(float64(cur.monoStreakIndex), 5.0, 20.0)
		}
		prevStam := c.stamina.curStrain
		c.stamina.curStrain = prevStam*stamDecay + stamDiff*monoBonus
		c.stamina.process(cur, prevStart, c.stamina.curStrain, func(dt float64) float64 {
			return prevStam * math.Pow(0.4, dt/1000.0)
		})

		// 5. SingleColourStamina skill (no monoLengthBonus, dampened above index 10, initStrain=0).
		c.singleStam.curStrain = c.singleStam.curStrain*stamDecay + stamDiff
		singleVal := diffLogisticExp(-float64(cur.monoStreakIndex-10)/2.0, c.singleStam.curStrain)
		c.singleStam.process(cur, prevStart, singleVal, func(float64) float64 { return 0 })

		c.idx++
	}
}

func (c *TaikoStarCalculator) combinePeaks(rhy, read, col, stam []float64, patternMult, strainLenBonus float64) []float64 {
	n := len(col)
	out := make([]float64, 0, n)
	stamDiv := 1.0
	if c.isConvert || c.isRelax {
		stamDiv = 1.5
	}
	for i := 0; i < n; i++ {
		rhyP := rhy[i] * taikoRhythmSkillMultiplier * patternMult
		readP := read[i] * taikoReadingSkillMultiplier
		colP := 0.0
		if !c.isRelax {
			colP = col[i] * taikoColourSkillMultiplier
		}
		stamP := stam[i] * taikoStaminaSkillMultiplier * strainLenBonus / stamDiv
		peak := diffNorm(2.0, diffNorm(1.5, colP, stamP), rhyP, readP)
		if peak > 0 {
			out = append(out, peak)
		}
	}
	return out
}

// Attributes computes the full official ppy/osu TaikoDifficultyAttrs for all
// objects processed so far.
func (c *TaikoStarCalculator) Attributes() TaikoDifficultyAttrs {
	if !c.started {
		return TaikoDifficultyAttrs{}
	}
	stamDiffVal := c.stamina.difficultyValue()
	rhySkill := c.rhythm.difficultyValue() * taikoRhythmSkillMultiplier
	readSkill := c.reading.difficultyValue() * taikoReadingSkillMultiplier
	colSkill := c.colour.difficultyValue() * taikoColourSkillMultiplier
	stamSkill := stamDiffVal * taikoStaminaSkillMultiplier
	monoStamSkill := c.singleStam.difficultyValue() * taikoStaminaSkillMultiplier

	monoStamFactor := 1.0
	if stamSkill > 0 {
		monoStamFactor = math.Pow(monoStamSkill/stamSkill, 5)
	}
	stamTopStrains := c.stamina.countTopWeightedStrains(stamDiffVal)
	patternMult := math.Pow(math.Max(0, stamSkill*colSkill), 0.10)
	strainLenBonus := 1.0 + 0.15*diffReverseLerp(stamTopStrains, 1000.0, 1555.0)

	peaks := c.combinePeaks(
		c.rhythm.allPeaks(),
		c.reading.allPeaks(),
		c.colour.allPeaks(),
		c.stamina.allPeaks(),
		patternMult,
		strainLenBonus,
	)
	if len(peaks) == 0 {
		return TaikoDifficultyAttrs{}
	}
	sort.Slice(peaks, func(i, j int) bool { return peaks[i] > peaks[j] })
	combined := 0.0
	w := 1.0
	for _, p := range peaks {
		combined += p * w
		w *= taikoDecayWeight
	}

	objPeaks := c.combinePeaks(
		c.rhythm.objDiffs,
		c.reading.objDiffs,
		c.colour.objDiffs,
		c.stamina.objDiffs,
		patternMult,
		strainLenBonus,
	)
	consistency := 0.0
	if len(objPeaks) > 0 {
		sortedObj := make([]float64, len(objPeaks))
		copy(sortedObj, objPeaks)
		sort.Slice(sortedObj, func(i, j int) bool { return sortedObj[i] > sortedObj[j] })
		take := 1 + len(sortedObj)/20
		topSum := 0.0
		for i := 0; i < take; i++ {
			topSum += sortedObj[i]
		}
		topAvg := topSum / float64(take)
		allSum := 0.0
		for _, v := range objPeaks {
			allSum += v
		}
		if topAvg > 0 {
			consistency = allSum / (topAvg * float64(len(objPeaks)))
		}
	}

	rawSR := combined * 1.4
	starRating := rawSR
	if rawSR >= 0 {
		starRating = 10.43 * math.Log(rawSR/8.0+1.0)
	}

	skillSum := rhySkill + readSkill + colSkill + stamSkill
	scale := 0.0
	if skillSum > 0 {
		scale = starRating / skillSum
	}
	return TaikoDifficultyAttrs{
		StarRating:        starRating,
		RhythmDifficulty:  rhySkill * scale,
		ReadingDifficulty: readSkill * scale,
		ColourDifficulty:  colSkill * scale,
		StaminaDifficulty: stamSkill * scale,
		MonoStaminaFactor: monoStamFactor,
		StaminaTopStrains: stamTopStrains,
		ConsistencyFactor: consistency,
	}
}

// Stars returns the official ppy/osu osu!taiko star rating accumulated so far.
func (c *TaikoStarCalculator) Stars() float64 {
	return c.Attributes().StarRating
}

// StrainPeaks returns chronological 400ms combined section peaks scaled for StrainGraph.
func (c *TaikoStarCalculator) StrainPeaks() []float64 {
	if !c.started {
		return nil
	}
	rhyP := c.rhythm.allPeaks()
	readP := c.reading.allPeaks()
	colP := c.colour.allPeaks()
	stamP := c.stamina.allPeaks()
	n := len(colP)
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		v := diffNorm(2.0,
			diffNorm(1.5, colP[i]*taikoColourSkillMultiplier, stamP[i]*taikoStaminaSkillMultiplier),
			rhyP[i]*taikoRhythmSkillMultiplier,
			readP[i]*taikoReadingSkillMultiplier,
		)
		out[i] = v * taikoStrainDisplayScale
	}
	return out
}

// Reset rewinds the calculator back to time 0.
func (c *TaikoStarCalculator) Reset() {
	c.idx = 0
	c.started = false
	c.readingInner = 0
	c.rhythm.reset()
	c.reading.reset()
	c.colour.reset()
	c.stamina.reset()
	c.singleStam.reset()
}

// CalculateTaikoStars computes the official ppy/osu osu!taiko star rating (v20260706).
func CalculateTaikoStars(objs []TaikoObjectInfo, clockRate float64) float64 {
	if len(objs) < 3 {
		return 0
	}
	calc := NewTaikoStarCalculator(objs, clockRate)
	calc.ProcessUpTo(math.Inf(1))
	return calc.Stars()
}

// CalculateTaikoStrainPeaks returns chronological 400ms strain section peaks
// normalized for danser's play.StrainGraph display.
func CalculateTaikoStrainPeaks(objs []TaikoObjectInfo, clockRate float64) []float64 {
	if len(objs) < 3 {
		return nil
	}
	calc := NewTaikoStarCalculator(objs, clockRate)
	calc.ProcessUpTo(math.Inf(1))
	return calc.StrainPeaks()
}

func taikoDeviationUpperBound(greatHitWindow, accuracy float64, totalHits int64) float64 {
	const z = 2.32634787404 // 99% critical value for normal distribution (one-tailed).
	n := float64(totalHits)
	p := diffClamp(accuracy, 0, 1)
	pLower := (n*p+z*z/2.0)/(n+z*z) - z/(n+z*z)*math.Sqrt(n*p*(1.0-p)+z*z/4.0)
	inv := diffErfInv(pLower)
	if inv <= 0 || math.IsNaN(inv) || math.IsInf(inv, 0) {
		return math.Inf(1)
	}
	return greatHitWindow / (diffSqrt2 * inv)
}

// CalculateTaikoPPFromAttrs computes the official ppy/osu osu!taiko performance
// points (v20260706, TaikoPerformanceCalculator.cs) using full difficulty attributes.
// rawGreatWindow is math.Floor(diffRange(od, 50, 35, 20)) - 0.5 (beatmap-time ms).
func CalculateTaikoPPFromAttrs(attrs TaikoDifficultyAttrs, rawGreatWindow float64, countGreat, countOk, countMiss int64, mods difficulty.Modifier, isConvert bool) float64 {
	totalHits := countGreat + countOk + countMiss
	if totalHits <= 0 || attrs.StarRating <= 0 || countGreat <= 0 || rawGreatWindow <= 0 {
		return 0
	}

	clockRate := ClockRate(mods)
	greatHitWindow := rawGreatWindow / clockRate
	if greatHitWindow <= 0 {
		return 0
	}

	estUR := taikoDeviationUpperBound(greatHitWindow, float64(countGreat)/float64(totalHits), totalHits) * 10.0
	if math.IsInf(estUR, 0) || math.IsNaN(estUR) || estUR <= 0 {
		return 0
	}

	totalDiffHits := float64(totalHits) * attrs.ConsistencyFactor
	isClassic := true // danser emulates osu!stable (Classic)

	// 1. Difficulty value.
	diffVal := 0.0
	if totalDiffHits > 0 {
		rhyExpectedUR := taikoDeviationUpperBound(greatHitWindow, 1.0, totalHits) * 10.0
		rhyMaxUR := taikoDeviationUpperBound(greatHitWindow, 0.8, totalHits) * 10.0
		rhyFactor := diffReverseLerp(attrs.RhythmDifficulty/attrs.StarRating, 0.15, 0.4)
		rhyPen := 1.0
		if rhyMaxUR > rhyExpectedUR {
			rhyPen = 1.0 - diffLogistic(
				estUR,
				(rhyExpectedUR+rhyMaxUR)/2.0,
				10.0/(rhyMaxUR-rhyExpectedUR),
				0.25*math.Pow(rhyFactor, 3),
			)
		}

		baseDiff := 5.0*math.Max(1.0, attrs.StarRating*rhyPen/0.110) - 4.0
		diffVal = math.Min(math.Pow(baseDiff, 3)/69052.51, math.Pow(baseDiff, 2.25)/1250.0)
		diffVal *= 1.0 + 0.10*math.Max(0, attrs.StarRating-10.0)

		lenBonus := 1.0 + 0.25*totalDiffHits/(totalDiffHits+4000.0)
		diffVal *= lenBonus

		missPen := 0.97 + 0.03*totalDiffHits/(totalDiffHits+1500.0)
		diffVal *= math.Pow(missPen, float64(countMiss))

		if mods.Active(difficulty.Hidden) {
			hdBonus := 0.1
			if isConvert {
				hdBonus = 0.025
			}
			if !mods.Active(difficulty.Flashlight) {
				if !isClassic {
					hdBonus *= 0.2
				}
				if mods.Active(difficulty.Easy) && isClassic {
					hdBonus *= 0.5
				}
			}
			diffVal *= 1.0 + hdBonus
		}

		if mods.Active(difficulty.Flashlight) {
			diffVal *= math.Max(1.0, 1.050-math.Min(attrs.MonoStaminaFactor/50.0, 1.0)*lenBonus)
		}

		monoExp := 2.0 + attrs.MonoStaminaFactor
		monoShift := 500.0 - 100.0*(attrs.MonoStaminaFactor*3.0)
		diffVal *= math.Pow(math.Max(0, diffErf(monoShift/(diffSqrt2*estUR))), monoExp)
	}
	diffVal *= 1.08

	// 2. Accuracy value.
	accVal := 470.0 * math.Pow(0.9885, estUR)
	accVal *= 1.0 + math.Pow(50.0/estUR, 2)*math.Pow(attrs.StarRating, 2.8)/600.0
	if mods.Active(difficulty.Hidden) && !isConvert {
		accVal *= 1.075
	}
	accVal *= 1.0 + 0.3*totalDiffHits/(totalDiffHits+4000.0)
	memLenBonus := math.Min(1.15, math.Pow(float64(totalHits)/1500.0, 0.3))
	if mods.Active(difficulty.Flashlight) && mods.Active(difficulty.Hidden) && !isConvert {
		accVal *= math.Max(1.0, 1.05*memLenBonus)
	}
	accVal *= 1.1

	total := diffVal + accVal
	if mods.Active(difficulty.NoFail) {
		total *= math.Max(0.90, 1.0-0.02*float64(countMiss))
	}

	return math.Max(0, total)
}

// CalculateTaikoPP is a convenience wrapper around CalculateTaikoPPFromAttrs
// for callers that only have star rating, great window, accuracy, and counts.
func CalculateTaikoPP(stars, greatWindow, accuracy float64, totalHits, misses int64, mods difficulty.Modifier) float64 {
	if totalHits <= 0 || stars <= 0 || accuracy <= 0 {
		return 0
	}
	nonMiss := totalHits - misses
	if nonMiss < 0 {
		nonMiss = 0
	}
	// Derive countGreat / countOk from accuracy = (countGreat + 0.5*countOk) / totalHits.
	countGreat := int64(math.Round(2.0*accuracy*float64(totalHits) - float64(nonMiss)))
	if countGreat < 0 {
		countGreat = 0
	}
	if countGreat > nonMiss {
		countGreat = nonMiss
	}
	countOk := nonMiss - countGreat
	attrs := TaikoDifficultyAttrs{
		StarRating:        stars,
		RhythmDifficulty:  stars * 0.25,
		MonoStaminaFactor: 0.25,
		ConsistencyFactor: 0.65,
	}
	return CalculateTaikoPPFromAttrs(attrs, greatWindow-0.5, countGreat, countOk, misses, mods, false)
}

// CatchObjectInfo describes a single paletted osu!catch hit object (fruit or large droplet).
type CatchObjectInfo struct {
	Time            float64
	X               float64
	HyperDash       bool
	DistanceToHyper float64
}

const (
	// Official ppy/osu CatchDifficultyCalculator / CatchDifficultyHitObject / Movement constants (v20260706).
	catchDifficultyMultiplier       = 4.59
	catchNormalizedHalfCatcherWidth = 41.0
	catchAbsolutePlayerPosError     = 16.0
	catchDirectionChangeBonus       = 21.0
	catchStrainDecayBase            = 0.20
	catchStrainSectionLength        = 750.0
	catchDecayWeight                = 0.94
	catchStrainDisplayScale         = 0.12
	catchBaseCatchWidthAtCS5        = 106.75 * 0.8
)

type catchDiffObj struct {
	startTime          float64 // scaled ms (raw / clockRate)
	deltaTime          float64 // scaled ms
	strainTime         float64 // max(40, deltaTime)
	normalizedPos      float64
	lastNormalizedPos  float64
	playerPos          float64
	lastPlayerPos      float64
	distanceMoved      float64
	exactDistanceMoved float64
	lastHyperDash      bool
	lastDistToHyper    float64
}

// CatchStarCalculator is a 1:1 port of ppy/osu's official osu!catch difficulty
// calculator (v20260706: CatchDifficultyCalculator + CatchDifficultyHitObject +
// MovementEvaluator + Movement). It runs progressively via ProcessUpTo so live
// PP, StrainGraph and Results Screen PP share one exact source of truth.
type CatchStarCalculator struct {
	dhos      []catchDiffObj
	clockRate float64

	idx            int
	currentStrain  float64
	sectionEnd     float64
	curSectionPeak float64
	sectionPeaks   []float64
	started        bool
}

// NewCatchStarCalculator prepares a progressive osu!catch strain calculator.
// Object times are expected in beatmap milliseconds; clockRate scales dt.
// catcherWidth is Catcher.CalculateCatchWidth(diff) = 106.75 * (1 - 0.7*(CS-5)/5) * 0.8.
func NewCatchStarCalculator(objs []CatchObjectInfo, catcherWidth, clockRate float64) *CatchStarCalculator {
	if clockRate <= 0 {
		clockRate = 1
	}
	if catcherWidth <= 0 {
		catcherWidth = catchBaseCatchWidthAtCS5
	}

	// Recover effective CS from CatcherWidth to apply ppy/osu's CS > 5.5 reduction:
	// halfCatcherWidth *= 1 - max(0, CS - 5.5) * 0.0625.
	effCS := 5.0 + (1.0-catcherWidth/catchBaseCatchWidthAtCS5)*(5.0/0.7)
	halfCatcherWidth := catcherWidth * 0.5
	if effCS > 5.5 {
		halfCatcherWidth *= 1.0 - (effCS-5.5)*0.0625
	}
	if halfCatcherWidth < 1.0 {
		halfCatcherWidth = 1.0
	}

	sorted := make([]CatchObjectInfo, len(objs))
	copy(sorted, objs)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Time < sorted[j].Time
	})

	var dhos []catchDiffObj
	if len(sorted) >= 2 {
		scalingFactor := catchNormalizedHalfCatcherWidth / halfCatcherWidth
		dhos = make([]catchDiffObj, len(sorted)-1)
		for i := 1; i < len(sorted); i++ {
			cur := sorted[i]
			prev := sorted[i-1]
			dhoIdx := i - 1

			dt := (cur.Time - prev.Time) / clockRate
			strainTime := math.Max(40.0, dt)

			normPos := cur.X * scalingFactor
			lastNormPos := prev.X * scalingFactor

			var lastPlayerPos float64
			if dhoIdx == 0 {
				lastPlayerPos = lastNormPos
			} else {
				lastPlayerPos = dhos[dhoIdx-1].playerPos
			}

			margin := catchNormalizedHalfCatcherWidth - catchAbsolutePlayerPosError
			playerPos := diffClamp(lastPlayerPos, normPos-margin, normPos+margin)
			distMoved := playerPos - lastPlayerPos
			exactDistMoved := normPos - lastPlayerPos

			if prev.HyperDash {
				playerPos = normPos
			}

			dhos[dhoIdx] = catchDiffObj{
				startTime:          cur.Time / clockRate,
				deltaTime:          dt,
				strainTime:         strainTime,
				normalizedPos:      normPos,
				lastNormalizedPos:  lastNormPos,
				playerPos:          playerPos,
				lastPlayerPos:      lastPlayerPos,
				distanceMoved:      distMoved,
				exactDistanceMoved: exactDistMoved,
				lastHyperDash:      prev.HyperDash,
				lastDistToHyper:    prev.DistanceToHyper,
			}
		}
	}

	return &CatchStarCalculator{
		dhos:      dhos,
		clockRate: clockRate,
	}
}

func catchSign(v float64) int {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

func catchMovementEvaluate(dhos []catchDiffObj, idx int, clockRate float64) float64 {
	cur := &dhos[idx]
	weightedStrainTime := cur.strainTime + 13.0 + (3.0 / clockRate)

	distanceAddition := math.Pow(math.Abs(cur.distanceMoved), 1.3) / 510.0
	sqrtStrain := math.Sqrt(weightedStrainTime)
	edgeDashBonus := 0.0

	// Direction change bonus + stream base bonus.
	if math.Abs(cur.distanceMoved) > 0.1 {
		if idx >= 1 {
			last := &dhos[idx-1]
			if math.Abs(last.distanceMoved) > 0.1 && catchSign(cur.distanceMoved) != catchSign(last.distanceMoved) {
				bonusFactor := math.Min(50.0, math.Abs(cur.distanceMoved)) / 50.0
				antiflowFactor := math.Max(math.Min(70.0, math.Abs(last.distanceMoved))/70.0, 0.38)
				distanceAddition += catchDirectionChangeBonus / math.Sqrt(last.strainTime+16.0) *
					bonusFactor * antiflowFactor * math.Max(1.0-math.Pow(weightedStrainTime/1000.0, 3.0), 0.0)
			}
		}

		distanceAddition += 12.5 * math.Min(math.Abs(cur.distanceMoved), catchNormalizedHalfCatcherWidth*2.0) /
			(catchNormalizedHalfCatcherWidth * 6.0) / sqrtStrain
	}

	// Linear spacing nerf (up to 10 previous same-direction objects within 5% speed).
	linearSpacingCount := 0
	limit := idx
	if limit > 10 {
		limit = 10
	}
	for i := 0; i < limit; i++ {
		prevObj := &dhos[idx-1-i]
		if catchSign(cur.distanceMoved) != catchSign(prevObj.distanceMoved) || cur.distanceMoved == 0 || prevObj.distanceMoved == 0 {
			break
		}
		curSpacing := math.Abs(cur.distanceMoved / cur.strainTime)
		prevSpacing := math.Abs(prevObj.distanceMoved / prevObj.strainTime)
		if prevSpacing == 0 || math.Abs(curSpacing/prevSpacing-1.0) > 0.05 {
			break
		}
		linearSpacingCount++
	}
	if linearSpacingCount > 0 {
		distanceAddition *= math.Pow(0.7, float64(linearSpacingCount))
	}

	// Edge dash bonus (strictly positive DistanceToHyper <= 20 so unset 0 in synthetic charts is ignored).
	if !cur.lastHyperDash && cur.lastDistToHyper > 0 && cur.lastDistToHyper <= 20.0 {
		edgeDashBonus += 5.7
		distanceAddition *= 1.0 + edgeDashBonus*((20.0-cur.lastDistToHyper)/20.0)*
			math.Pow(math.Min(cur.strainTime*clockRate, 265.0)/265.0, 1.5)
	}

	// Buzz slider detection.
	if idx >= 2 {
		last := &dhos[idx-1]
		lastLast := &dhos[idx-2]
		if math.Abs(cur.exactDistanceMoved) <= catchNormalizedHalfCatcherWidth*2.0 &&
			cur.exactDistanceMoved == -last.exactDistanceMoved &&
			last.exactDistanceMoved == -lastLast.exactDistanceMoved &&
			cur.strainTime == last.strainTime &&
			last.strainTime == lastLast.strainTime {
			distanceAddition = 0
		}
	}

	return distanceAddition / weightedStrainTime
}

// ProcessUpTo advances the catch movement strain simulation through beatmap
// timestamp t (pass math.Inf(1) to process the full chart).
func (c *CatchStarCalculator) ProcessUpTo(t float64) {
	if len(c.dhos) == 0 {
		return
	}
	threshold := t / c.clockRate
	for c.idx < len(c.dhos) && c.dhos[c.idx].startTime <= threshold {
		cur := &c.dhos[c.idx]
		if c.idx == 0 {
			c.started = true
			c.sectionEnd = math.Ceil(cur.startTime/catchStrainSectionLength) * catchStrainSectionLength
		}

		for cur.startTime > c.sectionEnd {
			c.sectionPeaks = append(c.sectionPeaks, c.curSectionPeak)
			if c.idx > 0 {
				prevStart := c.dhos[c.idx-1].startTime
				c.curSectionPeak = c.currentStrain * math.Pow(catchStrainDecayBase, (c.sectionEnd-prevStart)/1000.0)
			} else {
				c.curSectionPeak = 0
			}
			c.sectionEnd += catchStrainSectionLength
		}

		c.currentStrain *= math.Pow(catchStrainDecayBase, cur.deltaTime/1000.0)
		c.currentStrain += catchMovementEvaluate(c.dhos, c.idx, c.clockRate)
		if c.currentStrain > c.curSectionPeak {
			c.curSectionPeak = c.currentStrain
		}
		c.idx++
	}
}

// Stars returns the official ppy/osu osu!catch star rating accumulated so far.
func (c *CatchStarCalculator) Stars() float64 {
	if !c.started {
		return 0
	}
	all := make([]float64, 0, len(c.sectionPeaks)+1)
	for _, p := range c.sectionPeaks {
		if p > 0 {
			all = append(all, p)
		}
	}
	if c.curSectionPeak > 0 {
		all = append(all, c.curSectionPeak)
	}
	if len(all) == 0 {
		return 0
	}
	sort.Slice(all, func(i, j int) bool { return all[i] > all[j] })
	diff := 0.0
	weight := 1.0
	for _, p := range all {
		diff += p * weight
		weight *= catchDecayWeight
	}
	return math.Sqrt(math.Max(0, diff)) * catchDifficultyMultiplier
}

// StrainPeaks returns chronological 750ms section peaks scaled for StrainGraph.
func (c *CatchStarCalculator) StrainPeaks() []float64 {
	if !c.started {
		return nil
	}
	out := make([]float64, 0, len(c.sectionPeaks)+1)
	for _, p := range c.sectionPeaks {
		out = append(out, p*catchStrainDisplayScale)
	}
	out = append(out, c.curSectionPeak*catchStrainDisplayScale)
	return out
}

// Reset rewinds the calculator back to time 0.
func (c *CatchStarCalculator) Reset() {
	c.idx = 0
	c.currentStrain = 0
	c.sectionEnd = 0
	c.curSectionPeak = 0
	c.sectionPeaks = c.sectionPeaks[:0]
	c.started = false
}

// CalculateCatchStars computes the official ppy/osu osu!catch star rating (v20260706).
func CalculateCatchStars(objs []CatchObjectInfo, catcherWidth, clockRate float64) float64 {
	if len(objs) < 2 {
		return 0
	}
	calc := NewCatchStarCalculator(objs, catcherWidth, clockRate)
	calc.ProcessUpTo(math.Inf(1))
	return calc.Stars()
}

// CalculateCatchStrainPeaks returns chronological 750ms strain section peaks
// normalized for danser's play.StrainGraph display.
func CalculateCatchStrainPeaks(objs []CatchObjectInfo, catcherWidth, clockRate float64) []float64 {
	if len(objs) < 2 {
		return nil
	}
	calc := NewCatchStarCalculator(objs, catcherWidth, clockRate)
	calc.ProcessUpTo(math.Inf(1))
	return calc.StrainPeaks()
}

// CalculateCatchPP computes the official ppy/osu osu!catch performance points
// (v20260706, CatchPerformanceCalculator.cs).
// ar is the mod-adjusted (EZ/HR) Approach Rate before DT/HT clockRate scaling.
func CalculateCatchPP(stars, ar, accuracy float64, maxCombo, totalCombo, misses int64, mods difficulty.Modifier) float64 {
	if totalCombo <= 0 || stars <= 0 || accuracy <= 0 {
		return 0
	}

	scoreMaxCombo := float64(maxCombo)
	if scoreMaxCombo < 0 {
		scoreMaxCombo = 0
	}
	if scoreMaxCombo > float64(totalCombo) {
		scoreMaxCombo = float64(totalCombo)
	}

	// Base difficulty value.
	val := math.Pow(5.0*math.Max(1.0, stars/0.0049)-4.0, 2.0) / 100000.0

	// Length bonus (combo-granting hits).
	numTotalHits := float64(totalCombo)
	lenBonus := 0.95 + 0.3*math.Min(1.0, numTotalHits/2500.0)
	if numTotalHits > 2500.0 {
		lenBonus += math.Log10(numTotalHits/2500.0) * 0.475
	}
	val *= lenBonus

	// Miss penalty.
	val *= math.Pow(0.97, float64(misses))

	// Combo scaling (v20260706: exponent 0.35).
	if totalCombo > 0 {
		comboScale := math.Pow(scoreMaxCombo, 0.35) / math.Pow(float64(totalCombo), 0.35)
		if comboScale > 1.0 {
			comboScale = 1.0
		}
		val *= comboScale
	}

	// Effective AR with DT/NC/HT clockRate.
	clockRate := ClockRate(mods)
	preempt := diffRange(ar, 1800.0, 1200.0, 450.0) / clockRate
	var approachRate float64
	if preempt > 1200.0 {
		approachRate = -(preempt - 1800.0) / 120.0
	} else {
		approachRate = -(preempt-1200.0)/150.0 + 5.0
	}

	arFactor := 1.0
	if approachRate > 9.0 {
		arFactor += 0.1 * (approachRate - 9.0)
	}
	if approachRate > 10.0 {
		arFactor += 0.1 * (approachRate - 10.0)
	} else if approachRate < 8.0 {
		arFactor += 0.025 * (8.0 - approachRate)
	}
	val *= arFactor

	if mods.Active(difficulty.Hidden) {
		if approachRate <= 10.0 {
			val *= 1.05 + 0.075*(10.0-approachRate)
		} else {
			val *= 1.01 + 0.04*(11.0-math.Min(11.0, approachRate))
		}
	}

	if mods.Active(difficulty.Flashlight) {
		val *= 1.35 * lenBonus
	}

	val *= math.Pow(diffClamp(accuracy, 0, 1), 5.5)

	if mods.Active(difficulty.NoFail) {
		val *= math.Max(0.90, 1.0-0.02*float64(misses))
	}

	return math.Max(0, val)
}

// ManiaObjectInfo describes a single mania hit object.
type ManiaObjectInfo struct {
	Time    float64
	EndTime float64
	Column  int
	IsHold  bool
}

// ManiaHitCounts holds the per-judgement hit counts used by the osu!stable
// mania custom accuracy and PP formula.
type ManiaHitCounts struct {
	N300G int64
	N300  int64
	N200  int64
	N100  int64
	N50   int64
	NMiss int64
}

// Total returns the total number of judged hit objects.
func (c ManiaHitCounts) Total() int64 {
	return c.N300G + c.N300 + c.N200 + c.N100 + c.N50 + c.NMiss
}

// CustomAccuracy is the stable mania custom accuracy:
// (320*n300g + 300*n300 + 200*n200 + 100*n100 + 50*n50) / (320 * totalHits).
func (c ManiaHitCounts) CustomAccuracy() float64 {
	total := c.Total()
	if total <= 0 {
		return 0
	}
	return float64(320*c.N300G+300*c.N300+200*c.N200+100*c.N100+50*c.N50) / float64(320*total)
}

const (
	// Official ppy/osu ManiaDifficultyCalculator / Strain.cs constants (v20241007).
	maniaIndividualDecayBase = 0.125
	maniaOverallDecayBase    = 0.30
	maniaStarScalingFactor   = 0.018
	maniaStrainSectionLength = 400.0
	maniaReleaseThreshold    = 30.0
	maniaStrainDisplayScale  = 0.025
)

type maniaDiffObj struct {
	startTime float64 // scaled ms
	endTime   float64 // scaled ms
	column    int
}

// ManiaStarCalculator is a 1:1 port of ppy/osu's official osu!mania difficulty
// calculator (v20241007: Strain.cs + IndividualStrainEvaluator +
// OverallStrainEvaluator + StrainSkill). It runs progressively via ProcessUpTo
// so live PP, StrainGraph, and Results Screen PP share the exact same curve.
type ManiaStarCalculator struct {
	objs      []maniaDiffObj // sorted by round(StartTime), scaled by 1/clockRate
	clockRate float64
	keyCount  int

	idx               int // next index into objs to process (starts at 1 per ppy/osu)
	colStrain         []float64
	highestIndividual float64
	overall           float64
	prevInCol         []*maniaDiffObj // previous processed DifficultyHitObject per column
	prevObj           *maniaDiffObj   // previous processed DifficultyHitObject overall

	started     bool
	sectionPeak float64
	sectionEnd  float64
	peaks       []float64
}

// NewManiaStarCalculator creates a progressive mania strain calculator.
// Object times are in song milliseconds; clockRate compresses (DT = 1.5) or
// expands (HT = 0.75) them identically to osu!lazer/stable.
func NewManiaStarCalculator(objs []ManiaObjectInfo, keyCount int, clockRate float64) *ManiaStarCalculator {
	if clockRate <= 0 {
		clockRate = 1
	}
	if keyCount <= 0 {
		keyCount = 4
	}

	sorted := make([]ManiaObjectInfo, len(objs))
	copy(sorted, objs)
	sort.SliceStable(sorted, func(i, j int) bool {
		return int(math.Round(sorted[i].Time)) < int(math.Round(sorted[j].Time))
	})

	inv := 1.0 / clockRate
	diffObjs := make([]maniaDiffObj, len(sorted))
	for i, o := range sorted {
		col := o.Column
		if col < 0 {
			col = 0
		}
		if col >= keyCount {
			col = keyCount - 1
		}
		end := o.Time
		if o.IsHold && o.EndTime > o.Time {
			end = o.EndTime
		}
		diffObjs[i] = maniaDiffObj{
			startTime: o.Time * inv,
			endTime:   end * inv,
			column:    col,
		}
	}

	return &ManiaStarCalculator{
		objs:      diffObjs,
		clockRate: clockRate,
		keyCount:  keyCount,
		idx:       1, // ppy/osu CreateDifficultyHitObjects starts at i = 1
		colStrain: make([]float64, keyCount),
		overall:   1.0, // ppy/osu Strain constructor initializes overallStrain = 1
		prevInCol: make([]*maniaDiffObj, keyCount),
	}
}

func maniaApplyDecay(value, deltaTime, decayBase float64) float64 {
	return value * math.Pow(decayBase, deltaTime/1000.0)
}

// ProcessUpTo advances the strain simulation to the given song time (ms,
// unscaled). Idempotent: calling it repeatedly with growing times is cheap.
func (c *ManiaStarCalculator) ProcessUpTo(t float64) {
	threshold := t / c.clockRate

	for c.idx < len(c.objs) && c.objs[c.idx].startTime <= threshold {
		cur := &c.objs[c.idx]
		prevRaw := &c.objs[c.idx-1]
		dhoIndex := c.idx - 1
		c.idx++

		if dhoIndex == 0 {
			c.started = true
			c.sectionEnd = math.Ceil(cur.startTime/maniaStrainSectionLength) * maniaStrainSectionLength
		}

		for cur.startTime > c.sectionEnd {
			c.peaks = append(c.peaks, c.sectionPeak)
			// CalculateInitialStrain at sectionEnd relative to previous DifficultyHitObject.
			prevStart := prevRaw.startTime
			if c.prevObj != nil {
				prevStart = c.prevObj.startTime
			}
			dtInit := c.sectionEnd - prevStart
			c.sectionPeak = maniaApplyDecay(c.highestIndividual, dtInit, maniaIndividualDecayBase) +
				maniaApplyDecay(c.overall, dtInit, maniaOverallDecayBase)
			c.sectionEnd += maniaStrainSectionLength
		}

		// ColumnStrainTime = StartTime - PrevInColumn(0).StartTime (or StartTime if first in column).
		colStrainTime := cur.startTime
		if prevCol := c.prevInCol[cur.column]; prevCol != nil {
			colStrainTime = cur.startTime - prevCol.startTime
		}
		deltaTime := cur.startTime - prevRaw.startTime

		// IndividualStrainEvaluator + OverallStrainEvaluator over PreviousHitObjects (c.prevInCol).
		holdFactor := 1.0
		isOverlapping := false
		closestEndTime := math.Abs(cur.endTime - cur.startTime)

		for _, prev := range c.prevInCol {
			if prev == nil {
				continue
			}
			if prev.endTime > cur.startTime+1.0 &&
				cur.endTime > prev.endTime+1.0 &&
				cur.startTime > prev.startTime+1.0 {
				isOverlapping = true
			}
			if prev.endTime > cur.endTime+1.0 &&
				cur.startTime > prev.startTime+1.0 {
				holdFactor = 1.25
			}
			if d := math.Abs(cur.endTime - prev.endTime); d < closestEndTime {
				closestEndTime = d
			}
		}

		indEval := 2.0 * holdFactor
		holdAddition := 0.0
		if isOverlapping {
			holdAddition = 1.0 / (1.0 + math.Exp(-0.27*(closestEndTime-maniaReleaseThreshold)))
		}
		overallEval := (1.0 + holdAddition) * holdFactor

		c.colStrain[cur.column] = maniaApplyDecay(c.colStrain[cur.column], colStrainTime, maniaIndividualDecayBase) + indEval
		if deltaTime <= 1.0 {
			if c.colStrain[cur.column] > c.highestIndividual {
				c.highestIndividual = c.colStrain[cur.column]
			}
		} else {
			c.highestIndividual = c.colStrain[cur.column]
		}

		c.overall = maniaApplyDecay(c.overall, deltaTime, maniaOverallDecayBase) + overallEval
		curStrain := c.highestIndividual + c.overall
		if curStrain > c.sectionPeak {
			c.sectionPeak = curStrain
		}

		c.prevInCol[cur.column] = cur
		c.prevObj = cur
	}
}

// Stars returns the current star rating: weighted (0.9^n) sum of positive
// 400ms section peaks scaled by 0.018 (exact ppy/osu StrainSkill.DifficultyValue).
func (c *ManiaStarCalculator) Stars() float64 {
	if !c.started {
		return 0
	}

	list := make([]float64, 0, len(c.peaks)+1)
	for _, p := range c.peaks {
		if p > 0 {
			list = append(list, p)
		}
	}
	if c.sectionPeak > 0 {
		list = append(list, c.sectionPeak)
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(list)))

	total := 0.0
	weight := 1.0
	for _, peak := range list {
		total += peak * weight
		weight *= 0.9
	}

	return math.Max(total*maniaStarScalingFactor, 0)
}

// StrainPeaks returns the chronological 400ms strain section peaks (raw
// strain, unscaled) collected so far.
func (c *ManiaStarCalculator) StrainPeaks() []float64 {
	if !c.started {
		return nil
	}
	out := make([]float64, len(c.peaks), len(c.peaks)+1)
	copy(out, c.peaks)
	return append(out, c.sectionPeak)
}

// Reset rewinds the calculator to its initial state.
func (c *ManiaStarCalculator) Reset() {
	c.idx = 1
	for i := range c.colStrain {
		c.colStrain[i] = 0
		c.prevInCol[i] = nil
	}
	c.highestIndividual = 0
	c.overall = 1.0
	c.prevObj = nil
	c.started = false
	c.sectionPeak = 0
	c.sectionEnd = 0
	c.peaks = nil
}

// CalculateManiaStars computes the official osu!mania star rating (v20241007).
func CalculateManiaStars(objs []ManiaObjectInfo, keyCount int, clockRate float64) float64 {
	if len(objs) == 0 {
		return 0
	}
	calc := NewManiaStarCalculator(objs, keyCount, clockRate)
	calc.ProcessUpTo(math.Inf(1))
	return calc.Stars()
}

// CalculateManiaStrainPeaks returns chronological 400ms strain section peaks
// normalized for danser's play.StrainGraph display.
func CalculateManiaStrainPeaks(objs []ManiaObjectInfo, keyCount int, clockRate float64) []float64 {
	if len(objs) == 0 {
		return nil
	}
	calc := NewManiaStarCalculator(objs, keyCount, clockRate)
	calc.ProcessUpTo(math.Inf(1))

	raw := calc.StrainPeaks()
	peaks := make([]float64, len(raw))
	for i, v := range raw {
		peaks[i] = v * maniaStrainDisplayScale
	}
	return peaks
}

// CalculateManiaPP computes the official osu!mania PP (v20241007,
// ManiaPerformanceCalculator.cs) from star rating and hit counts.
func CalculateManiaPP(stars float64, counts ManiaHitCounts, mods difficulty.Modifier) float64 {
	total := counts.Total()
	if total <= 0 {
		return 0
	}

	accuracy := counts.CustomAccuracy()
	if accuracy < 0 {
		accuracy = 0
	}
	if accuracy > 1 {
		accuracy = 1
	}

	val := 8.0 * math.Pow(math.Max(stars-0.15, 0.05), 2.2)
	val *= math.Max(0.0, 5.0*accuracy-4.0)
	val *= 1.0 + 0.1*math.Min(1.0, float64(total)/1500.0)

	mult := 1.0
	if mods.Active(difficulty.NoFail) {
		mult *= 0.75
	}
	if mods.Active(difficulty.Easy) {
		mult *= 0.50
	}

	return val * mult
}
