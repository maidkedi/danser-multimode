// Package catch: osu!stable osu!catch gameplay logic — catcher movement from
// replay input (or autoplay), positional hit judgement and scoring.
package catch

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

type catcherGhost struct {
	x      float64
	facing int
	hyper  bool
	time   float64
}

type catchBeam struct {
	offsetX  float64 // horizontal offset relative to catcherX (anchored to catcher!)
	colorIdx int
	isBanana bool
	combo    int64
	kiai     bool
	time     float64
}

// kiaiSpark is an additive star/sparkle particle emitted from the catcher
// plate during Kiai sections.
type kiaiSpark struct {
	x, y      float64 // osu! playfield x (0..512), y measured UP from plate
	vx, vy    float64 // osu! px/ms
	rot, vrot float64 // radians, rad/ms
	size      float64 // osu! px
	colorIdx  int
	isBanana  bool
	spawnTime float64
	life      float64 // ms (real time)
}

// 0..512 playfield domain and the dash bit.
type replaySample struct {
	time    float64
	x       float64
	dashing bool
}

// popup is a judgement text that fades out on the playfield. The colour is kept
// as an opaque value so renderers can use whatever colour type the framework
// exposes.
type popup struct {
	time float64
	text string
	x    float64
	col  interface{}
}

// fruitParticle is a caught-fruit physics particle: the plate drop-off/explosion
// debris spawned on combo break, combo milestones ("new combo" pops) and banana
// shower ends. x/y are playfield coordinates with y measured UP from the plate
// (negative y = below the plate, i.e. falling), rot is degrees. renderer.go
// integrates vx/vy/rot/vrot and fades alpha out over life.
type fruitParticle struct {
	x, y      float64
	vx, vy    float64 // px/ms
	rot, vrot float64 // radians, rad/ms
	alpha     float64
	color     interface{}
	fruitType CatchObjectType
	colorIdx  int     // palette index for the fruit texture
	hyperDash bool    // preserve hyperdash border when dropped from plate
	time      float64 // spawn time (ms)
	life      float64 // ms
}

// CatchPlayer is the osu!catch playfield logic. It satisfies multimode.ModePlayer.
type CatchPlayer struct {
	bMap       *beatmap.BeatMap
	mods       difficulty.Modifier
	playerName string

	objects []*CatchObject
	nextIdx int

	replay     []replaySample
	isAutoplay bool

	preempt        float64
	catcherWidth   float64
	halfCatchWidth float64
	cs             float64

	catcherX      float64
	autoX         float64
	catcherFacing int // -1 facing left, +1 facing right
	dashing       bool
	hyperDash     bool

	movingLeft  bool
	movingRight bool

	strainPeaks []float64

	score    int64
	combo    int64
	maxCombo int64
	acc      float64
	hp       float64
	failed   bool

	count300  int64
	count100  int64
	count50   int64
	countMiss int64
	countGeki int64
	countKatu int64

	pile   []*CatchObject
	popups []popup
	beams  []catchBeam

	// particles are the dropped/exploded caught-fruit debris animated by
	// renderer.go (spawned on combo break, combo milestones and banana shower
	// ends).
	particles []fruitParticle
	sparks    []kiaiSpark

	// catcherVx / pileSway / catcherTilt / hyperGlow drive subtle visual polish
	// (plate inertia sway, damped horizontal lean, and smooth HyperDash glow).
	catcherVx     float64
	pileSway      float64
	catcherTilt   float64
	hyperGlow     float64
	lastKiaiSpark float64

	// clockRate is the DT/NC/HT timing multiplier; object and replay times stay
	// in beatmap/song time (matching danser-go's progressMsF), while real-time
	// visual/physics deltas divide by clockRate.
	clockRate float64

	// relax tracks Relax (RX) cursor X (set via UpdateRelaxCursor) and the RX
	// auto-dash state.
	relax             bool
	relaxCursorActive bool
	relaxX            float64

	// lastCatchTime/lastCatchColorIdx drive the stable-style catcher light beam,
	// combo counter pop animation and combo colour tinting.
	lastCatchTime     float64
	lastCatchColorIdx int

	// Cached combo string to avoid per-frame strconv.Itoa heap allocations.
	comboText    string
	comboTextVal int64

	ar            float64
	diffMult      float64
	modScoreMult  float64
	stars         float64
	ssPP          float64
	strainCalc    *multimode.CatchStarCalculator
	curStars      float64
	totalCombo    int64
	lastTime      float64
	ghosts        []catcherGhost
	lastGhostTime float64
	scoreTime     time.Time
	liveAudio     bool
}

// SetScoreTime sets the replay timestamp shown on the results screen.
func (p *CatchPlayer) SetScoreTime(t time.Time) {
	p.scoreTime = t
}

const (
	pileLimit      = 24
	popupLife      = 600.0
	hpMissFruit    = 6.0
	hpMissDroplet  = 3.0
	hpMissTiny     = 0.2
	hpCatchFruit   = 1.5
	hpCatchDroplet = 1.0

	particleGravity  = 0.0014 // px/ms^2 pulling thrown/dropped plate fruits down (y up)
	particleLife     = 680.0  // ms
	particleCap      = 48     // max simultaneous particles
	kiaiSparkCap     = 48
	bananaShowerPops = 10 // debris count at banana shower end
)

// NewCatchPlayer builds a catch player from a beatmap, its replay frames (if any)
// and the active mods. With no replay frames the player runs in autoplay.
func NewCatchPlayer(bMap *beatmap.BeatMap, replayFrames []*rplpa.ReplayData, playerName string, mods difficulty.Modifier) *CatchPlayer {
	p := &CatchPlayer{
		bMap:       bMap,
		mods:       mods,
		playerName: playerName,
		objects:    ConvertBeatmap(bMap, mods),
		scoreTime:  time.Now(),
	}

	// DT/NC/HT: danser-go drives Update/Draw in beatmap/song time (progressMsF),
	// and .osr replay deltas are also in beatmap time. Keep object and replay
	// times in beatmap time so DT/NC/HT stay 100% synced, and use clockRate for
	// real-time visual/physics durations and star/PP calculation.
	p.clockRate = multimode.ClockRate(mods)
	if p.clockRate <= 0 {
		p.clockRate = 1.0
	}

	// AR -> preempt with EZ (*0.5) & HR (min(10, *1.4)), then the stable
	// ApproachRate -> Preempt mapping (in beatmap ms; because song time runs at
	// clockRate, real-time preempt is automatically stablePreempt(ar)/clockRate).
	ar := bMap.Diff.GetAR()
	if mods.Active(difficulty.HardRock) {
		ar *= 1.4
	} else if mods.Active(difficulty.Easy) {
		ar *= 0.5
	}
	ar = clamp(ar, 0, 10)
	p.preempt = stablePreempt(ar)

	p.relax = mods.Active(difficulty.Relax)

	cs := effectiveCS(bMap, mods)
	p.cs = cs
	p.catcherWidth = CatcherWidth(cs)
	p.halfCatchWidth = p.catcherWidth * 0.5

	p.ar = ar
	p.diffMult = catchDifficultyMultiplier(bMap)
	p.modScoreMult = catchScoreModMultiplier(mods)

	// Real osu!stable (ppv2) star rating & progressive live PP from converted
	// fruits and droplets (o.Time is already in beatmap ms; CatchStarCalculator
	// applies clockRate itself).
	infos := make([]multimode.CatchObjectInfo, 0, len(p.objects))
	for _, o := range p.objects {
		if o.Type == ObjFruit || o.Type == ObjDroplet {
			infos = append(infos, multimode.CatchObjectInfo{
				Time:            o.Time,
				X:               o.X,
				HyperDash:       o.HyperDash,
				DistanceToHyper: o.DistanceToHyper,
			})
		}
	}

	p.totalCombo = int64(len(infos))
	finalCalc := multimode.NewCatchStarCalculator(infos, p.catcherWidth, p.clockRate)
	finalCalc.ProcessUpTo(math.Inf(1))
	p.stars = finalCalc.Stars()
	p.strainPeaks = finalCalc.StrainPeaks()
	p.ssPP = multimode.CalculateCatchPP(p.stars, ar, 1.0, p.totalCombo, p.totalCombo, 0, mods)
	p.strainCalc = multimode.NewCatchStarCalculator(infos, p.catcherWidth, p.clockRate)
	p.curStars = 0

	// Auto (AT) forces autoplay even when replay frames are present.
	if mods.Active(difficulty.Autoplay) || len(replayFrames) == 0 {
		p.isAutoplay = true
		p.buildAutoplay()
	} else {
		p.decodeReplay(replayFrames)
	}
	p.Reset()
	return p
}

// stablePreempt is osu!stable's ApproachRate → Preempt mapping.
func stablePreempt(ar float64) float64 {
	switch {
	case ar < 5:
		return 1800 - 120*ar
	case ar == 5:
		return 1200
	default:
		return 1200 - 150*(ar-5)
	}
}

// buttonHeld reports whether any of the catch dash keys is pressed in a raw
// replay button state. The concrete state type is left to the rplpa package, so
// the check is inlined at the call site.
func (p *CatchPlayer) keyStateHeld(f *rplpa.ReplayData) bool {
	if f == nil || f.KeyPressed == nil {
		return false
	}
	k := f.KeyPressed
	return k.LeftClick || k.RightClick || k.Key1 || k.Key2
}

// decodeReplay turns the raw replay frames into catcher samples using integer
// ms accumulation matching osu!stable .osr int32 deltas.
func (p *CatchPlayer) decodeReplay(frames []*rplpa.ReplayData) {
	p.replay = p.replay[:0]
	var tMs int64
	for i, f := range frames {
		if f == nil || f.Time == -12345 {
			continue
		}
		tMs += int64(math.Round(f.Time))
		// osu!stable seeds two lead-in placeholder frames at (256, -500) before
		// the negative lead-in jump; bake in their delta but skip emitting them
		// so p.replay stays strictly monotonic for binary search.
		if i < 2 && f.MouseY == -500 {
			continue
		}
		// Replay timestamps are in beatmap/song time, matching o.Time and progressMsF.
		p.replay = append(p.replay, replaySample{
			time:    float64(tMs),
			x:       clamp(float64(float32(f.MouseX)), 0, playfieldWidth),
			dashing: p.keyStateHeld(f),
		})
	}
	sort.SliceStable(p.replay, func(i, j int) bool {
		return p.replay[i].time < p.replay[j].time
	})
}

// buildAutoplay synthesises the sample stream the autoplay catcher steers along:
// uses osu!stable walk (0.5 px/ms) / dash (1.0 px/ms) physics rather than slow
// linear drift across breaks, and catches reachable bananas during showers.
func (p *CatchPlayer) buildAutoplay() {
	p.replay = p.replay[:0]
	const walkSpeed = 0.5 // osu! px/ms
	const dashSpeed = 1.0 // osu! px/ms

	curX := playfieldWidth / 2
	curT := 0.0
	p.replay = append(p.replay, replaySample{time: 0, x: curX})

	for idx, o := range p.objects {
		if o.Type == ObjBanana {
			// Check reachability from curX and ensure we can still reach the next non-banana object.
			dt := o.Time - curT
			if dt <= 0 || math.Abs(o.X-curX) > dt*dashSpeed {
				continue
			}
			canReturn := true
			for j := idx + 1; j < len(p.objects); j++ {
				if p.objects[j].Type != ObjBanana {
					rem := p.objects[j].Time - o.Time
					if rem > 0 && math.Abs(p.objects[j].X-o.X) > rem*dashSpeed+p.halfCatchWidth {
						canReturn = false
					}
					break
				}
			}
			if !canReturn {
				continue
			}
		}

		dist := math.Abs(o.X - curX)
		dt := o.Time - curT
		needDash := o.HyperDash || (dt > 0 && dist > dt*walkSpeed)
		speed := walkSpeed
		if needDash {
			speed = dashSpeed
		}
		moveDur := dist / speed
		// Hold current position until it's time to move, then move at walk/dash speed.
		if dt > moveDur+16.0 {
			p.replay = append(p.replay, replaySample{time: o.Time - moveDur, x: curX, dashing: needDash})
		}
		p.replay = append(p.replay, replaySample{time: o.Time, x: o.X, dashing: needDash})
		curX = o.X
		curT = o.Time
	}
}

// catcherXAt is the interpolated catcher X at `time`, held constant outside the
// sample range and clamped to the playfield.
func (p *CatchPlayer) catcherXAt(time float64) float64 {
	n := len(p.replay)
	if n == 0 {
		return playfieldWidth / 2
	}
	if time <= p.replay[0].time {
		return p.replay[0].x
	}
	if time >= p.replay[n-1].time {
		return p.replay[n-1].x
	}
	lo, hi := 0, n-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if p.replay[mid].time <= time {
			lo = mid
		} else {
			hi = mid
		}
	}
	a, b := p.replay[lo], p.replay[lo+1]
	dt := b.time - a.time
	if dt <= 0 {
		return a.x
	}
	return clamp(a.x+(b.x-a.x)*(time-a.time)/dt, 0, playfieldWidth)
}

// dashAt is the dash bit of the latest sample at or before `time` (O(log N)).
func (p *CatchPlayer) dashAt(time float64) bool {
	n := len(p.replay)
	if n == 0 || time < p.replay[0].time {
		return false
	}
	idx := sort.Search(n, func(i int) bool {
		return p.replay[i].time > time
	}) - 1
	if idx < 0 {
		return false
	}
	return p.replay[idx].dashing
}

// Update advances the catcher and judges everything up to `time`.
func (p *CatchPlayer) Update(time float64) {
	if time < p.lastTime-50 {
		p.Reset()
	}
	dt := time - p.lastTime
	if dt < 0 {
		dt = 0
	}
	p.lastTime = time

	prev := p.catcherX
	if p.relax && p.relaxCursorActive {
		// Live Relax (RX): catcher tracks the externally supplied cursor X and
		// auto-dashes whenever the next object is out of walking reach.
		p.catcherX = clamp(p.relaxX, 0, playfieldWidth)
		p.dashing = p.relaxAutoDash()
	} else {
		p.catcherX = p.catcherXAt(time)
		if p.relax {
			p.dashing = p.relaxAutoDash()
		} else {
			p.dashing = p.dashAt(time)
		}
	}
	dx := p.catcherX - prev
	if dx > 0.01 {
		p.catcherFacing = 1
	} else if dx < -0.01 {
		p.catcherFacing = -1
	}
	p.movingLeft = dx < -0.01
	p.movingRight = dx > 0.01
	p.autoX = p.catcherX
	realDt := dt / p.clockRate
	p.liveAudio = p.lastTime > 0 && realDt >= 0 && realDt < 100

	// Subtle horizontal pile inertia sway & damped catcher lean when accelerating/turning.
	if realDt > 0.1 && realDt < 100 {
		vx := dx / realDt
		accel := vx - p.catcherVx
		p.catcherVx = vx
		p.pileSway = clamp(p.pileSway-accel*5.5, -10.0, 10.0)
		p.pileSway *= math.Exp(-realDt / 85.0)

		targetTilt := clamp(vx*0.042, -0.048, 0.048)
		tiltAlpha := 1.0 - math.Exp(-realDt/45.0)
		p.catcherTilt += (targetTilt - p.catcherTilt) * tiltAlpha
	} else if realDt >= 100 {
		p.catcherVx = 0
		p.pileSway = 0
		p.catcherTilt = 0
	}

	// Smooth HyperDash glow envelope so the catcher aura gleams in and fades cleanly.
	if p.hyperDash {
		if realDt > 0 && realDt < 100 {
			p.hyperGlow += (1.0 - p.hyperGlow) * (1.0 - math.Exp(-realDt/25.0))
		} else {
			p.hyperGlow = 1.0
		}
	} else if p.hyperGlow > 0 {
		if realDt > 0 && realDt < 100 {
			p.hyperGlow *= math.Exp(-realDt / 110.0)
			if p.hyperGlow < 0.005 {
				p.hyperGlow = 0
			}
		} else if realDt >= 100 {
			p.hyperGlow = 0
		}
	}

	// osu!stable HyperDash and normal dash both leave a dense, unmistakable trail (~14-16ms).
	ghostInterval := 16.0
	if p.hyperDash {
		ghostInterval = 14.0
	}
	if (p.dashing || p.hyperDash) && (math.Abs(dx) > 0.05 || p.hyperDash) && (time-p.lastGhostTime)/p.clockRate >= ghostInterval {
		p.ghosts = append(p.ghosts, catcherGhost{x: p.catcherX, facing: p.catcherFacing, hyper: p.hyperDash, time: time})
		if len(p.ghosts) > 24 {
			p.ghosts = p.ghosts[len(p.ghosts)-24:]
		}
		p.lastGhostTime = time
	}

	// Gentle ambient kiai sparkles rising from the catcher while moving during Kiai.
	if p.kiaiActive(time) && math.Abs(dx) > 0.2 && (time-p.lastKiaiSpark)/p.clockRate >= 85.0 {
		p.lastKiaiSpark = time
		p.spawnKiaiSparks(p.catcherX, p.lastCatchColorIdx, false, time, 1)
	}

	p.judgeUpTo(time)
	p.updateHP(realDt)
	p.updateParticles(realDt)
	p.updateSparks(time, realDt)
	if p.strainCalc != nil {
		p.strainCalc.ProcessUpTo(time)
		p.curStars = p.strainCalc.Stars()
	}
}

// UpdateRelaxCursor feeds the Relax (RX) cursor X (0..512 playfield domain) to
// the player; the catcher follows it on the next Update.
func (p *CatchPlayer) UpdateRelaxCursor(x float64) {
	p.relaxCursorActive = true
	p.relaxX = clamp(x, 0, playfieldWidth)
}

// relaxAutoDash is the RX auto-dash: dash whenever any object within the reach
// window is out of plain walking reach from the current catcher X.
func (p *CatchPlayer) relaxAutoDash() bool {
	for i := p.nextIdx; i < len(p.objects); i++ {
		o := p.objects[i]
		if o.Time > p.lastTime+200 {
			break
		}
		if o.Type == ObjBanana {
			continue
		}
		if math.Abs(o.X-p.catcherX) > p.halfCatchWidth {
			return true
		}
	}
	return false
}

// judgeUpTo resolves every object whose time has passed. Catching is purely
// positional: |obj.X - catcherX(obj.Time)| <= halfCatchWidth.
func (p *CatchPlayer) judgeUpTo(time float64) {
	for p.nextIdx < len(p.objects) {
		o := p.objects[p.nextIdx]
		if o.Time > time {
			break
		}

		cx := p.catcherXAt(o.Time)
		caught := false
		if p.relax && p.relaxCursorActive {
			cx = p.catcherX
			caught = math.Abs(o.X-cx) <= p.halfCatchWidth
		} else {
			// osu!stable checks plate catch across a small vertical plate thickness
			// window around o.Time (~±10ms real time, i.e. 1 frame of fall) rather
			// than a zero-width instant, so fast hyperdash edge-catches land cleanly.
			caught = math.Abs(o.X-cx) <= p.halfCatchWidth
			if !caught && !p.isAutoplay && (o.Type == ObjFruit || o.Type == ObjDroplet) {
				halfWin := 4.0 * p.clockRate
				for _, off := range [...]float64{-halfWin, halfWin} {
					tx := p.catcherXAt(o.Time + off)
					if math.Abs(o.X-tx) <= p.halfCatchWidth {
						cx = tx
						caught = true
						break
					}
				}
			}
		}
		o.Judged = true
		o.Caught = caught
		if caught {
			o.CatchTime = o.Time
			o.CatchOffsetX = clamp(o.X-cx, -p.halfCatchWidth*0.85, p.halfCatchWidth*0.85)
			if p.liveAudio {
				multimode.PlayCatchHit(p.bMap, o.Time, o.HitSound, o.Type == ObjDroplet || o.Type == ObjTinyDroplet, int64(o.Index), o.X/playfieldWidth)
			}
		}

		switch o.Type {
		case ObjFruit:
			p.judgeFruit(o, cx, caught)
		case ObjDroplet:
			p.judgeDroplet(o, cx, caught)
		case ObjTinyDroplet:
			if caught {
				p.count50++
				p.score += 10
			} else {
				p.countKatu++
				p.drain(hpMissTiny)
				// PF fails on ANY miss, including tiny droplets.
				if p.mods.Active(difficulty.Perfect) {
					p.failed = true
				}
			}
		case ObjBanana:
			if caught {
				// Note: legacy osu!stable .osr files store completed-combo-end fruits in
				// CountGeki (while osu! web/lazer exports write CountGeki=0). We track
				// caught bananas in countGeki for display only; accuracy, grade, and
				// score are unaffected.
				p.countGeki++
				p.score += 1100
				kiaiNow := p.kiaiActive(o.Time)
				p.pushBeam(o.CatchOffsetX, o.ColorIndex, true, p.combo, kiaiNow, o.Time)
				p.pushPile(o)
				sparkCount := 2
				if kiaiNow {
					sparkCount = 3
				}
				p.spawnKiaiSparks(o.X, o.ColorIndex, true, o.Time, sparkCount)
			}
			// Banana shower end: scatter stacked bananas off the plate.
			if p.nextIdx+1 >= len(p.objects) || p.objects[p.nextIdx+1].Type != ObjBanana {
				p.bananaShowerEnd(o.Time)
			}
		}

		if p.combo > p.maxCombo {
			p.maxCombo = p.combo
		}
		p.nextIdx++
	}
	p.refreshAccuracy()
	if p.mods.Active(difficulty.ScoreV2) {
		p.recomputeScoreV2()
	}
}

func (p *CatchPlayer) judgeFruit(o *CatchObject, cx float64, caught bool) {
	if caught {
		p.count300++
		// osu!stable ScoreV1 Catch combo bonus uses max(0, preCombo - 1).
		comboBonus := float64(p.combo - 1)
		if comboBonus > 0 {
			p.score += 300 + int64(math.Floor(300.0*comboBonus*p.diffMult*p.modScoreMult/25.0))
		} else {
			p.score += 300
		}
		p.combo++
		p.hp = clamp(p.hp+hpCatchFruit, 0, 100)
		p.lastCatchTime = o.Time
		p.lastCatchColorIdx = o.ColorIndex
		kiaiNow := p.kiaiActive(o.Time)
		p.pushBeam(o.CatchOffsetX, o.ColorIndex, false, p.combo, kiaiNow, o.Time)
		if kiaiNow {
			p.spawnKiaiSparks(o.X, o.ColorIndex, false, o.Time, 3)
		}
		p.hyperDash = o.HyperDash
		if o.NewCombo && len(p.pile) > 0 {
			p.dropPile(o.Time, cx, true)
		}
		p.pushPile(o)
		return
	}
	if p.combo >= 20 && p.liveAudio {
		multimode.PlayComboBreak()
	}
	p.countMiss++
	p.combo = 0
	p.hyperDash = false
	p.dropPile(o.Time, cx, false) // caught fruits drop straight off the plate on combo break
	p.drain(hpMissFruit)
	// SD fails on any fruit miss; PF implies SD so it fails too.
	if p.mods.Active(difficulty.SuddenDeath) || p.mods.Active(difficulty.Perfect) {
		p.failed = true
	}
	p.pushPopup(o, "Miss", missColor)
}

func (p *CatchPlayer) judgeDroplet(o *CatchObject, cx float64, caught bool) {
	if caught {
		p.count100++
		p.score += 100
		p.combo++
		p.hp = clamp(p.hp+hpCatchDroplet, 0, 100)
		p.lastCatchTime = o.Time
		p.lastCatchColorIdx = o.ColorIndex
		kiaiNow := p.kiaiActive(o.Time)
		p.pushBeam(o.CatchOffsetX, o.ColorIndex, false, p.combo, kiaiNow, o.Time)
		if kiaiNow {
			p.spawnKiaiSparks(o.X, o.ColorIndex, false, o.Time, 2)
		}
		p.hyperDash = o.HyperDash
		p.pushPile(o)
		return
	}
	if p.combo >= 20 && p.liveAudio {
		multimode.PlayComboBreak()
	}
	p.countMiss++
	p.combo = 0
	p.hyperDash = false
	p.dropPile(o.Time, cx, false)
	p.drain(hpMissDroplet)
	// SD/PF fail on fruit/droplet misses.
	if p.mods.Active(difficulty.SuddenDeath) || p.mods.Active(difficulty.Perfect) {
		p.failed = true
	}
	p.pushPopup(o, "Miss", missColor)
}

func (p *CatchPlayer) drain(amount float64) {
	p.hp = clamp(p.hp-amount, 0, 100)
	// NF never fails at 0 HP.
	if p.hp <= 0 && !p.mods.Active(difficulty.NoFail) {
		p.failed = true
	}
}

// recomputeScoreV2 is the osu!stable ScoreV2 scoring approximation: 1,000,000
// scaled by accuracy with a maxCombo/totalCombo completion factor.
func (p *CatchPlayer) recomputeScoreV2() {
	if p.totalCombo == 0 {
		p.score = 0
		return
	}
	comboFactor := float64(p.maxCombo) / float64(p.totalCombo)
	p.score = int64(math.Round(1000000 * p.acc * (0.9 + 0.1*comboFactor)))
}

func (p *CatchPlayer) pushBeam(offsetX float64, colorIdx int, isBanana bool, combo int64, kiai bool, t float64) {
	p.beams = append(p.beams, catchBeam{offsetX: offsetX, colorIdx: colorIdx, isBanana: isBanana, combo: combo, kiai: kiai, time: t})
	if len(p.beams) > 12 {
		p.beams = p.beams[len(p.beams)-12:]
	}
}

func (p *CatchPlayer) spawnKiaiSparks(x float64, colorIdx int, isBanana bool, t float64, count int) {
	seed := uint32(t*11.0) ^ uint32(p.combo*2654435761)
	for i := 0; i < count; i++ {
		h := seed ^ uint32(i+1)*2246822519
		spread := (float64(h&0x3ff)/511.5 - 1.0)
		vx := spread * (0.06 + (float64((h>>10)&0xff)/255.0)*0.11)
		vy := 0.14 + (float64((h>>18)&0xff)/255.0)*0.18
		p.sparks = append(p.sparks, kiaiSpark{
			x:         clamp(x+spread*p.halfCatchWidth*0.45, 0, playfieldWidth),
			y:         8.0 + float64((h>>8)&0x7),
			vx:        vx,
			vy:        vy,
			rot:       float64(h&0xff) * 0.025,
			vrot:      spread * 0.008,
			size:      10.0 + (float64((h>>24)&0xff)/255.0)*10.0,
			colorIdx:  colorIdx,
			isBanana:  isBanana,
			spawnTime: t,
			life:      420.0 + float64((h>>16)&0x7f)*1.4,
		})
	}
	if len(p.sparks) > kiaiSparkCap {
		p.sparks = p.sparks[len(p.sparks)-kiaiSparkCap:]
	}
}

func (p *CatchPlayer) updateSparks(time, realDt float64) {
	if len(p.sparks) == 0 {
		return
	}
	alive := p.sparks[:0]
	for _, s := range p.sparks {
		age := (time - s.spawnTime) / p.clockRate
		if age < 0 || age > s.life {
			continue
		}
		s.x += s.vx * realDt
		s.y += s.vy * realDt
		s.vy -= 0.00035 * realDt
		s.rot += s.vrot * realDt
		alive = append(alive, s)
	}
	p.sparks = alive
}

// dropPile expels the caught-fruit pile off the plate: explode=true throws
// fruits upward & outward in a parabolic arc (NewCombo), explode=false drops
// them straight down (Miss).
func (p *CatchPlayer) dropPile(t, cx float64, explode bool) {
	for i, o := range p.pile {
		p.spawnParticle(o, t, cx, i, explode)
	}
	p.pile = p.pile[:0]
}

// burstPlate sheds the top fruit of the plate as a single physics particle.
func (p *CatchPlayer) burstPlate(t float64) {
	if len(p.pile) == 0 {
		return
	}
	o := p.pile[len(p.pile)-1]
	p.spawnParticle(o, t, p.catcherX, 0, true)
	p.pile = p.pile[:len(p.pile)-1]
}

// bananaShowerEnd scatters any bananas stacked on the plate (plus leftover shower debris) at time t.
func (p *CatchPlayer) bananaShowerEnd(t float64) {
	kept := p.pile[:0]
	scattered := 0
	for _, o := range p.pile {
		if o.Type == ObjBanana {
			p.spawnParticle(o, t, p.catcherX, scattered, true)
			scattered++
		} else {
			kept = append(kept, o)
		}
	}
	p.pile = kept
	for i := scattered; i < bananaShowerPops; i++ {
		dir := 1.0
		if i%2 == 0 {
			dir = -1.0
		}
		p.particles = append(p.particles, fruitParticle{
			x:         clamp(p.catcherX+dir*float64(i%4)*14.0, 0, playfieldWidth),
			y:         14.0 + float64(i%3)*4.0,
			vx:        dir * (0.14 + 0.03*float64(i%5)),
			vy:        0.30 + 0.06*float64(i%4),
			rot:       float64(i) * 0.45,
			vrot:      dir * (0.007 + 0.0015*float64(i%3)),
			alpha:     1,
			color:     bananaColor,
			fruitType: ObjBanana,
			colorIdx:  i % 3,
			time:      t,
			life:      particleLife,
		})
	}
	p.trimParticles()
	p.spawnKiaiSparks(p.catcherX, 0, true, t, 6)
}

// spawnParticle launches one caught-fruit debris particle from its plate offset.
// explode=true (NewCombo) pops fruits upward and outward in a parabolic arc;
// explode=false (Miss) drops them downward off the plate.
func (p *CatchPlayer) spawnParticle(o *CatchObject, t, cx float64, i int, explode bool) {
	halfW := math.Max(20.0, p.halfCatchWidth)
	rel := clamp(o.CatchOffsetX/halfW, -1.0, 1.0)
	// Deterministic per-fruit jitter in [-1, 1].
	h := uint32(o.Index+1)*2654435761 ^ uint32(i+1)*2246822519
	jitter := float64(h&0xffff)/32767.5 - 1.0

	var vx, vy, vrot, life float64
	if explode {
		// osu!stable NewCombo pile drop: gentle upward hop (~12-20px) with mild
		// outward scatter so the pile detaches cleanly and falls below the plate.
		outDir := rel
		if math.Abs(outDir) < 0.15 {
			if i%2 == 0 {
				outDir = -0.32
			} else {
				outDir = 0.32
			}
		}
		vx = outDir*0.14 + jitter*0.055
		vy = 0.11 + 0.02*float64(i%4) + math.Abs(jitter)*0.045
		vrot = (outDir + jitter*0.4) * 0.006
		life = particleLife
	} else {
		// Combo break: drop straight down off the plate with gentle drift.
		vx = jitter * 0.03
		vy = -0.04
		vrot = jitter * 0.004
		life = 560.0
	}

	p.particles = append(p.particles, fruitParticle{
		x:         cx + o.CatchOffsetX,
		y:         14.0 + o.CatchOffsetY,
		vx:        vx,
		vy:        vy,
		rot:       o.Rotation,
		vrot:      vrot,
		alpha:     1,
		color:     ObjectColors(o.Type),
		fruitType: o.Type,
		colorIdx:  o.ColorIndex,
		hyperDash: o.HyperDash,
		time:      t,
		life:      life,
	})
	p.trimParticles()
	p.spawnKiaiSparks(p.catcherX, 0, true, t, 6)
}

// catchDifficultyMultiplier computes osu!stable ScoreV1 difficulty multiplier.
func catchDifficultyMultiplier(bMap *beatmap.BeatMap) float64 {
	if bMap == nil {
		return 3.0
	}
	drainSec := 1.0
	if len(bMap.HitObjects) >= 2 {
		d := (bMap.HitObjects[len(bMap.HitObjects)-1].GetEndTime() - bMap.HitObjects[0].GetStartTime()) / 1000.0
		if d > 1.0 {
			drainSec = d
		}
	}
	density := clamp(float64(len(bMap.HitObjects))/drainSec*8.0, 0, 16)
	m := math.Round((bMap.Diff.GetHP() + bMap.Diff.GetCS() + bMap.Diff.GetOD() + density) / 38.0 * 5.0)
	if m < 1.0 {
		m = 1.0
	}
	return m
}

// catchScoreModMultiplier computes osu!stable Catch ScoreV1 mod score multiplier.
func catchScoreModMultiplier(mods difficulty.Modifier) float64 {
	m := 1.0
	if mods.Active(difficulty.Easy) {
		m *= 0.50
	}
	if mods.Active(difficulty.NoFail) {
		m *= 0.50
	}
	if mods.Active(difficulty.HalfTime) {
		m *= 0.30
	}
	if mods.Active(difficulty.HardRock) {
		m *= 1.12
	}
	if mods.Active(difficulty.DoubleTime) || mods.Active(difficulty.Nightcore) {
		m *= 1.06
	}
	if mods.Active(difficulty.Hidden) {
		m *= 1.06
	}
	if mods.Active(difficulty.Flashlight) {
		m *= 1.12
	}
	return m
}

func (p *CatchPlayer) trimParticles() {
	if len(p.particles) > particleCap {
		p.particles = p.particles[len(p.particles)-particleCap:]
	}
}

// updateParticles integrates the fruit debris physics: gravity (pulling down,
// i.e. decreasing y), rotation and alpha fade over life.
func (p *CatchPlayer) updateParticles(dt float64) {
	alive := p.particles[:0]
	for _, pt := range p.particles {
		age := (p.lastTime - pt.time) / p.clockRate
		if age > pt.life {
			continue
		}
		pt.x += pt.vx * dt
		pt.y += pt.vy * dt
		pt.vy -= particleGravity * dt
		pt.rot += pt.vrot * dt
		pt.alpha = clamp(1.0-age/pt.life, 0, 1)
		alive = append(alive, pt)
	}
	p.particles = alive
}

// refreshAccuracy is the stable Catch accuracy formula.
func (p *CatchPlayer) refreshAccuracy() {
	num := p.count300 + p.count100 + p.count50
	den := num + p.countKatu + p.countMiss
	if den == 0 {
		p.acc = 1.0
		return
	}
	p.acc = float64(num) / float64(den)
}

func (p *CatchPlayer) updateHP(dt float64) {
	// Passive osu!stable HP drain during active gameplay (no artificial regen).
	if !p.isAutoplay && p.nextIdx > 0 && p.nextIdx < len(p.objects) && dt > 0 {
		hpRate := 5.0
		if p.bMap != nil && p.bMap.Diff != nil {
			hpRate = p.bMap.Diff.GetHP()
			if p.mods.Active(difficulty.HardRock) {
				hpRate = math.Min(10.0, hpRate*1.4)
			} else if p.mods.Active(difficulty.Easy) {
				hpRate *= 0.5
			}
		}
		// Gentle passive drain (~0.2..1.5 HP/sec depending on HP Drain Rate).
		drainPerSec := 0.15 + hpRate*0.13
		p.drain(drainPerSec * (dt / 1000.0))
	}

	alive := p.popups[:0]
	for _, pop := range p.popups {
		if (p.lastTime-pop.time)/p.clockRate < popupLife {
			alive = append(alive, pop)
		}
	}
	p.popups = alive
}

func (p *CatchPlayer) pushPile(o *CatchObject) {
	// Stack compact (~0.52x) caught fruits naturally upward on the plate (capped at 26 osu! px).
	y := 0.0
	for _, ex := range p.pile {
		if math.Abs(ex.CatchOffsetX-o.CatchOffsetX) < 12.0 {
			if nextY := ex.CatchOffsetY + 4.5; nextY > y {
				y = nextY
			}
		}
	}
	o.CatchOffsetY = clamp(y, 0, 26.0)
	p.pile = append(p.pile, o)
	if len(p.pile) > pileLimit {
		p.pile = p.pile[1:]
	}
}

func (p *CatchPlayer) pushPopup(o *CatchObject, text string, c interface{}) {
	if len(p.popups) > 16 {
		p.popups = p.popups[1:]
	}
	p.popups = append(p.popups, popup{time: o.Time, text: text, x: o.X, col: c})
}

func catchSilverMods(mods difficulty.Modifier) bool {
	return mods.Active(difficulty.Hidden) || mods.Active(difficulty.Flashlight)
}

// GetHUDState snapshots the HUD-relevant state.
func (p *CatchPlayer) GetHUDState() multimode.HUDState {
	// Live PP: 0 until the first object is judged, then grows progressively
	// with the real CatchStarCalculator so Live PP at map end == Results PP.
	judged := p.count300 + p.count100 + p.count50 + p.countKatu + p.countMiss
	pp := 0.0
	if judged > 0 {
		elapsedCombo := p.count300 + p.count100 + p.countMiss
		if elapsedCombo <= 0 {
			elapsedCombo = 1
		}
		starsNow := p.curStars
		if p.nextIdx >= len(p.objects) {
			starsNow = p.stars
			elapsedCombo = p.totalCombo
		}
		if starsNow <= 0 {
			starsNow = p.stars
		}
		pp = multimode.CalculateCatchPP(starsNow, p.ar, p.acc, p.maxCombo, elapsedCombo, p.countMiss, p.mods)
	}

	return multimode.HUDState{
		Mode:       multimode.ModeCatch,
		Score:      p.score,
		Combo:      p.combo,
		MaxCombo:   p.maxCombo,
		Accuracy:   p.acc,
		HP:         p.hp / 100,
		PP:         pp,
		SSPP:       p.ssPP,
		Stars:      p.stars,
		Grade:        multimode.GradeFromCounts(multimode.ModeCatch, p.count300, p.countGeki, p.count100, p.countKatu, p.count50, p.countMiss, p.acc, catchSilverMods(p.mods)),
		PerfectCombo: p.countMiss == 0 && p.countKatu == 0 && p.maxCombo > 0,
		Count300:   p.count300,
		Count100:   p.count100,
		Count50:    p.count50,
		CountMiss:  p.countMiss,
		CountGeki:  p.countGeki,
		CountKatu:  p.countKatu,
		PlayerName: p.playerName,
		ScoreTime:  p.scoreTime,
		Mods:       p.mods,
		Failed:     p.failed,
		IsAutoplay: p.isAutoplay,
		KeyLabels:  []string{"L", "R", "D"},
		KeyStates:  []bool{p.movingLeft, p.movingRight, p.dashing || p.hyperDash},
	}
}

// GetStrainPeaks returns chronological 750ms strain peaks for StrainGraph.
func (p *CatchPlayer) GetStrainPeaks() []float64 {
	return p.strainPeaks
}

func (p *CatchPlayer) IsFailed() bool { return p.failed }

// Reset restores the player to its starting state (a backward seek needs this).
func (p *CatchPlayer) Reset() {
	for i := range p.objects {
		p.objects[i].Judged = false
		p.objects[i].Caught = false
		p.objects[i].CatchTime = 0
		p.objects[i].CatchOffsetX = 0
		p.objects[i].CatchOffsetY = 0
	}
	p.nextIdx = 0
	p.score, p.combo, p.maxCombo = 0, 0, 0
	p.count300, p.count100, p.count50 = 0, 0, 0
	p.countMiss, p.countGeki, p.countKatu = 0, 0, 0
	p.acc = 1.0
	p.hp = 100
	p.failed = false
	p.catcherX = playfieldWidth / 2
	p.autoX = playfieldWidth / 2
	p.catcherFacing = 1
	p.dashing, p.hyperDash = false, false
	p.pile = p.pile[:0]
	p.popups = p.popups[:0]
	p.beams = p.beams[:0]
	p.particles = p.particles[:0]
	p.sparks = p.sparks[:0]
	p.ghosts = p.ghosts[:0]
	p.catcherVx = 0
	p.pileSway = 0
	p.catcherTilt = 0
	p.hyperGlow = 0
	p.lastKiaiSpark = -1e9
	p.relaxX = playfieldWidth / 2
	p.relaxCursorActive = false
	p.lastCatchTime = -1e9
	p.lastCatchColorIdx = 0
	p.comboText = ""
	p.comboTextVal = -1
	p.lastGhostTime = -1e9
	p.lastTime = 0
	p.curStars = 0
	if p.strainCalc != nil {
		p.strainCalc.Reset()
	}
}

var (
	fruitColor   = color2.NewIRGBA(255, 200, 40, 255)
	dropletColor = color2.NewIRGBA(120, 200, 255, 255)
	tinyColor    = color2.NewIRGBA(255, 120, 120, 200)
	bananaColor  = color2.NewIRGBA(255, 240, 90, 255)
	catcherColor = color2.NewIRGBA(120, 220, 160, 255)
	missColor    = color2.NewIRGBA(255, 90, 90, 255)
)

// ObjectColors returns the display colour used for a catch object type.
func ObjectColors(t CatchObjectType) interface{} {
	switch t {
	case ObjFruit:
		return fruitColor
	case ObjDroplet:
		return dropletColor
	case ObjTinyDroplet:
		return tinyColor
	default:
		return bananaColor
	}
}

// CatcherColor is the plate colour used by renderers.
func CatcherColor() interface{} { return catcherColor }
