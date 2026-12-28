package overlays

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/wieku/danser-go/app/beatmap"
	camera2 "github.com/wieku/danser-go/app/bmath/camera"
	"github.com/wieku/danser-go/app/graphics"
	"github.com/wieku/danser-go/app/rulesets/multimode"
	"github.com/wieku/danser-go/app/rulesets/osu/performance/api"
	"github.com/wieku/danser-go/app/settings"
	"github.com/wieku/danser-go/app/skin"
	"github.com/wieku/danser-go/app/states/components/overlays/play"
	"github.com/wieku/danser-go/framework/bass"
	"github.com/wieku/danser-go/framework/graphics/batch"
	"github.com/wieku/danser-go/framework/graphics/font"
	"github.com/wieku/danser-go/framework/graphics/shape"
	"github.com/wieku/danser-go/framework/math/animation"
	color2 "github.com/wieku/danser-go/framework/math/color"
	"github.com/wieku/danser-go/framework/math/vector"
)

// MultiModeOverlay renders danser's osu!standard HUD and results screen verbatim
// for the Taiko, Catch the Fruit and Mania rulesets. Every component is the same
// type used by overlays/play.ScoreOverlay, only fed from a multimode.HUDState
// snapshot and drawn through an explicit camera so the layout stays identical.
type MultiModeOverlay struct {
	modePlayer multimode.ModePlayer
	beatMap    *beatmap.BeatMap
	camera     *camera2.Camera

	width  float64
	height float64

	lastTime float64
	music    bass.ITrack

	ScaledHeight float64
	ScaledWidth  float64

	hpBar         *play.HpBar
	comboCounter  *play.ComboCounter
	hitErrorMeter *play.HitErrorMeter
	ppDisplay     *play.PPDisplay
	hitDisplay    *play.HitDisplay
	strainGraph   *play.StrainGraph

	scoreGlider *animation.TargetGlider
	accGlider   *animation.TargetGlider

	scoreFont *font.Font

	modTextures []string

	panel       *play.RankingPanel
	resultsFade *animation.Glider
	beatmapEnd  float64
	created     bool

	hpSections []vector.Vector2d
	lastHPTime float64

	lastCombo  int64
	lastHitSeq int64

	modNames []string

	keyCounts     []int64
	lastKeyStates []bool

	progress      float64
	shapeRenderer *shape.Renderer
}

var _ Overlay = (*MultiModeOverlay)(nil)

// NewMultiModeOverlay returns an overlay drawing the standard HUD for the given
// mode player. width/height are the playfield size in unscaled units.
func NewMultiModeOverlay(mp multimode.ModePlayer, bMap *beatmap.BeatMap, width, height float64) *MultiModeOverlay {
	loadFonts()

	o := &MultiModeOverlay{
		modePlayer: mp,
		beatMap:    bMap,
		width:      width,
		height:     height,

		ScaledHeight: 768.0,
		ScaledWidth:  settings.Graphics.GetAspectRatio() * 768.0,

		lastHPTime: -1,
		beatmapEnd: math.Inf(1),
	}

	o.camera = camera2.NewCamera()
	o.camera.SetViewportF(0, int(o.ScaledHeight), int(o.ScaledWidth), 0)
	o.camera.Update()

	initMode := multimode.ModeStandard
	if mp != nil {
		initMode = mp.GetHUDState().Mode
	}

	o.hpBar = play.NewHpBar()
	o.comboCounter = play.NewComboCounter()
	o.hitErrorMeter = play.NewMultiModeHitErrorMeter(o.ScaledWidth, o.ScaledHeight, bMap.Diff, initMode)
	o.ppDisplay = play.NewPPDisplay(bMap.Diff.Mods)
	o.hitDisplay = play.NewMultiModeHitDisplay()

	if sp, ok := mp.(interface{ GetStrainPeaks() []float64 }); ok {
		if peaks := sp.GetStrainPeaks(); len(peaks) > 1 {
			o.strainGraph = play.NewStrainGraph(bMap, api.StrainPeaks{Total: peaks}, false, true)
			o.strainGraph.SetBaseLine(0)
			if initMode == multimode.ModeTaiko &&
				settings.Gameplay.StrainGraph.YPosition >= 200 &&
				settings.Gameplay.StrainGraph.YPosition <= 480 {
				// Place Taiko StrainGraph cleanly below the Taiko track (which sits around
				// height*0.41) so it never overlaps taiko-bar-left or the drum combo.
				o.strainGraph.SetOverrideY(o.ScaledHeight - 20)
			}
		}
	}

	o.scoreGlider = animation.NewTargetGlider(0, 0)
	o.accGlider = animation.NewTargetGlider(100, 2)

	o.scoreFont = skin.GetFont("score")

	o.resultsFade = animation.NewGlider(0)

	o.modNames = []string{}

	return o
}

// SetBeatmapEnd tells the overlay at which song time the results screen fades in.
func (o *MultiModeOverlay) SetBeatmapEnd(end float64) {
	o.beatmapEnd = end
}

func (o *MultiModeOverlay) Update(time float64) {
	if o == nil || o.modePlayer == nil {
		return
	}

	o.lastTime = time

	hud := o.modePlayer.GetHUDState()

	// Key press counts for osu!stable KeyOverlay: prefer exact ruleset counters
	// when provided (avoids dropping sub-frame taps or stalling on fast streams).
	if len(hud.KeyPressCounts) > 0 {
		for len(o.keyCounts) < len(hud.KeyPressCounts) {
			o.keyCounts = append(o.keyCounts, 0)
		}
		for i, c := range hud.KeyPressCounts {
			o.keyCounts[i] = c
		}
		o.lastKeyStates = append(o.lastKeyStates[:0], hud.KeyStates...)
	} else {
		for len(o.keyCounts) < len(hud.KeyStates) {
			o.keyCounts = append(o.keyCounts, 0)
		}
		for len(o.lastKeyStates) < len(hud.KeyStates) {
			o.lastKeyStates = append(o.lastKeyStates, false)
		}
		for i := range hud.KeyStates {
			if hud.KeyStates[i] && !o.lastKeyStates[i] {
				o.keyCounts[i]++
			}
		}
		o.lastKeyStates = append(o.lastKeyStates[:0], hud.KeyStates...)
	}

	if hud.Mode != multimode.ModeMania {
		o.hpBar.SetHp(hud.HP)
		o.hpBar.Update(time)
	}

	o.hitDisplay.UpdateCounts(uint(hud.CountGeki+hud.Count300), uint(hud.CountKatu+hud.Count100), uint(hud.Count50), uint(hud.CountMiss), 0)

	if o.strainGraph != nil {
		o.strainGraph.SetTimes(0, time)
	}

	if hud.Combo > o.lastCombo {
		for i := o.lastCombo; i < hud.Combo; i++ {
			o.comboCounter.Increase()
		}
	} else if hud.Combo < o.lastCombo {
		o.comboCounter.Reset()
		for i := int64(0); i < hud.Combo; i++ {
			o.comboCounter.Increase()
		}
	}
	o.comboCounter.Update(time)

	o.lastCombo = hud.Combo

	if len(hud.PendingHitErrors) > 0 {
		for _, ev := range hud.PendingHitErrors {
			o.hitErrorMeter.Add(ev.Time, ev.Delta, false)
		}
		o.lastHitSeq = hud.HitEventSeq
	} else if hud.HitEventSeq > o.lastHitSeq {
		o.hitErrorMeter.Add(hud.LastHitTime, hud.LastHitDelta, false)
		o.lastHitSeq = hud.HitEventSeq
	}
	o.hitErrorMeter.Update(time)

	o.ppDisplay.Add(api.PPv2Results{Total: hud.PP})
	o.ppDisplay.Update(time)

	o.scoreGlider.SetValue(float64(hud.Score), settings.Gameplay.Score.StaticScore)
	o.scoreGlider.Update(time)

	o.accGlider.SetValue(hud.Accuracy*100, settings.Gameplay.Score.StaticAccuracy)
	o.accGlider.Update(time)

	if time < o.beatmapEnd && (o.lastHPTime < 0 || time-o.lastHPTime >= 100.0) {
		o.hpSections = append(o.hpSections, vector.NewVec2d(time, hud.HP))
		o.lastHPTime = time
	}

	// Song progress for the score pie/bar (-1..0 green lead-in, 0..1 active play).
	if o.beatMap != nil && len(o.beatMap.HitObjects) > 0 {
		startTime := o.beatMap.HitObjects[0].GetStartTime()
		endTime := o.beatMap.HitObjects[len(o.beatMap.HitObjects)-1].GetEndTime()
		if time < startTime && startTime > 0 {
			o.progress = math.Min(math.Max(-1.0+time/startTime, -1.0), 0.0)
		} else {
			p := (time - startTime) / math.Max(1, endTime-startTime)
			o.progress = math.Min(math.Max(p, 0), 1)
		}
	}

	names := o.beatMap.Diff.GetModStringFull()
	if !equalStrings(names, o.modNames) {
		o.modNames = append([]string{}, names...)
	}

	if o.panel == nil && !o.created && settings.Gameplay.ShowResultsScreen && time >= o.beatmapEnd && !hud.Failed {
		o.created = true

		if len(o.hpSections) == 0 {
			o.hpSections = append(o.hpSections, vector.NewVec2d(0, hud.HP))
		}

		o.panel = play.NewMultiModeRankingPanel(hud, o.beatMap, o.hitErrorMeter, o.hpSections)

		resultsTime := settings.Gameplay.ResultsScreenTime * 1000

		o.resultsFade.AddEventS(time, time+500, 0, 1)
		o.resultsFade.AddEventS(time+resultsTime+500, time+resultsTime+1000, 1, 0)
	}

	if o.panel != nil {
		o.panel.Update(time)
	}

	o.resultsFade.Update(time)
}

// SetMusic stores the current track.
func (o *MultiModeOverlay) SetMusic(music bass.ITrack) {
	o.music = music
}

// DisableAudioSubmission forwards to the combo counter.
func (o *MultiModeOverlay) DisableAudioSubmission(b bool) {
	o.comboCounter.DisableAudioSubmission(b)
}

// IsBroken reports that the overlay is never broken by the cursor.
func (o *MultiModeOverlay) IsBroken(cursor *graphics.Cursor) bool {
	return false
}

// ShouldDrawHUDBeforeCursor reports that the HUD is drawn after the cursor.
func (o *MultiModeOverlay) ShouldDrawHUDBeforeCursor() bool {
	return false
}

func (o *MultiModeOverlay) DrawBackground(b *batch.QuadBatch, colors []color2.Color, alpha float64) {
}

func (o *MultiModeOverlay) DrawBeforeObjects(b *batch.QuadBatch, colors []color2.Color, alpha float64) {
}

func (o *MultiModeOverlay) DrawNormal(b *batch.QuadBatch, colors []color2.Color, alpha float64) {
}

// col builds a color literal without relying on any constructor helper.
func col(r, g, b, a float64) color2.Color {
	return color2.Color{
		R: float32(r),
		G: float32(g),
		B: float32(b),
		A: float32(a),
	}
}

// DrawHUD renders the standard HUD and, once the beatmap ends, the results screen.
func (o *MultiModeOverlay) DrawHUD(batch *batch.QuadBatch, colors []color2.Color, alpha float64) {
	if o == nil || o.modePlayer == nil {
		return
	}

	prev := batch.Projection
	batch.SetCamera(o.camera.GetProjectionView())
	batch.ResetTransform()
	defer batch.SetCamera(prev)

	hud := o.modePlayer.GetHUDState()

	hudAlpha := alpha * (1 - o.resultsFade.GetValue())

	if hudAlpha > 0.001 {
		if settings.Gameplay.HpBar.Show && hud.Mode != multimode.ModeMania {
			o.hpBar.Draw(batch, hudAlpha)
		}

		if settings.Gameplay.HitErrorMeter.Show && hud.Mode != multimode.ModeCatch {
			o.hitErrorMeter.Draw(batch, hudAlpha)
		}

		if settings.Gameplay.PPCounter.Show {
			o.ppDisplay.Draw(batch, hudAlpha)
		}

		if settings.Gameplay.HitCounter.Show {
			o.drawModeHitCounter(batch, hud, hudAlpha)
		}

		if o.strainGraph != nil {
			o.strainGraph.Draw(batch, hudAlpha)
		}

		// 1:1 Standard ScoreOverlay: score + accuracy top-right, with danser's
		// exact circular progress pie & circularmetre ring to the left of accuracy.
		grade := hud.Grade
		if grade == "" {
			grade = "D"
		}
		gradeX := o.ScaledWidth - 60
		gradeY := 130.0
		gradeScale := 1.0

		if settings.Gameplay.Score.Show {
			scoreAlpha := settings.Gameplay.Score.Opacity * hudAlpha

			if scoreAlpha > 0.001 {
				scoreScale := settings.Gameplay.Score.Scale
				xOff := settings.Gameplay.Score.XOffset
				yOff := settings.Gameplay.Score.YOffset
				rightOffset := -9.6 * scoreScale

				scoreVal := int64(math.Round(o.scoreGlider.GetValue()))
				if scoreVal < 0 {
					scoreVal = 0
				}
				score := fmt.Sprintf("%08d", scoreVal)
				acc := fmt.Sprintf("%5.2f%%", o.accGlider.GetValue())

				if o.scoreFont != nil {
					scoreSize := o.scoreFont.GetSize() * scoreScale * 0.96
					scoreOverlap := o.scoreFont.Overlap * scoreSize / o.scoreFont.GetSize()

					accSize := scoreSize * 0.6
					accOverlap := o.scoreFont.Overlap * accSize / o.scoreFont.GetSize()
					accYPos := scoreSize + 4.8*scoreScale

					accOffset := o.ScaledWidth - o.scoreFont.GetWidthMonospaced(accSize, "99.99%") + accOverlap - 38.4*scoreScale + rightOffset
					pieX := accOffset + xOff
					pieY := accYPos + accSize/2 + yOff

					batch.Flush()
					if o.shapeRenderer == nil {
						o.shapeRenderer = shape.NewRenderer()
					}
					o.shapeRenderer.SetCamera(o.camera.GetProjectionView())

					if settings.Gameplay.Score.ProgressBar == "Pie" {
						if o.progress < 0.0 {
							o.shapeRenderer.SetColor(0.4, 0.8, 0.4, 0.6*scoreAlpha)
						} else {
							o.shapeRenderer.SetColor(1, 1, 1, 0.6*scoreAlpha)
						}
						o.shapeRenderer.Begin()
						o.shapeRenderer.DrawCircleProgressS(vector.NewVec2f(float32(pieX), float32(pieY)), 16*float32(scoreScale), 40, float32(o.progress))
						o.shapeRenderer.End()

						if metre := skin.GetTextureSource("circularmetre", skin.LOCAL); metre != nil {
							batch.ResetTransform()
							batch.SetColor(1, 1, 1, scoreAlpha)
							batch.SetTranslation(vector.NewVec2d(pieX, pieY))
							batch.SetScale(scoreScale, scoreScale)
							batch.SetSubScale(1, 1)
							batch.DrawTexture(*metre)
						} else {
							multimode.DrawRing(batch, pieX, pieY, 16.5*scoreScale, 1.8*scoreScale, col(1, 1, 1, 0.85*scoreAlpha))
						}

						gradeX = accOffset - 44.8*scoreScale + xOff
					} else {
						if o.progress > 0.0 {
							thickness := barThickness * scoreScale
							var positionX, positionY, bWidth float64

							switch settings.Gameplay.Score.ProgressBar {
							case "BottomRight":
								bWidth = barWidth * 0.694 * scoreScale
								positionX = o.ScaledWidth - bWidth
								positionY = 736
								bWidth = 188
							case "Bottom":
								positionX = 0
								positionY = o.ScaledHeight - thickness
								bWidth = o.ScaledWidth
							default:
								positionX = o.ScaledWidth - (12+barWidth)*scoreScale + xOff
								positionY = scoreSize - 2*scoreScale + yOff
								bWidth = barWidth * scoreScale
							}

							positionY += thickness / 2

							o.shapeRenderer.SetColor(1, 1, 0.5, 0.5*scoreAlpha)
							o.shapeRenderer.Begin()
							o.shapeRenderer.SetAdditive(true)
							o.shapeRenderer.DrawLine(float32(positionX), float32(positionY), float32(positionX+o.progress*bWidth), float32(positionY), float32(thickness))
							o.shapeRenderer.SetAdditive(false)
							o.shapeRenderer.End()
						}

						gradeX = accOffset + xOff
					}

					batch.ResetTransform()
					batch.SetColor(1, 1, 1, scoreAlpha)
					o.scoreFont.DrawOrigin(batch, o.ScaledWidth+rightOffset+scoreOverlap+xOff, yOff, vector.TopRight, scoreSize, true, score)
					o.scoreFont.DrawOrigin(batch, o.ScaledWidth+rightOffset+accOverlap+xOff, accYPos+yOff, vector.TopRight, accSize, true, acc)

					gradeY = pieY
					gradeScale = scoreScale * 0.8
				} else {
					multimode.DrawTextRight(batch, score, o.ScaledWidth-10+xOff, 10+yOff, 30*scoreScale, col(1, 1, 1, scoreAlpha))
					multimode.DrawTextRight(batch, acc, o.ScaledWidth-10+xOff, 44+yOff, 16*scoreScale, col(1, 1, 1, scoreAlpha))
				}
			}
		}

		if settings.Gameplay.Score.Show && settings.Gameplay.Score.ShowGradeAlways {
			if !multimode.DrawSkinTextureFit(batch, gradeSkinName(grade), gradeX, gradeY, 44*gradeScale, 40*gradeScale, col(1, 1, 1, hudAlpha)) {
				multimode.DrawTextRight(batch, grade, gradeX+12, gradeY, 22*gradeScale, col(1, 1, 1, hudAlpha))
			}
		}

		if settings.Gameplay.Mods.Show {
			modAlpha := settings.Gameplay.Mods.Opacity * hudAlpha
			if settings.Gameplay.Mods.HideInReplays && o.beatMap != nil && len(o.beatMap.HitObjects) > 0 {
				startT := o.beatMap.HitObjects[0].GetStartTime()
				if o.lastTime > startT {
					fade := 1.0 - (o.lastTime-startT)/5000.0
					if fade < 0 {
						fade = 0
					}
					modAlpha *= fade
				}
			}
			if modAlpha > 0.001 {
				modScale := settings.Gameplay.Mods.Scale
				modX := o.ScaledWidth - 48.0*modScale + settings.Gameplay.Mods.XOffset
				modY := 150.0 + settings.Gameplay.Mods.YOffset
				step := (80.0 + settings.Gameplay.Mods.AdditionalSpacing) * modScale
				if settings.Gameplay.Mods.FoldInReplays {
					step = (16.0 + settings.Gameplay.Mods.AdditionalSpacing) * modScale
				}
				for _, s := range o.modNames {
					baseName := strings.Split(s, ":")[0]
					if !settings.Gameplay.Mods.ShowLazerMod && baseName == "Lazer" {
						continue
					}
					if hud.Mode == multimode.ModeMania && baseName == "LastMod" {
						baseName = "Mirror"
					}
					texName := "selection-mod-" + strings.ToLower(baseName)
					if tw, th, ok := multimode.GetSkinTextureSize(texName); ok {
						multimode.DrawSkinTexture(batch, texName, modX, modY, tw*modScale, th*modScale, col(1, 1, 1, modAlpha))
					} else {
						// Skin lacks the icon (e.g. selection-mod-mirror /
						// selection-mod-fadein / selection-mod-random): fall
						// back to the short mod acronym so the mod stays
						// visible and evenly spaced.
						label := multimode.ModAcronym(baseName)
						if label == "" {
							label = baseName
						}
						multimode.DrawRectCentered(batch, modX, modY, 34*modScale, 24*modScale, col(0.08, 0.08, 0.12, 0.82*modAlpha))
						multimode.DrawTextCentered(batch, label, modX+modScale, modY+modScale, 15.0*modScale, col(0, 0, 0, 0.75*modAlpha))
						multimode.DrawTextCentered(batch, label, modX, modY, 15.0*modScale, col(1, 1, 1, modAlpha))
					}
					modX -= step
				}
			}
		}

		// osu!stable KeyOverlay on the right edge (disabled in osu!mania).
		if settings.Gameplay.KeyOverlay.Show && hud.Mode != multimode.ModeMania && len(hud.KeyStates) > 0 {
			o.drawKeyOverlay(batch, hud, hudAlpha)
		}
	}

	if o.panel != nil && o.resultsFade.GetValue() > 0.001 {
		o.panel.Draw(batch, o.resultsFade.GetValue())
	}

	batch.SetColor(1, 1, 1, 1)
}

// drawModeHitCounter draws a mode-specific, color-coded hit counter showing
// every active judgement bucket (Mania: MAX/300/200/100/50/Miss,
// Taiko: 300/100/Miss, Catch: 300/100/50/Miss).
func (o *MultiModeOverlay) drawModeHitCounter(batch *batch.QuadBatch, hud multimode.HUDState, alpha float64) {
	hcAlpha := settings.Gameplay.HitCounter.Opacity * alpha
	if hcAlpha < 0.001 {
		return
	}

	type hitEntry struct {
		label string
		val   int64
		r, g, b float64
	}

	var entries []hitEntry
	switch hud.Mode {
	case multimode.ModeMania:
		entries = []hitEntry{
			{"MAX", hud.CountGeki, 0.62, 0.96, 1.0},
			{"300", hud.Count300, 1.0, 0.86, 0.25},
			{"200", hud.CountKatu, 0.42, 0.96, 0.38},
			{"100", hud.Count100, 0.35, 0.68, 1.0},
			{"50", hud.Count50, 0.78, 0.52, 0.96},
			{"X", hud.CountMiss, 1.0, 0.30, 0.30},
		}
	case multimode.ModeTaiko:
		entries = []hitEntry{
			{"300", hud.Count300, 0.35, 0.85, 1.0},
			{"100", hud.Count100, 0.42, 0.96, 0.38},
			{"X", hud.CountMiss, 1.0, 0.30, 0.30},
		}
	case multimode.ModeCatch:
		// osu!catch: omit tiny droplets (Count50) from the 300/100/50 counter so
		// droplets are not mislabeled as 50s; show Fruits (300), Drops (100), and Misses (X).
		entries = []hitEntry{
			{"300", hud.Count300, 0.35, 0.85, 1.0},
			{"100", hud.Count100, 0.42, 0.96, 0.38},
			{"X", hud.CountMiss, 1.0, 0.30, 0.30},
		}
	default:
		return
	}

	scale := settings.Gameplay.HitCounter.Scale
	if scale <= 0 {
		scale = 1.0
	}
	baseX := settings.Gameplay.HitCounter.XPosition + 6
	baseY := settings.Gameplay.HitCounter.YPosition
	spacing := 44.0 * scale

	valSize := 16.0 * scale
	lblSize := 9.5 * scale

	for i, e := range entries {
		cx := baseX + float64(i)*spacing + spacing*0.4
		valText := strconv.FormatInt(e.val, 10)
		multimode.DrawTextCentered(batch, valText, cx+scale, baseY+scale, valSize, col(0, 0, 0, hcAlpha*0.8))
		multimode.DrawTextCentered(batch, valText, cx, baseY, valSize, col(e.r, e.g, e.b, hcAlpha))
		multimode.DrawTextCentered(batch, e.label, cx+scale*0.7, baseY+14*scale+scale*0.7, lblSize, col(0, 0, 0, hcAlpha*0.65))
		multimode.DrawTextCentered(batch, e.label, cx, baseY+14*scale, lblSize, col(e.r, e.g, e.b, hcAlpha*0.8))
	}
}

// drawKeyOverlay draws the osu!stable KeyOverlay: a vertical stack of key boxes
// on the right edge, lit up on press and showing the rising-edge press count.
func (o *MultiModeOverlay) drawKeyOverlay(batch *batch.QuadBatch, hud multimode.HUDState, alpha float64) {
	keyAlpha := settings.Gameplay.KeyOverlay.Opacity * alpha
	if keyAlpha < 0.001 {
		return
	}

	scale := settings.Gameplay.KeyOverlay.Scale
	n := len(hud.KeyStates)

	spacing := 47.0 * scale
	centerY := o.ScaledHeight * 0.56
	if hud.Mode == multimode.ModeTaiko {
		centerY = o.ScaledHeight * 0.80
	}
	startY := centerY - (float64(n)-1)*spacing/2

	for i := 0; i < n; i++ {
		x := o.ScaledWidth - 32*scale + settings.Gameplay.KeyOverlay.XOffset
		y := startY + spacing*float64(i) + settings.Gameplay.KeyOverlay.YOffset

		keySize := 36.0 * scale
		tint := col(1, 1, 1, keyAlpha)
		if hud.KeyStates[i] {
			keySize = 32.0 * scale
			tint = col(1.0, 0.87, 0.0, keyAlpha)
		}

		if !multimode.DrawSkinTextureFit(batch, "inputoverlay-key", x, y, keySize, keySize, tint) {
			bgCol := col(0.15, 0.15, 0.15, 0.7*keyAlpha)
			if hud.KeyStates[i] {
				bgCol = col(0.3, 1, 1, 0.85*keyAlpha)
			}
			multimode.DrawRectCentered(batch, x, y, keySize*0.92, keySize*0.92, bgCol)
		}

		text := ""
		if i < len(hud.KeyLabels) {
			text = hud.KeyLabels[i]
		}
		if i < len(o.keyCounts) && o.keyCounts[i] > 0 {
			text = strconv.FormatInt(o.keyCounts[i], 10)
		}

		if text != "" {
			txtCol := col(0, 0, 0, keyAlpha)
			if c, ok := skin.TryGetColor(skin.InputOverlayText); ok {
				txtCol = col(float64(c.R), float64(c.G), float64(c.B), keyAlpha)
			}
			if hud.KeyStates[i] {
				txtCol = col(0, 0, 0, keyAlpha)
			}
			multimode.DrawTextCentered(batch, text, x, y, 13*scale, txtCol)
		}
	}
}

// gradeSkinName maps a letter grade to the matching skin ranking icon. Skin
// texture lookups are case-sensitive and osu! skins ship the lowercase names
// ("ranking-x-small" etc.), matching the osu!standard ScoreOverlay.
func gradeSkinName(grade string) string {
	switch grade {
	case "SSH", "Silver SS":
		return "ranking-xh-small"
	case "SS":
		return "ranking-x-small"
	case "SH", "Silver S", "Silver SH":
		return "ranking-sh-small"
	case "S":
		return "ranking-s-small"
	case "Silver A":
		return "ranking-a-small"
	case "Silver B":
		return "ranking-b-small"
	case "A":
		return "ranking-a-small"
	case "B":
		return "ranking-b-small"
	case "C":
		return "ranking-c-small"
	case "D":
		return "ranking-d-small"
	default:
		return ""
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}

	return true
}
