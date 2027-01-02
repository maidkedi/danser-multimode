// Package taiko implements osu!stable Taiko gameplay: hit windows, judgement,
// scoring and playfield state, built on the shared multimode infrastructure.
package taiko

import (
	"math"
	"sort"
	"time"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/rulesets/multimode"
	color2 "github.com/wieku/danser-go/framework/math/color"
	rplpa "github.com/wieku/rplpa"
)

type flyNote struct {
	isKat   bool
	isBig   bool
	hitTime float64
	hpAtHit float64
}

type taikoSpark struct {
	x, y      float64 // normalized offset from receptor in trackH units
	vx, vy    float64 // trackH units / ms
	rot, vrot float64 // radians, rad/ms
	size      float64 // trackH fraction
	col       color2.Color
	spawnTime float64
	life      float64 // ms (real time)
}

const (
	noDrumFlash = -1e9
	keyCount    = 4

	bonusWindow = 30.0
	seekGuard   = 50.0
	rollTick    = 55.0
)

// judgementPopup is a rendered judgement text queued by the playfield.
type judgementPopup struct {
	text string
	col  color2.Color
	time float64
}

// inputEvent is a single edge-triggered key press.
type inputEvent struct {
	time   float64
	isKat  bool
	isLeft bool
}

// TaikoPlayer holds the Taiko playfield state for one play.
type TaikoPlayer struct {
	bMap *beatmap.BeatMap
	mods difficulty.Modifier
	name string

	isAutoplay bool

	greatWin float64
	goodWin  float64
	missWin  float64

	notes          []*TaikoNote
	barlines       []Barline
	scrollTimeline []scrollSegment

	eventsAll []inputEvent
	events    []inputEvent

	lastTime float64

	keys [keyCount]bool

	leftDonTime  float64
	rightDonTime float64
	leftKatTime  float64
	rightKatTime float64

	bigDoubleHitTime float64
	lastBigNote      *TaikoNote
	lastBigHitTime float64
	lastBigIsKat   bool
	lastBigIsLeft  bool
	lastBigScore   int64

	score      int64
	v2Bonus    int64
	combo      int64
	maxCombo   int64
	hp         float64
	failed     bool

	count300  int64
	count100  int64
	count50   int64
	countMiss int64
	countGeki int64
	countKatu int64

	stars            float64
	attrs            multimode.TaikoDifficultyAttrs
	ssPP             float64
	strainCalc       *multimode.TaikoStarCalculator
	curAttrs         multimode.TaikoDifficultyAttrs
	lastStrainJudged int64
	isConvert        bool
	totalHitObjs     int64
	strainPeaks      []float64
	popups           []judgementPopup
	flyNotes         []flyNote
	sparks           []taikoSpark
	wasClear           bool
	clearToggleTime    float64
	comboMilestoneTime float64
	cachedCombo        int64
	cachedComboStr     string
	lastKiaiSpark      float64
	lastHitTime      float64
	lastHitDelta     float64
	hitEventSeq      int64
	pendingHitErrors []multimode.HitErrorEvent
	keyPressCounts   [keyCount]int64
	scoreTime        time.Time
	liveAudio        bool
}

// SetScoreTime sets the replay timestamp shown on the results screen.
func (p *TaikoPlayer) SetScoreTime(t time.Time) {
	p.scoreTime = t
}

// replay, a player name and the active mods. An empty replay enables autoplay.
func NewTaikoPlayer(bMap *beatmap.BeatMap, replayFrames []*rplpa.ReplayData, playerName string, mods difficulty.Modifier) *TaikoPlayer {
	od := effectiveOD(bMap, mods)

	great, good, miss := HitWindows(od)
	notes, barlines := ConvertBeatmap(bMap, mods)
	scrollTimeline := buildScrollTimeline(bMap)

	clockRate := multimode.ClockRate(mods)
	isConvert := bMap.Mode != 1
	isRelax := mods.Active(difficulty.Relax)
	sm := 1.4
	if bMap.Timings != nil && bMap.Timings.SliderMult > 0 {
		sm = bMap.Timings.SliderMult
	}

	infos := make([]multimode.TaikoObjectInfo, 0, len(notes))
	var hitObjCount int64
	for _, n := range notes {
		isHit := n.Type == NoteDon || n.Type == NoteKat
		if isHit {
			hitObjCount++
		}
		effBPM := 120.0 * clockRate
		if bMap.Timings != nil && bMap.Timings.HasPoints() {
			if bl := bMap.Timings.GetPointAt(n.StartTime).GetBeatLength(); bl > 0 {
				effBPM = (60000.0 / bl) * sm * clockRate
			}
		}
		infos = append(infos, multimode.TaikoObjectInfo{
			Time:         n.StartTime,
			IsKat:        n.Type == NoteKat,
			IsBig:        n.IsBig,
			IsNonHit:     !isHit,
			EffectiveBPM: effBPM,
		})
	}
	rawGreat := great - 0.5
	finalCalc := multimode.NewTaikoStarCalculatorWithOptions(infos, clockRate, rawGreat, isConvert, isRelax)
	finalCalc.ProcessUpTo(math.Inf(1))
	attrs := finalCalc.Attributes()
	stars := attrs.StarRating
	ssPP := multimode.CalculateTaikoPPFromAttrs(attrs, rawGreat, hitObjCount, 0, 0, mods, isConvert)
	strainPeaks := finalCalc.StrainPeaks()
	strainCalc := multimode.NewTaikoStarCalculatorWithOptions(infos, clockRate, rawGreat, isConvert, isRelax)

	p := &TaikoPlayer{
		bMap:         bMap,
		mods:         mods,
		name:         playerName,
		greatWin:     great,
		goodWin:      good,
		missWin:      miss,
		notes:          notes,
		barlines:       barlines,
		scrollTimeline: scrollTimeline,
		stars:        stars,
		attrs:        attrs,
		ssPP:         ssPP,
		strainCalc:   strainCalc,
		isConvert:    isConvert,
		totalHitObjs: hitObjCount,
		strainPeaks:  strainPeaks,
		scoreTime:    time.Now(),
	}

	if mods.Active(difficulty.Autoplay) || len(replayFrames) == 0 {
		p.isAutoplay = true
		p.eventsAll = generateAutoplayEvents(notes)
	} else {
		p.eventsAll = decodeReplayEvents(replayFrames)
	}

	p.Reset()

	return p
}

// HitWindows returns the stable Taiko judgement windows (ms) for an OD value.
func HitWindows(od float64) (great, good, miss float64) {
	if od < 0 {
		od = 0
	}
	if od > 10 {
		od = 10
	}

	great = math.Floor(50 - 3*od)
	if great < 15 {
		great = 15
	}

	if od <= 5 {
		good = math.Floor(120 - 8*od)
		miss = math.Floor(135 - 8*od)
	} else {
		good = math.Floor(110 - 6*od)
		miss = math.Floor(120 - 5*od)
	}

	if good < great {
		good = great
	}
	if miss < good {
		miss = good
	}

	return great, good, miss
}

func decodeReplayEvents(frames []*rplpa.ReplayData) []inputEvent {
	var events []inputEvent

	state := [keyCount]bool{}

	t := 0.0
	for _, f := range frames {
		if f == nil || f.Time == -12345 {
			continue
		}

		t += float64(f.Time)

		// Skip osu!stable lead-in placeholder frames (MouseY == -500).
		if f.MouseY == -500 {
			continue
		}

		kp := f.KeyPressed
		if kp == nil {
			continue
		}

		down := [keyCount]bool{kp.LeftClick, kp.RightClick, kp.Key1, kp.Key2}

		for i := 0; i < keyCount; i++ {
			if !down[i] {
				state[i] = false
				continue
			}
			if state[i] {
				continue
			}

			state[i] = true
			events = append(events, inputEvent{time: t, isKat: i == 1 || i == 3, isLeft: i < 2})
		}
	}

	sort.SliceStable(events, func(i, j int) bool {
		return events[i].time < events[j].time
	})

	return events
}

func generateAutoplayEvents(notes []*TaikoNote) []inputEvent {
	var events []inputEvent

	side := false

	for _, n := range notes {
		switch n.Type {
		case NoteDon:
			for _, left := range autoplayHands(n, &side) {
				events = append(events, inputEvent{time: n.StartTime, isLeft: left})
			}

		case NoteKat:
			for _, left := range autoplayHands(n, &side) {
				events = append(events, inputEvent{time: n.StartTime, isKat: true, isLeft: left})
			}

		case NoteDrumroll:
			rollLeft := true
			for t := n.StartTime; t <= n.EndTime; t += rollTick {
				events = append(events, inputEvent{time: t, isLeft: rollLeft})
				rollLeft = !rollLeft
			}

		case NoteSwell:
			required := n.RequiredHits
			if required < 1 {
				required = 1
			}

			span := n.EndTime - n.StartTime
			for i := 0; i < required; i++ {
				events = append(events, inputEvent{
					time:   n.StartTime + span*float64(i)/float64(required),
					isKat:  i%2 == 1,
					isLeft: (i/2)%2 == 0,
				})
			}
		}
	}

	return events
}

func autoplayHands(n *TaikoNote, side *bool) []bool {
	if n.IsBig {
		return []bool{true, false}
	}

	hands := []bool{*side}
	*side = !*side

	return hands
}

// Update advances the playfield to the given song time.
func (p *TaikoPlayer) Update(time float64) {
	if time < p.lastTime-seekGuard {
		p.Reset()
	}
	p.liveAudio = p.lastTime > 0 && time-p.lastTime >= 0 && time-p.lastTime < 100
	dt := time - p.lastTime
	if dt < 0 {
		dt = 0
	}
	p.lastTime = time

	for len(p.events) > 0 && p.events[0].time <= time {
		ev := p.events[0]
		p.events = p.events[1:]
		p.handleInput(ev)
	}

	// Track HP >= 80% clear flower bloom transitions.
	isClear := p.hp >= 0.8 && !p.failed
	if isClear != p.wasClear {
		p.wasClear = isClear
		p.clearToggleTime = time
	}

	// Spawn subtle ambient kiai stars rising above the receptor/track during Kiai.
	clockRate := multimode.ClockRate(p.mods)
	realDt := dt / clockRate
	if p.isKiaiAt(time) && (time-p.lastKiaiSpark)/clockRate >= 110.0 {
		p.lastKiaiSpark = time
		p.spawnAmbientKiaiSpark(time)
	}
	p.updateSparks(time, realDt, clockRate)

	missBound := p.missWin - 0.5

	for _, n := range p.notes {
		if n.Judged {
			continue
		}

		switch n.Type {
		case NoteDon, NoteKat:
			if n.StartTime+missBound < time {
				p.judgeMiss(n)
			}
		default:
			if n.EndTime <= time {
				p.finalizeHeld(n)
			}
		}
	}

	if p.strainCalc != nil {
		p.strainCalc.ProcessUpTo(time)
		totalJudged := p.count300 + p.count100 + p.count50 + p.countMiss
		if totalJudged != p.lastStrainJudged {
			p.lastStrainJudged = totalJudged
			if cur := p.strainCalc.Attributes(); cur.StarRating > 0 {
				p.curAttrs = cur
			}
		}
	}

	// osu!stable Taiko checks clear gauge (>= 0.8) only after all notes are judged.
	if !p.isAutoplay && !p.mods.Active(difficulty.NoFail) && len(p.notes) > 0 {
		allJudged := true
		for _, n := range p.notes {
			if !n.Judged {
				allJudged = false
				break
			}
		}
		if allJudged && p.hp < 0.8 {
			p.failed = true
		}
	}
}

func (p *TaikoPlayer) handleInput(ev inputEvent) {
	if ev.isLeft && ev.isKat {
		p.leftKatTime = ev.time
		p.keyPressCounts[0]++
	} else if ev.isLeft {
		p.leftDonTime = ev.time
		p.keyPressCounts[1]++
	} else if ev.isKat {
		p.rightKatTime = ev.time
		p.keyPressCounts[3]++
	} else {
		p.rightDonTime = ev.time
		p.keyPressCounts[2]++
	}

	// osu!stable Big Note double-hit: a second press of the same colour from
	// the opposite hand within bonusWindow (30ms) upgrades the big note to 2x
	// bonus score and taiko-hit300k / taiko-hit100k without consuming the next note.
	if p.lastBigNote != nil && !p.lastBigNote.DoubleHit &&
		ev.time-p.lastBigHitTime >= 0 && ev.time-p.lastBigHitTime <= bonusWindow &&
		ev.isKat == p.lastBigIsKat && ev.isLeft != p.lastBigIsLeft {
		p.lastBigNote.DoubleHit = true
		p.bigDoubleHitTime = ev.time
		if p.mods.Active(difficulty.ScoreV2) {
			p.v2Bonus += int64(300 * p.modMultiplier())
			p.updateScoreV2()
		} else {
			p.score += p.lastBigScore
		}
		if ev.time == p.lastBigHitTime {
			if p.lastBigNote.Result == 300 {
				p.countGeki++
			} else if p.lastBigNote.Result == 100 {
				p.countKatu++
			}
		}
		if p.lastBigNote.Result == 300 {
			p.replaceOrPushJudgement("300k", colGreat, ev.time)
		} else if p.lastBigNote.Result == 100 {
			p.replaceOrPushJudgement("100k", colGood, ev.time)
		}
		p.spawnHitSparks(ev.time, ev.isKat, true, p.isKiaiAt(ev.time))
		if p.liveAudio {
			multimode.PlayTaikoHit(p.bMap, ev.time, ev.isKat, true, int64(p.lastBigNote.Index))
		}
		return
	}

	if n := p.activeHeld(ev.time); n != nil {
		kiai := p.kiaiMultiplier(ev.time)
		if n.Type == NoteSwell {
			// osu!stable Taiko swells require alternating Don <-> Kat hits
			// (Relax auto-alternates and accepts any key).
			if !n.HasSwellHit || n.LastSwellKat != ev.isKat || p.mods.Active(difficulty.Relax) {
				n.HasSwellHit = true
				n.LastSwellKat = ev.isKat
				n.LastSwellHitTime = ev.time
				n.Hits++
				swellHitPts := int64(math.Floor(300.0 * kiai * p.modMultiplier()))
				if p.mods.Active(difficulty.ScoreV2) {
					p.v2Bonus += swellHitPts
					p.updateScoreV2()
				} else {
					p.score += swellHitPts
				}
				p.addHP(0.004)
				if p.liveAudio {
					multimode.PlayTaikoHit(p.bMap, ev.time, ev.isKat, false, int64(n.Index))
				}
				required := n.RequiredHits
				if required < 1 {
					required = 1
				}
				if n.Hits >= required {
					n.Judged = true
					n.Result = 300
					n.HitTime = ev.time
					swellClearPts := int64(math.Floor(1000.0 * kiai * p.modMultiplier()))
					if p.mods.Active(difficulty.ScoreV2) {
						p.v2Bonus += swellClearPts
						p.updateScoreV2()
					} else {
						p.score += swellClearPts
					}
					p.addHP(0.03)
					p.pushJudgement("300k", colGreat, ev.time)
				}
			}
			return
		}
		n.Hits++
		n.HitTime = ev.time
		rollScore := 300.0
		if n.IsBig {
			rollScore = 600.0
		}
		rollPts := int64(math.Floor(rollScore * kiai * p.modMultiplier()))
		if p.mods.Active(difficulty.ScoreV2) {
			p.v2Bonus += rollPts
			p.updateScoreV2()
		} else {
			p.score += rollPts
		}
		p.addHP(0.005)
		p.flyNotes = append(p.flyNotes, flyNote{isKat: ev.isKat, isBig: n.IsBig, hitTime: ev.time, hpAtHit: p.hp})
		if len(p.flyNotes) > 48 {
			p.flyNotes = p.flyNotes[len(p.flyNotes)-48:]
		}
		p.spawnHitSparks(ev.time, ev.isKat, n.IsBig, true)
		if p.liveAudio {
			multimode.PlayTaikoHit(p.bMap, ev.time, ev.isKat, n.IsBig, int64(n.Index))
		}
		return
	}

	idx, diff := p.earliestNoteCandidate(ev.time)
	if idx < 0 {
		if p.liveAudio {
			multimode.PlayTaikoEmptyHit(p.bMap, ev.time, ev.isKat, -1)
		}
		return
	}

	n := p.notes[idx]
	// Relax (RX) automatically matches the note's Don/Kat colour.
	if !p.mods.Active(difficulty.Relax) && (n.Type == NoteKat) != ev.isKat {
		if p.liveAudio {
			multimode.PlayTaikoEmptyHit(p.bMap, ev.time, ev.isKat, int64(n.Index))
		}
		p.judgeMiss(n)
		return
	}

	// osu!stable Taiko hit windows are evaluated in beatmap time with -0.5ms
	// half-frame precision (DT/HT naturally scale real-time difficulty).
	result := 100
	if diff <= p.greatWin-0.5 {
		result = 300
	} else if diff > p.goodWin-0.5 {
		if p.liveAudio {
			multimode.PlayTaikoEmptyHit(p.bMap, ev.time, ev.isKat, int64(n.Index))
		}
		p.judgeMiss(n)
		return
	}

	n.Judged = true
	n.Result = result
	n.HitTime = ev.time

	p.lastHitTime = ev.time
	p.lastHitDelta = ev.time - n.StartTime
	p.hitEventSeq++
	p.pendingHitErrors = append(p.pendingHitErrors, multimode.HitErrorEvent{Time: ev.time, Delta: p.lastHitDelta})
	p.flyNotes = append(p.flyNotes, flyNote{isKat: ev.isKat, isBig: n.IsBig, hitTime: ev.time, hpAtHit: p.hp})
	if len(p.flyNotes) > 48 {
		p.flyNotes = p.flyNotes[len(p.flyNotes)-48:]
	}
	if n.IsBig || p.isKiaiAt(ev.time) {
		p.spawnHitSparks(ev.time, ev.isKat, n.IsBig, p.isKiaiAt(ev.time))
	}
	if p.liveAudio {
		multimode.PlayTaikoHit(p.bMap, ev.time, ev.isKat, n.IsBig, int64(n.Index))
	}
	if p.mods.Active(difficulty.Perfect) && result != 300 {
		p.failed = true
	}

	p.judgeHit(n, result, ev.time, ev.isKat, ev.isLeft)
}

// activeHeld returns the first unjudged drumroll/swell active at evTime.
func (p *TaikoPlayer) activeHeld(evTime float64) *TaikoNote {
	for _, n := range p.notes {
		if n.Judged || (n.Type != NoteDrumroll && n.Type != NoteSwell) {
			continue
		}
		if evTime >= n.StartTime && evTime <= n.EndTime {
			return n
		}
	}

	return nil
}

// earliestNoteCandidate returns the index and absolute delta of the earliest
// unjudged Don/Kat note inside the miss window (osu!stable FIFO judgement
// order), or -1 when nothing is reachable.
func (p *TaikoPlayer) earliestNoteCandidate(evTime float64) (int, float64) {
	missBound := p.missWin - 0.5

	for i, n := range p.notes {
		if n.Judged || (n.Type != NoteDon && n.Type != NoteKat) {
			continue
		}
		if n.StartTime-evTime > missBound {
			break
		}
		d := math.Abs(n.StartTime - evTime)
		if d <= missBound {
			return i, d
		}
	}

	return -1, math.Inf(1)
}

func (p *TaikoPlayer) judgeHit(n *TaikoNote, result int, evTime float64, isKat, isLeft bool) {
	p.combo++
	if p.combo > p.maxCombo {
		p.maxCombo = p.combo
	}
	if isComboMilestone(p.combo) {
		p.comboMilestoneTime = evTime
	}

	base := 150.0
	tierStep := 40.0
	if result == 300 {
		base = 300.0
		tierStep = 80.0
	}
	hitScore := int64(math.Floor((base + tierStep*p.comboBonusTier()) * p.kiaiMultiplier(evTime) * p.modMultiplier()))

	if n.IsBig {
		p.lastBigNote = n
		p.lastBigHitTime = evTime
		p.lastBigIsKat = isKat
		p.lastBigIsLeft = isLeft
		p.lastBigScore = hitScore
	}

	if result == 300 {
		p.count300++
		p.addHP(0.015)
		p.pushJudgement("Great", colGreat, evTime)
	} else {
		p.count100++
		p.addHP(0.0075)
		p.pushJudgement("Good", colGood, evTime)
	}

	if p.mods.Active(difficulty.ScoreV2) {
		p.updateScoreV2()
	} else {
		p.score += hitScore
	}
}

func (p *TaikoPlayer) judgeMiss(n *TaikoNote) {
	n.Judged = true
	n.Result = 0
	n.HitTime = -1

	if p.combo >= 20 && p.liveAudio {
		multimode.PlayComboBreak()
	}
	p.combo = 0
	p.countMiss++
	p.addHP(-0.05)

	if p.lastBigNote == n {
		p.lastBigNote = nil
	p.bigDoubleHitTime = noDrumFlash
	}

	p.pushJudgement("Miss", colMiss, n.StartTime)

	// osu!stable Taiko never fails mid-map on 0 HP; only SD/PF fail mid-map.
	if !p.isAutoplay && !p.mods.Active(difficulty.NoFail) {
		if p.mods.Active(difficulty.SuddenDeath) || p.mods.Active(difficulty.Perfect) {
			p.failed = true
		}
	}
}

func (p *TaikoPlayer) finalizeHeld(n *TaikoNote) {
	n.Judged = true
	n.HitTime = n.EndTime

	switch n.Type {
	case NoteSwell:
		required := n.RequiredHits
		if required < 1 {
			required = 1
		}

		if n.Hits >= required {
			n.Result = 300
			swellClearPts := int64(math.Floor(1000.0 * p.kiaiMultiplier(n.EndTime) * p.modMultiplier()))
			if p.mods.Active(difficulty.ScoreV2) {
				p.v2Bonus += swellClearPts
				p.updateScoreV2()
			} else {
				p.score += swellClearPts
			}
			p.addHP(0.03)
			p.pushJudgement("300k", colGreat, n.EndTime)
		} else {
			n.Result = 0
			p.addHP(-0.02)
		}

	default:
		if n.Hits > 0 {
			n.Result = 300
			p.addHP(0.015)
		} else {
			n.Result = 0
		}
	}
}

func (p *TaikoPlayer) isKiaiAt(time float64) bool {
	if p.bMap == nil || p.bMap.Timings == nil || !p.bMap.Timings.HasPoints() {
		return false
	}
	return p.bMap.Timings.GetPointAt(time).Kiai
}

func (p *TaikoPlayer) kiaiMultiplier(time float64) float64 {
	if p.isKiaiAt(time) {
		return 1.2
	}
	return 1.0
}

// comboBonusTier returns osu!stable Taiko's combo tier floor(combo/10) capped at 10.
func (p *TaikoPlayer) comboBonusTier() float64 {
	if p.combo < 10 {
		return 0
	}
	tier := math.Floor(float64(p.combo) / 10.0)
	if tier > 10 {
		tier = 10
	}
	return tier
}

// updateScoreV2 computes the osu!stable ScoreV2 score (700k accuracy + 300k
// combo scaled by modMultiplier, plus bonus points from big notes/rolls/swells).
func (p *TaikoPlayer) updateScoreV2() {
	if p.totalHitObjs <= 0 {
		p.score = p.v2Bonus
		return
	}
	accPart := 700000.0 * (float64(p.count300) + 0.5*float64(p.count100)) / float64(p.totalHitObjs)
	comboPart := 300000.0 * float64(p.maxCombo) / float64(p.totalHitObjs)
	p.score = int64(math.Round((accPart+comboPart)*p.modMultiplier())) + p.v2Bonus
}

func (p *TaikoPlayer) modMultiplier() float64 {
	m := 1.0

	if p.mods.Active(difficulty.NoFail) {
		m *= 0.5
	}
	if p.mods.Active(difficulty.Easy) {
		m *= 0.5
	}
	if p.mods.Active(difficulty.HalfTime) {
		m *= 0.3
	}
	if p.mods.Active(difficulty.HardRock) {
		m *= 1.06
	}
	if p.mods.Active(difficulty.Hidden) {
		m *= 1.06
	}
	if p.mods.Active(difficulty.DoubleTime) || p.mods.Active(difficulty.Nightcore) {
		m *= 1.12
	}
	if p.mods.Active(difficulty.Flashlight) {
		m *= 1.12
	}

	return m
}

func (p *TaikoPlayer) addHP(amount float64) {
	p.hp = math.Min(1, math.Max(0, p.hp+amount))
}

// pushJudgement sets the active judgement popup at the receptor (osu!stable
// replaces the previous judgement rather than stacking a vertical ladder).
func (p *TaikoPlayer) pushJudgement(text string, col color2.Color, time float64) {
	p.popups = append(p.popups[:0], judgementPopup{text: text, col: col, time: time})
}

// replaceOrPushJudgement upgrades the active first-hit popup of a Big Note
// into 300k/100k cleanly.
func (p *TaikoPlayer) replaceOrPushJudgement(text string, col color2.Color, time float64) {
	p.pushJudgement(text, col, time)
}

func (p *TaikoPlayer) accuracy() float64 {
	total := p.count300 + p.count100 + p.count50 + p.countMiss
	if total == 0 {
		return 1
	}

	return (float64(p.count300) + 0.5*float64(p.count100)) / float64(total)
}

// GetStrainPeaks returns chronological 400ms strain peaks for StrainGraph.
func (p *TaikoPlayer) GetStrainPeaks() []float64 {
	return p.strainPeaks
}

func taikoSilverMods(mods difficulty.Modifier) bool {
	return mods.Active(difficulty.Hidden) || mods.Active(difficulty.Flashlight)
}

// GetHUDState returns the current HUD snapshot.
func (p *TaikoPlayer) GetHUDState() multimode.HUDState {
	acc := p.accuracy()

	// Use cached progressive attributes updated in Update() (avoids re-sorting strain arrays every frame).
	totalJudged := p.count300 + p.count100 + p.count50 + p.countMiss
	attrsNow := p.attrs
	if totalJudged < p.totalHitObjs && p.curAttrs.StarRating > 0 {
		attrsNow = p.curAttrs
	}
	pp := multimode.CalculateTaikoPPFromAttrs(attrsNow, p.greatWin-0.5, p.count300, p.count100, p.countMiss, p.mods, p.isConvert)

	clockRate := multimode.ClockRate(p.mods)
	keyFlashMs := 55.0 * clockRate
	k1 := p.lastTime-p.leftKatTime >= 0 && p.lastTime-p.leftKatTime <= keyFlashMs
	d1 := p.lastTime-p.leftDonTime >= 0 && p.lastTime-p.leftDonTime <= keyFlashMs
	d2 := p.lastTime-p.rightDonTime >= 0 && p.lastTime-p.rightDonTime <= keyFlashMs
	k2 := p.lastTime-p.rightKatTime >= 0 && p.lastTime-p.rightKatTime <= keyFlashMs

	var pending []multimode.HitErrorEvent
	if len(p.pendingHitErrors) > 0 {
		pending = make([]multimode.HitErrorEvent, len(p.pendingHitErrors))
		copy(pending, p.pendingHitErrors)
		p.pendingHitErrors = p.pendingHitErrors[:0]
	}

	return multimode.HUDState{
		Mode:             multimode.ModeTaiko,
		Score:            p.score,
		Combo:            p.combo,
		MaxCombo:         p.maxCombo,
		Accuracy:         acc,
		HP:               p.hp,
		PP:               pp,
		SSPP:             p.ssPP,
		Stars:            p.stars,
		Grade:            multimode.GradeFromCounts(multimode.ModeTaiko, p.count300, p.countGeki, p.count100, p.countKatu, p.count50, p.countMiss, acc, taikoSilverMods(p.mods)),
		Count300:         p.count300,
		Count100:         p.count100,
		Count50:          p.count50,
		CountMiss:        p.countMiss,
		CountGeki:        p.countGeki,
		CountKatu:        p.countKatu,
		PlayerName:       p.name,
		ScoreTime:        p.scoreTime,
		Mods:             p.mods,
		Failed:           p.failed,
		IsAutoplay:       p.isAutoplay,
		PerfectCombo:     p.countMiss == 0 && p.maxCombo > 0,
		LastHitTime:      p.lastHitTime,
		LastHitDelta:     p.lastHitDelta,
		HitEventSeq:      p.hitEventSeq,
		PendingHitErrors: pending,
		KeyLabels:        []string{"K1", "D1", "D2", "K2"},
		KeyStates:        []bool{k1, d1, d2, k2},
		KeyPressCounts:   []int64{p.keyPressCounts[0], p.keyPressCounts[1], p.keyPressCounts[2], p.keyPressCounts[3]},
	}
}
func (p *TaikoPlayer) IsFailed() bool {
	return p.failed
}

// Reset restores the initial playfield state, keeping the decoded input events.
func (p *TaikoPlayer) Reset() {
	p.events = append([]inputEvent(nil), p.eventsAll...)
	p.lastTime = 0

	for i := range p.keys {
		p.keys[i] = false
	}

	p.leftDonTime = noDrumFlash
	p.rightDonTime = noDrumFlash
	p.leftKatTime = noDrumFlash
	p.rightKatTime = noDrumFlash

	p.lastBigNote = nil
	p.bigDoubleHitTime = noDrumFlash
	p.lastBigHitTime = noDrumFlash
	p.lastBigIsKat = false
	p.lastBigIsLeft = false
	p.lastBigScore = 0

	p.score = 0
	p.v2Bonus = 0
	p.combo = 0
	p.maxCombo = 0
	p.hp = 0.0
	p.failed = false

	p.count300 = 0
	p.count100 = 0
	p.count50 = 0
	p.countMiss = 0
	p.countGeki = 0
	p.countKatu = 0
	p.lastStrainJudged = -1
	p.pendingHitErrors = p.pendingHitErrors[:0]
	for i := range p.keyPressCounts {
		p.keyPressCounts[i] = 0
	}

	p.popups = p.popups[:0]
	p.flyNotes = p.flyNotes[:0]
	p.sparks = p.sparks[:0]
	p.wasClear = false
	p.clearToggleTime = noDrumFlash
	p.comboMilestoneTime = noDrumFlash
	p.cachedCombo = -1
	p.cachedComboStr = ""
	p.lastKiaiSpark = noDrumFlash
	p.lastHitTime = 0
	p.lastHitDelta = 0
	p.hitEventSeq = 0
	p.curAttrs = multimode.TaikoDifficultyAttrs{}
	if p.strainCalc != nil {
		p.strainCalc.Reset()
	}

	for _, n := range p.notes {
		n.Judged = false
		n.Result = 0
		n.HitTime = 0
		n.Hits = 0
		n.DoubleHit = false
		n.HasSwellHit = false
		n.LastSwellKat = false
		n.LastSwellHitTime = noDrumFlash
	}
}

func (p *TaikoPlayer) spawnHitSparks(t float64, isKat, isBig, isKiai bool) {
	count := 3
	if isBig {
		count = 6
	} else if isKiai {
		count = 4
	}
	baseCol := colKiaiGlow
	if !isKiai {
		if isKat {
			baseCol = colKatFlash
		} else {
			baseCol = colDonFlash
		}
	}
	seed := uint32(t*13.0) ^ uint32(p.hitEventSeq*2654435761)
	for i := 0; i < count; i++ {
		h := seed ^ uint32(i+1)*2246822519
		angle := -math.Pi*0.88 + (float64(h&0x3ff)/1023.0)*math.Pi*0.76
		speed := 0.0014 + (float64((h>>10)&0x3ff)/1023.0)*0.0018
		if isBig {
			speed *= 1.25
		}
		size := 0.14 + (float64((h>>20)&0xff)/255.0)*0.11
		if isBig {
			size *= 1.25
		}
		vrot := (float64((h>>8)&0xff)/127.5 - 1.0) * 0.009
		p.sparks = append(p.sparks, taikoSpark{
			x:         0,
			y:         0,
			vx:        math.Cos(angle) * speed,
			vy:        math.Sin(angle) * speed,
			rot:       float64(h&0xff) * 0.025,
			vrot:      vrot,
			size:      size,
			col:       baseCol,
			spawnTime: t,
			life:      380.0 + float64((h>>16)&0x7f)*1.4,
		})
	}
	if len(p.sparks) > 64 {
		p.sparks = p.sparks[len(p.sparks)-64:]
	}
}

func (p *TaikoPlayer) spawnAmbientKiaiSpark(t float64) {
	h := uint32(t*7.0) * 2654435761
	xOff := 0.4 + (float64(h&0x3ff)/1023.0)*4.8
	p.sparks = append(p.sparks, taikoSpark{
		x:         xOff,
		y:         -0.48,
		vx:        (float64((h>>10)&0xff)/127.5 - 1.0) * 0.00035,
		vy:        -(0.00075 + (float64((h>>18)&0xff)/255.0)*0.00065),
		rot:       float64(h&0xff) * 0.025,
		vrot:      (float64((h>>8)&0xff)/127.5 - 1.0) * 0.005,
		size:      0.13 + (float64((h>>24)&0xff)/255.0)*0.09,
		col:       colKiaiGlow,
		spawnTime: t,
		life:      520.0,
	})
	if len(p.sparks) > 64 {
		p.sparks = p.sparks[len(p.sparks)-64:]
	}
}

func (p *TaikoPlayer) updateSparks(time, realDt, clockRate float64) {
	if len(p.sparks) == 0 {
		return
	}
	alive := p.sparks[:0]
	for _, s := range p.sparks {
		age := (time - s.spawnTime) / clockRate
		if age < 0 || age > s.life {
			continue
		}
		s.x += s.vx * realDt
		s.y += s.vy * realDt
		s.vy += 0.0000022 * realDt // gentle gravity
		s.rot += s.vrot * realDt
		alive = append(alive, s)
	}
	p.sparks = alive
}

// ScrollPosAt returns the beatmap's cumulative SV+BPM scroll position at time t.
func (p *TaikoPlayer) ScrollPosAt(t float64) float64 {
	return scrollPosAt(p.scrollTimeline, t)
}

var (
	colGreat = color2.NewRGBA(1, 1, 1, 1)
	colGood  = color2.NewRGBA(0.2, 0.8, 1, 1)
	colMiss  = color2.NewRGBA(1, 0.2, 0.2, 1)
)
