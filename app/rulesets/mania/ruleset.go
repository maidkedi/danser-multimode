package mania

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/rulesets/multimode"
	"github.com/wieku/danser-go/framework/graphics/texture"
	color2 "github.com/wieku/danser-go/framework/math/color"
	rplpa "github.com/wieku/rplpa"
)
const (
	judgeMiss int = iota
	judge50
	judge100
	judge200
	judge300
	judgeMAX
)

// InputEvent is a single decoded key press or release for one column.
type InputEvent struct {
	time float64
	col  int
	down bool
}

// ManiaPlayer implements the osu!stable osu!mania playfield logic.
type ManiaPlayer struct {
	bMap       *beatmap.BeatMap
	mods       difficulty.Modifier
	playerName string

	notes          []*ManiaNote
	keyCount       int
	scrollTable    []ScrollSegment
	barLines       []float64
	barLineScrolls []float64
	refBase        float64
	firstActive    int

	events     []InputEvent
	inputIdx   int
	isAutoplay bool

	keyStates        []bool
	colFlashTime     []float64
	colReleaseTime   []float64
	colHoldStartTime []float64
	keyLabels        []string
	burstTimes       []float64
	comboPopTime     float64
	comboBreakVal    int64
	comboBreakTime   float64
	holdComboBlend   float64
	displayHP        float64

	lastJudgeText string
	lastJudgeCol  color2.Color
	lastJudgeTime float64

	CountGeki int64
	Count300  int64
	Count100  int64
	Count50   int64
	CountKatu int64
	CountMiss int64

	combo    int64
	maxCombo int64
	hp       float64
	scoreSum     float64
	baseScore    float64
	bonusScore   float64
	bonus        float64
	totalEvents  int
	nextTick     []float64
	strainPeaks  []float64
	score        int64
	acc      float64
	grade    string
	failed   bool
	lastTime float64

	stars            float64
	ssPP             float64
	strainCalc       *multimode.ManiaStarCalculator
	curStars         float64
	livePP           float64
	lastHitTime      float64
	lastHitDelta     float64
	hitEventSeq      int64
	pendingHitErrors []multimode.HitErrorEvent
	keyPressCounts   []int64
	comboBroken      bool
	scoreTime        time.Time
	liveAudio        bool

	// Scratch buffers reused across frames to avoid per-frame allocations in Draw.
	// All are written before being read within a single Draw call, never read across frames.
	colWScratch       []float64
	colSpacingScratch []float64
	colXScratch       []float64
	holdingColsScratch []bool
	holdingStartScratch []float64
	spanXScratch      []float64
	spanWScratch      []float64
	// Skin-frame resolution caches for note drawing, reused across frames
	// when the skin configuration (splitLeft/specialStyle/texture names) is unchanged.
	frameCacheKey    maniaFrameCacheKey
	noteFrameCache   [][]*texture.TextureRegion
	headFrameCache   [][]*texture.TextureRegion
	holdFrameCache   [][]*texture.TextureRegion
	tailCache        []resolvedTail
}

// SetScoreTime sets the replay timestamp shown on the results screen.
func (p *ManiaPlayer) SetScoreTime(t time.Time) {
	p.scoreTime = t
}

// GetStrainPeaks returns chronological 400ms strain peaks for StrainGraph.
func (p *ManiaPlayer) GetStrainPeaks() []float64 {
	return p.strainPeaks
}
func HitWindows(od float64, mods difficulty.Modifier) (wMax, w300, w200, w100, w50, wMiss float64) {
	wMax = 16.0
	if mods.Active(difficulty.Easy) {
		wMax = 22.0
	}
	if mods.Active(difficulty.HardRock) {
		wMax = 11.0
	}

	w300 = 64 - 3*od
	w200 = 97 - 3*od
	w100 = 127 - 3*od
	w50 = 151 - 3*od
	wMiss = 188 - 3*od

	if mods.Active(difficulty.HardRock) {
		w300 /= 1.4
		w200 /= 1.4
		w100 /= 1.4
		w50 /= 1.4
		wMiss /= 1.4
	}
	if mods.Active(difficulty.Easy) {
		w300 *= 1.4
		w200 *= 1.4
		w100 *= 1.4
		w50 *= 1.4
		wMiss *= 1.4
	}

	// osu!stable truncates mania hit windows to integer milliseconds.
	w300 = math.Floor(w300)
	w200 = math.Floor(w200)
	w100 = math.Floor(w100)
	w50 = math.Floor(w50)
	wMiss = math.Floor(wMiss)

	if w300 < 1 {
		w300 = 1
	}
	if wMiss < w300 {
		wMiss = w300
	}
	return wMax, w300, w200, w100, w50, wMiss
}

// NewManiaPlayer creates a mania player from a beatmap and an osu!stable .osr
// replay (an empty replay enables autoplay).
func NewManiaPlayer(bMap *beatmap.BeatMap, replayFrames []*rplpa.ReplayData, playerName string, mods difficulty.Modifier) *ManiaPlayer {
	// Extract osu!stable Random mod seed from the -12345 trailing replay frame.
	var replaySeed int64
	for _, f := range replayFrames {
		if f != nil && f.Time == -12345 {
			if f.MouseX != 0 {
				replaySeed = int64(f.MouseX)
			} else if f.KeyPressed != nil {
				var mask int64
				if f.KeyPressed.LeftClick {
					mask |= 1
				}
				if f.KeyPressed.RightClick {
					mask |= 2
				}
				if f.KeyPressed.Key1 {
					mask |= 4
				}
				if f.KeyPressed.Key2 {
					mask |= 8
				}
				if f.KeyPressed.Smoke {
					mask |= 16
				}
				replaySeed = mask
			}
			break
		}
	}

	notes, keyCount, scrollTable := ConvertBeatmapWithSeed(bMap, mods, replaySeed)

	barLines := BuildBarLines(bMap, notes)
	barLineScrolls := make([]float64, len(barLines))
	for i, bt := range barLines {
		barLineScrolls[i] = ScrollPosAt(scrollTable, bt)
	}

	p := &ManiaPlayer{
		bMap:           bMap,
		mods:           mods,
		playerName:     playerName,
		notes:          notes,
		keyCount:       keyCount,
		scrollTable:    scrollTable,
		barLines:       barLines,
		barLineScrolls: barLineScrolls,
		refBase:        MostCommonBeatLength(bMap, notes),
		keyStates:        make([]bool, keyCount),
		keyPressCounts:   make([]int64, keyCount),
		colFlashTime:     make([]float64, keyCount),
		colReleaseTime:   make([]float64, keyCount),
		colHoldStartTime: make([]float64, keyCount),
		keyLabels:        buildKeyLabels(keyCount),
		burstTimes:       make([]float64, keyCount),
		lastJudgeCol:     color2.NewRGBA(1, 1, 1, 1),
		scoreTime:        time.Now(),
	}

	for i := range p.burstTimes {
		p.burstTimes[i] = -1e9
		p.colReleaseTime[i] = -1e9
		p.colHoldStartTime[i] = -1e9
	}
	p.comboPopTime = -1e9
	p.comboBreakTime = -1e9

	p.isAutoplay = len(replayFrames) == 0
	p.buildInput(replayFrames)

	// Real stable mania star rating / PP from the converted notes.
	infos := make([]multimode.ManiaObjectInfo, 0, len(p.notes))
	for _, n := range p.notes {
		infos = append(infos, multimode.ManiaObjectInfo{
			Time:    n.StartTime,
			EndTime: n.EndTime,
			Column:  n.Column,
			IsHold:  n.IsHold,
		})
	}

	// Final star rating and strain peaks over the whole map.
	finalCalc := multimode.NewManiaStarCalculator(infos, p.keyCount, multimode.ClockRate(mods))
	finalCalc.ProcessUpTo(math.Inf(1))
	p.stars = finalCalc.Stars()
	p.strainPeaks = multimode.CalculateManiaStrainPeaks(infos, p.keyCount, multimode.ClockRate(mods))

	// Max PP (SS): ScoreV1 judges each note/LN once; ScoreV2 judges LN head & tail separately.
	scoreV2 := mods.Active(difficulty.ScoreV2)
	ssCounts := multimode.ManiaHitCounts{N300G: int64(len(p.notes))}
	holdTails := 0
	for _, n := range p.notes {
		if n.IsHold {
			holdTails++
		}
	}
	if scoreV2 {
		ssCounts.N300G += int64(holdTails)
	}
	p.ssPP = multimode.CalculateManiaPP(p.stars, ssCounts, mods)

	// Progressive strain calculator driving the live PP / StrainGraph.
	p.strainCalc = multimode.NewManiaStarCalculator(infos, p.keyCount, multimode.ClockRate(mods))
	p.curStars = 0
	p.nextTick = make([]float64, len(p.notes))
	p.totalEvents = len(p.notes)
	if scoreV2 {
		p.totalEvents += holdTails
	}
	if p.totalEvents < 1 {
		p.totalEvents = 1
	}

	p.Reset()
	return p
}

func (p *ManiaPlayer) buildInput(frames []*rplpa.ReplayData) {
	if p.isAutoplay {
		for i, n := range p.notes {
			p.events = append(p.events, InputEvent{time: n.StartTime, col: n.Column, down: true})
			var rel float64
			if n.IsHold {
				rel = n.EndTime
			} else {
				rel = n.StartTime + 40
				for j := i + 1; j < len(p.notes); j++ {
					if p.notes[j].Column == n.Column {
						if nextStart := p.notes[j].StartTime; nextStart <= rel {
							rel = math.Max(n.StartTime+1, nextStart-1)
						}
						break
					}
				}
			}
			p.events = append(p.events, InputEvent{time: rel, col: n.Column, down: false})
		}
		sort.SliceStable(p.events, func(i, j int) bool {
			if p.events[i].time != p.events[j].time {
				return p.events[i].time < p.events[j].time
			}
			// Release before press at identical timestamps so back-to-back notes
			// in the same column never drop the newly pressed LN.
			if p.events[i].down != p.events[j].down {
				return !p.events[i].down
			}
			return p.events[i].col < p.events[j].col
		})
		return
	}

	t := 0.0
	prevMask := 0
	for _, f := range frames {
		if f == nil || f.Time == -12345 {
			continue
		}
		t += float64(f.Time)
		mask := int(f.MouseX)
		for col := 0; col < p.keyCount; col++ {
			bit := 1 << uint(col)
			nowDown := (mask & bit) != 0
			wasDown := (prevMask & bit) != 0
			if nowDown != wasDown {
				p.events = append(p.events, InputEvent{time: t, col: col, down: nowDown})
			}
		}
		prevMask = mask
	}

	sort.SliceStable(p.events, func(i, j int) bool {
		if p.events[i].time != p.events[j].time {
			return p.events[i].time < p.events[j].time
		}
		return p.events[i].col < p.events[j].col
	})
}

func buildKeyLabels(keyCount int) []string {
	presets := map[int][]string{
		4: {"Z", "X", ",", "."},
		5: {"Z", "X", "C", ",", "."},
		6: {"S", "D", "Z", "X", ",", "."},
		7: {"S", "D", "F", "Z", "X", ",", "."},
	}
	if labels, ok := presets[keyCount]; ok {
		return labels
	}
	labels := make([]string, keyCount)
	for i := range labels {
		labels[i] = fmt.Sprintf("K%d", i+1)
	}
	return labels
}

// Update advances the playfield to the given song time.
func (p *ManiaPlayer) Update(time float64) {
	if p.lastTime > 0 && time < p.lastTime-50 {
		p.Reset()
	}
	prevTime := p.lastTime
	dt := time - prevTime
	p.liveAudio = prevTime > 0 && dt >= 0 && dt < 100
	p.lastTime = time

	// osu!stable Mania hit windows are defined in real time; replay and note
	// timestamps are in beatmap time, so scale windows by ClockRate (DT=1.5, HT=0.75).
	wMax, w300, w200, w100, w50, wMiss := HitWindows(p.bMap.Diff.GetOD(), p.mods)
	if rate := multimode.ClockRate(p.mods); rate != 1.0 {
		wMax *= rate
		w300 *= rate
		w200 *= rate
		w100 *= rate
		w50 *= rate
		wMiss *= rate
	}

	for p.inputIdx < len(p.events) && p.events[p.inputIdx].time <= time {
		ev := p.events[p.inputIdx]
		p.inputIdx++
		if ev.col < 0 || ev.col >= p.keyCount {
			continue
		}
		p.advanceNotes(ev.time, wMiss)
		p.applyReplayEvent(ev, wMax, w300, w200, w100, w50, wMiss)
	}

	p.advanceNotes(time, wMiss)
	p.recompute()
	p.updateVisualState(time, dt)

	// Advance the real mania strain simulation for live PP / StrainGraph.
	if p.strainCalc != nil {
		p.strainCalc.ProcessUpTo(time)
		p.curStars = p.strainCalc.Stars()
	}
	p.updateLivePP(dt)
}

// updateLivePP computes a smooth progressive Live PP during gameplay that
// avoids 400ms section-boundary step spikes and early-diffspike saturation,
// while converging to the exact official final PP once all objects are judged.
func (p *ManiaPlayer) updateLivePP(dt float64) {
	counts := multimode.ManiaHitCounts{
		N300G: p.CountGeki,
		N300:  p.Count300,
		N200:  p.CountKatu,
		N100:  p.Count100,
		N50:   p.Count50,
		NMiss: p.CountMiss,
	}
	total := counts.Total()
	if total <= 0 {
		p.livePP = 0
		return
	}
	if int(total) >= p.totalEvents {
		p.livePP = multimode.CalculateManiaPP(p.stars, counts, p.mods)
		return
	}
	progress := float64(total) / float64(p.totalEvents)
	if progress > 1.0 {
		progress = 1.0
	}
	target := multimode.CalculateManiaPP(p.curStars, counts, p.mods) * math.Pow(progress, 0.35)
	if dt <= 0 || dt > 2000 {
		p.livePP = target
		return
	}
	const tauMs = 350.0
	k := 1.0 - math.Exp(-dt/tauMs)
	p.livePP += (target - p.livePP) * k
}

// updateVisualState advances smooth 60fps visual-only animations (ColourHold
// blend and vertical HP bar interpolation) in real time without affecting
// mechanical scoring or fail checks.
func (p *ManiaPlayer) updateVisualState(time, dt float64) {
	anyHolding := false
	for i := p.firstActive; i < len(p.notes); i++ {
		n := p.notes[i]
		if n.StartTime > time+500 && !n.Holding {
			break
		}
		if n.IsHold && n.Holding && !n.TailJudged {
			anyHolding = true
			break
		}
	}

	targetBlend := 0.0
	if anyHolding {
		targetBlend = 1.0
	}

	realDt := dt / multimode.ClockRate(p.mods)
	if dt <= 0 || dt > 500 || realDt <= 0 {
		p.holdComboBlend = targetBlend
		p.displayHP = p.hp
		return
	}

	const holdBlendDurationMs = 80.0
	step := realDt / holdBlendDurationMs
	if p.holdComboBlend < targetBlend {
		p.holdComboBlend = math.Min(targetBlend, p.holdComboBlend+step)
	} else if p.holdComboBlend > targetBlend {
		p.holdComboBlend = math.Max(targetBlend, p.holdComboBlend-step)
	}

	const hpTauMs = 80.0
	k := 1.0 - math.Exp(-realDt/hpTauMs)
	p.displayHP += (p.hp - p.displayHP) * k
	if math.Abs(p.hp-p.displayHP) < 1e-4 {
		p.displayHP = p.hp
	}
	if p.displayHP < 0 {
		p.displayHP = 0
	} else if p.displayHP > 1 {
		p.displayHP = 1
	}
}

func (p *ManiaPlayer) applyReplayEvent(ev InputEvent, wMax, w300, w200, w100, w50, wMiss float64) {
	wasDown := p.keyStates[ev.col]
	p.keyStates[ev.col] = ev.down
	if ev.down {
		if !wasDown && ev.col < len(p.keyPressCounts) {
			p.keyPressCounts[ev.col]++
		}
		p.colFlashTime[ev.col] = ev.time
		p.judgeHead(ev.col, ev.time, wMax, w300, w200, w100, w50, wMiss)
	} else {
		p.colReleaseTime[ev.col] = ev.time
		p.judgeTail(ev.col, ev.time, wMax, w300, w200, w100, w50, wMiss)
	}
}

func (p *ManiaPlayer) advanceNotes(t, wMiss float64) {
	scoreV2 := p.mods.Active(difficulty.ScoreV2)
	for p.firstActive < len(p.notes) {
		n := p.notes[p.firstActive]
		if n.HeadJudged && (!n.IsHold || n.TailJudged) {
			p.firstActive++
		} else {
			break
		}
	}
	for i := p.firstActive; i < len(p.notes); i++ {
		n := p.notes[i]
		if !n.HeadJudged && n.StartTime+wMiss < t {
			p.judgeHeadResult(n, judgeMiss, t)
		}
		if !n.IsHold {
			continue
		}
		if !scoreV2 && n.Holding && !n.TailJudged && !n.Dropped {
			for p.nextTick[n.Index] > 0 && p.nextTick[n.Index] <= t && p.nextTick[n.Index] < n.EndTime {
				p.combo++
				if p.combo > p.maxCombo {
					p.maxCombo = p.combo
				}
				p.comboPopTime = p.nextTick[n.Index]
				p.nextTick[n.Index] += 100.0
			}
		}
		if n.HeadJudged && !n.TailJudged {
			if n.EndTime+wMiss*1.5 < t {
				// osu!stable ScoreV1 awards 50 on LN overhold; ScoreV2 awards Miss.
				overholdRes := judge50
				if scoreV2 {
					overholdRes = judgeMiss
				}
				p.judgeTailResult(n, overholdRes, t, false)
			}
		}
	}
}

func (p *ManiaPlayer) judgeHead(col int, t float64, wMax, w300, w200, w100, w50, wMiss float64) {
	var target *ManiaNote
	var targetDelta float64

	// osu!stable OrderedHitPolicy: evaluate notes in column chronologically.
	// Only the earliest note whose successor hasn't started yet (t < next.StartTime)
	// is hittable; earlier notes cannot be skipped while still active.
	for i := p.firstActive; i < len(p.notes); i++ {
		n := p.notes[i]
		if n.HeadJudged || n.Column != col {
			continue
		}

		var next *ManiaNote
		for j := i + 1; j < len(p.notes); j++ {
			if p.notes[j].Column == col {
				next = p.notes[j]
				break
			}
		}

		if next != nil && t >= next.StartTime {
			continue
		}

		d := math.Abs(t - n.StartTime)
		if d > wMiss {
			return
		}

		target = n
		targetDelta = d
		break
	}

	if target == nil {
		return
	}

	res := judgeMiss
	switch {
	case targetDelta <= wMax:
		res = judgeMAX
	case targetDelta <= w300:
		res = judge300
	case targetDelta <= w200:
		res = judge200
	case targetDelta <= w100:
		res = judge100
	case targetDelta <= w50:
		res = judge50
	}

	if res != judgeMiss {
		// OrderedHitPolicy.HandleHit: hitting a later note forcefully misses
		// all earlier unjudged notes in the same column whose EndTime < target.StartTime.
		for i := p.firstActive; i < len(p.notes); i++ {
			prev := p.notes[i]
			if prev.Index >= target.Index {
				break
			}
			if prev.Column != col || prev.EndTime >= target.StartTime {
				continue
			}
			if !prev.HeadJudged {
				p.judgeHeadResult(prev, judgeMiss, t)
			}
			if prev.IsHold && !prev.TailJudged {
				p.judgeTailResult(prev, judgeMiss, t, false)
			}
		}
	}

	target.HeadDelta = targetDelta
	p.judgeHeadResult(target, res, t)
	if res != judgeMiss {
		p.burstTimes[col] = t
		p.lastHitTime = t
		p.lastHitDelta = t - target.StartTime
		p.hitEventSeq++
		p.pendingHitErrors = append(p.pendingHitErrors, multimode.HitErrorEvent{Time: t, Delta: p.lastHitDelta})
		if p.liveAudio {
			multimode.PlayManiaHitWithSample(p.bMap, t, target.HitSound, target.SampleSet, target.AdditionSet, target.CustomIndex, target.CustomFile, int64(target.Index), target.Column, p.keyCount)
		}
	}
	if target.IsHold && res != judgeMiss {
		target.Holding = true
		p.nextTick[target.Index] = t + 100.0
		if col >= 0 && col < len(p.colHoldStartTime) {
			p.colHoldStartTime[col] = t
		}
	}
}

func (p *ManiaPlayer) judgeTail(col int, t float64, wMax, w300, w200, w100, w50, wMiss float64) {
	var best *ManiaNote
	bestDelta := math.Inf(1)

	for i := p.firstActive; i < len(p.notes); i++ {
		n := p.notes[i]
		if !n.IsHold || !n.Holding || n.TailJudged || n.Column != col {
			continue
		}
		d := math.Abs(t - n.EndTime)
		if d < bestDelta {
			bestDelta = d
			best = n
		}
	}

	if best == nil {
		return
	}

	if t < best.EndTime-wMiss*1.5 {
		dropRes := judge50
		if p.mods.Active(difficulty.ScoreV2) {
			dropRes = judgeMiss
		}
		p.judgeTailResult(best, dropRes, t, true)
		return
	}

	res := judgeMiss
	if p.mods.Active(difficulty.ScoreV2) {
		switch {
		case bestDelta/1.5 <= wMax:
			res = judgeMAX
		case bestDelta/1.5 <= w300:
			res = judge300
		case bestDelta/1.5 <= w200:
			res = judge200
		case bestDelta/1.5 <= w100:
			res = judge100
		case bestDelta/1.5 <= w50:
			res = judge50
		}
	} else {
		// osu!stable ScoreV1 combined LN judgement from head + tail error.
		hd := best.HeadDelta
		comb := hd + bestDelta
		switch {
		case hd <= wMax*1.2 && comb <= wMax*2.4:
			res = judgeMAX
		case hd <= w300*1.1 && comb <= w300*2.2:
			res = judge300
		case hd <= w200 && comb <= w200*2.0:
			res = judge200
		case hd <= w100 && comb <= w100*2.0:
			res = judge100
		default:
			res = judge50
		}
	}

	p.judgeTailResult(best, res, t, false)
	if res != judgeMiss {
		p.burstTimes[col] = t
		p.lastHitTime = t
		p.lastHitDelta = t - best.EndTime
		p.hitEventSeq++
		p.pendingHitErrors = append(p.pendingHitErrors, multimode.HitErrorEvent{Time: t, Delta: p.lastHitDelta})
	}
}

func (p *ManiaPlayer) breakCombo(t float64) {
	if p.combo > 0 {
		if p.combo >= 20 && p.liveAudio {
			multimode.PlayComboBreak()
		}
		p.comboBreakVal = p.combo
		p.comboBreakTime = t
	}
	p.comboBroken = true
	p.combo = 0
}

func (p *ManiaPlayer) judgeHeadResult(n *ManiaNote, res int, t float64) {
	if n.HeadJudged {
		return
	}
	n.HeadJudged = true
	n.HeadResult = res
	n.Missed = res == judgeMiss
	scoreV2 := p.mods.Active(difficulty.ScoreV2)

	if res == judgeMiss {
		p.CountMiss++
		p.breakCombo(t)
		if !p.mods.Active(difficulty.NoFail) && !p.mods.Active(difficulty.Autoplay) {
			p.hp -= 0.05
		}
		if !p.isAutoplay && (p.mods.Active(difficulty.SuddenDeath) || p.mods.Active(difficulty.Perfect)) {
			p.failed = true
		}
		// Under ScoreV1, a missed LN head accounts for the entire LN (single miss).
		if n.IsHold && !scoreV2 {
			n.TailJudged = true
			n.TailResult = judgeMiss
		}
		p.lastJudgeText = judgeText(res)
		p.lastJudgeCol = judgeColor(res)
		p.lastJudgeTime = t
		p.addScore(res)
		p.clampHP()
		return
	}

	if !p.isAutoplay && p.mods.Active(difficulty.Perfect) && res != judgeMAX && res != judge300 {
		p.failed = true
	}

	// Under ScoreV1, LN hit count & score are recorded once as a combined judgement
	// upon release; head press still increments combo and displays feedback.
	if !n.IsHold || scoreV2 {
		switch res {
		case judgeMAX:
			p.CountGeki++
			p.scoreSum += 300
		case judge300:
			p.Count300++
			p.scoreSum += 300
		case judge200:
			p.CountKatu++
			p.scoreSum += 200
		case judge100:
			p.Count100++
			p.scoreSum += 100
		case judge50:
			p.Count50++
			p.scoreSum += 50
		}
		p.addScore(res)
	}
	p.combo++
	if p.combo > p.maxCombo {
		p.maxCombo = p.combo
	}
	p.comboPopTime = t
	if !p.mods.Active(difficulty.NoFail) {
		p.hp += 0.01
	}
	p.lastJudgeText = judgeText(res)
	p.lastJudgeCol = judgeColor(res)
	p.lastJudgeTime = t
	p.clampHP()
}

func (p *ManiaPlayer) judgeTailResult(n *ManiaNote, res int, t float64, dropped bool) {
	if n.TailJudged {
		return
	}
	n.TailJudged = true
	n.TailResult = res
	n.Holding = false
	n.Dropped = dropped
	scoreV2 := p.mods.Active(difficulty.ScoreV2)

	if dropped {
		p.breakCombo(t)
		if scoreV2 {
			p.CountMiss++
			if !p.mods.Active(difficulty.NoFail) && !p.mods.Active(difficulty.Autoplay) {
				p.hp -= 0.05
			}
		} else {
			p.Count50++
			p.scoreSum += 50
		}
		if !p.isAutoplay && (p.mods.Active(difficulty.SuddenDeath) || p.mods.Active(difficulty.Perfect)) {
			p.failed = true
		}
	} else if res == judgeMiss {
		p.CountMiss++
		p.breakCombo(t)
		if !p.mods.Active(difficulty.NoFail) && !p.mods.Active(difficulty.Autoplay) {
			p.hp -= 0.05
		}
		if !p.isAutoplay && (p.mods.Active(difficulty.SuddenDeath) || p.mods.Active(difficulty.Perfect)) {
			p.failed = true
		}
	} else {
		if p.mods.Active(difficulty.Perfect) && !p.isAutoplay && res != judgeMAX && res != judge300 {
			p.failed = true
		}
		switch res {
		case judgeMAX:
			p.CountGeki++
			p.scoreSum += 300
		case judge300:
			p.Count300++
			p.scoreSum += 300
		case judge200:
			p.CountKatu++
			p.scoreSum += 200
		case judge100:
			p.Count100++
			p.scoreSum += 100
		case judge50:
			p.Count50++
			p.scoreSum += 50
		}
		// Under ScoreV1, combo already incremented on head + hold ticks;
		// only ScoreV2 increments combo on the tail release.
		if scoreV2 {
			p.combo++
			if p.combo > p.maxCombo {
				p.maxCombo = p.combo
			}
			p.comboPopTime = t
		}
		if !p.mods.Active(difficulty.NoFail) {
			p.hp += 0.005
		}
	}
	p.lastJudgeText = judgeText(res)
	p.lastJudgeCol = judgeColor(res)
	p.lastJudgeTime = t
	p.addScore(res)
	p.clampHP()
}

var (
	maniaHitValue      = [6]float64{0, 50, 100, 200, 300, 320}
	maniaHitBonusValue = [6]float64{0, 4, 8, 16, 32, 32}
	maniaHitBonusAdd   = [6]float64{0, 0, 0, 0, 1, 2}
	maniaHitPunish     = [6]float64{1e9, 44, 24, 8, 0, 0}
)

// addScore dispatches to the ScoreV1 or ScoreV2 formula based on active mods.
func (p *ManiaPlayer) addScore(res int) {
	if p.mods.Active(difficulty.ScoreV2) {
		p.addScoreV2(res)
		return
	}
	p.addScoreV1(res)
}

// addScoreV2 implements osu!stable ScoreV2 for mania:
// score = round(1e6 * (0.5 + (OD+1)/50) * modMult * Σ(hitValue + bonusValue*sqrt(bonus)) / (320 * totalEvents)).
// The bonus pool starts at 100 and never decays under ScoreV2 (no punish term).
func (p *ManiaPlayer) addScoreV2(res int) {
	if res < 0 || res > judgeMAX {
		return
	}
	modMult := 1.0
	if p.mods.Active(difficulty.NoFail) {
		modMult *= 0.5
	}
	if p.mods.Active(difficulty.SpunOut) {
		modMult *= 0.5
	}
	if p.mods.Active(difficulty.Easy) {
		modMult *= 0.5
	}
	if p.mods.Active(difficulty.HalfTime) {
		modMult *= 0.3
	}

	if res == judgeMiss {
		p.bonus = 0
	} else {
		p.bonus += maniaHitBonusAdd[res]
		if p.bonus > 100 {
			p.bonus = 100
		}
	}

	p.baseScore += maniaHitValue[res] + maniaHitBonusValue[res]*math.Sqrt(p.bonus)
	p.score = int64(math.Round(1e6 * modMult * p.baseScore / (640.0 * float64(p.totalEvents))))
}

func (p *ManiaPlayer) addScoreV1(res int) {
	if res < 0 || res > judgeMAX {
		return
	}
	modMult := 1.0
	if p.mods.Active(difficulty.NoFail) {
		modMult *= 0.5
	}
	if p.mods.Active(difficulty.Easy) {
		modMult *= 0.5
	}
	if p.mods.Active(difficulty.HalfTime) {
		modMult *= 0.5
	}
	if res == judgeMiss {
		p.bonus = 0
	} else {
		p.bonus += maniaHitBonusAdd[res] - maniaHitPunish[res]
		if p.bonus < 0 {
			p.bonus = 0
		} else if p.bonus > 100 {
			p.bonus = 100
		}
	}
	scale := (1000000.0 * modMult * 0.5) / float64(p.totalEvents)
	p.baseScore += scale * (maniaHitValue[res] / 320.0)
	p.bonusScore += scale * (maniaHitBonusValue[res] * math.Sqrt(p.bonus) / 320.0)
	p.score = int64(math.Round(p.baseScore + p.bonusScore))
}


func (p *ManiaPlayer) clampHP() {
	if p.hp < 0 {
		p.hp = 0
	}
	if p.hp > 1 {
		p.hp = 1
	}
}

// maniaSilverMods reports whether an active mod turns mania grades into their
// silver variants (Silver SS / Silver S / ...), matching osu!stable: Hidden,
// FadeIn and Flashlight all qualify.
func maniaSilverMods(mods difficulty.Modifier) bool {
	return mods.Active(difficulty.Hidden) || mods.Active(difficulty.FadeIn) || mods.Active(difficulty.Flashlight)
}

func (p *ManiaPlayer) recompute() {
	total := p.CountGeki + p.Count300 + p.CountKatu + p.Count100 + p.Count50 + p.CountMiss
	if total > 0 {
		if p.mods.Active(difficulty.ScoreV2) {
			p.acc = float64(p.CountGeki*305+p.Count300*300+p.CountKatu*200+p.Count100*100+p.Count50*50) / float64(total*305)
		} else {
			p.acc = float64(p.CountGeki*300+p.Count300*300+p.CountKatu*200+p.Count100*100+p.Count50*50) / float64(total*300)
		}
	} else {
		p.acc = 1.0
	}

	p.grade = multimode.GradeFromCounts(multimode.ModeMania, p.Count300, p.CountGeki, p.Count100, p.CountKatu, p.Count50, p.CountMiss, p.acc, maniaSilverMods(p.mods))

	if p.hp <= 0 && !p.mods.Active(difficulty.NoFail) && !p.isAutoplay && !p.mods.Active(difficulty.Autoplay) {
		p.failed = true
	}
}

func judgeText(res int) string {
	switch res {
	case judgeMAX:
		return "MAX"
	case judge300:
		return "300"
	case judge200:
		return "200"
	case judge100:
		return "100"
	case judge50:
		return "50"
	}
	return "MISS"
}

func judgeColor(res int) color2.Color {
	switch res {
	case judgeMAX:
		return color2.NewRGBA(1.0, 0.82, 0.25, 1.0)
	case judge300:
		return color2.NewRGBA(0.35, 0.85, 0.45, 1.0)
	case judge200:
		return color2.NewRGBA(0.35, 0.65, 0.95, 1.0)
	case judge100:
		return color2.NewRGBA(0.95, 0.85, 0.35, 1.0)
	case judge50:
		return color2.NewRGBA(0.95, 0.55, 0.25, 1.0)
	}
	return color2.NewRGBA(0.95, 0.3, 0.35, 1.0)
}

// GetHUDState returns a snapshot for the shared multimode HUD.
func (p *ManiaPlayer) GetHUDState() multimode.HUDState {
	pp := p.livePP
	total := p.CountGeki + p.Count300 + p.CountKatu + p.Count100 + p.Count50 + p.CountMiss
	if total > 0 && int(total) >= p.totalEvents {
		counts := multimode.ManiaHitCounts{
			N300G: p.CountGeki,
			N300:  p.Count300,
			N200:  p.CountKatu,
			N100:  p.Count100,
			N50:   p.Count50,
			NMiss: p.CountMiss,
		}
		pp = multimode.CalculateManiaPP(p.stars, counts, p.mods)
	}

	var pending []multimode.HitErrorEvent
	if len(p.pendingHitErrors) > 0 {
		pending = make([]multimode.HitErrorEvent, len(p.pendingHitErrors))
		copy(pending, p.pendingHitErrors)
		p.pendingHitErrors = p.pendingHitErrors[:0]
	}

	return multimode.HUDState{
		Mode:        multimode.ModeMania,
		Score:       p.score,
		Combo:       p.combo,
		MaxCombo:    p.maxCombo,
		Accuracy:    p.acc,
		HP:          p.hp,
		Grade:       p.grade,
		PP:          pp,
		SSPP:        p.ssPP,
		Stars:       p.stars,
		Count300:    p.Count300,
		Count100:    p.Count100,
		Count50:     p.Count50,
		CountMiss:   p.CountMiss,
		CountGeki:   p.CountGeki,
		CountKatu:   p.CountKatu,

		PlayerName:       p.playerName,
		ScoreTime:        p.scoreTime,
		Mods:             p.mods,
		Failed:           p.failed,
		IsAutoplay:       p.isAutoplay,
		PerfectCombo:     !p.comboBroken && p.CountMiss == 0 && p.maxCombo > 0,
		LastHitTime:      p.lastHitTime,
		LastHitDelta:     p.lastHitDelta,
		HitEventSeq:      p.hitEventSeq,
		PendingHitErrors: pending,
		KeyLabels:        p.keyLabels,
		KeyStates:        p.keyStates,
		KeyPressCounts:   p.keyPressCounts,
	}
}
func (p *ManiaPlayer) IsFailed() bool {
	return p.failed
}

// Reset restores the playfield to its initial state.
func (p *ManiaPlayer) Reset() {
	for _, n := range p.notes {
		n.HeadJudged = false
		n.TailJudged = false
		n.Holding = false
		n.Missed = false
		n.Dropped = false
		n.HeadResult = 0
		n.TailResult = 0
		n.HeadDelta = 0
	}

	p.inputIdx = 0
	p.firstActive = 0
	for i := range p.keyStates {
		p.keyStates[i] = false
	}
	for i := range p.keyPressCounts {
		p.keyPressCounts[i] = 0
	}
	p.pendingHitErrors = p.pendingHitErrors[:0]
	p.comboBroken = false
	for i := range p.colFlashTime {
		p.colFlashTime[i] = 0
	}
	for i := range p.colReleaseTime {
		p.colReleaseTime[i] = -1e9
	}
	for i := range p.colHoldStartTime {
		p.colHoldStartTime[i] = -1e9
	}
	for i := range p.burstTimes {
		p.burstTimes[i] = -1e9
	}
	p.comboPopTime = -1e9
	p.comboBreakVal = 0
	p.comboBreakTime = -1e9
	p.holdComboBlend = 0

	p.CountGeki = 0
	p.Count300 = 0
	p.Count100 = 0
	p.Count50 = 0
	p.CountKatu = 0
	p.CountMiss = 0
	p.combo = 0
	p.maxCombo = 0
	p.hp = 1.0
	p.displayHP = 1.0
	p.scoreSum = 0
	p.baseScore = 0
	p.bonusScore = 0
	p.bonus = 100.0
	p.score = 0
	for i := range p.nextTick {
		p.nextTick[i] = 0
	}
	p.acc = 1.0
	p.grade = multimode.GradeFromAccMods(1.0, 0, maniaSilverMods(p.mods), p.mods, multimode.ModeMania)
	p.failed = false
	if p.strainCalc != nil {
		p.strainCalc.Reset()
	}
	p.curStars = 0
	p.livePP = 0
	p.lastTime = 0
	p.lastHitTime = 0
	p.lastHitDelta = 0
	p.hitEventSeq = 0
	p.lastJudgeText = ""
	p.lastJudgeCol = color2.NewRGBA(1, 1, 1, 1)
	p.lastJudgeTime = 0
}
