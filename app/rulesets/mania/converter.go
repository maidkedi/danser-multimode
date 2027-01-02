package mania

import (
	"math"
	"math/rand"
	"sort"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/beatmap/objects"
)

// ManiaNote represents a single note in a converted osu!mania beatmap.
type ManiaNote struct {
	Index       int
	Column      int
	StartTime   float64
	EndTime     float64
	IsHold      bool
	HitSound    int
	SampleSet   int
	AdditionSet int
	CustomIndex int
	CustomFile  string
	StartScroll float64
	EndScroll   float64

	HeadJudged bool
	TailJudged bool
	Holding    bool
	Missed     bool
	Dropped    bool

	HeadResult int
	TailResult int
	HeadDelta  float64
}

// ScrollSegment represents a piecewise-linear scroll velocity segment.
// Velocity is expressed in milliseconds of scroll distance per millisecond
// of song time; Position is the accumulated scroll distance at Time.
type ScrollSegment struct {
	Time     float64
	Velocity float64
	Position float64
}

func keyModOverride(mods difficulty.Modifier) int {
	switch {
	case mods.Active(difficulty.Key1):
		return 1
	case mods.Active(difficulty.Key2):
		return 2
	case mods.Active(difficulty.Key3):
		return 3
	case mods.Active(difficulty.Key4):
		return 4
	case mods.Active(difficulty.Key5):
		return 5
	case mods.Active(difficulty.Key6):
		return 6
	case mods.Active(difficulty.Key7):
		return 7
	case mods.Active(difficulty.Key8):
		return 8
	case mods.Active(difficulty.Key9):
		return 9
	}
	return 0
}

// KeyCount returns the number of columns for the given beatmap and mods.
// Key1..Key9 mods take precedence when active.
// Native mania (Mode == 3) uses CS directly, clamped to 1..18 (default 4).
// Standard-to-mania convert (Mode == 0) clamps CS to 4..7.
func KeyCount(bMap *beatmap.BeatMap, mods difficulty.Modifier) int {
	if k := keyModOverride(mods); k > 0 {
		if mods.Active(difficulty.KeyCoop) {
			k *= 2
			if k > 18 {
				k = 18
			}
		}
		return k
	}
	if bMap == nil || bMap.Diff == nil {
		return 4
	}

	cs := bMap.Diff.GetCS()
	k := int(math.Round(cs))

	if bMap.Mode == 3 {
		if k < 1 {
			k = 4
		}
		if k > 18 {
			k = 18
		}
		return k
	}

	// Mode == 0 (standard-to-mania convert): osu!stable percentSliderOrSpinner + CS/OD rule.
	return stdConvertKeyCount(bMap, mods)
}

// ConvertBeatmap converts a beatmap into mania notes and a scroll velocity table.
func ConvertBeatmap(bMap *beatmap.BeatMap, mods difficulty.Modifier) (notes []*ManiaNote, keyCount int, scrollTable []ScrollSegment) {
	return ConvertBeatmapWithSeed(bMap, mods, 0)
}

// ConvertBeatmapWithSeed converts a beatmap into mania notes using an optional
// osu!stable Random mod seed (extracted from the -12345 .osr replay frame).
func ConvertBeatmapWithSeed(bMap *beatmap.BeatMap, mods difficulty.Modifier, randomSeed int64) (notes []*ManiaNote, keyCount int, scrollTable []ScrollSegment) {
	keyCount = KeyCount(bMap, mods)
	if keyCount < 1 {
		keyCount = 4
	}

	var randomPerm []int
	if mods.Active(difficulty.Random) {
		randomPerm = RandomColumnsWithSeed(keyCount, randomSeed)
	}

	var rawNotes []*ManiaNote
	if bMap != nil {
		if bMap.Mode == 0 {
			rawNotes = convertStandardToMania(bMap, keyCount)
			for _, mn := range rawNotes {
				if mods.Active(difficulty.Mirror) || mods.Active(difficulty.LastMod) {
					mn.Column = keyCount - 1 - mn.Column
				}
				if randomPerm != nil {
					mn.Column = randomPerm[mn.Column]
				}
			}
		} else {
			for _, o := range bMap.HitObjects {
				mn := convertObject(o, keyCount)
				if mn != nil {
					if mods.Active(difficulty.Mirror) || mods.Active(difficulty.LastMod) {
						// Replay key bits record the physical (on-screen) columns, so
						// mirroring beatmap columns during conversion matches .osr input.
						// osu!stable encodes Mania Mirror as 1<<30 (LastMod).
						mn.Column = keyCount - 1 - mn.Column
					}
					if randomPerm != nil {
						mn.Column = randomPerm[mn.Column]
					}
					rawNotes = append(rawNotes, mn)
				}
			}
		}
	}

	sort.SliceStable(rawNotes, func(i, j int) bool {
		if rawNotes[i].StartTime != rawNotes[j].StartTime {
			return rawNotes[i].StartTime < rawNotes[j].StartTime
		}
		return rawNotes[i].Column < rawNotes[j].Column
	})

	scrollTable = buildScrollTable(bMap, rawNotes)

	for i, n := range rawNotes {
		n.StartScroll = ScrollPosAt(scrollTable, n.StartTime)
		if n.IsHold {
			n.EndScroll = ScrollPosAt(scrollTable, n.EndTime)
		} else {
			n.EndScroll = n.StartScroll
		}
		n.Index = i
	}

	return rawNotes, keyCount, scrollTable
}

func convertObject(o objects.IHitObject, keyCount int) *ManiaNote {
	startTime := o.GetStartTime()
	endTime := o.GetEndTime()
	x := float64(o.GetStartPosition().X)

	mn := &ManiaNote{
		StartTime: startTime,
		EndTime:   endTime,
		Column:    clampColumn(x, keyCount),
	}

	switch obj := o.(type) {
	case *objects.HoldNote:
		mn.IsHold = true
		mn.HitSound = obj.HitSound
		mn.SampleSet = obj.BasicHitSound.SampleSet
		mn.AdditionSet = obj.BasicHitSound.AdditionSet
		mn.CustomIndex = obj.BasicHitSound.CustomIndex
		mn.CustomFile = obj.BasicHitSound.CustomFile
		if t := obj.GetEndTime(); t > mn.StartTime {
			mn.EndTime = t
		}

	case *objects.Slider:
		mn.Column = clampColumn(float64(obj.GetStartPosition().X), keyCount)
		mn.HitSound = obj.HitSound
		mn.SampleSet = obj.BasicHitSound.SampleSet
		mn.AdditionSet = obj.BasicHitSound.AdditionSet
		mn.CustomIndex = obj.BasicHitSound.CustomIndex
		mn.CustomFile = obj.BasicHitSound.CustomFile
		mn.IsHold = (obj.GetEndTime() - obj.GetStartTime()) >= 150
		if !mn.IsHold {
			mn.EndTime = mn.StartTime
		}

	case *objects.Spinner:
		mn.IsHold = true
		mn.HitSound = obj.HitSound
		mn.SampleSet = obj.BasicHitSound.SampleSet
		mn.AdditionSet = obj.BasicHitSound.AdditionSet
		mn.CustomIndex = obj.BasicHitSound.CustomIndex
		mn.CustomFile = obj.BasicHitSound.CustomFile
		mn.Column = keyCount / 2
		if mn.EndTime <= mn.StartTime {
			mn.EndTime = mn.StartTime
		}

	case *objects.Circle:
		// Normal tap note: nothing extra to compute.
		mn.HitSound = obj.HitSound
		mn.SampleSet = obj.BasicHitSound.SampleSet
		mn.AdditionSet = obj.BasicHitSound.AdditionSet
		mn.CustomIndex = obj.BasicHitSound.CustomIndex
		mn.CustomFile = obj.BasicHitSound.CustomFile
		if mn.EndTime <= mn.StartTime {
			mn.EndTime = mn.StartTime
		}
	}

	if mn.StartTime > mn.EndTime {
		mn.EndTime = mn.StartTime
	}

	return mn
}

// RandomColumns returns a deterministic, bijective column permutation for the
// Random mod using a default keyCount-derived seed.
func RandomColumns(keyCount int) []int {
	return RandomColumnsWithSeed(keyCount, 0)
}

// RandomColumnsWithSeed returns a bijective column permutation seeded by the
// osu!stable replay seed (-12345 frame) when non-zero, or keyCount otherwise.
func RandomColumnsWithSeed(keyCount int, seed int64) []int {
	perm := make([]int, keyCount)
	for i := range perm {
		perm[i] = i
	}
	if seed == 0 {
		seed = int64(keyCount)*7919 + 0x5DEECE66D
	}
	rng := rand.New(rand.NewSource(seed))
	for i := keyCount - 1; i > 0; i-- {
		j := rng.Intn(i + 1)
		perm[i], perm[j] = perm[j], perm[i]
	}
	return perm
}

func clampColumn(x float64, keyCount int) int {
	col := int(math.Floor(x * float64(keyCount) / 512.0))
	if col < 0 {
		col = 0
	}
	if col >= keyCount {
		col = keyCount - 1
	}
	return col
}

// MostCommonBeatLength returns the uninherited beat length active for the longest
// total duration up to the last object's EndTime (osu!stable/lazer parity).
func MostCommonBeatLength(bMap *beatmap.BeatMap, notes []*ManiaNote) float64 {
	if bMap == nil || bMap.Timings == nil || !bMap.Timings.HasPoints() {
		return 500.0
	}

	lastTime := 0.0
	for _, n := range notes {
		if n.EndTime > lastTime {
			lastTime = n.EndTime
		}
		if n.StartTime > lastTime {
			lastTime = n.StartTime
		}
	}
	if lastTime == 0 {
		for _, o := range bMap.HitObjects {
			if t := o.GetEndTime(); t > lastTime {
				lastTime = t
			}
			if t := o.GetStartTime(); t > lastTime {
				lastTime = t
			}
		}
	}

	origPts := bMap.Timings.OriginalPoints()
	if len(origPts) == 0 {
		for _, pt := range bMap.Timings.Points() {
			if !pt.Inherited && pt.GetBaseBeatLength() > 0 {
				origPts = append(origPts, pt)
			}
		}
	}
	if len(origPts) == 0 {
		for _, pt := range bMap.Timings.Points() {
			if b := pt.GetBaseBeatLength(); b > 0 {
				return b
			}
		}
		return 500.0
	}

	durations := make(map[float64]float64, len(origPts))
	order := make([]float64, 0, len(origPts))
	firstPositive := 0.0

	for i, pt := range origPts {
		bl := pt.GetBaseBeatLength()
		if bl <= 0 || math.IsNaN(bl) || math.IsInf(bl, 0) {
			continue
		}
		if firstPositive <= 0 {
			firstPositive = bl
		}
		endT := lastTime
		if i+1 < len(origPts) {
			endT = origPts[i+1].Time
		}
		if endT > lastTime {
			endT = lastTime
		}
		dur := endT - pt.Time
		if dur < 0 {
			dur = 0
		}
		if _, exists := durations[bl]; !exists {
			order = append(order, bl)
		}
		durations[bl] += dur
	}

	bestBL := 0.0
	bestDur := -1.0
	for _, bl := range order {
		if d := durations[bl]; d > bestDur {
			bestDur = d
			bestBL = bl
		}
	}
	if bestBL > 0 && bestDur > 0 {
		return bestBL
	}
	if firstPositive > 0 {
		return firstPositive
	}
	return 500.0
}

// BuildBarLines generates measure barline timestamps from uninherited timing points
// (respecting Signature beats per measure and OmitFirstBarLine) up to the last object's EndTime.
func BuildBarLines(bMap *beatmap.BeatMap, notes []*ManiaNote) []float64 {
	if bMap == nil || bMap.Timings == nil || !bMap.Timings.HasPoints() {
		return nil
	}

	lastEnd := 0.0
	for _, n := range notes {
		if n.EndTime > lastEnd {
			lastEnd = n.EndTime
		}
		if n.StartTime > lastEnd {
			lastEnd = n.StartTime
		}
	}
	if lastEnd <= 0 {
		for _, o := range bMap.HitObjects {
			if t := o.GetEndTime(); t > lastEnd {
				lastEnd = t
			}
		}
	}
	if lastEnd <= 0 {
		return nil
	}

	origPts := bMap.Timings.OriginalPoints()
	if len(origPts) == 0 {
		for _, pt := range bMap.Timings.Points() {
			if !pt.Inherited && pt.GetBaseBeatLength() > 0 {
				origPts = append(origPts, pt)
			}
		}
	}
	if len(origPts) == 0 {
		return nil
	}

	var barLines []float64
	for i, pt := range origPts {
		baseLen := pt.GetBaseBeatLength()
		if baseLen <= 0 || math.IsNaN(baseLen) || math.IsInf(baseLen, 0) {
			continue
		}
		sig := pt.Signature
		if sig <= 0 {
			sig = 4
		}
		measureLen := baseLen * float64(sig)
		if measureLen < 1.0 || math.IsNaN(measureLen) || math.IsInf(measureLen, 0) {
			continue
		}
		sectionEnd := lastEnd
		if i+1 < len(origPts) {
			sectionEnd = origPts[i+1].Time - 1.0
		}
		if sectionEnd > lastEnd {
			sectionEnd = lastEnd
		}
		barIdx := 0
		for t := pt.Time; t <= sectionEnd && barIdx < 16384; t += measureLen {
			if barIdx > 0 || !pt.OmitFirstBarLine {
				barLines = append(barLines, t)
			}
			barIdx++
		}
	}
	return barLines
}

// buildScrollTable builds a piecewise-linear SV table from the beatmap timings,
// with a breakpoint at every timing point, note start, and hold tail.
func buildScrollTable(bMap *beatmap.BeatMap, notes []*ManiaNote) []ScrollSegment {
	if bMap == nil || bMap.Timings == nil || !bMap.Timings.HasPoints() {
		return []ScrollSegment{{Time: 0, Velocity: 1.0, Position: 0}}
	}
	points := bMap.Timings.Points()
	if len(points) == 0 {
		return []ScrollSegment{{Time: 0, Velocity: 1.0, Position: 0}}
	}

	refBase := MostCommonBeatLength(bMap, notes)
	if refBase <= 0 {
		refBase = 500.0
	}

	times := make([]float64, 0, len(notes)*2+len(points))
	for _, pt := range points {
		times = append(times, pt.Time)
	}
	for _, n := range notes {
		times = append(times, n.StartTime)
		if n.IsHold && n.EndTime > n.StartTime {
			times = append(times, n.EndTime)
		}
	}

	sort.Float64s(times)
	dedup := make([]float64, 0, len(times))
	for i, t := range times {
		if i == 0 || t > dedup[len(dedup)-1] {
			dedup = append(dedup, t)
		}
	}

	if len(dedup) == 0 {
		return nil
	}

	// Sort a local copy stably by Time, placing uninherited points before
	// inherited points at identical timestamps so red+green line order in .osu
	// does not affect scroll velocity.
	pts := make([]objects.TimingPoint, len(points))
	copy(pts, points)
	sort.SliceStable(pts, func(i, j int) bool {
		if pts[i].Time != pts[j].Time {
			return pts[i].Time < pts[j].Time
		}
		return !pts[i].Inherited && pts[j].Inherited
	})

	// Only inherited green-line slider velocity multipliers are clamped to
	// [0.1, 10.0] in osu!stable. Uninherited red-line BPM ratios (refBase/curBase)
	// are unclamped so SV maps with stops (tiny BPM), teleports (huge BPM), and
	// reverse scroll (negative BPM) integrate accurately.
	clampSV := func(v float64) float64 {
		if v < 0.1 {
			return 0.1
		}
		if v > 10.0 {
			return 10.0
		}
		return v
	}

	hasUninherited := false
	curBase := refBase
	curSV := 1.0

	applyPoint := func(pt objects.TimingPoint) {
		if !pt.Inherited {
			bl := pt.GetBaseBeatLength()
			if bl != 0 && !math.IsNaN(bl) && !math.IsInf(bl, 0) {
				curBase = bl
				hasUninherited = true
			}
			curSV = 1.0
			return
		}
		ratio := pt.GetRatio()
		if ratio > 0 {
			curSV = clampSV(1.0 / ratio)
		} else {
			curSV = 1.0
		}
	}

	currentVel := func() float64 {
		sv := clampSV(curSV)
		if !hasUninherited {
			return sv
		}
		if curBase == 0 || math.IsNaN(curBase) || math.IsInf(curBase, 0) {
			return 0.0
		}
		vel := (refBase / curBase) * sv
		if math.IsNaN(vel) || math.IsInf(vel, 0) {
			return 0.0
		}
		return vel
	}

	// Compute initial velocity from the first timing point group in case a note
	// precedes pts[0].Time.
	for i := 0; i < len(pts) && pts[i].Time == pts[0].Time; i++ {
		applyPoint(pts[i])
	}
	initVel := currentVel()

	// Reset state before sweeping dedup timestamps.
	hasUninherited = false
	curBase = refBase
	curSV = 1.0

	segments := make([]ScrollSegment, 0, len(dedup))
	pos := 0.0
	prevTime := dedup[0]
	prevVel := initVel
	idx := 0

	for i, t := range dedup {
		if i > 0 {
			dt := t - prevTime
			if dt > 0 {
				pos += prevVel * dt
			}
		}

		for idx < len(pts) && pts[idx].Time <= t {
			applyPoint(pts[idx])
			idx++
		}

		vel := initVel
		if idx > 0 {
			vel = currentVel()
		}
		segments = append(segments, ScrollSegment{
			Time:     t,
			Velocity: vel,
			Position: pos,
		})
		prevTime = t
		prevVel = vel
	}

	return segments
}

// ScrollPosAt returns the scroll position at time t using linear interpolation
// and linear extrapolation before segs[0].Time and after segs[last].Time.
func ScrollPosAt(segs []ScrollSegment, t float64) float64 {
	if len(segs) == 0 {
		return 0.0
	}

	if t <= segs[0].Time {
		return segs[0].Position + (t-segs[0].Time)*segs[0].Velocity
	}

	last := segs[len(segs)-1]
	if t >= last.Time {
		return last.Position + (t-last.Time)*last.Velocity
	}

	idx := sort.Search(len(segs), func(i int) bool {
		return segs[i].Time > t
	}) - 1
	if idx < 0 {
		idx = 0
	}

	seg := segs[idx]
	if idx+1 < len(segs) {
		next := segs[idx+1]
		dt := next.Time - seg.Time
		if dt > 0 {
			frac := (t - seg.Time) / dt
			return seg.Position + frac*(next.Position-seg.Position)
		}
	}

	return seg.Position
}
