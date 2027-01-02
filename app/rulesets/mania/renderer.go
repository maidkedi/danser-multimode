package mania

import (
	"math"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/rulesets/multimode"
	"github.com/wieku/danser-go/app/settings"
	"github.com/wieku/danser-go/app/skin"
	"github.com/wieku/danser-go/framework/graphics/batch"
	"github.com/wieku/danser-go/framework/graphics/font"
	"github.com/wieku/danser-go/framework/graphics/texture"
	color2 "github.com/wieku/danser-go/framework/math/color"
	"github.com/wieku/danser-go/framework/math/vector"
)

var _ multimode.ModePlayer = (*ManiaPlayer)(nil)

const (
	defaultManiaScrollSpeed = 26.0
	maniaNoteHeight         = 24.0
)

func isOsuDefaultActive() bool {
	return skin.CurrentSkin == "osu-default" || (skin.CurrentSkin != "default" && skin.FallbackSkin == "osu-default")
}

func isPlaceholderTex(rg *texture.TextureRegion) bool {
	return rg == nil || (rg.Width <= 2 && rg.Height <= 2)
}

// resolveUpscroll returns whether the playfield scrolls upwards. The skin.ini
// [Mania] UpsideDown value is respected unless the user config explicitly
// forces upscroll on (settings.Gameplay.Mania.Upscroll).
func resolveUpscroll(userUpscroll bool, ini *skin.ManiaKeyInfo) bool {
	return userUpscroll || (ini != nil && ini.UpsideDown)
}

// computeStageSplit returns the StageSeparation gap (in screen pixels) between
// the left and right stage halves and the number of columns in the left half.
// Splitting is active when the skin.ini requests SplitStages with at least two
// keys, or automatically for 10K+ playfields (osu!stable behaviour). The gap
// defaults to 40 in 480p osu! coordinates when unset.
func computeStageSplit(keyCount int, ini *skin.ManiaKeyInfo, s480 float64) (gap float64, leftCount int) {
	if keyCount < 2 {
		return 0, 0
	}

	split := keyCount >= 10
	if ini != nil && ini.SplitStages {
		split = true
	}
	if !split {
		return 0, 0
	}

	sep := 40.0
	if ini != nil && ini.StageSeparation > 0 {
		sep = ini.StageSeparation
	}

	return sep * s480, keyCount / 2
}

// computeColumnX returns the left-edge x coordinate of every column, laid out
// left to right starting at stageX. When the stage is split (splitGap > 0) the
// StageSeparation gap is inserted right after the left half (after column
// splitLeft-1), pushing the right half further right.
func computeColumnX(keyCount int, colW, colSpacing []float64, stageX, splitGap float64, splitLeft int, colX []float64) []float64 {
	if cap(colX) < keyCount {
		colX = make([]float64, keyCount)
	} else {
		colX = colX[:keyCount:keyCount]
	}
	curX := stageX
	for c := 0; c < keyCount; c++ {
		colX[c] = curX
		curX += colW[c]
		if c < len(colSpacing) {
			curX += colSpacing[c]
		}
		if splitGap > 0 && c == splitLeft-1 {
			curX += splitGap
		}
	}

	return colX
}

// ensureDrawScratch grows the per-player scratch buffers used by Draw so the
// steady state performs zero heap allocations per frame.
func (p *ManiaPlayer) ensureDrawScratch() {
	if cap(p.colWScratch) < p.keyCount {
		p.colWScratch = make([]float64, p.keyCount)
	}
	if cap(p.colSpacingScratch) < max(0, p.keyCount-1) {
		p.colSpacingScratch = make([]float64, max(0, p.keyCount-1))
	}
	if cap(p.holdingColsScratch) < p.keyCount {
		p.holdingColsScratch = make([]bool, p.keyCount)
	}
	if cap(p.holdingStartScratch) < p.keyCount {
		p.holdingStartScratch = make([]float64, p.keyCount)
	}
	if cap(p.spanXScratch) < 2 {
		p.spanXScratch = make([]float64, 2)
		p.spanWScratch = make([]float64, 2)
	}
}

func resolveAnimFrame(frames []*texture.TextureRegion, time, frameTime float64) *texture.TextureRegion {
	if len(frames) == 0 {
		return nil
	}
	if len(frames) == 1 || frameTime <= 0 {
		return frames[0]
	}
	idx := int(math.Floor(math.Max(0, time)/frameTime)) % len(frames)
	return frames[idx]
}

func skinFrameTime(frames int) float64 {
	if frames <= 1 {
		return 1000.0
	}
	if info := skin.GetInfo(); info != nil {
		return info.GetFrameTime(frames)
	}
	return 1000.0 / float64(frames)
}

func computeScrollWindowMs(scrollSpeed float64, mods difficulty.Modifier, scaleWithBPM bool, refBase float64) float64 {
	if scrollSpeed <= 0 {
		scrollSpeed = defaultManiaScrollSpeed
	}
	scrollWindowMs := (11485.0 / scrollSpeed) * multimode.ClockRate(mods)
	if scaleWithBPM {
		if refBase <= 0 {
			refBase = 500.0
		}
		scrollWindowMs *= refBase / 500.0
	}
	return scrollWindowMs
}

func noteYAt(hitY, sign, noteScroll, nowScroll, scrollWindowMs, scrollDistance float64) float64 {
	return hitY + sign*((noteScroll-nowScroll)/scrollWindowMs)*scrollDistance
}

// osu!stable mania cover parameters: coverage starts at 160px (in 480px
// playfield units) and grows toward 0.56 of the playfield height as combo
// increases, ramping linearly over the first ~1000 combo.
const (
	maniaCoverBaseFrac = 160.0 / 480.0
	maniaCoverMaxFrac  = 0.56
	maniaCoverComboRamp = 1000.0
)

// maniaHideCoverHeight returns the cover height (playfield pixels) for Hidden
// and FadeIn at the given combo. Both mods share the same stable scaling.
func maniaHideCoverHeight(combo, playfieldH float64) float64 {
	frac := maniaCoverBaseFrac
	if combo > 0 {
		t := math.Min(1.0, combo/maniaCoverComboRamp)
		frac += t * (maniaCoverMaxFrac - maniaCoverBaseFrac)
	}
	return frac * playfieldH
}

// maniaFlashlightWindow returns the visible band (centerY, halfWindowHeight)
// for Flashlight: covers grow from both sides leaving a middle visibility
// window that narrows as combo increases. The window is symmetric about
// centerY so upscroll/downscroll behave identically.
func maniaFlashlightWindow(combo, playfieldH float64) (centerY, halfWindow float64) {
	t := math.Min(1.0, combo/maniaCoverComboRamp)
	if combo < 0 {
		t = 0
	}
	halfWindow = playfieldH * (0.30 - 0.18*t)
	if halfWindow < 0 {
		halfWindow = 0
	}
	centerY = playfieldH * 0.45
	return centerY, halfWindow
}

// coverStripAlpha returns the opacity of gradient strip i (0..steps-1)
// inside the fade edge of a mania cover. When edgeAtBottom is true the solid
// cover is above the gradient (alpha decreases downward); otherwise the solid
// cover is below the gradient (alpha increases downward).
func coverStripAlpha(i, steps int, edgeAtBottom bool, alpha float64) float32 {
	t := (float64(i) + 0.5) / float64(steps)
	fade := t
	if edgeAtBottom {
		fade = 1.0 - t
	}
	return float32(0.95 * alpha * fade)
}

// drawManiaCoverEdge draws a single black cover block starting at coverY with
// the given height and width. The outer side is fully solid while the edge
// facing the visible playfield fades out smoothly using a 12-step vertical
// alpha gradient. When edgeAtBottom is true the gradient fades toward larger y.
func drawManiaCoverEdge(b *batch.QuadBatch, x, w, coverY, cov, alpha float64, edgeAtBottom bool) {
	if w <= 0 || cov <= 0 || alpha <= 0.001 {
		return
	}

	const steps = 12

	fadeEdge := math.Min(cov*0.35, 64.0)
	solidH := cov - fadeEdge
	if solidH < 0 {
		solidH = 0
	}

	gradY := coverY
	solidY := coverY
	if edgeAtBottom {
		gradY = coverY + solidH
	} else {
		solidY = coverY + fadeEdge
	}

	if solidH > 0 {
		multimode.DrawRect(b, x, solidY, w, solidH, color2.NewRGBA(0, 0, 0, float32(0.95*alpha)))
	}

	if fadeEdge <= 0 {
		return
	}

	stripH := fadeEdge / float64(steps)
	for i := 0; i < steps; i++ {
		a := coverStripAlpha(i, steps, edgeAtBottom, alpha)
		if a <= 0.001 {
			continue
		}
		multimode.DrawRect(b, x, gradY+float64(i)*stripH, w, stripH, color2.NewRGBA(0, 0, 0, a))
	}
}

// drawManiaCovers renders the dark HD / FadeIn / Flashlight cover quads over
// the mania stage only (stageX..stageX+stageW), never over the background or
// HUD. The HD cover sits on the receptor side (bottom in downscroll, top in
// upscroll); FadeIn covers the opposite (incoming) side (top in downscroll,
// bottom in upscroll); Flashlight covers both sides leaving a narrow middle
// window. All covers carry a smooth 12-step gradient edge facing the visible
// playfield.
func drawManiaCovers(b *batch.QuadBatch, stageX, stageW, height, combo float64, upscroll, hd, fi, fl bool, alpha float64) {
	if stageW <= 0 {
		return
	}

	if hd || fi {
		cov := maniaHideCoverHeight(combo, height)
		if cov > 0 {
			if hd {
				y := 0.0
				if !upscroll {
					y = height - cov
				}
				drawManiaCoverEdge(b, stageX, stageW, y, cov, alpha, upscroll)
			}
			if fi {
				y := height - cov
				if !upscroll {
					y = 0
				}
				drawManiaCoverEdge(b, stageX, stageW, y, cov, alpha, !upscroll)
			}
		}
	}
	if fl {
		cy, halfWin := maniaFlashlightWindow(combo, height)
		if upscroll {
			cy = height - cy
		}
		if topH := cy - halfWin; topH > 0 {
			drawManiaCoverEdge(b, stageX, stageW, 0, topH, alpha, true)
		}
		if botY := cy + halfWin; botY < height {
			drawManiaCoverEdge(b, stageX, stageW, botY, height-botY, alpha, false)
		}
	}
}

// Draw renders the osu!stable style mania playfield.
func (p *ManiaPlayer) Draw(b *batch.QuadBatch, camera mgl32.Mat4, width, height float64, time float64, alpha float64) {
	if width <= 0 || height <= 0 || alpha <= 0.001 || p.keyCount <= 0 {
		return
	}

	b.Begin()
	b.SetCamera(camera)
	defer b.End()

	useSkinIni := true
	upscroll := false
	scrollSpeed := defaultManiaScrollSpeed
	scaleSpeedWithBPM := false
	colWidthScale := 1.0
	stageOpacity := 1.0
	showKeyOverlay := true
	showColumnLines := true
	judgementScale := 1.0
	comboScale := 1.0
	if settings.Gameplay.Mania != nil {
		m := settings.Gameplay.Mania
		useSkinIni = m.UseSkinIni
		upscroll = m.Upscroll
		if m.ScrollSpeed > 0 {
			scrollSpeed = m.ScrollSpeed
		}
		scaleSpeedWithBPM = m.ScaleSpeedWithBPM
		if m.ColumnWidthScale > 0 {
			colWidthScale = m.ColumnWidthScale
		}
		stageOpacity = m.StageOpacity
		showKeyOverlay = m.ShowKeyOverlay
		showColumnLines = m.ShowColumnLines
		if m.JudgementScale > 0 {
			judgementScale = m.JudgementScale
		}
		if m.ComboScale > 0 {
			comboScale = m.ComboScale
		}
	}

	var ini *skin.ManiaKeyInfo
	if useSkinIni && skin.GetInfo() != nil {
		ini = skin.GetInfo().GetManiaInfo(p.keyCount)
	}
	upscroll = resolveUpscroll(upscroll, ini)

	hd := p.mods.Active(difficulty.Hidden)
	fl := p.mods.Active(difficulty.Flashlight)
	fi := p.mods.Active(difficulty.FadeIn)

	noteAlpha := 1.0

	s480 := height / 480.0
	s768 := height / 768.0

	// Reuse per-player scratch buffers to avoid per-frame allocations.
	p.ensureDrawScratch()
	colW := p.colWScratch[:p.keyCount]
	osuDef := isOsuDefaultActive()
	if ini != nil && len(ini.ColumnWidth) == p.keyCount {
		for c := 0; c < p.keyCount; c++ {
			colW[c] = math.Max(1.0, ini.ColumnWidth[c]*s480)
		}
	} else if osuDef {
		w := 30.0 * s480
		for c := range colW {
			colW[c] = w
		}
	} else {
		w := math.Min(92.0, (width*0.45)/float64(p.keyCount))
		for c := range colW {
			colW[c] = w
		}
	}

	// User config override: scale all column widths (osu!stable ColumnWidthScale).
	if colWidthScale != 1.0 {
		for c := range colW {
			colW[c] = math.Max(1.0, colW[c]*colWidthScale)
		}
	}

	colSpacing := p.colSpacingScratch[:max(0, p.keyCount-1)]
	if ini != nil {
		for c := 0; c < len(colSpacing) && c < len(ini.ColumnSpacing); c++ {
			colSpacing[c] = ini.ColumnSpacing[c] * s480
		}
	}

	splitGap, splitLeft := computeStageSplit(p.keyCount, ini, s480)

	stageW := splitGap
	for c := 0; c < p.keyCount; c++ {
		stageW += colW[c]
	}
	for _, sp := range colSpacing {
		stageW += sp
	}

	stageX := (width - stageW) / 2.0
	if ini != nil && ini.ColumnStartSet {
		stageX = ini.ColumnStart * s480
	}

	p.colXScratch = computeColumnX(p.keyCount, colW, colSpacing, stageX, splitGap, splitLeft, p.colXScratch)
	colX := p.colXScratch

	// Horizontal spans of the stage(s). When SplitStages is active the
	// playfield is drawn as two separate stages with a StageSeparation gap
	// between them, so full-width elements (barlines, judgement line,
	// StageHint) are drawn per span instead of crossing the gap.
	spanX := p.spanXScratch[:1]
	spanW := p.spanWScratch[:1]
	spanX[0] = stageX
	spanW[0] = stageW
	if splitGap > 0 && splitLeft > 0 && splitLeft < p.keyCount {
		leftW := 0.0
		for c := 0; c < splitLeft; c++ {
			leftW += colW[c]
			if c < len(colSpacing) {
				leftW += colSpacing[c]
			}
		}
		spanX = p.spanXScratch[:2]
		spanX[0] = stageX
		spanX[1] = stageX + leftW + splitGap
		spanW = p.spanWScratch[:2]
		spanW[0] = leftW
		spanW[1] = stageW - leftW - splitGap
	}

	hitPos := 402.0 * s480
	if ini != nil && ini.HitPosition > 0 {
		hp := ini.HitPosition
		if hp < 240 {
			hp = 240
		}
		if hp > 480 {
			hp = 480
		}
		hitPos = hp * s480
	}

	sign := -1.0
	if upscroll {
		sign = 1.0
		hitPos = height - hitPos
	}

	var keyTex, keyTexD, noteTex, holdTex, tailTex, headTex []string
	var judgeTex func(string) string
	judgeLineOn := true
	keysUnderNotes := false
	stageLeftTex := "mania-stage-left"
	stageRightTex := "mania-stage-right"
	stageHintTex := "mania-stage-hint"
	stageLightTex := "mania-stage-light"
	stageBottomTex := "mania-stage-bottom"
	lightingNTex := "lightingN"
	lightingLTex := "lightingL"
	comboFontName := ""
	noteScaleWidthOverride := 0.0
	bodyStyle := -1
	specialStyle := 0
	comboPos := 0.0
	scorePos := 0.0
	holdComboCol := color2.NewRGBA(1, 1, 1, 1)
	breakComboCol := color2.NewRGBA(1, 0, 0, 0)
	if osuDef {
		holdComboCol = color2.NewRGBA(1.0, 199.0/255.0, 51.0/255.0, 1.0)
		breakComboCol = color2.NewRGBA(1, 0, 0, 1)
	}

	if ini != nil {
		comboPos = ini.ComboPosition
		scorePos = ini.ScorePosition
		judgeLineOn = ini.JudgementLine
		keysUnderNotes = ini.KeysUnderNotes
		comboFontName = ini.FontCombo
		noteScaleWidthOverride = ini.WidthForNoteHeightScale * s480
		bodyStyle = ini.NoteBodyStyle
		specialStyle = ini.SpecialStyle
		holdComboCol = ini.ColourHold
		breakComboCol = ini.ColourBreak
		if ini.StageLeft != "" {
			stageLeftTex = ini.StageLeft
		}
		if ini.StageRight != "" {
			stageRightTex = ini.StageRight
		}
		if ini.StageHint != "" {
			stageHintTex = ini.StageHint
		}
		if ini.StageLight != "" {
			stageLightTex = ini.StageLight
		}
		if ini.StageBottom != "" {
			stageBottomTex = ini.StageBottom
		}
		if ini.LightingN != "" {
			lightingNTex = ini.LightingN
		}
		if ini.LightingL != "" {
			lightingLTex = ini.LightingL
		}
		judgeTex = func(key string) string {
			if t := ini.HitImages[key]; t != "" {
				return t
			}
			return "mania-hit" + key
		}
		keyTex, keyTexD = ini.KeyImages, ini.KeyImagesD
		noteTex, holdTex, tailTex = ini.NoteImages, ini.NoteImagesL, ini.NoteImagesT
		headTex = ini.NoteImagesH
	}
	// osu!stable skin.ini Version-based NoteBodyStyle default when unset:
	// Version < 2.5 defaults to Stretch (0); Version >= 2.5 defaults to RepeatTop (2).
	if bodyStyle < 0 {
		if info := skin.GetInfo(); info != nil && info.Version < 2.5 {
			bodyStyle = 0
		} else {
			bodyStyle = 2
		}
	}

	if comboPos > 0 {
		comboPos *= s480
	} else if osuDef {
		comboPos = 111.0 * s480
	} else {
		comboPos = height * 0.39
	}
	if scorePos > 0 {
		scorePos *= s480
	} else if osuDef {
		scorePos = 325.0 * s480
	} else {
		scorePos = height * 0.52
	}
	if upscroll {
		comboPos = height - comboPos
		scorePos = height - scorePos
	}

	scrollWindowMs := computeScrollWindowMs(scrollSpeed, p.mods, scaleSpeedWithBPM, p.refBase)
	scrollDistance := 402.0 * s480
	nowScroll := ScrollPosAt(p.scrollTable, time)

	// 1. StageLeft / StageRight (per stage span when SplitStages is active)
	if rg := skin.GetTexture(stageLeftTex); rg != nil {
		if !isPlaceholderTex(rg) {
			lw := float64(rg.Width) * s768
			for i := range spanX {
				multimode.DrawSkinTextureFlipped(b, rg, spanX[i]-lw, 0, lw, height, false, upscroll, color2.NewRGBA(1, 1, 1, float32(alpha)))
			}
		}
	} else {
		for i := range spanX {
			multimode.DrawRect(b, spanX[i]-6*s768, 0, 6*s768, height, color2.NewRGBA(0.7, 0.7, 0.85, float32(0.4*alpha)))
		}
	}
	if rg := skin.GetTexture(stageRightTex); rg != nil {
		if !isPlaceholderTex(rg) {
			rw := float64(rg.Width) * s768
			for i := range spanX {
				multimode.DrawSkinTextureFlipped(b, rg, spanX[i]+spanW[i], 0, rw, height, false, upscroll, color2.NewRGBA(1, 1, 1, float32(alpha)))
			}
		}
	} else {
		for i := range spanX {
			multimode.DrawRect(b, spanX[i]+spanW[i], 0, 6*s768, height, color2.NewRGBA(0.7, 0.7, 0.85, float32(0.4*alpha)))
		}
	}

	// 2. Per-column backgrounds
	for c := 0; c < p.keyCount; c++ {
		var bgCol color2.Color
		if ini != nil && c < len(ini.ColumnColors) {
			bgCol = ini.ColumnColors[c]
		} else if osuDef {
			bgCol = color2.NewRGBA(0, 0, 0, 1)
		} else {
			bgCol = color2.NewRGBA(0.06, 0.06, 0.09, 0.82)
		}
		bgCol.A *= float32(alpha * stageOpacity)
		if bgCol.A > 0.001 {
			multimode.DrawRect(b, colX[c], 0, colW[c], height, bgCol)
		}
	}

	// 3. ColumnLineWidth (0..keyCount) with ColourColumnLine
	lineCol := color2.NewRGBA(1, 1, 1, 1)
	if ini != nil {
		lineCol = ini.ColourColumnLine
	}
	lineCol.A *= float32(alpha)
	if showColumnLines && lineCol.A > 0.001 {
		for c := 0; c <= p.keyCount; c++ {
			lineW := 2.0 * 0.74 * s768
			if ini != nil && ini.ColumnLineWidthSet {
				if c < len(ini.ColumnLineWidth) {
					lineW = ini.ColumnLineWidth[c] * s480
				} else {
					lineW = 0
				}
			}
			if lineW <= 0 {
				continue
			}
			var lx float64
			if c == 0 {
				lx = colX[0] - lineW/2
			} else if c == p.keyCount {
				lx = colX[p.keyCount-1] + colW[p.keyCount-1] - lineW/2
			} else if splitGap > 0 && c == splitLeft {
				// Draw the inner edges of each split stage rather than a line across the empty gap.
				multimode.DrawRect(b, colX[c-1]+colW[c-1]-lineW/2, 0, lineW, height, lineCol)
				lx = colX[c] - lineW/2
			} else {
				gap := colX[c] - (colX[c-1] + colW[c-1])
				lx = colX[c] - gap/2 - lineW/2
			}
			multimode.DrawRect(b, lx, 0, lineW, height, lineCol)
		}
	}

	// 4. Barlines
	barlineH := 1.2
	barlineCol := color2.NewRGBA(1, 1, 1, 1)
	if ini != nil {
		barlineH = ini.BarlineHeight
		barlineCol = ini.ColourBarline
	}
	barlineCol.A *= float32(alpha)
	if barlineH > 0 && barlineCol.A > 0.001 && len(p.barLines) > 0 {
		bh := barlineH * s480
		if bh < 1.0 {
			bh = 1.0
		}
		for i, bt := range p.barLines {
			var bs float64
			if i < len(p.barLineScrolls) {
				bs = p.barLineScrolls[i]
			} else {
				bs = ScrollPosAt(p.scrollTable, bt)
			}
			by := noteYAt(hitPos, sign, bs, nowScroll, scrollWindowMs, scrollDistance)
			if by < -bh || by > height+bh {
				continue
			}
			for i := range spanX {
				multimode.DrawRect(b, spanX[i], by-bh/2, spanW[i], bh, barlineCol)
			}
		}
	}

	// 5. StageHint & JudgementLine
	// osu!stable draw order: barlines scroll BEHIND the stage hint and the
	// judgement line, while StageLight sits behind keys/notes — so hint and
	// judgement line are drawn here (after Barlines, before StageLight).
	if rg := skin.GetTexture(stageHintTex); rg != nil && !isPlaceholderTex(rg) {
		hintH := float64(rg.Height) * s768
		for i := range spanX {
			multimode.DrawSkinTextureFlipped(b, rg, spanX[i], hitPos-hintH/2, spanW[i], hintH, false, upscroll, color2.NewRGBA(1, 1, 1, float32(alpha)))
		}
	}
	if judgeLineOn {
		jCol := color2.NewRGBA(1, 1, 1, 1)
		if ini != nil {
			jCol = ini.ColourJudgementLine
		}
		jCol.A *= float32(0.9 * alpha)
		if jCol.A > 0.001 {
			jH := math.Max(1.0, s768)
			for i := range spanX {
				multimode.DrawRect(b, spanX[i], hitPos-jH/2, spanW[i], jH, jCol)
			}
		}
	}

	// 6. StageLight (column light beams with 250ms fade-out)
	stageLightFrames := skin.GetFrames(stageLightTex, true)
	hasStageLightFrames := len(stageLightFrames) > 0
	stageLightPlaceholder := hasStageLightFrames && isPlaceholderTex(stageLightFrames[0])
	if !stageLightPlaceholder {
		lightFPS := 60
		lightPos := 413.0
		if ini != nil {
			if ini.LightFramePerSecond > 0 {
				lightFPS = ini.LightFramePerSecond
			} else {
				lightFPS = 24
			}
			if ini.LightPosition > 0 {
				lightPos = ini.LightPosition
			}
		}
		lightAnchorY := lightPos * s480
		if upscroll {
			lightAnchorY = height - lightAnchorY
		}

		clockRate := multimode.ClockRate(p.mods)
		for c := 0; c < p.keyCount; c++ {
			lightFade := 0.0
			if p.keyStates[c] {
				lightFade = 1.0
			} else if c < len(p.colReleaseTime) {
				if releaseAge := (time - p.colReleaseTime[c]) / clockRate; releaseAge >= 0 && releaseAge < 250.0 {
					u := 1.0 - releaseAge/250.0
					lightFade = u * (0.35 + 0.65*u) // smooth 250ms osu!stable StageLight release decay
				}
			}
			if lightFade <= 0.001 {
				continue
			}

			var lightCol color2.Color
			if ini != nil && c < len(ini.ColumnLightColorsSet) && ini.ColumnLightColorsSet[c] {
				lc := ini.ColumnLightColors[c]
				if lc.A <= 0.001 {
					continue
				}
				lightCol = color2.NewRGBA(lc.R, lc.G, lc.B, lc.A*float32(lightFade*alpha))
			} else {
				col := maniaColumnColorStyled(c, p.keyCount, splitLeft, specialStyle)
				lightCol = color2.NewRGBA(float32(col[0]), float32(col[1]), float32(col[2]), float32(0.75*lightFade*alpha))
			}

			if hasStageLightFrames {
				frameIdx := 0
				if len(stageLightFrames) > 1 && c < len(p.colFlashTime) {
					pressAge := math.Max(0, (time-p.colFlashTime[c])/clockRate)
					frameIdx = int(pressAge*float64(lightFPS)/1000.0) % len(stageLightFrames)
				}
				rg := stageLightFrames[frameIdx]
				if rg != nil && !isPlaceholderTex(rg) {
					lh := float64(rg.Height) * s768
					ly := lightAnchorY - lh
					if upscroll {
						ly = lightAnchorY
					}
					b.SetAdditive(true)
					multimode.DrawSkinTextureFlipped(b, rg, colX[c], ly, colW[c], lh, false, upscroll, lightCol)
					b.SetAdditive(false)
				}
			} else {
				lh := 250.0 * s768
				ly := lightAnchorY - lh
				if upscroll {
					ly = lightAnchorY
				}
				b.SetAdditive(true)
				multimode.DrawRect(b, colX[c], ly, colW[c], lh, lightCol)
				b.SetAdditive(false)
			}
		}
	}

	// 7. Keys & Notes (ordered by KeysUnderNotes)
	animTime := time / multimode.ClockRate(p.mods)
	keyFlipY := upscroll && (ini == nil || ini.KeyFlipWhenUpsideDown)
	noteFlipY := upscroll && (ini == nil || ini.NoteFlipWhenUpsideDown)
	receptorY := height
	if upscroll {
		receptorY = 0
	}
	drawKeys := func() {
		for c := 0; c < p.keyCount; c++ {
			x := colX[c]
			cw := colW[c]
			white := color2.NewRGBA(1, 1, 1, float32(alpha))
			recRectY := receptorY
			if sign < 0 {
				recRectY = receptorY - cw
			}
			kind := maniaTexKindStyled(c, p.keyCount, splitLeft, specialStyle)
			if p.keyStates[c] {
				fallbackD := "mania-key" + kind + "D"
				texD := pickTexCol(keyTexD, c, fallbackD)
				if !drawManiaKey(b, texD, fallbackD, x+cw/2, height, cw, animTime, upscroll, keyFlipY, white) {
					col := maniaColumnColorStyled(c, p.keyCount, splitLeft, specialStyle)
					multimode.DrawRect(b, x, recRectY, cw, cw, color2.NewRGBA(float32(col[0]), float32(col[1]), float32(col[2]), float32(0.92*alpha)))
				}
			} else {
				fallback := "mania-key" + kind
				tex := pickTexCol(keyTex, c, fallback)
				if !drawManiaKey(b, tex, fallback, x+cw/2, height, cw, animTime, upscroll, keyFlipY, white) {
					multimode.DrawRect(b, x, recRectY, cw, cw, color2.NewRGBA(0.14, 0.14, 0.18, float32(0.92*alpha)))
					col := maniaColumnColorStyled(c, p.keyCount, splitLeft, specialStyle)
					accentH := math.Max(2.0, cw*0.08)
					accentY := recRectY
					if upscroll {
						accentY = recRectY + cw - accentH
					}
					multimode.DrawRect(b, x, accentY, cw, accentH, color2.NewRGBA(float32(col[0]), float32(col[1]), float32(col[2]), float32(0.85*alpha)))
				}
			}

			if showKeyOverlay && c < len(p.keyLabels) {
				multimode.DrawTextCentered(b, p.keyLabels[c], x+cw/2, receptorY+sign*cw*0.9, math.Min(18.0, cw*0.34),
					color2.NewRGBA(0.9, 0.9, 0.95, float32(0.65*alpha)))
			}
		}
	}

	drawCovers := func() {
		if hd || fi || fl {
			for i := range spanX {
				drawManiaCovers(b, spanX[i], spanW[i], height, float64(p.combo), upscroll, hd, fi, fl, alpha)
			}
		}
	}

	if keysUnderNotes {
		drawKeys()
		p.drawNotes(b, colX, colW, height, hitPos, nowScroll, scrollWindowMs, scrollDistance, sign, alpha, noteAlpha, time, animTime, noteScaleWidthOverride, bodyStyle, splitLeft, specialStyle, upscroll, noteFlipY, noteTex, headTex, holdTex, tailTex)
		drawCovers()
	} else {
		p.drawNotes(b, colX, colW, height, hitPos, nowScroll, scrollWindowMs, scrollDistance, sign, alpha, noteAlpha, time, animTime, noteScaleWidthOverride, bodyStyle, splitLeft, specialStyle, upscroll, noteFlipY, noteTex, headTex, holdTex, tailTex)
		drawCovers()
		drawKeys()
	}

	// 8. StageBottom
	if rg := skin.GetTexture(stageBottomTex); rg != nil && !isPlaceholderTex(rg) {
		bw := float64(rg.Width) * s768
		bh := float64(rg.Height) * s768
		bx := stageX + stageW/2 - bw/2
		by := height - bh
		if upscroll {
			by = 0
		}
		multimode.DrawSkinTextureFlipped(b, rg, bx, by, bw, bh, false, upscroll, color2.NewRGBA(1, 1, 1, float32(alpha)))
	}

	// 9. LightingN (non-miss hits only) & LightingL (while holding LN)
	clockRate := multimode.ClockRate(p.mods)
	holdingCols := make([]bool, p.keyCount)
	holdingStart := make([]float64, p.keyCount)
	anyHolding := false
	for _, n := range p.notes {
		if n.IsHold && n.Holding && !n.TailJudged && n.Column >= 0 && n.Column < p.keyCount {
			start := n.StartTime
			if n.Column < len(p.colHoldStartTime) && p.colHoldStartTime[n.Column] > -1e8 {
				start = p.colHoldStartTime[n.Column]
			}
			if !holdingCols[n.Column] || start > holdingStart[n.Column] {
				holdingStart[n.Column] = start
			}
			holdingCols[n.Column] = true
			anyHolding = true
		}
	}

	lightFPS := 60.0
	if info := skin.GetInfo(); info != nil && info.AnimationFramerate > 0 {
		lightFPS = info.AnimationFramerate
	}
	lightFrameTime := 1000.0 / lightFPS

	lightNFrames := skin.GetFrames(lightingNTex, true)
	if len(lightNFrames) > 0 && !isPlaceholderTex(lightNFrames[0]) {
		// Single-frame LightingN lasts 180ms with smooth scale/alpha decay;
		// multi-frame LightingN plays through all frames at AnimationFramerate (default 60 FPS).
		dur := lightFrameTime * float64(len(lightNFrames))
		if len(lightNFrames) == 1 {
			dur = 180.0
		}
		for c := 0; c < p.keyCount; c++ {
			if c >= len(p.burstTimes) {
				break
			}
			age := (time - p.burstTimes[c]) / clockRate
			if age < 0 || age >= dur {
				continue
			}
			idx := int(age / lightFrameTime)
			if idx >= len(lightNFrames) {
				idx = len(lightNFrames) - 1
			}
			rg := lightNFrames[idx]
			if isPlaceholderTex(rg) {
				continue
			}
			t := age / dur
			fade := 1.0
			scaleMult := 1.0
			if len(lightNFrames) == 1 {
				// Smooth EaseOut fade and gentle expansion for single-frame LightingN skins.
				u := 1.0 - t
				fade = u * u
				scaleMult = 0.92 + 0.24*(1.0-u*u)
			} else if t > 0.65 {
				u := (1.0 - t) / 0.35
				fade = u * u
			}
			// Crisp head-hit burst that cross-fades cleanly into LightingL when holding an LN.
			baseAlpha := 0.82
			if holdingCols[c] {
				colHoldAge := math.Max(0, (time-holdingStart[c])/clockRate)
				nMult, _, _ := computeLightingTransition(colHoldAge)
				baseAlpha *= nMult
			}
			lw := float64(rg.Width) * s768 * scaleMult
			lh := float64(rg.Height) * s768 * scaleMult
			if ini != nil && c < len(ini.LightingNWidth) && ini.LightingNWidth[c] > 0 && rg.Width > 0 {
				lw = ini.LightingNWidth[c] * s480 * scaleMult
				lh = lw * (float64(rg.Height) / float64(rg.Width))
			}
			b.SetAdditive(true)
			multimode.DrawSkinTextureFlipped(b, rg, colX[c]+colW[c]/2-lw/2, hitPos-lh/2, lw, lh, false, upscroll, color2.NewRGBA(1, 1, 1, float32(baseAlpha*fade*alpha)))
			b.SetAdditive(false)
		}
	}

	lightLFrames := skin.GetFrames(lightingLTex, true)
	if anyHolding && len(lightLFrames) > 0 && !isPlaceholderTex(lightLFrames[0]) {
		b.SetAdditive(true)
		for c := 0; c < p.keyCount; c++ {
			if !holdingCols[c] {
				continue
			}
			// Independent per-column hold animation phase starting from each LN's press time.
			colHoldAge := math.Max(0, (time-holdingStart[c])/clockRate)
			_, lAlphaMult, lScaleIn := computeLightingTransition(colHoldAge)
			if lAlphaMult <= 0.001 {
				continue
			}
			rg := resolveAnimFrame(lightLFrames, colHoldAge, lightFrameTime)
			if rg == nil || isPlaceholderTex(rg) {
				continue
			}
			lScale := lScaleIn
			if len(lightLFrames) == 1 {
				lScale *= 0.96 + 0.08*math.Sin(colHoldAge*0.025)
			}
			lw := float64(rg.Width) * s768 * lScale
			lh := float64(rg.Height) * s768 * lScale
			if ini != nil && c < len(ini.LightingLWidth) && ini.LightingLWidth[c] > 0 && rg.Width > 0 {
				lw = ini.LightingLWidth[c] * s480 * lScale
				lh = lw * (float64(rg.Height) / float64(rg.Width))
			}
			multimode.DrawSkinTextureFlipped(b, rg, colX[c]+colW[c]/2-lw/2, hitPos-lh/2, lw, lh, false, upscroll, color2.NewRGBA(1, 1, 1, float32(0.80*lAlphaMult*alpha)))
		}
		b.SetAdditive(false)
	}

	// 10. Vertical HP Bar on right of stage
	p.drawHPBar(b, stageX, stageW, height, s480, s768, time, alpha)

	// 11. Combo & Judgement Overlay
	p.drawOverlay(b, stageX, stageW, s768, alpha, time, comboPos, scorePos, comboFontName, judgeTex, comboScale, judgementScale, holdComboCol, breakComboCol)
}

func (p *ManiaPlayer) drawHPBar(b *batch.QuadBatch, stageX, stageW, height, s480, s768, time, alpha float64) {
	hpAlpha := alpha
	if settings.Gameplay.HpBar != nil {
		if !settings.Gameplay.HpBar.Show {
			return
		}
		hpAlpha *= settings.Gameplay.HpBar.Opacity
	}
	if hpAlpha <= 0.001 {
		return
	}

	hpVal := p.displayHP
	if hpVal < 0 {
		hpVal = 0
	}
	if hpVal > 1 {
		hpVal = 1
	}

	realTime := time / multimode.ClockRate(p.mods)
	tintR, tintG, tintB, lowGlow := computeLowHPPulse(hpVal, realTime)

	hpScale := 0.7 * s768
	anchorX := stageX + stageW + 6*s768
	anchorY := height - 4*s768

	bg := skin.GetTexture("scorebar-bg")
	hasBg := bg != nil && !isPlaceholderTex(bg)

	var barRg *texture.TextureRegion
	if barFrames := skin.GetFrames("scorebar-colour", true); len(barFrames) > 0 {
		barRg = resolveAnimFrame(barFrames, time, skinFrameTime(len(barFrames)))
		if isPlaceholderTex(barRg) {
			barRg = nil
		}
	}

	if hasBg || barRg != nil {
		offX, offY := 0.0, 0.0
		if hasBg {
			b.ResetTransform()
			b.SetColor(1, 1, 1, 1)
			b.SetColorM(color2.NewL(1))
			b.DrawStObject(
				vector.NewVec2d(anchorX, anchorY),
				vector.TopLeft,
				vector.NewVec2d(hpScale, hpScale),
				false, false,
				-math.Pi/2,
				color2.NewRGBA(1, 1, 1, float32(hpAlpha)),
				false,
				*bg,
			)
			if barRg != nil {
				if marker := skin.GetTextureSource("scorebar-marker", skin.GetSourceFromTexture(barRg)); marker != nil && !isPlaceholderTex(marker) {
					offX, offY = 7.5, 7.8
				} else {
					offX, offY = 3.0, 10.0
				}
			}
		}

		if barRg != nil && hpVal > 0 {
			barX := anchorX + offY*hpScale
			barY := anchorY - offX*hpScale
			sub := *barRg
			sub.U2 = barRg.U1 + (barRg.U2-barRg.U1)*float32(hpVal)
			sub.Width = barRg.Width * float32(hpVal)
			b.ResetTransform()
			b.SetColor(1, 1, 1, 1)
			b.SetColorM(color2.NewL(1))
			b.DrawStObject(
				vector.NewVec2d(barX, barY),
				vector.TopLeft,
				vector.NewVec2d(hpScale, hpScale),
				false, false,
				-math.Pi/2,
				color2.NewRGBA(float32(tintR), float32(tintG), float32(tintB), float32(hpAlpha)),
				false,
				sub,
			)
			if lowGlow > 0.001 {
				b.SetAdditive(true)
				b.DrawStObject(
					vector.NewVec2d(barX, barY),
					vector.TopLeft,
					vector.NewVec2d(hpScale, hpScale),
					false, false,
					-math.Pi/2,
					color2.NewRGBA(1.0, 0.22, 0.22, float32(lowGlow*hpAlpha)),
					false,
					sub,
				)
				b.SetAdditive(false)
			}
		}
		return
	}

	// Fallback vector HP bar when neither scorebar-bg nor scorebar-colour is present.
	b.ResetTransform()
	b.SetColor(1, 1, 1, 1)
	b.SetColorM(color2.NewL(1))
	hbW := math.Max(4.0, 3.0*s480)
	trackH := height * 0.58
	hbH := trackH * hpVal
	hbX := stageX + stageW + 10*s768
	multimode.DrawRect(b, hbX, height-trackH, hbW, trackH, color2.NewRGBA(0.08, 0.08, 0.12, float32(0.65*hpAlpha)))
	hbCol := color2.NewRGBA(0.35, 0.82, 0.98, float32(hpAlpha))
	if hpVal < 0.20 {
		p := lowGlow / 0.25
		hbCol = color2.NewRGBA(float32(0.94+0.06*p), float32(0.24+0.18*p), float32(0.24+0.10*p), float32(hpAlpha))
	} else if hpVal < 0.25 {
		hbCol = color2.NewRGBA(0.94, 0.24, 0.24, float32(hpAlpha))
	}
	if hbH > 0 {
		multimode.DrawRect(b, hbX, height-hbH, hbW, hbH, hbCol)
	}
}

// computeLightingTransition cross-fades a column's head-hit burst (LightingN)
// into its sustained hold glow (LightingL) over ~65ms real time.
func computeLightingTransition(holdAgeMs float64) (lightNMult, lightLAlpha, lightLScale float64) {
	const transMs = 65.0
	if holdAgeMs <= 0 {
		return 1.0, 0.0, 0.88
	}
	if holdAgeMs >= transMs {
		return 0.50, 1.0, 1.0
	}
	t := holdAgeMs / transMs
	ease := t * (2.0 - t)
	return 1.0 - 0.50*ease, ease, 0.88 + 0.12*ease
}

// holdBodyGlowAlpha returns the subtle additive brightness boost for an active
// held LN body, ramping smoothly over 60ms real time with a gentle pulse.
func holdBodyGlowAlpha(holdAgeMs float64) float64 {
	if holdAgeMs < 0 {
		return 0
	}
	ramp := math.Min(1.0, holdAgeMs/60.0)
	ease := ramp * (2.0 - ramp)
	pulse := 0.5 + 0.5*math.Sin(holdAgeMs*0.022)
	return (0.14 + 0.06*pulse) * ease
}

// computeLowHPPulse returns the bar tint and additive warning glow alpha when
// display HP is below 20%.
func computeLowHPPulse(hpVal, realTimeMs float64) (tintR, tintG, tintB, glowAlpha float64) {
	if hpVal <= 0 || hpVal >= 0.20 {
		return 1.0, 1.0, 1.0, 0.0
	}
	sev := (0.20 - hpVal) / 0.20
	pulse := 0.5 + 0.5*math.Sin(realTimeMs*0.015)
	gb := 1.0 - 0.55*sev*pulse
	return 1.0, gb, gb, 0.25 * sev * pulse
}

func smoothstep01(x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	return x * x * (3.0 - 2.0*x)
}

// computeComboBreakState returns the fade alpha, scaleY, and downward drop
// offset for a broken combo over 240ms real time.
func computeComboBreakState(ageMs, s768 float64) (alphaMult, scaleY, yOff float64, visible bool) {
	const breakDurMs = 240.0
	if ageMs < 0 || ageMs >= breakDurMs {
		return 0, 1.0, 0, false
	}
	t := ageMs / breakDurMs
	u := 1.0 - t
	return u * u, 1.0 - 0.14*t, 18.0 * s768 * (t * t), true
}

func drawManiaKey(b *batch.QuadBatch, name, fallback string, cx, screenH, cw, time float64, upscroll, flipY bool, col color2.Color) bool {
	tryDrawKey := func(texName string) bool {
		if texName == "" {
			return false
		}
		if frames := skin.GetFrames(texName, true); len(frames) > 1 {
			if rg := resolveAnimFrame(frames, time, skinFrameTime(len(frames))); rg != nil && rg.Width > 0 && rg.Height > 0 {
				h := float64(rg.Height) * (screenH / 768.0)
				y := screenH - h
				if upscroll {
					y = 0
				}
				return multimode.DrawSkinTextureFlipped(b, rg, cx-cw/2, y, cw, h, false, flipY, col)
			}
		}
		if rg := skin.GetTexture(texName); rg != nil && rg.Width > 0 && rg.Height > 0 {
			h := float64(rg.Height) * (screenH / 768.0)
			y := screenH - h
			if upscroll {
				y = 0
			}
			return multimode.DrawSkinTextureFlipped(b, rg, cx-cw/2, y, cw, h, false, flipY, col)
		}
		if frames := skin.GetFrames(texName, false); len(frames) > 0 {
			if rg := resolveAnimFrame(frames, time, skinFrameTime(len(frames))); rg != nil && rg.Width > 0 && rg.Height > 0 {
				h := float64(rg.Height) * (screenH / 768.0)
				y := screenH - h
				if upscroll {
					y = 0
				}
				return multimode.DrawSkinTextureFlipped(b, rg, cx-cw/2, y, cw, h, false, flipY, col)
			}
		}
		return false
	}
	if tryDrawKey(name) {
		return true
	}
	if fallback != "" && fallback != name {
		return tryDrawKey(fallback)
	}
	return false
}

func pickTexCol(list []string, col int, fallback string) string {
	if col >= 0 && col < len(list) && list[col] != "" {
		return list[col]
	}
	return fallback
}

type resolvedTail struct {
	frames      []*texture.TextureRegion
	fromHead    bool
	placeholder bool
}

func resolveNoteFramesCol(col, keyCount, splitLeft, specialStyle int, noteTex []string) []*texture.TextureRegion {
	if col >= 0 && col < len(noteTex) && noteTex[col] != "" {
		if frames := skin.GetFrames(noteTex[col], true); len(frames) > 0 {
			return frames
		}
	}
	return skin.GetFrames("mania-note"+maniaTexKindStyled(col, keyCount, splitLeft, specialStyle), true)
}

func resolveHeadFramesCol(col, keyCount, splitLeft, specialStyle int, headTex, noteTex []string) []*texture.TextureRegion {
	if col >= 0 && col < len(headTex) && headTex[col] != "" {
		if frames := skin.GetFrames(headTex[col], true); len(frames) > 0 {
			return frames
		}
	}
	if col >= 0 && col < len(noteTex) && noteTex[col] != "" {
		if frames := skin.GetFrames(noteTex[col], true); len(frames) > 0 {
			return frames
		}
	}
	prefix := "mania-note" + maniaTexKindStyled(col, keyCount, splitLeft, specialStyle)
	if frames := skin.GetFrames(prefix+"H", true); len(frames) > 0 {
		return frames
	}
	return skin.GetFrames(prefix, true)
}

func resolveHoldFramesCol(col, keyCount, splitLeft, specialStyle int, holdTex []string) []*texture.TextureRegion {
	if col >= 0 && col < len(holdTex) && holdTex[col] != "" {
		if frames := skin.GetFrames(holdTex[col], true); len(frames) > 0 {
			return frames
		}
	}
	return skin.GetFrames("mania-note"+maniaTexKindStyled(col, keyCount, splitLeft, specialStyle)+"L", true)
}

func resolveTailFramesCol(col, keyCount, splitLeft, specialStyle int, tailTex, headTex, noteTex []string) resolvedTail {
	if col >= 0 && col < len(tailTex) && tailTex[col] != "" {
		if frames := skin.GetFrames(tailTex[col], true); len(frames) > 0 {
			if isPlaceholderTex(frames[0]) {
				return resolvedTail{placeholder: true}
			}
			return resolvedTail{frames: frames}
		}
	}
	if col >= 0 && col < len(headTex) && headTex[col] != "" {
		if frames := skin.GetFrames(headTex[col], true); len(frames) > 0 && !isPlaceholderTex(frames[0]) {
			return resolvedTail{frames: frames, fromHead: true}
		}
	}
	if col >= 0 && col < len(noteTex) && noteTex[col] != "" {
		if frames := skin.GetFrames(noteTex[col], true); len(frames) > 0 && !isPlaceholderTex(frames[0]) {
			return resolvedTail{frames: frames, fromHead: true}
		}
	}
	prefix := "mania-note" + maniaTexKindStyled(col, keyCount, splitLeft, specialStyle)
	if frames := skin.GetFrames(prefix+"T", true); len(frames) > 0 {
		if isPlaceholderTex(frames[0]) {
			return resolvedTail{placeholder: true}
		}
		return resolvedTail{frames: frames}
	}
	if frames := skin.GetFrames(prefix+"H", true); len(frames) > 0 && !isPlaceholderTex(frames[0]) {
		return resolvedTail{frames: frames, fromHead: true}
	}
	if frames := skin.GetFrames(prefix, true); len(frames) > 0 && !isPlaceholderTex(frames[0]) {
		return resolvedTail{frames: frames, fromHead: true}
	}
	return resolvedTail{}
}

// emitLNBodySlices yields visible vertical sub-quads (y, h, v0, v1) for an LN
// body across NoteBodyStyle 0 (Stretch), 2 (RepeatTop), 3 (RepeatBottom), and
// 4 (RepeatTopAndBottom), clipped cleanly to [0, screenH] for both downscroll
// and upscroll with zero allocations.
func emitLNBodySlices(topY, bodyH, unitH, screenH float64, bodyStyle int, upscroll bool, emit func(y, h, v0, v1 float64)) {
	if bodyH <= 0 || screenH <= 0 {
		return
	}
	if bodyStyle == 0 || unitH < 0.5 {
		botY := topY + bodyH
		visTop := math.Max(topY, 0)
		visBot := math.Min(botY, screenH)
		if visBot <= visTop {
			return
		}
		f0 := (visTop - topY) / bodyH
		f1 := (visBot - topY) / bodyH
		if upscroll {
			emit(visTop, visBot-visTop, 1.0-f1, 1.0-f0)
		} else {
			emit(visTop, visBot-visTop, f0, f1)
		}
		return
	}
	if bodyStyle == 4 {
		// RepeatTopAndBottom: anchor top half to topY and bottom half to botY.
		halfH := bodyH * 0.5
		topStyle, botStyle := 2, 3
		if upscroll {
			topStyle, botStyle = 3, 2
		}
		emitLNBodySlices(topY, halfH, unitH, screenH, topStyle, upscroll, emit)
		emitLNBodySlices(topY+halfH, bodyH-halfH, unitH, screenH, botStyle, upscroll, emit)
		return
	}

	botY := topY + bodyH
	repeatBottom := bodyStyle == 3

	// RepeatTop anchors the top of the sprite (v=0) at the tail edge (topY downscroll, botY upscroll).
	// RepeatBottom anchors the bottom of the sprite (v=1) at the head edge (botY downscroll, topY upscroll).
	anchorAtBot := (repeatBottom && !upscroll) || (!repeatBottom && upscroll)
	useVStart := repeatBottom

	if !anchorAtBot {
		curY := topY
		if curY < -unitH {
			skip := math.Floor((-curY) / unitH)
			curY += skip * unitH
		}
		for curY < botY-0.01 && curY <= screenH {
			segH := math.Min(unitH, botY-curY)
			if curY+segH >= 0 && curY <= screenH {
				frac := segH / unitH
				if useVStart {
					emit(curY, segH, 1.0-frac, 1.0)
				} else {
					emit(curY, segH, 0, frac)
				}
			}
			curY += segH
		}
	} else {
		segEnd := botY
		if segEnd > screenH+unitH {
			skip := math.Floor((segEnd - screenH) / unitH)
			segEnd -= skip * unitH
		}
		for segEnd > topY+0.01 && segEnd >= 0 {
			segH := math.Min(unitH, segEnd-topY)
			curY := segEnd - segH
			if curY+segH >= 0 && curY <= screenH {
				frac := segH / unitH
				if useVStart {
					emit(curY, segH, 1.0-frac, 1.0)
				} else {
					emit(curY, segH, 0, frac)
				}
			}
			segEnd -= segH
		}
	}
}

func drawLNBody(b *batch.QuadBatch, holdRg *texture.TextureRegion, x, topY, cw, bodyH, height float64, bodyStyle int, upscroll bool, tint color2.Color) {
	if holdRg == nil || bodyH <= 0 || cw <= 0 || holdRg.Width <= 0 || holdRg.Height <= 0 {
		return
	}
	unitH := cw * (float64(holdRg.Height) / float64(holdRg.Width))
	emitLNBodySlices(topY, bodyH, unitH, height, bodyStyle, upscroll, func(y, h, v0, v1 float64) {
		multimode.DrawSkinTextureSubRect(b, holdRg, x, y, cw, h, 0, v0, 1, v1, upscroll, tint)
	})
}

// maniaFrameCacheKey identifies the skin-frame-resolution inputs so the
// per-column frame caches can be reused across frames. The resolve* functions
// are deterministic given these inputs and skin.GetFrames itself memoizes,
// so reusing the slices produces identical renders with zero per-frame allocs.
type maniaFrameCacheKey struct {
	keyCount, splitLeft, specialStyle int
	noteTex, headTex, holdTex, tailTex string
}

// refreshFrameCaches re-resolves the per-column note/head/hold/tail frame
// caches in-place when the skin configuration changed since the last frame.
func (p *ManiaPlayer) refreshFrameCaches(splitLeft, specialStyle int, noteTex, headTex, holdTex, tailTex []string) {
	key := maniaFrameCacheKey{p.keyCount, splitLeft, specialStyle, strings.Join(noteTex, "\x00"), strings.Join(headTex, "\x00"), strings.Join(holdTex, "\x00"), strings.Join(tailTex, "\x00")}
	if p.frameCacheKey == key && len(p.noteFrameCache) == p.keyCount {
		return
	}
	p.frameCacheKey = key
	if cap(p.noteFrameCache) < p.keyCount {
		p.noteFrameCache = make([][]*texture.TextureRegion, p.keyCount)
		p.headFrameCache = make([][]*texture.TextureRegion, p.keyCount)
		p.holdFrameCache = make([][]*texture.TextureRegion, p.keyCount)
		p.tailCache = make([]resolvedTail, p.keyCount)
	}
	p.noteFrameCache = p.noteFrameCache[:p.keyCount]
	p.headFrameCache = p.headFrameCache[:p.keyCount]
	p.holdFrameCache = p.holdFrameCache[:p.keyCount]
	p.tailCache = p.tailCache[:p.keyCount]
	for c := 0; c < p.keyCount; c++ {
		p.noteFrameCache[c] = resolveNoteFramesCol(c, p.keyCount, splitLeft, specialStyle, noteTex)
		p.headFrameCache[c] = resolveHeadFramesCol(c, p.keyCount, splitLeft, specialStyle, headTex, noteTex)
		p.holdFrameCache[c] = resolveHoldFramesCol(c, p.keyCount, splitLeft, specialStyle, holdTex)
		p.tailCache[c] = resolveTailFramesCol(c, p.keyCount, splitLeft, specialStyle, tailTex, headTex, noteTex)
	}
}

func (p *ManiaPlayer) drawNotes(b *batch.QuadBatch, colX, colW []float64, height, hitY, nowScroll, scrollWindowMs, scrollDistance, sign, alpha, noteAlpha, time, animTime, noteScaleWidthOverride float64, bodyStyle, splitLeft, specialStyle int, upscroll, noteFlipY bool, noteTex, headTex, holdTex, tailTex []string) {
	p.refreshFrameCaches(splitLeft, specialStyle, noteTex, headTex, holdTex, tailTex)
	noteFrameCache := p.noteFrameCache
	headFrameCache := p.headFrameCache
	holdFrameCache := p.holdFrameCache
	tailCache := p.tailCache

	noteHeightFor := func(rg *texture.TextureRegion, cw float64) float64 {
		if rg == nil || rg.Width <= 0 || rg.Height <= 0 {
			return maniaNoteHeight
		}
		nw := cw
		if noteScaleWidthOverride > 0 {
			nw = noteScaleWidthOverride
		}
		return nw * (float64(rg.Height) / float64(rg.Width))
	}

	for _, n := range p.notes {
		if n.Column < 0 || n.Column >= p.keyCount {
			continue
		}

		y := noteYAt(hitY, sign, n.StartScroll, nowScroll, scrollWindowMs, scrollDistance)

		col := maniaColumnColorStyled(n.Column, p.keyCount, splitLeft, specialStyle)
		x := colX[n.Column]
		cw := colW[n.Column]
		a := noteAlpha

		if !n.IsHold {
			if n.HeadJudged {
				continue
			}
			if y < -cw*4 || y > height+cw*4 {
				continue
			}
			c := color2.NewRGBA(float32(col[0]), float32(col[1]), float32(col[2]), float32(0.92*a*alpha))
			white := color2.NewRGBA(1, 1, 1, float32(a*alpha))
			frames := noteFrameCache[n.Column]
			rg := resolveAnimFrame(frames, animTime, skinFrameTime(len(frames)))
			if rg != nil && !isPlaceholderTex(rg) {
				nh := noteHeightFor(rg, cw)
				ny := y - nh
				if upscroll {
					ny = y
				}
				multimode.DrawSkinTextureFlipped(b, rg, x, ny, cw, nh, false, noteFlipY, white)
			} else if rg == nil {
				ny := y - maniaNoteHeight
				if upscroll {
					ny = y
				}
				multimode.DrawRect(b, x, ny, cw, maniaNoteHeight, c)
			}
			continue
		}

		if n.Missed || n.Dropped {
			if time > n.EndTime+250 {
				continue
			}
		} else if n.TailJudged {
			continue
		}

		y2 := noteYAt(hitY, sign, n.EndScroll, nowScroll, scrollWindowMs, scrollDistance)

		headY := y
		if n.Holding && time >= n.StartTime {
			if sign < 0 {
				headY = math.Min(headY, hitY)
			} else {
				headY = math.Max(headY, hitY)
			}
		}

		if math.Max(headY, y2) < -cw*4 && math.Min(headY, y2) < -cw*4 {
			continue
		}
		if math.Min(headY, y2) > height+cw*4 && math.Max(headY, y2) > height+cw*4 {
			continue
		}

		tint := color2.NewRGBA(1, 1, 1, float32(a*alpha))
		vecHeadCol := color2.NewRGBA(float32(col[0]), float32(col[1]), float32(col[2]), float32(0.92*a*alpha))
		vecBodyCol := color2.NewRGBA(float32(col[0]), float32(col[1]), float32(col[2]), float32(0.32*a*alpha))
		lnGlowAlpha := 0.0
		if n.Missed || n.Dropped {
			tint = color2.NewRGBA(0.35, 0.35, 0.35, float32(a*alpha))
			vecHeadCol = color2.NewRGBA(float32(col[0]*0.35), float32(col[1]*0.35), float32(col[2]*0.35), float32(0.92*a*alpha))
			vecBodyCol = color2.NewRGBA(float32(col[0]*0.35), float32(col[1]*0.35), float32(col[2]*0.35), float32(0.32*a*alpha))
		} else if n.Holding {
			holdStart := n.StartTime
			if n.Column < len(p.colHoldStartTime) && p.colHoldStartTime[n.Column] > -1e8 {
				holdStart = p.colHoldStartTime[n.Column]
			}
			holdAge := math.Max(0, (time-holdStart)/multimode.ClockRate(p.mods))
			lnGlowAlpha = holdBodyGlowAlpha(holdAge)
			vecBodyCol = color2.NewRGBA(
				float32(math.Min(1.0, col[0]+0.12)),
				float32(math.Min(1.0, col[1]+0.12)),
				float32(math.Min(1.0, col[2]+0.12)),
				float32((0.32+0.85*lnGlowAlpha)*a*alpha),
			)
		}

		headFrames := headFrameCache[n.Column]
		headRg := resolveAnimFrame(headFrames, time, skinFrameTime(len(headFrames)))
		headH := maniaNoteHeight
		if headRg != nil && !isPlaceholderTex(headRg) {
			headH = noteHeightFor(headRg, cw)
		} else if headRg != nil {
			headH = 0
		}

		tailInfo := tailCache[n.Column]
		var tailRg *texture.TextureRegion
		tailH := 0.0
		if !tailInfo.placeholder && len(tailInfo.frames) > 0 {
			tailRg = resolveAnimFrame(tailInfo.frames, time, skinFrameTime(len(tailInfo.frames)))
			if tailRg != nil && !isPlaceholderTex(tailRg) {
				tailH = noteHeightFor(tailRg, cw)
			} else {
				tailRg = nil
			}
		}

		topY, botY, ty, tailFlipY := computeLNVerticalBounds(headY, y2, headH, tailH, upscroll)
		bodyTop, bodyBot := topY, botY
		// Negative SV can invert an unheld LN so tail sits beyond head; render body across the inverted span cleanly.
		if !n.Holding && bodyTop > bodyBot {
			bodyTop, bodyBot = bodyBot, bodyTop
		}

		holdFrames := holdFrameCache[n.Column]
		holdRg := resolveAnimFrame(holdFrames, time, skinFrameTime(len(holdFrames)))
		useVecBody := false
		if bodyBot > bodyTop {
			bodyH := bodyBot - bodyTop
			if holdRg != nil {
				if !isPlaceholderTex(holdRg) {
					drawLNBody(b, holdRg, x, bodyTop, cw, bodyH, height, bodyStyle, upscroll, tint)
					if lnGlowAlpha > 0.001 {
						glowTint := color2.NewRGBA(1, 1, 1, float32(lnGlowAlpha*a*alpha))
						b.SetAdditive(true)
						drawLNBody(b, holdRg, x, bodyTop, cw, bodyH, height, bodyStyle, upscroll, glowTint)
						b.SetAdditive(false)
					}
				}
			} else {
				drawTop := math.Max(bodyTop, -cw*2)
				drawBot := math.Min(bodyBot, height+cw*2)
				if drawBot > drawTop {
					multimode.DrawRect(b, x, drawTop, cw, drawBot-drawTop, vecBodyCol)
				}
				useVecBody = true
			}
		}

		// Tail sprite: NoteImage*T is authored pointing downward and must flip vertically
		// in downscroll (tailFlipY = !upscroll), matching LegacyHoldNoteTailPiece.
		if tailH > 0 && tailRg != nil {
			if !n.Holding {
				multimode.DrawSkinTextureFlipped(b, tailRg, x, ty, cw, tailH, false, tailFlipY, tint)
			} else if !upscroll {
				if y2 <= headY {
					multimode.DrawSkinTextureFlipped(b, tailRg, x, ty, cw, tailH, false, tailFlipY, tint)
				} else if ty < headY {
					visH := headY - ty
					frac := visH / tailH
					multimode.DrawSkinTextureSubRect(b, tailRg, x, ty, cw, visH, 0, 1.0-frac, 1, 1, tailFlipY, tint)
				}
			} else {
				if y2 >= headY {
					multimode.DrawSkinTextureFlipped(b, tailRg, x, ty, cw, tailH, false, tailFlipY, tint)
				} else if ty+tailH > headY {
					visH := ty + tailH - headY
					frac := visH / tailH
					multimode.DrawSkinTextureSubRect(b, tailRg, x, headY, cw, visH, 0, 1.0-frac, 1, 1, tailFlipY, tint)
				}
			}
		} else if useVecBody && bodyBot > bodyTop {
			if !upscroll {
				multimode.DrawRect(b, x, bodyTop-5, cw, 5, vecHeadCol)
			} else {
				multimode.DrawRect(b, x, bodyBot, cw, 5, vecHeadCol)
			}
		}

		// Head sprite (hide once a held LN's tail has passed the receptor).
		tailPassed := n.Holding && ((!upscroll && y2 > headY) || (upscroll && y2 < headY))
		if !tailPassed {
			if headRg != nil {
				if !isPlaceholderTex(headRg) {
					hy := headY - headH
					if upscroll {
						hy = headY
					}
					multimode.DrawSkinTextureFlipped(b, headRg, x, hy, cw, headH, false, upscroll, tint)
				}
			} else {
				multimode.DrawRect(b, x, headY-maniaNoteHeight/2, cw, maniaNoteHeight, vecHeadCol)
			}
		}
	}
}

func computeLNVerticalBounds(headY, y2, headH, tailH float64, upscroll bool) (topY, botY, tailY float64, tailFlipY bool) {
	tailFlipY = !upscroll
	if !upscroll {
		// Downscroll: tail is anchored above y2 ([y2 - tailH, y2]), body ends at tail center y2 - tailH/2.
		topY = y2 - tailH/2
		botY = headY - headH/2
		tailY = y2 - tailH
		return topY, botY, tailY, tailFlipY
	}
	// Upscroll: tail is anchored below y2 ([y2, y2 + tailH]), body ends at tail center y2 + tailH/2.
	topY = headY + headH/2
	botY = y2 + tailH/2
	tailY = y2
	return topY, botY, tailY, tailFlipY
}

// maniaTexKind returns the osu!stable column key type ("S", "1", "2") used to
// build skin texture names for the given column.
func maniaTexKind(c, keyCount int) string {
	return maniaTexKindStyled(c, keyCount, 0, 0)
}

// maniaTexKindStyled resolves the column key type ("S", "1", "2") respecting
// SplitStages (independent symmetric halves) and SpecialStyle (1=left S, 2=right S).
func maniaTexKindStyled(c, keyCount, splitLeft, specialStyle int) string {
	if splitLeft > 0 && splitLeft < keyCount {
		if c < splitLeft {
			return maniaTexKindStyled(c, splitLeft, 0, specialStyle)
		}
		return maniaTexKindStyled(c-splitLeft, keyCount-splitLeft, 0, specialStyle)
	}
	if keyCount%2 == 0 && specialStyle == 1 {
		if c == 0 {
			return "S"
		}
		if (c-1)%2 == 0 {
			return "1"
		}
		return "2"
	}
	if keyCount%2 == 0 && specialStyle == 2 {
		if c == keyCount-1 {
			return "S"
		}
		if c%2 == 0 {
			return "1"
		}
		return "2"
	}
	if keyCount%2 == 1 && c == keyCount/2 {
		return "S"
	}
	d := c
	if keyCount-1-c < d {
		d = keyCount - 1 - c
	}
	if d%2 == 0 {
		return "1"
	}
	return "2"
}

func maniaColumnColor(c, keyCount int) [3]float64 {
	return maniaColumnColorStyled(c, keyCount, 0, 0)
}

func maniaColumnColorStyled(c, keyCount, splitLeft, specialStyle int) [3]float64 {
	switch maniaTexKindStyled(c, keyCount, splitLeft, specialStyle) {
	case "S":
		return [3]float64{1.0, 0.85, 0.25}
	case "1":
		return [3]float64{0.95, 0.95, 0.98}
	default:
		return [3]float64{0.28, 0.72, 1.0}
	}
}

func (p *ManiaPlayer) drawOverlay(b *batch.QuadBatch, stageX, stageW, s768, alpha, time, comboPos, scorePos float64, comboFontName string, judgeTex func(string) string, comboScale, judgementScale float64, holdComboCol, breakComboCol color2.Color) {
	b.ResetTransform()
	b.SetColor(1, 1, 1, 1)
	b.SetColorM(color2.NewL(1))
	cx := stageX + stageW/2

	drawCombo := func(val int64, yPos, scaleY float64, comboCol color2.Color) {
		if comboCol.A <= 0.001 {
			return
		}
		var f *font.Font
		if comboFontName != "" {
			f = skin.GetFontDirect(comboFontName)
		}
		if f == nil {
			f = skin.GetFont("combo")
		}
		if f == nil {
			f = skin.GetFont("score")
		}
		comboText := strconv.FormatInt(val, 10)
		if f != nil {
			comboSize := f.GetSize() * s768 * comboScale
			b.ResetTransform()
			b.SetScale(1, scaleY)
			b.SetColor(1, 1, 1, 1)
			b.SetColorM(color2.NewL(1))
			// Draw per-digit so vertical scaleY pop/shrink does not stretch font.go's X advance.
			if math.Abs(scaleY-1.0) > 0.001 && f.GetSize() > 0 {
				totalW := f.GetWidth(comboSize, comboText)
				digitScale := comboSize / f.GetSize()
				curX := cx - totalW/2.0
				for i, r := range comboText {
					ch := string(r)
					if i > 0 {
						curX -= f.Overlap * digitScale
					}
					f.DrawOriginRotationColor(b, curX, yPos, vector.CentreLeft, comboSize, 0, false, comboCol, ch)
					curX += f.GetWidth(comboSize, ch)
				}
			} else {
				f.DrawOriginRotationColor(b, cx, yPos, vector.Centre, comboSize, 0, false, comboCol, comboText)
			}
			b.ResetTransform()
		} else {
			fallbackCol := color2.NewRGBA(comboCol.R, comboCol.G, comboCol.B, float32(0.85)*comboCol.A)
			multimode.DrawTextCentered(b, comboText, cx, yPos, 58*s768*scaleY*comboScale, fallbackCol)
		}
	}

	clockRate := multimode.ClockRate(p.mods)
	if p.combo > 0 {
		scaleY := 1.0
		// osu!stable Mania combo pop: 100ms EaseOut (1.4 -> 1.0).
		if age := (time - p.comboPopTime) / clockRate; age >= 0 && age < 100.0 {
			u := 1.0 - age/100.0
			scaleY = 1.0 + 0.4*(u*u)
		}
		comboCol := color2.NewRGBA(1, 1, 1, float32(alpha))
		// Smoothly blend into/out of ColourHold over ~80ms instead of hard-snapping on release.
		holdT := smoothstep01(p.holdComboBlend)
		if holdT > 0.001 {
			pulse := 0.5 + 0.5*math.Sin((time/clockRate)*0.022)
			scaleY *= 1.0 + 0.04*pulse*holdT
			hr := holdComboCol.R + (1.0-holdComboCol.R)*float32(0.18*pulse)
			hg := holdComboCol.G + (1.0-holdComboCol.G)*float32(0.18*pulse)
			hb := holdComboCol.B + (1.0-holdComboCol.B)*float32(0.18*pulse)
			ft := float32(holdT)
			r := 1.0 + (hr-1.0)*ft
			g := 1.0 + (hg-1.0)*ft
			bl := 1.0 + (hb-1.0)*ft
			a := 1.0 + (holdComboCol.A-1.0)*ft
			comboCol = color2.NewRGBA(r, g, bl, a*float32(alpha))
		}
		drawCombo(p.combo, comboPos, scaleY, comboCol)
	} else if p.comboBreakVal > 0 && breakComboCol.A > 0.001 {
		age := (time - p.comboBreakTime) / clockRate
		if fade, breakScaleY, dropY, ok := computeComboBreakState(age, s768); ok {
			col := color2.NewRGBA(breakComboCol.R, breakComboCol.G, breakComboCol.B, breakComboCol.A*float32(fade*alpha))
			drawCombo(p.comboBreakVal, comboPos+dropY, breakScaleY, col)
		}
	}

	if p.lastJudgeText != "" {
		// osu!stable Mania judgement: 0..50ms EaseOut 0.6->1.1, 50..100ms 1.1->1.0, 140..240ms fade-out.
		age := (time - p.lastJudgeTime) / clockRate
		if age >= 0 && age < 240.0 {
			fade := 1.0
			jScale := 1.0
			yOff := 0.0
			isMiss := p.lastJudgeText == "MISS" || p.lastJudgeText == "Miss"
			switch {
			case age < 50.0:
				t := age / 50.0
				ease := 1.0 - (1.0-t)*(1.0-t)
				fade = 0.5 + 0.5*ease
				jScale = 0.6 + 0.5*ease
			case age < 100.0:
				t := (age - 50.0) / 50.0
				jScale = 1.1 - 0.1*t
			case age >= 140.0:
				t := (age - 140.0) / 100.0
				fade = 1.0 - t
				if isMiss {
					yOff = 14.0 * s768 * t
					jScale = 1.0 - 0.12*t
				}
			}
			if fade > 0.001 {
				key := maniaJudgeKey(p.lastJudgeText)
				tex := ""
				if judgeTex != nil && key != "" {
					tex = judgeTex(key)
				}
				if tex == "" {
					tex = maniaJudgeTexture(p.lastJudgeText)
				}
				var frames []*texture.TextureRegion
				if tex != "" {
					frames = skin.GetFrames(tex, true)
				}
				if len(frames) > 0 && !isPlaceholderTex(frames[0]) {
					// Animated judgements (e.g. rainbow MAX/300g) run at AnimationFramerate or 60 FPS when multi-frame.
					jFrameTime := skinFrameTime(len(frames))
					if len(frames) > 1 {
						if info := skin.GetInfo(); info != nil && info.AnimationFramerate > 0 {
							jFrameTime = 1000.0 / info.AnimationFramerate
						} else if len(frames) >= 4 {
							jFrameTime = 1000.0 / 30.0
						}
					}
					rg := resolveAnimFrame(frames, age, jFrameTime)
					if rg != nil && !isPlaceholderTex(rg) {
						jw := float64(rg.Width) * s768 * jScale * judgementScale
						jh := float64(rg.Height) * s768 * jScale * judgementScale
						multimode.DrawSkinTextureFlipped(b, rg, cx-jw/2, scorePos+yOff-jh/2, jw, jh, false, false, color2.NewRGBA(1, 1, 1, float32(fade*alpha)))
						return
					}
				}
				multimode.DrawTextCentered(b, p.lastJudgeText, cx, scorePos+yOff, 34*s768*jScale*judgementScale,
					color2.NewRGBA(p.lastJudgeCol.R, p.lastJudgeCol.G, p.lastJudgeCol.B, float32(fade*alpha)))
			}
		}
	}
}

func maniaJudgeKey(text string) string {
	switch text {
	case "MAX":
		return "300g"
	case "300":
		return "300"
	case "200":
		return "200"
	case "100":
		return "100"
	case "50":
		return "50"
	case "MISS", "Miss":
		return "0"
	}
	return ""
}

// maniaJudgeTexture maps judgement text to its osu!stable skin texture name.
func maniaJudgeTexture(text string) string {
	switch text {
	case "MAX":
		return "mania-hit300g"
	case "300":
		return "mania-hit300"
	case "200":
		return "mania-hit200"
	case "100":
		return "mania-hit100"
	case "50":
		return "mania-hit50"
	case "MISS":
		return "mania-hit0"
	}
	return ""
}
