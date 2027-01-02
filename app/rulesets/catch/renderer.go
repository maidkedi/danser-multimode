package catch

import (
	"math"
	"sort"
	"strconv"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/rulesets/multimode"
	"github.com/wieku/danser-go/app/settings"
	"github.com/wieku/danser-go/app/skin"
	"github.com/wieku/danser-go/framework/graphics/batch"
	"github.com/wieku/danser-go/framework/graphics/texture"
	color2 "github.com/wieku/danser-go/framework/math/color"
	"github.com/wieku/danser-go/framework/math/vector"
)

var _ multimode.ModePlayer = (*CatchPlayer)(nil)

const (
	pfRatioW        = 512.0
	pfScreenH       = 480.0
	catcherPlayY    = 412.0 // osu!stable plate surface Y in 640x480 coordinates
	plateFruitScale = 0.52  // caught fruits on plate & detached pile are ~half falling size in osu!stable
	missFade        = 250.0 // osu!stable missed fruit drop/fade duration (ms)
	ghostLife       = 260.0 // osu!stable dash/hyperdash afterimage duration (ms)
	beamLife        = 360.0
	beamHeight      = 0.66
	comboYOff       = 195.0
	comboPopLife    = 300.0 // osu!stable combo pop & echo duration (ms)
	comboPopScale   = 0.25
	comboEchoMult   = 1.40
	splashLife      = 140.0 // caught fruit landing splash glow duration (ms)

	// Hidden fade-out window (osu!stable catch): fruits fade smoothly from
	// fully visible to invisible between these approach-progress values.
	hdFadeStart = 0.40
	hdFadeEnd   = 0.72

	// Flashlight clear-spotlight radii in osu! pixels (full / medium / narrow).
	flFullRadius   = 145.0
	flMediumRadius = 110.0
	flNarrowRadius = 80.0
	flMaxDim       = 0.98
	flGridCols     = 32
	flGridRows     = 24
)

// fruitColors are the fallback object palettes when the skin has no ComboColors.
var fruitColors = [4]color2.Color{
	color2.NewRGBA(1.0, 0.25, 0.45, 1.0),
	color2.NewRGBA(1.0, 0.6, 0.15, 1.0),
	color2.NewRGBA(0.55, 0.95, 0.25, 1.0),
	color2.NewRGBA(0.2, 0.75, 1.0, 1.0),
}

// bananaColors are the 3 osu!stable banana yellow/gold tint variants.
var bananaColors = [3]color2.Color{
	color2.NewIRGBA(255, 240, 0, 255),
	color2.NewIRGBA(255, 192, 0, 255),
	color2.NewIRGBA(214, 221, 28, 255),
}

func bananaTintAt(idx int, alpha float64) color2.Color {
	i := ((idx % len(bananaColors)) + len(bananaColors)) % len(bananaColors)
	return withAlpha(bananaColors[i], alpha)
}

// bananaFallScale computes osu!stable's smooth scale-in growth as a banana
// enters from the top of the playfield (0.25x -> 1.0x over first 38% of fall).
func bananaFallScale(progress, scaleMult float64) float64 {
	if scaleMult <= 0 {
		scaleMult = 1.0
	}
	t := clamp(progress/0.38, 0.0, 1.0)
	ease := 1.0 - (1.0-t)*(1.0-t)*(1.0-t)
	return (0.25 + 0.75*ease) * scaleMult
}

// catchBeamMetrics computes osu!stable combo + kiai scaling for catcher-anchored hit lighting:
// compact/slender flame at low combo, taller laser-like plume reaching through combo at 180-200+,
// boosted during Kiai.
func catchBeamMetrics(combo int64, kiai bool) (heightFrac, widthMult, alphaMult float64) {
	comboT := clamp(float64(combo)/200.0, 0.0, 1.0)
	heightFrac = 0.22 + 0.36*comboT
	widthMult = 0.78 + 0.38*comboT
	alphaMult = 0.72 + 0.32*comboT
	if kiai {
		heightFrac = math.Min(0.72, heightFrac*1.20)
		widthMult *= 1.15
		alphaMult = math.Min(1.25, alphaMult*1.18)
	}
	return heightFrac, widthMult, alphaMult
}

// fruitTextures are the osu! stable skin texture names cycled with obj.ColorIndex.
var fruitTextures = [4]string{"fruit-apple", "fruit-grapes", "fruit-orange", "fruit-pear"}

// paletteIndex normalises a palette index into the 0..3 cycle.
func paletteIndex(idx int) int {
	i := idx % 4
	if i < 0 {
		i += 4
	}
	return i
}

// fruitColorAt returns the palette colour for idx with the given alpha, preferring
// the skin's ComboColors when present.
func fruitColorAt(idx int, alpha float64) color2.Color {
	if info := skin.GetInfo(); info != nil && len(info.ComboColors) > 0 {
		cc := info.ComboColors
		c := cc[((idx%len(cc))+len(cc))%len(cc)]
		return withAlpha(c, alpha)
	}
	return withAlpha(fruitColors[paletteIndex(idx)], alpha)
}

func hyperDashCatcherColor(alpha float64) color2.Color {
	if info := skin.GetInfo(); info != nil {
		return withAlpha(info.HyperDashColor, alpha)
	}
	return color2.NewRGBA(1, 0, 0, f32(alpha))
}

func hyperDashAfterImageColor(alpha float64) color2.Color {
	if info := skin.GetInfo(); info != nil {
		c := info.HyperDashAfterImageColor
		// Skins like Motionctb+(white) set HyperDashAfterImage: 0,0,0,0 to keep
		// bright translucent neutral afterimages instead of solid black silhouettes.
		if c.R == 0 && c.G == 0 && c.B == 0 {
			return color2.NewRGBA(1, 1, 1, f32(alpha*0.78))
		}
		return withAlpha(c, alpha*0.78)
	}
	return color2.NewRGBA(1, 0, 0, f32(alpha*0.78))
}

func hyperDashFruitColor(alpha float64) color2.Color {
	if info := skin.GetInfo(); info != nil {
		return withAlpha(info.HyperDashFruitColor, alpha)
	}
	return color2.NewRGBA(1, 0, 0, f32(alpha))
}

func (p *CatchPlayer) fruitDiameter(scale float64) float64 {
	fScale := 1.0
	if settings.Gameplay.Catch != nil && settings.Gameplay.Catch.FruitScale > 0 {
		fScale = settings.Gameplay.Catch.FruitScale
	}
	// osu!stable Catch fruit diameter in 640x480 playfield coordinates.
	return 128.0 * catchScale(p.cs) * scale * fScale
}

func (p *CatchPlayer) catcherSpriteSize(scale float64) float64 {
	cScale := 1.0
	if settings.Gameplay.Catch != nil && settings.Gameplay.Catch.CatcherScale > 0 {
		cScale = settings.Gameplay.Catch.CatcherScale
	}
	// CatcherWidth(cs) = 106.75 * (2*catchScale) * 0.8; full sprite width is /0.8.
	return (p.catcherWidth / allowedCatchRange) * scale * cScale
}

// Draw renders the falling objects, catcher, ghosts, beam, pile, combo counter and
// popups over the dimmed beatmap background (no playfield backdrop, no side rails).
func (p *CatchPlayer) Draw(b *batch.QuadBatch, camera mgl32.Mat4, width, height float64, time float64, alpha float64) {
	if b == nil || alpha <= 0 {
		return
	}

	b.Begin()
	b.SetCamera(camera)
	defer b.End()

	// osu!stable 640x480 coordinate system: 512px playfield centered horizontally,
	// catcher plate at Y = 412 / 480 of screen height.
	scale := height / pfScreenH
	pfW := pfRatioW * scale
	pfX := (width - pfW) / 2.0
	pfY := 0.0
	catcherY := height * (catcherPlayY / pfScreenH)

	// osu!stable Catch draw order (back to front):
	//  1. catcher hit-lighting beams (behind catcher and all gameplay sprites)
	//  2. falling objects (fruits/droplets/bananas tumble in front of everything
	//     except the plate pile and catcher sprite)
	//  3. HyperDash ghost afterimages
	//  4. catcher sprite (+ HyperDash additive glow)
	//  5. plate fruit pile (fruits sit ON TOP of the catcher plate)
	//  6. detached plate particles falling off the pile
	//  7. kiai sparks bursting at the plate
	//  8. combo counter
	p.drawCatcherBeam(b, pfX, catcherY, height, scale, time, alpha)
	p.drawObjects(b, pfX, pfY, catcherY, scale, time, alpha)
	p.drawGhostTrail(b, pfX, catcherY, scale, time, alpha)
	p.drawCatcher(b, pfX, catcherY, scale, time, alpha)
	p.drawPlateFruits(b, pfX, catcherY, scale, time, alpha)
	p.drawParticles(b, pfX, catcherY, scale, alpha)
	p.drawKiaiSparks(b, pfX, catcherY, scale, time, alpha)
	p.drawCombo(b, pfX, catcherY, scale, time, alpha)
	p.drawFlashlight(b, pfX, catcherY, width, height, scale, alpha)
	p.drawPopups(b, pfX, catcherY, scale, time, alpha)
}

// missedFruitVisuals computes osu!stable missed-fruit gravity drop, accelerating
// tumble spin, smooth fade, and darken curve over missFade ms.
func missedFruitVisuals(missAge float64, idx int) (dropY, rotExtra, alphaMult, darken float64) {
	if missAge <= 0 {
		return 0, 0, 1, 1
	}
	t := clamp(missAge/missFade, 0.0, 1.0)
	dropY = 0.22*missAge + 0.0022*missAge*missAge
	rotExtra = 0.0045*missAge + 0.000018*missAge*missAge
	if idx%2 == 0 {
		rotExtra = -rotExtra
	}
	inv := 1.0 - t
	alphaMult = math.Pow(inv, 1.4)
	darken = 0.35 + 0.65*math.Pow(inv, 1.6)
	return dropY, rotExtra, alphaMult, darken
}

// comboPopMetrics computes the combo counter pop scale, additive echo expansion,
// echo alpha, and milestone halo intensity (boosted subtly at 50 / 100 / ...).
func comboPopMetrics(combo int64, ageMs float64) (popScale, echoScale, echoAlpha, milestoneGlow float64) {
	if ageMs < 0 {
		return 1.0, 1.0, 0.0, 0.0
	}
	is100 := combo > 0 && combo%100 == 0
	is50 := combo > 0 && combo%50 == 0

	life := comboPopLife
	popBoost := comboPopScale
	echoMax := comboEchoMult
	echoBaseAlpha := 0.62
	if is100 {
		life = 440.0
		popBoost += 0.20
		echoMax = 1.68
		echoBaseAlpha = 0.80
	} else if is50 {
		life = 380.0
		popBoost += 0.12
		echoMax = 1.55
		echoBaseAlpha = 0.72
	}
	if ageMs >= life {
		return 1.0, 1.0, 0.0, 0.0
	}

	t := ageMs / life
	inv := 1.0 - t
	easeOut := 1.0 - inv*inv
	popScale = 1.0 + popBoost*math.Pow(inv, 2.2)
	echoScale = 1.0 + (echoMax-1.0)*easeOut
	echoAlpha = echoBaseAlpha * math.Pow(inv, 1.35)
	if is100 {
		milestoneGlow = 0.55 * inv * inv
	} else if is50 {
		milestoneGlow = 0.38 * inv * inv
	}
	return popScale, echoScale, echoAlpha, milestoneGlow
}

// drawObjects renders the falling fruits, droplets and bananas in the visible window.
func (p *CatchPlayer) drawObjects(b *batch.QuadBatch, pfX, pfY, catcherY, scale, time, alpha float64) {
	missFadeBeatmap := missFade * p.clockRate
	from := time - missFadeBeatmap
	to := time + p.preempt
	fruitD := p.fruitDiameter(scale)
	showAura := true
	if settings.Gameplay.Catch != nil {
		showAura = settings.Gameplay.Catch.ShowHyperDashAura
	}
	hyperPulse := 0.5 + 0.5*math.Sin((time/p.clockRate)*0.014)

	startIdx := sort.Search(len(p.objects), func(i int) bool {
		return p.objects[i].Time >= from
	})
	for i := startIdx; i < len(p.objects); i++ {
		o := p.objects[i]
		if o.Time > to {
			break
		}

		progress := 1.0 - (o.Time-time)/p.preempt
		spawnY := pfY - fruitD*0.5
		// Contact the top surface of the catcher plate at progress=1.0 rather than sinking deep into the catcher.
		landY := catcherY - fruitD*0.26
		y := spawnY + progress*(landY-spawnY)
		a := alpha

		if time > o.Time {
			if o.Caught {
				continue
			}
			missAge := (time - o.Time) / p.clockRate
			dropY, oRotExtra, aMult, darkVal := missedFruitVisuals(missAge, o.Index)
			a = alpha * aMult
			if a <= 0.005 {
				continue
			}
			y += dropY * scale
			dark := float32(darkVal)
			x := pfX + o.X*scale
			idx := paletteIndex(o.ColorIndex)
			col := fruitColorAt(o.ColorIndex, a)
			col = color2.NewRGBA(col.R*dark, col.G*dark, col.B*dark, col.A)
			switch o.Type {
			case ObjFruit:
				drawFruitSkinRot(b, fruitTextures[idx], x, y, fruitD, o.Rotation+oRotExtra, col, a, false, 0, 2*scale)
			case ObjDroplet:
				drawFruitSkinRot(b, "fruit-drop", x, y, fruitD*0.52, o.Rotation+oRotExtra, col, a, false, 0, 1.5*scale)
			case ObjTinyDroplet:
				drawFruitSkinRot(b, "fruit-drop", x, y, fruitD*0.28, o.Rotation+oRotExtra, withAlpha(col, a*0.85), a*0.85, false, 0, 1.0*scale)
			case ObjBanana:
				bd := fruitD * 0.90 * bananaFallScale(1.0, o.ScaleMult)
				gold := bananaTintAt(o.ColorIndex, a)
				gold = color2.NewRGBA(gold.R*dark, gold.G*dark, gold.B*dark, gold.A)
				drawFruitSkinRot(b, "fruit-bananas", x, y, bd, o.Rotation+o.SpinRate+oRotExtra, gold, a, false, 0, 1.5*scale)
			}
			continue
		}

		// Hidden fades fruits out smoothly as they approach the catcher.
		if p.mods.Active(difficulty.Hidden) {
			a *= catchHiddenAlpha(progress)
			if a <= 0 {
				continue
			}
		}

		x := pfX + o.X*scale
		idx := paletteIndex(o.ColorIndex)
		col := fruitColorAt(o.ColorIndex, a)

		switch o.Type {
		case ObjFruit:
			drawFruitSkinRot(b, fruitTextures[idx], x, y, fruitD, o.Rotation, col, a, o.HyperDash && showAura, hyperPulse, 2*scale)
		case ObjDroplet:
			dd := fruitD * 0.52
			drawFruitSkinRot(b, "fruit-drop", x, y, dd, o.Rotation, col, a, o.HyperDash && showAura, hyperPulse, 1.5*scale)
		case ObjTinyDroplet:
			td := fruitD * 0.28
			drawFruitSkinRot(b, "fruit-drop", x, y, td, o.Rotation, withAlpha(col, a*0.85), a*0.85, false, 0, 1.0*scale)
		case ObjBanana:
			bd := fruitD * 0.90 * bananaFallScale(progress, o.ScaleMult)
			spin := o.SpinRate
			if spin == 0 {
				spin = 2.0
			}
			gold := bananaTintAt(o.ColorIndex, a)
			// Subtle warm golden shimmer halo behind falling banana shower fruits.
			if glowRg := getCatchGlowRegion(); glowRg != nil {
				b.SetAdditive(true)
				b.SetColorM(bananaTintAt(o.ColorIndex, a*(0.24+0.08*hyperPulse)))
				b.SetTranslation(vector.NewVec2d(x, y))
				b.SetSubScale(1, 1)
				b.SetScale(bd*0.72, bd*0.72)
				b.SetRotation(0)
				b.DrawUnit(*glowRg)
				b.SetAdditive(false)
			}
			drawFruitSkinRot(b, "fruit-bananas", x, y, bd, o.Rotation+progress*spin, gold, a, false, 0, 1.5*scale)
		}
	}
}

var catchBeamTex *texture.TextureSingle
var catchBeamReg texture.TextureRegion
var catchGlowTex *texture.TextureSingle
var catchGlowReg texture.TextureRegion

// getCatchGlowRegion lazily builds a 64x64 silky-smooth radial glow texture for
// plate landing splashes, banana shower shimmer, and combo milestone halos.
func getCatchGlowRegion() *texture.TextureRegion {
	if catchGlowTex == nil {
		const size = 64
		data := make([]byte, size*size*4)
		half := float64(size-1) / 2.0
		for y := 0; y < size; y++ {
			dy := (float64(y) - half) / half
			for x := 0; x < size; x++ {
				dx := (float64(x) - half) / half
				r2 := dx*dx + dy*dy
				a := 0.0
				if r2 < 1.0 {
					edge := 1.0 - r2
					a = math.Exp(-4.2*r2) * edge * edge
				}
				idx := (y*size + x) * 4
				data[idx+0] = 0xFF
				data[idx+1] = 0xFF
				data[idx+2] = 0xFF
				data[idx+3] = byte(clamp(a, 0, 1) * 255.0)
			}
		}
		catchGlowTex = texture.NewTextureSingle(size, size, 0)
		catchGlowTex.SetData(0, 0, size, size, data)
		catchGlowReg = catchGlowTex.GetRegion()
	}
	return &catchGlowReg
}

// getCatchBeamRegion lazily builds a 64x128 silky-smooth tapered light plume
// texture (pure white alpha-masked cone) so osu!stable catch hit-lighting never
// shows horizontal banding or hollow skin lighting rings.
func getCatchBeamRegion() *texture.TextureRegion {
	if catchBeamTex == nil {
		const w, h = 64, 128
		data := make([]byte, w*h*4)
		for y := 0; y < h; y++ {
			v := float64(y) / float64(h-1) // 0 at top tip, 1 at bottom plate base
			halfW := 0.06 + 0.94*math.Pow(v, 0.78)
			vert := math.Pow(v, 1.35)
			if v > 0.92 {
				t := (1.0 - v) / 0.08
				vert *= t * t * (3.0 - 2.0*t)
			}
			for x := 0; x < w; x++ {
				u := (float64(x) - float64(w-1)/2.0) / (float64(w-1) / 2.0)
				r := u / halfW
				horiz := math.Exp(-3.4 * r * r)
				a := horiz * vert
				if a < 0 {
					a = 0
				}
				if a > 1 {
					a = 1
				}
				idx := (y*w + x) * 4
				data[idx+0] = 0xFF
				data[idx+1] = 0xFF
				data[idx+2] = 0xFF
				data[idx+3] = byte(a * 255.0)
			}
		}
		catchBeamTex = texture.NewTextureSingle(w, h, 0)
		catchBeamTex.SetData(0, 0, w, h, data)
		catchBeamReg = catchBeamTex.GetRegion()
	}
	return &catchBeamReg
}

// drawGhostTrail draws the animated catcher afterimages fading over ghostLife ms.
func (p *CatchPlayer) drawGhostTrail(b *batch.QuadBatch, pfX, catcherY, scale, time, alpha float64) {
	if settings.Gameplay.Catch != nil && !settings.Gameplay.Catch.ShowHyperDashTrail {
		return
	}

	cSize := p.catcherSpriteSize(scale)
	for i := range p.ghosts {
		g := p.ghosts[i]
		age := (time - g.time) / p.clockRate
		if age < 0 || age > ghostLife {
			continue
		}
		t := 1.0 - age/ghostLife
		a := alpha * t
		if a <= 0.005 {
			continue
		}

		tex := p.catcherFrameAt(g.time)
		if tex == nil || tex.Width <= 0 || tex.Height <= 0 {
			continue
		}
		cH := cSize * float64(tex.Height) / float64(tex.Width)
		topY := catcherY - cH*0.05

		var col color2.Color
		if g.hyper {
			// osu!stable HyperDash afterimages: prominent, bright trail fading smoothly.
			b.SetAdditive(true)
			s := 1.0 + 0.03*(age/ghostLife)
			cw := cSize * s
			ch := cH * s
			col = hyperDashAfterImageColor(a)
			multimode.DrawSkinTextureFlipped(b, tex, pfX+g.x*scale-cw/2, topY-(ch-cH)*0.5, cw, ch, g.facing < 0, false, col)
			b.SetAdditive(false)
			continue
		}
		col = color2.NewRGBA(1, 1, 1, f32(a*0.62))
		multimode.DrawSkinTextureFlipped(b, tex, pfX+g.x*scale-cSize/2, topY, cSize, cH, g.facing < 0, false, col)
	}
}

// drawCatcherBeam draws per-caught-fruit additive vertical light plumes rising
// directly from the exact X where each fruit landed on the plate.
func (p *CatchPlayer) drawCatcherBeam(b *batch.QuadBatch, pfX, catcherY, height, scale, time, alpha float64) {
	if settings.Gameplay.Catch != nil && !settings.Gameplay.Catch.ShowCatcherBeam {
		return
	}
	if len(p.beams) == 0 {
		return
	}
	// Always use the silky tapered vertical plume unless the active skin supplies
	// an explicitly tall vertical beam texture (Height > Width*1.5). Standard-mode
	// circular/halo lighting.png textures (and osu-default's circular lighting)
	// would otherwise flatten or break Catch's vertical hit beam.
	rg := getCatchBeamRegion()
	if skinRg := skin.GetTexture("lighting"); skinRg != nil && skinRg.Width > 8 && float64(skinRg.Height) > float64(skinRg.Width)*1.5 {
		rg = skinRg
	}
	if rg == nil {
		return
	}

	b.SetAdditive(true)
	baseW := p.catcherWidth * scale * 0.34
	kiaiNow := p.kiaiActive(time)
	kiaiPulse := 1.0
	if kiaiNow {
		kiaiPulse = 1.0 + 0.08*math.Sin((time/p.clockRate)*0.025)
	}
	for _, bm := range p.beams {
		age := (time - bm.time) / p.clockRate
		if age < 0 || age >= beamLife {
			continue
		}
		t := 1.0 - age/beamLife
		fade := t * t
		// osu!stable hit lighting is anchored to the catcher plate (moves with catcherX).
		bx := pfX + (p.catcherX+bm.offsetX)*scale
		isKiai := bm.kiai || kiaiNow
		hFrac, wMult, aMult := catchBeamMetrics(bm.combo, isKiai)
		pulse := 1.0
		if isKiai {
			pulse = kiaiPulse
		}
		beamH := hFrac * pulse * height * (0.45 + 0.55*t)
		bw := baseW * wMult * pulse
		var col color2.Color
		if bm.isBanana {
			col = bananaTintAt(bm.colorIdx, clamp(alpha*0.92*aMult*fade, 0, 1))
		} else {
			col = fruitColorAt(bm.colorIdx, clamp(alpha*0.92*aMult*fade, 0, 1))
		}
		core := color2.NewRGBA(1, 1, 1, f32(clamp(alpha*1.0*aMult*fade, 0, 1)))

		// Outer ComboColor plume rising straight up from the catcher plate.
		b.SetColorM(col)
		b.SetTranslation(vector.NewVec2d(bx, catcherY-beamH*0.48))
		b.SetSubScale(1, 1)
		b.SetScale(bw*0.80, beamH*0.50)
		b.SetRotation(0)
		b.DrawUnit(*rg)

		// Bright white inner laser core anchored at the catch point on the plate.
		b.SetColorM(core)
		b.SetTranslation(vector.NewVec2d(bx, catcherY-beamH*0.40))
		b.SetScale(bw*0.42, beamH*0.42)
		b.DrawUnit(*rg)

		// Crisp plate landing splash/glow right where the fruit hits the catcher plate.
		if age < splashLife {
			if glowRg := getCatchGlowRegion(); glowRg != nil {
				st := 1.0 - age/splashLife
				sFade := st * st
				splashW := baseW * (1.15 + 0.55*(1.0-st)) * (0.85 + 0.25*wMult)
				splashH := baseW * 0.34 * (0.85 + 0.25*st)
				var sCol color2.Color
				if bm.isBanana {
					sCol = bananaTintAt(bm.colorIdx, clamp(alpha*0.88*sFade, 0, 1))
				} else {
					sCol = fruitColorAt(bm.colorIdx, clamp(alpha*0.82*sFade, 0, 1))
				}
				b.SetColorM(sCol)
				b.SetTranslation(vector.NewVec2d(bx, catcherY-2.0*scale))
				b.SetSubScale(1, 1)
				b.SetScale(splashW*0.62, splashH*0.58)
				b.SetRotation(0)
				b.DrawUnit(*glowRg)

				b.SetColorM(color2.NewRGBA(1, 1, 1, f32(clamp(alpha*0.85*sFade, 0, 1))))
				b.SetScale(splashW*0.32, splashH*0.30)
				b.DrawUnit(*glowRg)
			}
		}
	}
	b.SetAdditive(false)
}

// drawCatcher draws the animated catcher sprite (fruit-catcher-idle / -fail /
// -kiai frames with direction flip and subtle damped movement tilt) in normal
// white plus an additive [CatchTheBeat] HyperDash outer glow/highlight layer so
// skin sprite detail stays intact.
func (p *CatchPlayer) drawCatcher(b *batch.QuadBatch, pfX, catcherY, scale, time, alpha float64) {
	cSize := p.catcherSpriteSize(scale)
	cx := pfX + p.catcherX*scale

	glow := p.hyperGlow
	if p.hyperDash && glow < 0.85 {
		glow = 1.0
	}
	glowPulse := 1.0 + 0.025*math.Sin((time/p.clockRate)*0.018)

	tex := p.catcherFrameAt(time)
	if tex != nil && tex.Width > 0 && tex.Height > 0 {
		cH := cSize * float64(tex.Height) / float64(tex.Width)
		topY := catcherY - cH*0.05
		flipX := p.catcherFacing < 0
		tilt := p.catcherTilt

		// Additive HyperDash outer aura behind the normal catcher.
		if glow > 0.01 {
			b.SetAdditive(true)
			gw := cSize * 1.08 * glowPulse
			gh := cH * 1.08 * glowPulse
			drawCatcherTex(b, tex, cx, topY-(gh-cH)*0.5, gw, gh, flipX, tilt, hyperDashCatcherColor(alpha*0.62*glow))
			b.SetAdditive(false)
		}

		// osu!stable tints the catcher sprite itself with [CatchTheBeat] HyperDash color
		// during HyperDash (blending smoothly via glow envelope).
		baseCol := color2.NewRGBA(1, 1, 1, f32(alpha))
		if glow > 0.01 {
			hc := hyperDashCatcherColor(alpha)
			g32 := float32(clamp(glow, 0, 1))
			baseCol = color2.NewRGBA(
				1.0+(hc.R-1.0)*g32,
				1.0+(hc.G-1.0)*g32,
				1.0+(hc.B-1.0)*g32,
				f32(alpha),
			)
		}
		drawCatcherTex(b, tex, cx, topY, cSize, cH, flipX, tilt, baseCol)

		// Additive HyperDash rim highlight on top so edges gleam without washing out detail.
		if glow > 0.01 {
			b.SetAdditive(true)
			hw := cSize * 1.01
			hh := cH * 1.01
			drawCatcherTex(b, tex, cx, topY-(hh-cH)*0.5, hw, hh, flipX, tilt, hyperDashCatcherColor(alpha*0.36*glow))
			b.SetAdditive(false)
		}
		return
	}

	plateW := p.catcherWidth * scale
	plateH := 10 * scale
	if glow > 0.01 {
		b.SetAdditive(true)
		multimode.DrawRectCentered(b, cx, catcherY, plateW*1.12*glowPulse, plateH*1.8*glowPulse, hyperDashCatcherColor(alpha*0.60*glow))
		b.SetAdditive(false)
	}
	multimode.DrawRectCentered(b, cx, catcherY, plateW, plateH, color2.NewRGBA(0.25, 0.85, 0.9, f32(alpha)))
	multimode.DrawRectCentered(b, cx, catcherY+plateH, plateW*0.55, 5*scale, color2.NewRGBA(0.15, 0.55, 0.65, f32(alpha)))
	multimode.DrawCircle(b, cx-float64(p.catcherFacing)*plateW*0.2, catcherY+18*scale, 9*scale, color2.NewRGBA(0.1, 0.35, 0.45, f32(alpha)))
	multimode.DrawRectCentered(b, cx, catcherY+16*scale, 10*scale, 12*scale, color2.NewRGBA(0.1, 0.35, 0.45, f32(alpha)))
}

// drawCatcherTex draws a catcher frame centered horizontally at cx, top-aligned
// at topY, with optional horizontal flip and subtle tilt rotation.
func drawCatcherTex(b *batch.QuadBatch, tex *texture.TextureRegion, cx, topY, w, h float64, flipX bool, tilt float64, col color2.Color) {
	if b == nil || tex == nil || tex.Texture == nil || w <= 0 || h <= 0 {
		return
	}
	sub := *tex
	if flipX {
		sub.U1, sub.U2 = sub.U2, sub.U1
	}
	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d(cx, topY+h/2))
	b.SetScale(w/2, h/2)
	b.SetRotation(tilt)
	b.DrawUnit(sub)
}

// kiaiActive reports whether `time` falls inside a kiai section.
func (p *CatchPlayer) kiaiActive(time float64) bool {
	return p.bMap != nil && p.bMap.Timings != nil && p.bMap.Timings.HasPoints() && p.bMap.Timings.GetPointAt(time).Kiai
}

// catcherAnimName picks the osu!stable catcher animation: fail while failed,
// kiai during kiai time, idle otherwise.
func (p *CatchPlayer) catcherAnimName(time float64) string {
	if p.failed {
		return "fruit-catcher-fail"
	}
	if p.kiaiActive(time) {
		return "fruit-catcher-kiai"
	}
	return "fruit-catcher-idle"
}

func (p *CatchPlayer) catcherFrameAt(time float64) *texture.TextureRegion {
	frames := skin.GetFrames(p.catcherAnimName(time), true)
	if len(frames) == 0 {
		frames = skin.GetFrames("fruit-catcher-idle", true)
	}
	if len(frames) == 0 {
		return nil
	}
	delay := 1000.0 / float64(len(frames))
	if info := skin.GetInfo(); info != nil && info.GetFrameTime(len(frames)) > 0 {
		delay = info.GetFrameTime(len(frames))
	}
	fi := int(math.Floor((time/p.clockRate)/delay)) % len(frames)
	if fi < 0 {
		fi += len(frames)
	}
	return frames[fi]
}

// fruitOverlayName returns the "-overlay" skin texture name without allocating
// a new string on every fruit draw call.
func fruitOverlayName(body string) string {
	switch body {
	case "fruit-apple":
		return "fruit-apple-overlay"
	case "fruit-grapes":
		return "fruit-grapes-overlay"
	case "fruit-orange":
		return "fruit-orange-overlay"
	case "fruit-pear":
		return "fruit-pear-overlay"
	case "fruit-drop":
		return "fruit-drop-overlay"
	case "fruit-bananas":
		return "fruit-bananas-overlay"
	case "fruit-ryuuta":
		return "fruit-ryuuta-overlay"
	default:
		return body + "-overlay"
	}
}

// drawFruitSkinRot draws an osu!stable Catch fruit/droplet rotated by rot:
// optional pulsing additive HyperDash aura + enlarged [CatchTheBeat] HyperDashFruit
// border behind, tinted body, and untinted "-overlay" layer on top at full alpha.
func drawFruitSkinRot(b *batch.QuadBatch, name string, x, y, d, rot float64, col color2.Color, a float64, hyperDash bool, hyperPulse float64, ringW float64) {
	body := name
	hasBody := skin.GetTexture(body) != nil
	if !hasBody && body != "fruit-drop" && body != "fruit-bananas" {
		if skin.GetTexture("fruit-ryuuta") != nil {
			body = "fruit-ryuuta"
			hasBody = true
		}
	}
	if !hasBody {
		r := d / 2
		if hyperDash {
			b.SetAdditive(true)
			multimode.DrawCircle(b, x, y, r*(1.24+0.07*hyperPulse), hyperDashFruitColor(a*(0.28+0.16*hyperPulse)))
			b.SetAdditive(false)
			multimode.DrawCircle(b, x, y, r*1.16, hyperDashFruitColor(a))
		}
		multimode.DrawCircle(b, x, y, r, col)
		multimode.DrawRing(b, x, y, r, ringW, withAlpha(color2.NewRGBA(1, 1, 1, 1), a*0.35))
		return
	}

	w, h := d, d
	if rg := skin.GetTexture(body); rg != nil && rg.Width > 0 && rg.Height > 0 {
		if rg.Width >= rg.Height {
			h = d * float64(rg.Height) / float64(rg.Width)
		} else {
			w = d * float64(rg.Width) / float64(rg.Height)
		}
	}

	// osu!stable HyperDash fruit: smooth pulsing additive outer aura + crisp 1.16x border behind.
	if hyperDash {
		auraScale := 1.22 + 0.07*hyperPulse
		auraAlpha := a * (0.28 + 0.16*hyperPulse)
		b.SetAdditive(true)
		multimode.DrawSkinTextureRot(b, body, x, y, w*auraScale, h*auraScale, rot, hyperDashFruitColor(auraAlpha))
		b.SetAdditive(false)
		multimode.DrawSkinTextureRot(b, body, x, y, w*1.16, h*1.16, rot, hyperDashFruitColor(a))
	}

	multimode.DrawSkinTextureRot(b, body, x, y, w, h, rot, col)
	multimode.DrawSkinTextureRot(b, fruitOverlayName(body), x, y, w, h, rot, color2.NewRGBA(1, 1, 1, f32(a)))
}

// catchHiddenAlpha is the osu!stable Hidden fade-out for falling fruits: fully
// visible until approach progress hdFadeStart, then fading smoothly (smoothstep)
// to invisible by hdFadeEnd.
func catchHiddenAlpha(progress float64) float64 {
	if progress <= hdFadeStart {
		return 1
	}
	if progress >= hdFadeEnd {
		return 0
	}
	t := (progress - hdFadeStart) / (hdFadeEnd - hdFadeStart)
	return 1 - t*t*(3-2*t)
}

// catchFlashlightRadius is the osu!stable Flashlight clear-spotlight radius in
// osu! pixels: full below 100 combo, medium at 100..199 and narrow from 200 on.
func catchFlashlightRadius(combo int64) float64 {
	switch {
	case combo >= 200:
		return flNarrowRadius
	case combo >= 100:
		return flMediumRadius
	default:
		return flFullRadius
	}
}

// drawPlateFruits draws caught fruits stacked at their actual catch X offsets on the plate,
// with a brief osu!stable landing settle bounce over the first 110ms.
func (p *CatchPlayer) drawPlateFruits(b *batch.QuadBatch, pfX, catcherY, scale, time, alpha float64) {
	if settings.Gameplay.Catch != nil && !settings.Gameplay.Catch.ShowCaughtFruitsOnPlate {
		return
	}

	cx := pfX + p.catcherX*scale
	fruitD := p.fruitDiameter(scale)
	showAura := true
	if settings.Gameplay.Catch != nil {
		showAura = settings.Gameplay.Catch.ShowHyperDashAura
	}

	for i := range p.pile {
		o := p.pile[i]
		name := fruitTextures[paletteIndex(o.ColorIndex)]
		// osu!stable shrinks caught fruits to ~half size on the plate.
		d := fruitD * plateFruitScale
		col := fruitColorAt(o.ColorIndex, alpha)
		if o.Type == ObjDroplet {
			name = "fruit-drop"
			d = fruitD * 0.34
		} else if o.Type == ObjBanana {
			name = "fruit-bananas"
			d = fruitD * 0.48
			col = bananaTintAt(o.ColorIndex, alpha)
		}
		// Quick shrink-in settle (1.28x -> 1.0x over 70ms) upon contacting the plate.
		settleScale := 1.0
		if age := (time - o.CatchTime) / p.clockRate; age >= 0 && age < 70.0 {
			u := 1.0 - age/70.0
			settleScale = 1.0 + 0.28*(u*u)
		}
		// Subtle inertia sway proportional to stack height when catcher reverses direction.
		swayFactor := (o.CatchOffsetY + 4.0) / 26.0
		px := cx + (o.CatchOffsetX+p.pileSway*swayFactor)*scale
		// Rest the compact fruit cleanly ON TOP of the plate surface, stacking upward.
		py := catcherY - d*0.42 - o.CatchOffsetY*scale
		drawFruitSkinRot(b, name, px, py, d*settleScale, o.Rotation+p.pileSway*0.012*swayFactor, col, alpha, o.HyperDash && showAura, 0.5, 1.0*scale)
	}
}

// drawKiaiSparks renders additive star/sparkle particles bursting from the catcher during Kiai.
func (p *CatchPlayer) drawKiaiSparks(b *batch.QuadBatch, pfX, catcherY, scale, time, alpha float64) {
	if len(p.sparks) == 0 {
		return
	}
	texName := "star2"
	if skin.GetTexture(texName) == nil {
		texName = "star"
	}
	hasTex := skin.GetTexture(texName) != nil

	b.SetAdditive(true)
	defer b.SetAdditive(false)
	for _, s := range p.sparks {
		age := (time - s.spawnTime) / p.clockRate
		if age < 0 || age > s.life {
			continue
		}
		t := age / s.life
		fade := alpha * (1.0 - t) * (1.0 - t*0.3)
		if fade <= 0.005 {
			continue
		}
		px := pfX + s.x*scale
		py := catcherY - s.y*scale
		sz := s.size * scale * (1.0 - 0.35*t)
		var col color2.Color
		if s.isBanana {
			col = bananaTintAt(s.colorIdx, fade)
		} else {
			col = fruitColorAt(s.colorIdx, fade)
		}
		if hasTex {
			multimode.DrawSkinTextureRot(b, texName, px, py, sz, sz, s.rot, col)
		} else {
			multimode.DrawCircle(b, px, py, sz*0.35, col)
		}
	}
}

// drawParticles animates the caught-fruit drop-off/explosion physics particles
// (vx/vy position, rot rotation, fading alpha) spawned on new combo, combo break
// and banana shower ends, keeping each fruit's exact overlay and hyperdash border.
func (p *CatchPlayer) drawParticles(b *batch.QuadBatch, pfX, catcherY, scale, alpha float64) {
	fruitD := p.fruitDiameter(scale)
	showAura := true
	if settings.Gameplay.Catch != nil {
		showAura = settings.Gameplay.Catch.ShowHyperDashAura
	}
	for _, pt := range p.particles {
		if pt.alpha <= 0 {
			continue
		}
		a := pt.alpha * alpha
		x := pfX + pt.x*scale
		// pt.y is height above the plate; negative y falls below the plate.
		y := catcherY - pt.y*scale

		name := fruitTextures[paletteIndex(pt.colorIdx)]
		d := fruitD * plateFruitScale
		col := fruitColorAt(pt.colorIdx, a)
		switch pt.fruitType {
		case ObjDroplet:
			name = "fruit-drop"
			d = fruitD * 0.34
		case ObjTinyDroplet:
			name = "fruit-drop"
			d = fruitD * 0.22
		case ObjBanana:
			name = "fruit-bananas"
			d = fruitD * 0.48
			col = bananaTintAt(pt.colorIdx, a)
		}
		drawFruitSkinRot(b, name, x, y, d, pt.rot, col, a, pt.hyperDash && showAura, 0.3, 1.2*scale)
	}
}

// drawCombo draws the floating combo counter above the catcher, popping smoothly
// on each catch (with subtle extra boost on 50/100/... milestones) and a luminous
// additive echo behind it.
func (p *CatchPlayer) drawCombo(b *batch.QuadBatch, pfX, catcherY, scale, time, alpha float64) {
	if p.combo <= 0 {
		return
	}
	if settings.Gameplay.Catch != nil && !settings.Gameplay.Catch.ShowCatcherCombo {
		return
	}

	cx := pfX + p.catcherX*scale
	cy := catcherY - comboYOff*scale
	if p.combo != p.comboTextVal {
		p.comboTextVal = p.combo
		p.comboText = strconv.Itoa(int(p.combo))
	}
	text := p.comboText

	age := (time - p.lastCatchTime) / p.clockRate
	pop, echoScale, echoAlpha, milestoneGlow := comboPopMetrics(p.combo, age)

	size := 34.0 * scale * pop
	rawCol := fruitColorAt(p.lastCatchColorIdx, alpha)
	// osu!stable Catch combo counter stays bright/luminous by blending ComboColor toward white.
	col := color2.NewRGBA(
		rawCol.R*0.45+0.55,
		rawCol.G*0.45+0.55,
		rawCol.B*0.45+0.55,
		f32(alpha),
	)
	echo := withAlpha(rawCol, alpha*echoAlpha)

	if milestoneGlow > 0.005 {
		if glowRg := getCatchGlowRegion(); glowRg != nil {
			b.SetAdditive(true)
			b.SetColorM(withAlpha(col, alpha*milestoneGlow))
			b.SetTranslation(vector.NewVec2d(cx, cy))
			b.SetSubScale(1, 1)
			haloR := size * (1.25 + 0.35*(echoScale-1.0))
			b.SetScale(haloR, haloR*0.65)
			b.SetRotation(0)
			b.DrawUnit(*glowRg)
			b.SetAdditive(false)
		}
	}

	f := skin.GetFont("combo")
	if f == nil {
		f = skin.GetFont("score")
	}
	if f == nil {
		if echoAlpha > 0.001 {
			b.SetAdditive(true)
			multimode.DrawTextCentered(b, text, cx, cy, size*echoScale, echo)
			b.SetAdditive(false)
		}
		multimode.DrawTextCentered(b, text, cx, cy, size, col)
		return
	}

	if echoAlpha > 0.001 {
		b.SetAdditive(true)
		b.ResetTransform()
		b.SetColorM(color2.NewL(1))
		f.DrawOriginRotationColor(b, cx, cy, vector.Centre, size*echoScale, 0, false, echo, text)
		b.SetAdditive(false)
	}
	b.ResetTransform()
	b.SetColorM(color2.NewL(1))
	f.DrawOriginRotationColor(b, cx, cy, vector.Centre, size, 0, false, col, text)
}

// drawFlashlight draws the osu!stable Flashlight mask: a dark vignette over the
// full viewport with a clear spotlight centred on the catcher's screen position
// whose radius shrinks with combo (catchFlashlightRadius).
func (p *CatchPlayer) drawFlashlight(b *batch.QuadBatch, pfX, catcherY, width, height, scale, alpha float64) {
	if !p.mods.Active(difficulty.Flashlight) {
		return
	}

	radius := catchFlashlightRadius(p.combo) * scale
	cx := pfX + p.catcherX*scale
	falloff := math.Max(60.0*scale, radius*0.55)

	cols := flGridCols * 2
	rows := flGridRows
	cw := width / float64(cols)
	ch := height / float64(rows)
	for i := 0; i < cols; i++ {
		for j := 0; j < rows; j++ {
			gx := (float64(i) + 0.5) * cw
			gy := (float64(j) + 0.5) * ch
			d := math.Hypot(gx-cx, gy-catcherY)
			t := (d - radius) / falloff
			if t <= 0 {
				continue
			}
			if t > 1 {
				t = 1
			}
			// Smoothstep ramp for a soft spotlight edge.
			a := flMaxDim * alpha * t * t * (3.0 - 2.0*t)
			if a <= 0 {
				continue
			}
			multimode.DrawRect(b, float64(i)*cw, float64(j)*ch, cw+0.75, ch+0.75, color2.NewRGBA(0, 0, 0, f32(a)))
		}
	}
}

// drawPopups draws miss markers fading upward from the hit position.
func (p *CatchPlayer) drawPopups(b *batch.QuadBatch, pfX, catcherY, scale, time, alpha float64) {
	for i := range p.popups {
		pop := p.popups[i]
		if pop.text != "Miss" {
			continue
		}
		age := (time - pop.time) / p.clockRate
		if age < 0 || age > popupLife {
			continue
		}
		a := alpha * (1.0 - age/popupLife)
		if a <= 0 {
			continue
		}

		x := pfX + pop.x*scale
		y := catcherY - age*0.4 - 40*scale
		col := color2.NewRGBA(1, 1, 1, 1)
		if c, ok := pop.col.(color2.Color); ok {
			col = c
		}
		col = withAlpha(col, a)

		if !multimode.DrawSkinTexture(b, "hit0", x, y, 48*scale, 48*scale, col) {
			multimode.DrawTextCentered(b, pop.text, x, y, 22*scale, col)
		}
	}
}

func withAlpha(c color2.Color, a float64) color2.Color {
	c.A = f32(a)
	return c
}

func f32(v float64) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return float32(v)
}
