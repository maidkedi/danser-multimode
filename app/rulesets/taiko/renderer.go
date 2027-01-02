package taiko

import (
	"math"
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/rulesets/multimode"
	"github.com/wieku/danser-go/app/settings"
	"github.com/wieku/danser-go/app/skin"
	"github.com/wieku/danser-go/framework/graphics/batch"
	color2 "github.com/wieku/danser-go/framework/math/color"
	"github.com/wieku/danser-go/framework/math/vector"
)

var _ multimode.ModePlayer = (*TaikoPlayer)(nil)

const (
	flyDuration    = 360.0 // osu!stable parabolic arc to HP bar tip (ms)
	hitBurstTime   = 200.0 // osu!stable drum flash (100ms hold + 100ms fade)
	swellClearFade = 280.0
	popupFade      = 350.0 // osu!stable judgement total duration (ms)
	popupRise      = 0.008
	popupPop       = 80.0
	flRadius       = 0.45
	drumInnerRatio = 0.62
	drumOuterRatio = 1.55
)

var (
	colTrackFill  = color2.NewRGBA(0.05, 0.05, 0.07, 0.55)
	colTrackLight = color2.NewRGBA(0.13, 0.13, 0.17, 0.5)
	colBorder     = color2.NewRGBA(0.85, 0.87, 0.92, 0.75)
	colBar        = color2.NewRGBA(0.85, 0.87, 0.92, 0.35)
	colBarMajor   = color2.NewRGBA(0.9, 0.92, 0.96, 0.6)
	colDon        = color2.NewRGBA(0.93, 0.24, 0.16, 1)
	colKat        = color2.NewRGBA(0.31, 0.63, 0.83, 1)
	colDonFlash   = color2.NewRGBA(1, 0.45, 0.35, 1)
	colKatFlash   = color2.NewRGBA(0.55, 0.9, 1, 1)
	colSwell      = color2.NewRGBA(0.95, 0.8, 0.24, 1)
	colSwellLight = color2.NewRGBA(0.99, 0.9, 0.55, 1)
	colRoll       = color2.NewRGBA(0.97, 0.74, 0.15, 1)
	colWhite      = color2.NewRGBA(1, 1, 1, 1)
	colBlack      = color2.NewRGBA(0, 0, 0, 1)
	colKiaiGlow   = color2.NewRGBA(0.95, 0.72, 0.2, 1)
)

// Draw renders the osu!stable Taiko playfield (conveyor, drum, receptor,
// barlines, notes, flying notes, popups) for the given song time.
func (p *TaikoPlayer) Draw(b *batch.QuadBatch, camera mgl32.Mat4, width, height float64, time float64, alpha float64) {
	b.Begin()
	b.SetCamera(camera)
	defer b.End()

	if width <= 0 || height <= 0 || alpha <= 0.001 {
		return
	}

	pfScale := 1.0
	speedMult := 1.0
	kiaiFlash := true
	showBarlines := true
	showHitArcs := true
	showDrumCombo := true
	showPippidon := true

	if settings.Gameplay.Taiko != nil {
		if settings.Gameplay.Taiko.PlayfieldScale > 0 {
			pfScale = settings.Gameplay.Taiko.PlayfieldScale
		}
		if settings.Gameplay.Taiko.ScrollSpeedMultiplier > 0 {
			speedMult = settings.Gameplay.Taiko.ScrollSpeedMultiplier
		}
		kiaiFlash = settings.Gameplay.Taiko.ShowKiaiFlash
		showBarlines = settings.Gameplay.Taiko.ShowBarlines
		showHitArcs = settings.Gameplay.Taiko.ShowHitArcs
		showDrumCombo = settings.Gameplay.Taiko.ShowDrumCombo
		showPippidon = settings.Gameplay.Taiko.ShowPippidon
	}

	// osu!stable Taiko HardRock increases scroll velocity by 4/3x.
	if p.mods.Active(difficulty.HardRock) {
		speedMult *= 4.0 / 3.0
	}

	// osu!stable Taiko places the conveyor centered at ~196/480 (~41% height).
	trackY := height * 0.41
	trackH := height * 0.235 * pfScale
	barSplit := trackH * 0.90
	if lw, lh, ok := multimode.GetSkinTextureSize("taiko-bar-left"); ok && lh > 0 {
		barSplit = trackH * (lw / lh)
	}
	drumX := barSplit * 0.5
	receptorX := barSplit + trackH*0.48
	baseRadius := trackH * 0.285

	scrollScale := speedMult * (height / 480.0)

	drawTaikoTopBanner(b, width, trackY, trackH, time, alpha, p)
	if showPippidon {
		drawClearFlower(b, barSplit, trackY, trackH, time, alpha, p)
		drawPippidon(b, barSplit, trackY, trackH, time, alpha, p)
	}
	drawTrack(b, width, barSplit, trackY, trackH, alpha)
	drawKiaiGlow(b, width, barSplit, trackY, trackH, time, alpha, kiaiFlash, p)
	// osu!stable Taiko z-order: barlines scroll BEHIND the receptor circle and
	// conveyor notes — draw them before drawReceptor/drawNotes.
	if showBarlines {
		drawBarlines(b, p, time, scrollScale, barSplit, trackY, trackH, width, receptorX, alpha)
	}
	drawReceptor(b, receptorX, trackY, baseRadius, p, time, alpha, kiaiFlash)
	drawNotes(b, p, time, scrollScale, barSplit, receptorX, trackY, baseRadius, width, alpha)
	drawDrum(b, barSplit, drumX, trackY, trackH, baseRadius, p, time, alpha)
	if showDrumCombo {
		drawCombo(b, drumX, trackY, trackH, time, alpha, p)
	}
	drawSparks(b, p, receptorX, trackY, trackH, time, alpha)
	if showHitArcs {
		drawFlyingNotes(b, p, receptorX, trackY, baseRadius, width, height, time, alpha)
	}
	drawFL(b, width, height, receptorX, alpha, p.combo, p.mods)
	drawActiveSwells(b, p, time, width, height, alpha)
	drawPopups(b, p, time, receptorX, trackY, trackH, alpha)
}

// pippidonState returns the osu!stable Pippidon animation prefix:
// fail > kiai > clear (hp >= 0.8) > idle.
func pippidonState(failed, kiai bool, hp float64) string {
	switch {
	case failed:
		return "pippidonfail"
	case kiai:
		return "pippidonkiai"
	case hp >= 0.8:
		return "pippidonclear"
	default:
		return "pippidonidle"
	}
}

// isComboMilestone reports whether combo hits an osu!stable Taiko celebration
// milestone (50, 100, 200, 300, ...).
func isComboMilestone(combo int64) bool {
	return combo == 50 || (combo >= 100 && combo%100 == 0)
}

// beatPulseAt returns a smooth beat-synced [0..1] pulse (1 on downbeat,
// quadratically decaying across the beat) aligned to the active timing point.
func beatPulseAt(p *TaikoPlayer, time float64) float64 {
	if p.bMap == nil || p.bMap.Timings == nil || !p.bMap.Timings.HasPoints() {
		return 0.5
	}
	pt := p.bMap.Timings.GetPointAt(time)
	bl := pt.GetBaseBeatLength()
	if bl <= 0 {
		return 0.5
	}
	phase := math.Mod(time-pt.Time, bl) / bl
	if phase < 0 {
		phase += 1.0
	}
	u := 1.0 - phase
	return u * u
}

// drawTaikoTopBanner renders the scrolling osu!stable upper playfield strip
// (taiko-slider / taiko-slider-fail) directly above the conveyor, brightening
// with a smooth beat-synced pulse during Kiai.
func drawTaikoTopBanner(b *batch.QuadBatch, width, trackY, trackH, time, alpha float64, p *TaikoPlayer) {
	texName := "taiko-slider"
	if p.failed && skin.GetTexture("taiko-slider-fail") != nil {
		texName = "taiko-slider-fail"
	}
	rg := skin.GetTexture(texName)
	if rg == nil || rg.Width <= 2 || rg.Height <= 2 {
		return
	}

	bannerH := trackH * 0.78
	tileW := bannerH * (float64(rg.Width) / float64(rg.Height))
	if tileW <= 1 {
		return
	}
	topY := trackY - trackH*0.5 - bannerH
	clockRate := multimode.ClockRate(p.mods)
	scrollPx := math.Mod(math.Max(0, (time/clockRate)*0.045*(bannerH/100.0)), tileW)
	bannerAlpha := alpha * 0.72
	if p.isKiaiAt(time) {
		bannerAlpha = alpha * (0.86 + 0.12*beatPulseAt(p, time))
	}
	col := shade(colWhite, bannerAlpha)
	for x := -scrollPx; x < width+tileW; x += tileW {
		multimode.DrawSkinTextureFlipped(b, rg, x, topY, tileW+1.0, bannerH, false, false, col)
	}
}

// drawClearFlower renders the osu!stable Taiko clear flower (taiko-flower-clear /
// taiko-flower-group) blooming above the left track edge when HP >= 80%.
func drawClearFlower(b *batch.QuadBatch, barSplit, trackY, trackH, time, alpha float64, p *TaikoPlayer) {
	rg := skin.GetTexture("taiko-flower-clear")
	if rg == nil || rg.Width <= 2 || rg.Height <= 2 {
		rg = skin.GetTexture("taiko-flower-group")
	}
	if rg == nil || rg.Width <= 2 || rg.Height <= 2 {
		return
	}

	clockRate := multimode.ClockRate(p.mods)
	age := (time - p.clearToggleTime) / clockRate
	var scale, visAlpha float64
	if p.wasClear {
		if age < 0 {
			age = 0
		}
		if age < 260.0 {
			t := age / 260.0
			// EaseOutBack bloom pop.
			u := 1.0 - t
			scale = 1.0 - u*u*u + 0.14*math.Sin(t*math.Pi)
			visAlpha = math.Min(1.0, t*1.6)
		} else {
			scale = 1.0
			visAlpha = 1.0
		}
	} else {
		if age < 0 || age >= 200.0 || p.clearToggleTime <= noDrumFlash+1 {
			return
		}
		t := age / 200.0
		scale = 1.0 - 0.35*t
		visAlpha = 1.0 - t
	}

	// Subtle beat-synced pulse while bloomed.
	if p.bMap != nil && p.bMap.Timings != nil && p.bMap.Timings.HasPoints() {
		if bl := p.bMap.Timings.GetPointAt(time).GetBaseBeatLength(); bl > 0 {
			phase := math.Mod(math.Max(0, time), bl) / bl
			scale *= 1.0 + 0.04*(1.0-phase)
		}
	}

	flowerH := trackH * 0.72 * scale
	flowerW := flowerH * (float64(rg.Width) / float64(rg.Height))
	cx := barSplit * 0.92
	cy := trackY - trackH*0.5 - flowerH*0.36
	multimode.DrawSkinTextureFlipped(b, rg, cx-flowerW/2, cy-flowerH/2, flowerW, flowerH, false, false, shade(colWhite, alpha*visAlpha))
}

// drawPippidon renders the animated Taiko mascot above the left drum when the
// active skin (or osu-default fallback) supplies pippidon{idle,kiai,clear,fail} frames.
func drawPippidon(b *batch.QuadBatch, barSplit, trackY, trackH, time, alpha float64, p *TaikoPlayer) {
	name := pippidonState(p.failed, p.isKiaiAt(time), p.hp)

	// osu!stable names Pippidon frames without a hyphen (pippidonidle0.png, etc.).
	frames := skin.GetFrames(name, false)
	if len(frames) == 0 {
		frames = skin.GetFrames(name, true)
	}
	if len(frames) == 0 && name != "pippidonidle" {
		frames = skin.GetFrames("pippidonidle", false)
		if len(frames) == 0 {
			frames = skin.GetFrames("pippidonidle", true)
		}
	}
	if len(frames) == 0 {
		return
	}

	// Beat-synced osu!stable Pippidon cadence: 1 beat per 2 frames in idle/kiai,
	// brisker full-cycle bounce in clear, slower in fail.
	beatLen := 480.0
	if p.bMap != nil && p.bMap.Timings != nil && p.bMap.Timings.HasPoints() {
		if bl := p.bMap.Timings.GetPointAt(time).GetBaseBeatLength(); bl > 0 {
			beatLen = math.Max(180.0, math.Min(1000.0, bl))
		}
	}
	frameMs := beatLen * 0.5
	switch name {
	case "pippidonclear":
		frameMs = math.Max(45.0, beatLen/float64(len(frames)))
	case "pippidonkiai":
		frameMs = math.Max(70.0, beatLen*0.35)
	case "pippidonfail":
		frameMs = math.Max(120.0, beatLen*0.65)
	}
	if info := skin.GetInfo(); info != nil && info.AnimationFramerate > 0 {
		frameMs = 1000.0 / info.AnimationFramerate
	}

	idx := int(math.Max(0, time)/frameMs) % len(frames)
	rg := frames[idx]
	if rg == nil || rg.Width <= 2 || rg.Height <= 2 {
		return
	}

	// Subtle beat bounce on kiai/clear matching osu!stable's lively mascot hop.
	bounceY := 0.0
	if name == "pippidonkiai" || name == "pippidonclear" {
		phase := math.Mod(math.Max(0, time), beatLen) / beatLen
		bounceY = trackH * 0.06 * math.Sin(phase*math.Pi)
	}

	mascotH := trackH * 0.96
	mascotW := mascotH * (float64(rg.Width) / float64(rg.Height))
	cx := barSplit * 0.52
	cy := trackY - trackH*0.5 - mascotH*0.44 - bounceY
	multimode.DrawSkinTextureFlipped(b, rg, cx-mascotW/2, cy-mascotH/2, mascotW, mascotH, false, false, shade(colWhite, alpha))
}

// drawSparks renders additive star/spark particles from Kiai, Big Note and Drumroll hits.
func drawSparks(b *batch.QuadBatch, p *TaikoPlayer, receptorX, trackY, trackH, time, alpha float64) {
	if len(p.sparks) == 0 {
		return
	}
	clockRate := multimode.ClockRate(p.mods)
	texName := "star2"
	if skin.GetTexture(texName) == nil {
		texName = "star"
	}
	hasTex := skin.GetTexture(texName) != nil

	b.SetAdditive(true)
	defer b.SetAdditive(false)
	for _, s := range p.sparks {
		age := (time - s.spawnTime) / clockRate
		if age < 0 || age > s.life {
			continue
		}
		t := age / s.life
		fade := alpha * (1.0 - t) * (1.0 - t*0.35)
		if fade <= 0.005 {
			continue
		}
		px := receptorX + s.x*trackH
		py := trackY + s.y*trackH
		sz := s.size * trackH * (1.0 - 0.35*t)
		col := shade(s.col, fade)
		if hasTex {
			multimode.DrawSkinTextureRot(b, texName, px, py, sz, sz, s.rot, col)
		} else {
			multimode.DrawCircle(b, px, py, sz*0.35, col)
		}
	}
}

// drawKiaiGlow lays a smooth beat-pulsed glow over the conveyor during kiai.
func drawKiaiGlow(b *batch.QuadBatch, width, barSplit, trackY, trackH, time, alpha float64, kiaiFlash bool, p *TaikoPlayer) {
	if !kiaiFlash || !p.isKiaiAt(time) {
		return
	}

	pulse := beatPulseAt(p, time)
	top := trackY - trackH/2
	b.SetAdditive(true)
	defer b.SetAdditive(false)
	if multimode.DrawSkinTextureRect(b, "taiko-bar-right-glow", barSplit, top, width-barSplit, trackH, shade(colWhite, alpha*(0.36+0.30*pulse))) {
		return
	}
	multimode.DrawRect(b, barSplit, top, width-barSplit, trackH, shade(colKiaiGlow, alpha*(0.11+0.09*pulse)))
}

// drawCombo renders the combo counter inside the left drum, preferring skin fonts.
// The batch transform and colour are always reset first so the counter is never
// faded by whatever the previous draw call left behind.
func drawCombo(b *batch.QuadBatch, drumX, trackY, trackH, time, alpha float64, p *TaikoPlayer) {
	if p.combo <= 0 {
		return
	}

	f := skin.GetFont("score")
	if f == nil {
		f = skin.GetFont("combo")
	}

	text := strconv.FormatInt(p.combo, 10)
	size := trackH * 0.26
	clockRate := multimode.ClockRate(p.mods)
	if age := (time - p.lastHitTime) / clockRate; age >= 0 && age < 90.0 {
		size *= 1.0 + 0.14*(1.0-age/90.0)
	}

	milestoneT := -1.0
	if mAge := (time - p.comboMilestoneTime) / clockRate; mAge >= 0 && mAge < 320.0 {
		milestoneT = mAge / 320.0
		u := 1.0 - milestoneT
		size *= 1.0 + 0.24*u*u
	}

	b.ResetTransform()

	if f != nil {
		if milestoneT >= 0 {
			u := 1.0 - milestoneT
			echoSize := size * (1.0 + 0.35*milestoneT)
			b.SetAdditive(true)
			b.ResetTransform()
			b.SetColorM(color2.NewL(1))
			f.DrawOriginRotationColor(b, drumX, trackY, vector.Centre, echoSize, 0, false, shade(colKiaiGlow, alpha*0.55*u*u), text)
			b.SetAdditive(false)
		}
		b.ResetTransform()
		b.SetColorM(color2.NewL(1))
		f.DrawOriginRotationColor(b, drumX+2, trackY+2, vector.Centre, size, 0, false, shade(colBlack, alpha*0.65), text)
		b.ResetTransform()
		b.SetColorM(color2.NewL(1))
		f.DrawOriginRotationColor(b, drumX, trackY, vector.Centre, size, 0, false, shade(colWhite, alpha), text)
		return
	}

	if milestoneT >= 0 {
		u := 1.0 - milestoneT
		b.SetAdditive(true)
		multimode.DrawTextCentered(b, text, drumX, trackY, size*(1.0+0.35*milestoneT), shade(colKiaiGlow, alpha*0.55*u*u))
		b.SetAdditive(false)
	}
	multimode.DrawTextCentered(b, text, drumX+2, trackY+2, size, shade(colBlack, alpha*0.65))
	multimode.DrawTextCentered(b, text, drumX, trackY, size, shade(colWhite, alpha))
}

// shade applies an extra alpha multiplier to a colour.
func shade(col color2.Color, alpha float64) color2.Color {
	a := float32(alpha) * col.A
	if a < 0 {
		a = 0
	}
	if a > 1 {
		a = 1
	}
	return color2.NewRGBA(col.R, col.G, col.B, a)
}

// drawTrack renders the scrolling conveyor right of the drum panel.
func drawTrack(b *batch.QuadBatch, width, barSplit, trackY, trackH, alpha float64) {
	top := trackY - trackH/2

	if multimode.DrawSkinTextureRect(b, "taiko-bar-right", barSplit, top, width-barSplit, trackH, shade(colWhite, alpha)) {
		return
	}

	multimode.DrawRect(b, barSplit, top, width-barSplit, trackH*0.5, shade(colTrackLight, alpha))
	multimode.DrawRect(b, barSplit, trackY, width-barSplit, trackH*0.5, shade(colTrackFill, alpha))
	multimode.DrawLine(b, barSplit, top, width, top, 2, shade(colBorder, alpha))
	multimode.DrawLine(b, barSplit, trackY+trackH/2, width, trackY+trackH/2, 2, shade(colBorder, alpha))
}

// drawDrum renders the left drum panel (drawn above notes so passing notes
// vanish cleanly behind the drum) and flashes exact left/right half overlays.
func drawDrum(b *batch.QuadBatch, barSplit, drumX, trackY, trackH, radius float64, p *TaikoPlayer, time, alpha float64) {
	top := trackY - trackH/2
	hasBarLeft := multimode.DrawSkinTextureRect(b, "taiko-bar-left", 0, top, barSplit, trackH, shade(colWhite, alpha))
	if !hasBarLeft {
		multimode.DrawRect(b, 0, top, barSplit, trackH, shade(color2.NewRGBA(0.10, 0.14, 0.22, 0.96), alpha))
		multimode.DrawLine(b, 0, top, barSplit, top, 2, shade(colBorder, alpha))
		multimode.DrawLine(b, 0, trackY+trackH/2, barSplit, trackY+trackH/2, 2, shade(colBorder, alpha))
	}

	clockRate := multimode.ClockRate(p.mods)
	lDonAge := (time - p.leftDonTime) / clockRate
	rDonAge := (time - p.rightDonTime) / clockRate
	lKatAge := (time - p.leftKatTime) / clockRate
	rKatAge := (time - p.rightKatTime) / clockRate
	lDon := lDonAge >= 0 && lDonAge <= hitBurstTime
	rDon := rDonAge >= 0 && rDonAge <= hitBurstTime
	lKat := lKatAge >= 0 && lKatAge <= hitBurstTime
	rKat := rKatAge >= 0 && rKatAge <= hitBurstTime

	drumFlashAlpha := func(age float64) float64 {
		// osu!stable drum half-flash: 100ms full hold + 100ms linear fade.
		if age <= 100.0 {
			return alpha
		}
		return alpha * math.Max(0, 1.0-(age-100.0)/100.0)
	}
	if hasBarLeft {
		// In osu!stable, taiko-drum-outer is the RIGHT rim half (flipX=true for
		// left Kat, false for right Kat) and taiko-drum-inner is the LEFT center
		// half (flipX=false for left Don, true for right Don). Anchor both halves
		// flush against the vertical center seam (drumX) so custom aspect ratios
		// never leave a seam gap.
		if lKat {
			drawDrumHalf(b, "taiko-drum-outer", drumX, top, trackH, true, true, shade(colWhite, drumFlashAlpha(lKatAge)))
		}
		if rKat {
			drawDrumHalf(b, "taiko-drum-outer", drumX, top, trackH, false, false, shade(colWhite, drumFlashAlpha(rKatAge)))
		}
		if lDon {
			drawDrumHalf(b, "taiko-drum-inner", drumX, top, trackH, true, false, shade(colWhite, drumFlashAlpha(lDonAge)))
		}
		if rDon {
			drawDrumHalf(b, "taiko-drum-inner", drumX, top, trackH, false, true, shade(colWhite, drumFlashAlpha(rDonAge)))
		}
		drawComboMilestoneFlash(b, drumX, trackY, radius, time, clockRate, alpha, p)
		return
	}

	outer := radius * drumOuterRatio
	inner := radius * 1.05
	donHit := lDon || rDon
	katHit := lKat || rKat

	multimode.DrawCircle(b, drumX, trackY, outer, shade(color2.NewRGBA(0.95, 0.92, 0.85, 1), alpha*0.95))

	outerRing := color2.NewRGBA(0.75, 0.72, 0.65, 1)
	if katHit {
		outerRing = colKatFlash
	}
	multimode.DrawRing(b, drumX, trackY, outer, 4, shade(outerRing, alpha))

	innerCol := color2.NewRGBA(0.88, 0.85, 0.78, 1)
	innerAlpha := alpha * 0.5
	if donHit {
		innerCol = colDonFlash
		innerAlpha = alpha * 0.85
	}
	multimode.DrawCircle(b, drumX, trackY, inner, shade(innerCol, innerAlpha))
	multimode.DrawRing(b, drumX, trackY, inner*drumInnerRatio, 2.5, shade(colWhite, alpha*0.6))
	drawComboMilestoneFlash(b, drumX, trackY, radius, time, clockRate, alpha, p)
}

// drawComboMilestoneFlash renders a subtle expanding golden celebration flash
// over the drum when hitting 50/100/200/... combo milestones.
func drawComboMilestoneFlash(b *batch.QuadBatch, drumX, trackY, radius, time, clockRate, alpha float64, p *TaikoPlayer) {
	mAge := (time - p.comboMilestoneTime) / clockRate
	if mAge < 0 || mAge >= 420.0 {
		return
	}
	t := mAge / 420.0
	ease := 1.0 - (1.0-t)*(1.0-t)
	fade := alpha * 0.72 * (1.0 - t) * (1.0 - t)
	if fade <= 0.005 {
		return
	}

	b.SetAdditive(true)
	defer b.SetAdditive(false)
	glowD := radius * 2.0 * (1.05 + 0.95*ease)
	ringD := radius * 2.0 * (1.0 + 0.65*ease)
	drewTex := multimode.DrawSkinTexture(b, "taiko-glow", drumX, trackY, glowD, glowD, shade(colKiaiGlow, fade))
	if multimode.DrawSkinTexture(b, "taikohitcircleoverlay", drumX, trackY, ringD, ringD, shade(colWhite, fade*0.75)) {
		drewTex = true
	}
	if !drewTex {
		multimode.DrawRing(b, drumX, trackY, glowD*0.46, 4.0*(1.0-t), shade(colKiaiGlow, fade))
	}
}

// drawDrumHalf renders a half-drum flash texture flush against seamX (left side
// ends at seamX, right side starts at seamX) preserving native aspect ratio.
func drawDrumHalf(b *batch.QuadBatch, name string, seamX, top, trackH float64, onLeft, flipX bool, col color2.Color) {
	rg := skin.GetTexture(name)
	if rg == nil || rg.Width <= 0 || rg.Height <= 0 {
		return
	}
	w := trackH * (float64(rg.Width) / float64(rg.Height))
	x := seamX
	if onLeft {
		x = seamX - w
	}
	multimode.DrawSkinTextureFlipped(b, rg, x, top, w, trackH, flipX, false, col)
}

// drawReceptor renders the osu!stable hit zone (translucent taikohitcircle +
// overlay) with subtle hit recoil, Kiai receptor aura, smooth additive big-note
// shockwaves, and layered skin-texture hit explosions.
func drawReceptor(b *batch.QuadBatch, receptorX, trackY, radius float64, p *TaikoPlayer, time, alpha float64, kiaiFlash bool) {
	clockRate := multimode.ClockRate(p.mods)

	// Kiai beat-pulsed golden receptor aura behind the hit zone.
	if kiaiFlash && p.isKiaiAt(time) {
		kp := beatPulseAt(p, time)
		auraSize := radius * 2.0 * (1.28 + 0.14*kp)
		b.SetAdditive(true)
		if !multimode.DrawSkinTexture(b, "taiko-glow", receptorX, trackY, auraSize, auraSize, shade(colKiaiGlow, alpha*(0.32+0.26*kp))) {
			multimode.DrawCircle(b, receptorX, trackY, auraSize*0.42, shade(colKiaiGlow, alpha*(0.16+0.12*kp)))
		}
		b.SetAdditive(false)
	}

	lastDon := maxTime(p.leftDonTime, p.rightDonTime)
	lastKat := maxTime(p.leftKatTime, p.rightKatTime)
	lastHit := maxTime(lastDon, lastKat)
	age := (time - lastHit) / clockRate

	bigDoubleAge := (time - p.bigDoubleHitTime) / clockRate
	bigSingleAge := (time - p.lastBigHitTime) / clockRate

	// Subtle receptor hit recoil (punchier on Big Note hits).
	recoil := 1.0
	if age >= 0 && age < 110.0 {
		u := 1.0 - age/110.0
		amp := 0.085
		if (bigDoubleAge >= 0 && bigDoubleAge < 110.0) || (bigSingleAge >= 0 && bigSingleAge < 110.0) {
			amp = 0.14
		}
		recoil = 1.0 + amp*u*u
	}

	recSize := radius * 2.0 * recoil
	hasCircle := multimode.DrawSkinTexture(b, "taikohitcircle", receptorX, trackY, recSize, recSize, shade(colWhite, alpha*0.28))
	if hasCircle {
		multimode.DrawSkinTexture(b, "taikohitcircleoverlay", receptorX, trackY, recSize, recSize, shade(colWhite, alpha*0.55))
	} else {
		multimode.DrawCircle(b, receptorX, trackY, radius*recoil, shade(colWhite, alpha*0.14))
		multimode.DrawRing(b, receptorX, trackY, radius*1.12*recoil, 3.0, shade(colWhite, alpha*0.75))
	}

	// Big Note shockwave: smooth additive skin-texture burst (double-hit stronger than single).
	if bigDoubleAge >= 0 && bigDoubleAge < 240.0 {
		bt := bigDoubleAge / 240.0
		bease := 1.0 - (1.0-bt)*(1.0-bt)
		ringCol := colDonFlash
		if p.lastBigIsKat {
			ringCol = colKatFlash
		}
		bFade := alpha * 0.85 * (1.0 - bt) * (1.0 - bt*0.4)
		b.SetAdditive(true)
		glowD := radius * 2.0 * (1.15 + 1.20*bease)
		haloD := radius * 2.0 * (1.05 + 0.80*bease)
		drewTex := multimode.DrawSkinTexture(b, "taiko-glow", receptorX, trackY, glowD, glowD, shade(ringCol, bFade))
		if multimode.DrawSkinTexture(b, "taikobigcircleoverlay", receptorX, trackY, haloD, haloD, shade(colWhite, bFade*0.8)) ||
			multimode.DrawSkinTexture(b, "taikohitcircleoverlay", receptorX, trackY, haloD, haloD, shade(colWhite, bFade*0.8)) {
			drewTex = true
		}
		if !drewTex {
			multimode.DrawRing(b, receptorX, trackY, radius*(1.2+1.1*bease), 5.0*(1.0-bt), shade(ringCol, bFade))
		}
		b.SetAdditive(false)
	} else if bigSingleAge >= 0 && bigSingleAge < 180.0 {
		bt := bigSingleAge / 180.0
		bease := 1.0 - (1.0-bt)*(1.0-bt)
		ringCol := colDonFlash
		if p.lastBigIsKat {
			ringCol = colKatFlash
		}
		bFade := alpha * 0.52 * (1.0 - bt) * (1.0 - bt)
		b.SetAdditive(true)
		glowD := radius * 2.0 * (1.08 + 0.72*bease)
		if !multimode.DrawSkinTexture(b, "taiko-glow", receptorX, trackY, glowD, glowD, shade(ringCol, bFade)) {
			if !multimode.DrawSkinTexture(b, "taikohitcircle", receptorX, trackY, glowD, glowD, shade(ringCol, bFade)) {
				multimode.DrawCircle(b, receptorX, trackY, glowD*0.45, shade(ringCol, bFade*0.6))
			}
		}
		b.SetAdditive(false)
	}

	if age < 0 || age > hitBurstTime {
		return
	}

	b.SetAdditive(true)
	defer b.SetAdditive(false)

	t := age / hitBurstTime
	u := 1.0 - t
	burstBase := colDonFlash
	if lastKat >= lastDon {
		burstBase = colKatFlash
	}

	// Smooth two-layer skin-texture additive hit explosion (core glow + expanding halo).
	ease := 1.0 - u*u
	glowSize := radius * 2.0 * (1.02 + 0.46*ease)
	coreFade := alpha * 0.68 * u * u
	drewCore := multimode.DrawSkinTexture(b, "taiko-glow", receptorX, trackY, glowSize*1.2, glowSize*1.2, shade(burstBase, coreFade))
	if !drewCore {
		drewCore = multimode.DrawSkinTexture(b, "taikohitcircle", receptorX, trackY, glowSize, glowSize, shade(burstBase, coreFade))
	}

	if age < 160.0 {
		ht := age / 160.0
		hease := 1.0 - (1.0-ht)*(1.0-ht)
		haloSize := radius * 2.0 * (1.0 + 0.68*hease)
		if multimode.DrawSkinTexture(b, "taikohitcircleoverlay", receptorX, trackY, haloSize, haloSize, shade(burstBase, alpha*0.52*(1.0-ht))) {
			drewCore = true
		}
	}

	if !drewCore {
		r := radius * (1.02 + 0.45*ease)
		th := 4.5 * u
		multimode.DrawRing(b, receptorX, trackY, r, th, shade(burstBase, coreFade))
	}
}

func maxTime(times ...float64) float64 {
	best := times[0]
	for _, t := range times[1:] {
		if t > best {
			best = t
		}
	}
	return best
}

// drawBarlines renders barlines right-to-left using each barline's constant
// osu!stable Taiko scroll velocity (from its own timestamp).
func drawBarlines(b *batch.QuadBatch, p *TaikoPlayer, time, scrollScale, barSplit, trackY, trackH, width, receptorX, alpha float64) {
	inset := trackH * 0.04
	top := trackY - trackH/2 + inset
	bot := trackY + trackH/2 - inset
	barH := bot - top
	hasBarTex := skin.GetTexture("taiko-barline") != nil

	for i := len(p.barlines) - 1; i >= 0; i-- {
		bl := p.barlines[i]
		x := receptorX + (bl.Time-time)*bl.ScrollSpeed*scrollScale
		if x < barSplit || x > width {
			continue
		}

		col := shade(colBar, alpha)
		th := 1.5
		if bl.Major {
			col = shade(colBarMajor, alpha)
			th = 3
		}
		if hasBarTex {
			multimode.DrawSkinTextureRect(b, "taiko-barline", x-th*0.5, top, th, barH, shade(colWhite, alpha*map[bool]float64{false: 0.45, true: 0.8}[bl.Major]))
			continue
		}
		multimode.DrawLine(b, x, top, x, bot, th, col)
	}
}

// hdFade returns the HD fade factor: fully visible far right of the receptor,
// fully faded well before it.
func hdFade(x, receptorX, width float64, hd bool) float64 {
	if !hd {
		return 1
	}

	far := receptorX + width*0.42
	near := receptorX + width*0.22
	if far <= near {
		return 1
	}

	t := (x - near) / (far - near)
	if t < 0 {
		return 0
	}
	if t > 1 {
		return 1
	}
	return t
}

// drawNotes renders unjudged conveyor notes back-to-front (latest first) using
// each note's constant osu!stable Taiko scroll velocity so fast SV notes can
// overtake slow SV notes. Active swells render above the conveyor in drawActiveSwells.
func drawNotes(b *batch.QuadBatch, p *TaikoPlayer, time, scrollScale, barSplit, receptorX, trackY, radius, width, alpha float64) {
	hd := p.mods.Active(difficulty.Hidden)
	clockRate := multimode.ClockRate(p.mods)

	for i := len(p.notes) - 1; i >= 0; i-- {
		n := p.notes[i]
		if n.Judged {
			continue
		}

		x := receptorX + (n.StartTime-time)*n.ScrollSpeed*scrollScale

		switch n.Type {
		case NoteDon, NoteKat:
			if x < barSplit-radius*1.5 || x > width+radius*2 {
				continue
			}
			drawHitNote(b, n, x, trackY, radius, alpha*hdFade(x, receptorX, width, hd))

		case NoteDrumroll:
			endX := receptorX + (n.EndTime-time)*n.ScrollSpeed*scrollScale
			if endX < barSplit-radius*2 || x > width+radius*3 {
				continue
			}
			rollAlpha := alpha
			if hd && time < n.StartTime {
				rollAlpha *= hdFade(x, receptorX, width, true)
			}
			hitFlash := 0.0
			if n.Hits > 0 {
				if rollAge := (time - n.HitTime) / clockRate; rollAge >= 0 && rollAge < 120.0 {
					hitFlash = 1.0 - rollAge/120.0
				}
			}
			drawDrumroll(b, x, endX, trackY, radius, n.IsBig, hitFlash, rollAlpha)

		case NoteSwell:
			if time < n.StartTime && x >= barSplit && x <= width+radius*2 {
				size := radius * 2.1
				if !multimode.DrawSkinTextureFit(b, "spinner-warning", x, trackY, size, size, shade(colWhite, alpha)) {
					if !multimode.DrawSkinTextureFit(b, "spinner-circle", x, trackY, size, size, shade(colSwell, alpha)) {
						multimode.DrawCircle(b, x, trackY, radius*0.95, shade(colSwell, alpha*0.85))
						multimode.DrawRing(b, x, trackY, radius*1.05, 3, shade(colWhite, alpha*0.85))
					}
				}
			}
		}
	}
}

// drawHitNote renders a Don/Katnote, preferring skin textures.
func drawHitNote(b *batch.QuadBatch, n *TaikoNote, x, trackY, radius float64, alpha float64) {
	col := colDon
	texName := "taikohitcircle"
	if n.Type == NoteKat {
		col = colKat
	}

	size := radius * 2
	if n.IsBig {
		size = radius * 2.9
		texName = "taikobigcircle"
	}

	if multimode.DrawSkinTexture(b, texName, x, trackY, size, size, shade(col, alpha)) {
		if !multimode.DrawSkinTexture(b, texName+"overlay", x, trackY, size, size, shade(colWhite, alpha*0.9)) && n.IsBig {
			multimode.DrawSkinTexture(b, "taikohitcircleoverlay", x, trackY, size, size, shade(colWhite, alpha*0.9))
		}
		return
	}
	if n.IsBig && multimode.DrawSkinTexture(b, "taikohitcircle", x, trackY, size, size, shade(col, alpha)) {
		multimode.DrawSkinTexture(b, "taikohitcircleoverlay", x, trackY, size, size, shade(colWhite, alpha*0.9))
		return
	}

	r := radius
	if n.IsBig {
		r = radius * 1.45
	}

	multimode.DrawCircle(b, x, trackY, r, shade(col, alpha))
	multimode.DrawRing(b, x, trackY, r+1.5, 2.5, shade(colWhite, alpha*0.85))
}

// drawDrumroll renders a drumroll body between its head and tail using
// osu!stable's hyphenated taiko-roll-middle / taiko-roll-end textures.
func drawDrumroll(b *batch.QuadBatch, startX, endX, trackY, radius float64, isBig bool, hitFlash, alpha float64) {
	if endX < startX {
		startX, endX = endX, startX
	}

	th := radius * 2.0
	headTex := "taikohitcircle"
	if isBig {
		th = radius * 2.8
		headTex = "taikobigcircle"
	}
	if hitFlash > 0 {
		// Subtle active-hit vertical/radial bounce on drumroll hits.
		th *= 1.0 + 0.09*hitFlash*hitFlash
	}
	bodyW := math.Max(1.0, endX-startX)
	rollCol := colRoll
	if hitFlash > 0 {
		// Warm fiery brighten on each drumroll hit.
		rollCol = color2.NewRGBA(
			colRoll.R+(1.0-colRoll.R)*float32(hitFlash)*0.5,
			colRoll.G+(0.88-colRoll.G)*float32(hitFlash)*0.5,
			colRoll.B+(0.35-colRoll.B)*float32(hitFlash)*0.5,
			1,
		)
	}

	if multimode.DrawSkinTextureRect(b, "taiko-roll-middle", startX, trackY-th/2, bodyW, th, shade(rollCol, alpha)) {
		endW := th * 0.5
		if ew, eh, ok := multimode.GetSkinTextureSize("taiko-roll-end"); ok && eh > 0 {
			endW = th * (ew / eh)
		}
		multimode.DrawSkinTexture(b, "taiko-roll-end", endX+endW*0.5, trackY, endW, th, shade(rollCol, alpha))
		if !multimode.DrawSkinTexture(b, headTex, startX, trackY, th, th, shade(rollCol, alpha)) {
			multimode.DrawSkinTexture(b, "taikohitcircle", startX, trackY, th, th, shade(rollCol, alpha))
		}
		if !multimode.DrawSkinTexture(b, headTex+"overlay", startX, trackY, th, th, shade(colWhite, alpha*0.9)) {
			multimode.DrawSkinTexture(b, "taikohitcircleoverlay", startX, trackY, th, th, shade(colWhite, alpha*0.9))
		}
		if hitFlash > 0 {
			b.SetAdditive(true)
			glowD := th * (1.18 + 0.18*(1.0-hitFlash))
			if !multimode.DrawSkinTexture(b, "taiko-glow", startX, trackY, glowD, glowD, shade(colSwellLight, alpha*0.55*hitFlash)) {
				multimode.DrawSkinTexture(b, headTex, startX, trackY, glowD, glowD, shade(colSwellLight, alpha*0.4*hitFlash))
			}
			b.SetAdditive(false)
		}
		return
	}

	headR := th / 2
	multimode.DrawRectCentered(b, (startX+endX)/2, trackY, bodyW, th, shade(rollCol, alpha*0.85))
	multimode.DrawCircle(b, endX, trackY, headR, shade(rollCol, alpha*0.9))
	multimode.DrawCircle(b, startX, trackY, headR, shade(colSwellLight, alpha*0.95))
	multimode.DrawRing(b, startX, trackY, headR, 2.5, shade(colWhite, alpha*0.8))
	if hitFlash > 0 {
		b.SetAdditive(true)
		multimode.DrawCircle(b, startX, trackY, headR*(1.15+0.15*(1.0-hitFlash)), shade(colSwellLight, alpha*0.42*hitFlash))
		b.SetAdditive(false)
	}
}

// drawActiveSwells renders active Denden/Swell spinners (and brief clear
// celebrations) cleanly above the conveyor and Flashlight mask.
func drawActiveSwells(b *batch.QuadBatch, p *TaikoPlayer, time, width, height, alpha float64) {
	clockRate := multimode.ClockRate(p.mods)
	isRelax := p.mods.Active(difficulty.Relax)
	for _, n := range p.notes {
		if n.Type != NoteSwell {
			continue
		}
		if !n.Judged && time >= n.StartTime && time <= n.EndTime {
			drawSwellActive(b, p, n, time, clockRate, isRelax, width, height, alpha)
		} else if n.Judged && n.Result == 300 {
			age := (time - n.HitTime) / clockRate
			if age >= 0 && age <= swellClearFade {
				drawSwellClear(b, age, width, height, alpha)
			}
		}
	}
}

// drawSwellActive renders a full osu!stable rotating Denden/Swell spinner with
// expanding inner fill circle, alternating Don/Kat cue, shrinking approach
// circle, hit pulse, and remaining hits.
func drawSwellActive(b *batch.QuadBatch, p *TaikoPlayer, n *TaikoNote, time, clockRate float64, isRelax bool, width, height, alpha float64) {
	cx := width * 0.5
	cy := height * 0.54
	hitKick := 1.0
	if age := (time - n.LastSwellHitTime) / clockRate; age >= 0 && age < 90.0 {
		u := 1.0 - age/90.0
		hitKick = 1.0 + 0.08*u*u
	}
	spinSize := height * 0.50 * hitKick
	dur := math.Max(1.0, n.EndTime-n.StartTime)
	timeFrac := math.Max(0, math.Min(1, (n.EndTime-time)/dur))

	required := n.RequiredHits
	if required < 1 {
		required = 1
	}
	hitFrac := math.Min(1.0, float64(n.Hits)/float64(required))
	rot := float64(n.Hits)*0.65 + (time-n.StartTime)*0.0028

	// Spinner glow scales up as the player nears completion.
	if hitFrac > 0.01 {
		b.SetAdditive(true)
		if !multimode.DrawSkinTexture(b, "spinner-glow", cx, cy, spinSize*1.28, spinSize*1.28, shade(colSwellLight, alpha*0.58*hitFrac)) {
			multimode.DrawCircle(b, cx, cy, spinSize*0.52, shade(colSwellLight, alpha*0.28*hitFrac))
		}
		b.SetAdditive(false)
	}

	// Background + rotating spinner wheel.
	hasSpinTex := multimode.DrawSkinTextureRot(b, "spinner-circle", cx, cy, spinSize, spinSize, rot, shade(colWhite, alpha*0.94))
	if !hasSpinTex {
		multimode.DrawSkinTexture(b, "spinner-background", cx, cy, spinSize, spinSize, shade(colWhite, alpha*0.7))
		hasSpinTex = multimode.DrawSkinTextureRot(b, "spinner-bottom", cx, cy, spinSize, spinSize, rot, shade(colWhite, alpha*0.94))
	}
	if !hasSpinTex {
		multimode.DrawCircle(b, cx, cy, spinSize*0.45, shade(colSwell, alpha*0.82))
		multimode.DrawRing(b, cx, cy, spinSize*0.47, 5, shade(colSwellLight, alpha*0.95))
	}

	// Expanding inner fill circle growing smoothly with hitFrac toward full clear.
	if hitFrac > 0.001 {
		fillSize := spinSize * (0.14 + 0.72*hitFrac)
		fillCol := color2.NewRGBA(
			colSwell.R+(colSwellLight.R-colSwell.R)*float32(hitFrac),
			colSwell.G+(colSwellLight.G-colSwell.G)*float32(hitFrac),
			colSwell.B+(colSwellLight.B-colSwell.B)*float32(hitFrac),
			1,
		)
		fillAlpha := alpha * (0.28 + 0.42*hitFrac)
		b.SetAdditive(true)
		if !multimode.DrawSkinTexture(b, "taikohitcircle", cx, cy, fillSize, fillSize, shade(fillCol, fillAlpha)) {
			multimode.DrawCircle(b, cx, cy, fillSize*0.48, shade(fillCol, fillAlpha))
		}
		b.SetAdditive(false)
	}

	// Shrinking approach circle.
	appSize := spinSize * (0.25 + 0.85*timeFrac)
	if !multimode.DrawSkinTexture(b, "spinner-approachcircle", cx, cy, appSize, appSize, shade(colWhite, alpha*0.85)) {
		multimode.DrawRing(b, cx, cy, appSize*0.5, 4, shade(colWhite, alpha*0.85))
	}

	// Progress ring + radial completion arc (tinted by next expected Don/Kat).
	ringCol := colSwellLight
	if n.HasSwellHit {
		if n.LastSwellKat {
			ringCol = colDonFlash
		} else {
			ringCol = colKatFlash
		}
	}
	drawProgressArc(b, cx, cy, spinSize*0.30, 6.0, hitFrac, shade(ringCol, alpha*0.92))

	// Alternating Don (left) / Kat (right) visual cue highlighting next expected colour.
	bp := beatPulseAt(p, time)
	donActive := isRelax || !n.HasSwellHit || n.LastSwellKat
	katActive := isRelax || !n.HasSwellHit || !n.LastSwellKat
	pipOffset := spinSize * 0.39
	pipBase := spinSize * 0.145
	drawSwellCuePip(b, cx-pipOffset, cy, pipBase, colDon, colDonFlash, donActive, bp, alpha)
	drawSwellCuePip(b, cx+pipOffset, cy, pipBase, colKat, colKatFlash, katActive, bp, alpha)

	// Remaining hit count positioned cleanly below the spinner hub (osu!stable Taiko layout).
	rem := required - n.Hits
	if rem < 0 {
		rem = 0
	}
	remText := strconv.Itoa(rem)
	numY := cy + spinSize*0.36
	if f := skin.GetFont("score"); f != nil {
		numSize := height * 0.085 * hitKick
		b.ResetTransform()
		b.SetColorM(color2.NewL(1))
		f.DrawOriginRotationColor(b, cx+3, numY+3, vector.Centre, numSize, 0, false, shade(colBlack, alpha*0.75), remText)
		b.ResetTransform()
		b.SetColorM(color2.NewL(1))
		f.DrawOriginRotationColor(b, cx, numY, vector.Centre, numSize, 0, false, shade(colWhite, alpha), remText)
	} else {
		multimode.DrawTextCentered(b, remText, cx, numY, height*0.09*hitKick, shade(colWhite, alpha))
	}
}

// drawSwellCuePip renders one Don or Kat alternating cue indicator beside the
// active Denden/Swell spinner.
func drawSwellCuePip(b *batch.QuadBatch, cx, cy, baseSize float64, col, flashCol color2.Color, active bool, beatPulse, alpha float64) {
	scale := 0.84
	pipAlpha := alpha * 0.36
	if active {
		scale = 1.16 * (1.0 + 0.07*beatPulse)
		pipAlpha = alpha * 0.94
	}
	sz := baseSize * scale
	if active {
		b.SetAdditive(true)
		glowSz := sz * 1.65
		if !multimode.DrawSkinTexture(b, "taiko-glow", cx, cy, glowSz, glowSz, shade(flashCol, alpha*0.55)) {
			multimode.DrawCircle(b, cx, cy, glowSz*0.42, shade(flashCol, alpha*0.30))
		}
		b.SetAdditive(false)
	}
	if multimode.DrawSkinTexture(b, "taikohitcircle", cx, cy, sz, sz, shade(col, pipAlpha)) {
		multimode.DrawSkinTexture(b, "taikohitcircleoverlay", cx, cy, sz, sz, shade(colWhite, pipAlpha*0.9))
		return
	}
	multimode.DrawCircle(b, cx, cy, sz*0.48, shade(col, pipAlpha))
	multimode.DrawRing(b, cx, cy, sz*0.50, 2.5, shade(colWhite, pipAlpha*0.85))
}

// drawSwellClear renders a brief expanding celebration with a radial starburst
// when a swell completes.
func drawSwellClear(b *batch.QuadBatch, age, width, height, alpha float64) {
	t := age / swellClearFade
	if t < 0 || t > 1 {
		return
	}
	cx := width * 0.5
	cy := height * 0.54
	u := 1.0 - t
	ease := 1.0 - u*u
	fade := alpha * u

	b.SetAdditive(true)
	glowSize := height * 0.55 * (1.0 + 0.38*ease)
	if !multimode.DrawSkinTexture(b, "spinner-glow", cx, cy, glowSize, glowSize, shade(colSwellLight, fade*0.72)) {
		multimode.DrawCircle(b, cx, cy, glowSize*0.45, shade(colSwellLight, fade*0.35))
	}

	// Radial 12-star celebration starburst expanding from the spinner hub.
	starTex := "star2"
	if skin.GetTexture(starTex) == nil {
		starTex = "star"
	}
	hasStarTex := skin.GetTexture(starTex) != nil
	const rays = 12
	starFade := alpha * u * math.Sqrt(u)
	for i := 0; i < rays; i++ {
		ang := float64(i)*(2.0*math.Pi/rays) + 0.25*t
		dist := height * (0.06 + 0.28*ease) * (0.85 + 0.25*float64(i%2))
		px := cx + dist*math.Cos(ang)
		py := cy + dist*math.Sin(ang)
		sz := height * (0.055 - 0.02*t) * (0.85 + 0.25*float64(i%2))
		col := colSwellLight
		if i%3 == 1 {
			col = colDonFlash
		} else if i%3 == 2 {
			col = colKatFlash
		}
		if hasStarTex {
			multimode.DrawSkinTextureRot(b, starTex, px, py, sz, sz, ang+t*2.4, shade(col, starFade))
		} else {
			multimode.DrawCircle(b, px, py, sz*0.32, shade(col, starFade))
		}
	}
	b.SetAdditive(false)

	clearScale := 0.85 + 0.25*ease + 0.08*math.Sin(t*math.Pi)
	clearW := height * 0.36 * clearScale
	multimode.DrawSkinTextureFit(b, "spinner-clear", cx, cy-height*0.04, clearW, height*0.14*clearScale, shade(colWhite, fade))
}

// drawProgressArc draws a clockwise progress arc starting at 12 o'clock.
func drawProgressArc(b *batch.QuadBatch, cx, cy, radius, thickness, frac float64, col color2.Color) {
	if frac <= 0.001 {
		return
	}
	if frac > 1 {
		frac = 1
	}
	const totalSegs = 40
	segs := int(math.Ceil(float64(totalSegs) * frac))
	step := (2 * math.Pi * frac) / float64(segs)
	for i := 0; i < segs; i++ {
		a0 := -math.Pi/2 + float64(i)*step
		a1 := a0 + step
		multimode.DrawLine(b,
			cx+radius*math.Cos(a0), cy+radius*math.Sin(a0),
			cx+radius*math.Cos(a1), cy+radius*math.Sin(a1),
			thickness, col)
	}
}

// drawFlyingNotes renders hit notes arcing from the receptor straight into the
// current top-left HP bar fill tip over flyDuration ms, with an arrival flash.
func drawFlyingNotes(b *batch.QuadBatch, p *TaikoPlayer, receptorX, trackY, radius, width, height, time, alpha float64) {
	clockRate := multimode.ClockRate(p.mods)
	hpBarY := height * 0.032
	for _, f := range p.flyNotes {
		age := (time - f.hitTime) / clockRate
		if age < 0 || age > flyDuration {
			continue
		}
		t := age / flyDuration

		// osu!stable Taiko flies each hit note straight into the current HP bar tip
		// (~4%..36% viewport width along the top scorebar).
		hpFrac := math.Max(0, math.Min(1, f.hpAtHit))
		targetX := width * (0.04 + 0.32*hpFrac)
		targetY := hpBarY

		easeOut := 1.0 - (1.0-t)*(1.0-t)
		x := receptorX + (targetX-receptorX)*t
		y := trackY + (targetY-trackY)*easeOut - height*0.04*math.Sin(t*math.Pi)

		col := colDon
		if f.isKat {
			col = colKat
		}

		r := radius * (1.0 - 0.35*t)
		size := r * 2
		texName := "taikohitcircle"
		if f.isBig {
			size = radius * 2.8 * (1.0 - 0.35*t)
			texName = "taikobigcircle"
		}

		fade := alpha
		if t > 0.78 {
			fade = alpha * math.Max(0, 1.0-(t-0.78)/0.22)
		}
		if !multimode.DrawSkinTexture(b, texName, x, y, size, size, shade(col, fade)) {
			multimode.DrawCircle(b, x, y, r, shade(col, fade))
			multimode.DrawRing(b, x, y, r+1.5, 2, shade(colWhite, fade*0.8))
		} else {
			multimode.DrawSkinTexture(b, texName+"overlay", x, y, size, size, shade(colWhite, fade))
		}

		// Arrival burst flash right on the HP bar tip as the flying note impacts.
		if t >= 0.78 {
			bt := (t - 0.78) / 0.22
			burstR := radius * (0.85 + 0.95*bt)
			burstCol := colDonFlash
			if f.isKat {
				burstCol = colKatFlash
			}
			b.SetAdditive(true)
			if !multimode.DrawSkinTexture(b, "taiko-glow", targetX, targetY, burstR*2.1, burstR*2.1, shade(burstCol, alpha*0.75*(1.0-bt))) {
				multimode.DrawCircle(b, targetX, targetY, burstR*0.65, shade(burstCol, alpha*0.5*(1.0-bt)))
			}
			b.SetAdditive(false)
		}
	}
}

// taikoFlashlightFraction returns the visible playfield width fraction to the
// right of the receptor for Flashlight, shrinking at 100 and 200 combo per osu!stable.
func taikoFlashlightFraction(combo int64) float64 {
	switch {
	case combo >= 200:
		return 0.24
	case combo >= 100:
		return 0.34
	default:
		return flRadius
	}
}

// drawFL applies the osu!stable Flashlight dark mask across the full viewport
// height to the right of the combo-scaled visibility window with a smooth 12-step edge.
func drawFL(b *batch.QuadBatch, width, height, receptorX float64, alpha float64, combo int64, mods difficulty.Modifier) {
	if !mods.Active(difficulty.Flashlight) {
		return
	}

	visW := width * taikoFlashlightFraction(combo)
	fadeStart := receptorX + visW*0.72
	maskX := receptorX + visW
	if fadeStart >= width {
		return
	}

	const steps = 12
	if fadeW := maskX - fadeStart; fadeW > 0 {
		sw := fadeW / steps
		for i := 0; i < steps; i++ {
			t := (float64(i) + 0.5) / steps
			a := 0.96 * alpha * t * t * (3.0 - 2.0*t)
			multimode.DrawRect(b, fadeStart+float64(i)*sw, 0, sw+0.75, height, shade(colBlack, a))
		}
	}
	if maskX < width {
		multimode.DrawRect(b, maskX, 0, width-maskX, height, shade(colBlack, alpha*0.96))
	}
}

// drawPopups renders judgement popups rising and fading out.
func drawPopups(b *batch.QuadBatch, p *TaikoPlayer, time, receptorX, trackY, trackH, alpha float64) {
	clockRate := multimode.ClockRate(p.mods)
	for _, pop := range p.popups {
		age := (time - pop.time) / clockRate
		if age < 0 || age > popupFade {
			continue
		}

		// osu!stable Taiko judgement: 0..80ms EaseOut 0.6->1.1, 80..120ms 1.1->1.0, 150..350ms fade-out.
		fade := alpha
		scale := 1.0
		switch {
		case age < popupPop:
			t := age / popupPop
			ease := 1.0 - (1.0-t)*(1.0-t)
			scale = 0.6 + 0.5*ease
		case age < 120.0:
			t := (age - popupPop) / (120.0 - popupPop)
			scale = 1.1 - 0.1*t
		default:
			if age >= 150.0 {
				fade = alpha * math.Max(0, 1.0-(age-150.0)/(popupFade-150.0))
			}
		}

		y := trackY - trackH*0.52 - age*popupRise
		col := color2.NewRGBA(pop.col.R, pop.col.G, pop.col.B, float32(math.Max(0, fade)))

		if name := taikoJudgeTexture(pop.text); name != "" {
			if frames := skin.GetFrames(name, true); len(frames) > 0 {
				idx := int(age/50.0) % len(frames)
				if rg := frames[idx]; rg != nil && rg.Width > 0 && rg.Height > 0 {
					maxW := trackH * 0.85 * scale
					maxH := trackH * 0.45 * scale
					s := math.Min(maxW/float64(rg.Width), maxH/float64(rg.Height))
					w := float64(rg.Width) * s
					h := float64(rg.Height) * s
					multimode.DrawSkinTextureFlipped(b, rg, receptorX-w/2, y-h/2, w, h, false, false, col)
					continue
				}
			}
			if multimode.DrawSkinTextureFit(b, name, receptorX, y, trackH*0.85*scale, trackH*0.45*scale, col) {
				continue
			}
		}
		multimode.DrawTextCentered(b, pop.text, receptorX, y, trackH*0.3*scale, col)
	}
}

// taikoJudgeTexture maps judgement popup text to its skin texture name.
func taikoJudgeTexture(text string) string {
	switch text {
	case "300k":
		return "taiko-hit300k"
	case "300", "Great":
		return "taiko-hit300"
	case "100k":
		return "taiko-hit100k"
	case "100", "Good":
		return "taiko-hit100"
	case "0", "Miss":
		return "taiko-hit0"
	}
	return ""
}
