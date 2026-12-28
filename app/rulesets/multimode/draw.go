package multimode

import (
	"math"

	"github.com/wieku/danser-go/app/graphics"
	"github.com/wieku/danser-go/app/skin"
	"github.com/wieku/danser-go/framework/graphics/batch"
	"github.com/wieku/danser-go/framework/graphics/font"
	"github.com/wieku/danser-go/framework/graphics/texture"
	color2 "github.com/wieku/danser-go/framework/math/color"
	"github.com/wieku/danser-go/framework/math/mutils"
	"github.com/wieku/danser-go/framework/math/vector"
)

const (
	circleSegments = 32
	hudFontName    = "Quicksand Bold"
)

// pixelRegion returns the 1x1 white pixel texture region, or nil if textures
// have not been loaded yet.
func pixelRegion() *texture.TextureRegion {
	if graphics.Pixel == nil {
		return nil
	}
	rg := graphics.Pixel.GetRegion()
	return &rg
}

// DrawRect draws an axis-aligned rectangle given its top-left corner (x, y),
// width w and height h. Note: danser's uiCamera has Y=0 at the top of the
// screen and Y=height at the bottom.
func DrawRect(b *batch.QuadBatch, x, y, w, h float64, col color2.Color) {
	rg := pixelRegion()
	if rg == nil || b == nil || w <= 0 || h <= 0 {
		return
	}

	b.SetColorM(col)
	b.SetTranslation(vector.NewVec2d(x+w/2, y+h/2))
	b.SetSubScale(1, 1)
	b.SetScale(w/2, h/2)
	b.SetRotation(0)
	b.DrawUnit(*rg)
}

// DrawRectCentered draws a rectangle centered at (cx, cy) with size w x h.
func DrawRectCentered(b *batch.QuadBatch, cx, cy, w, h float64, col color2.Color) {
	DrawRect(b, cx-w/2, cy-h/2, w, h, col)
}

// DrawCircle draws a filled circle centered at (cx, cy) with the given radius
// using `circleSegments` horizontal slices of the pixel texture.
func DrawCircle(b *batch.QuadBatch, cx, cy, radius float64, col color2.Color) {
	rg := pixelRegion()
	if rg == nil || b == nil || radius <= 0 {
		return
	}

	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetRotation(0)

	sliceH := radius * 2 / circleSegments

	for i := 0; i < circleSegments; i++ {
		// Offset of the slice center from the circle center.
		dy := -radius + sliceH*(float64(i)+0.5)
		half := math.Sqrt(math.Max(0, radius*radius-dy*dy))
		if half <= 0 {
			continue
		}

		b.SetTranslation(vector.NewVec2d(cx, cy+dy))
		b.SetScale(half, (sliceH+0.5)/2) // half-extents for DrawUnit
		b.DrawUnit(*rg)
	}
}

// DrawRing draws a circle outline centered at (cx, cy) with the given radius
// and thickness using rotated pixel quads placed around the circumference.
func DrawRing(b *batch.QuadBatch, cx, cy, radius, thickness float64, col color2.Color) {
	rg := pixelRegion()
	if rg == nil || b == nil || radius <= 0 {
		return
	}

	b.SetColorM(col)
	b.SetSubScale(1, 1)

	// Chord length between adjacent segments; overlap a bit to avoid gaps.
	step := 2 * math.Pi / circleSegments
	segLen := radius*step + 1

	for i := 0; i < circleSegments; i++ {
		ang := step * float64(i)

		b.SetTranslation(vector.NewVec2d(cx+radius*math.Cos(ang), cy+radius*math.Sin(ang)))
		b.SetScale(segLen/2, thickness/2)
		b.SetRotation(ang + math.Pi/2) // tangent direction
		b.DrawUnit(*rg)
	}
}

// DrawLine draws a line from (x1, y1) to (x2, y2) with the given thickness.
func DrawLine(b *batch.QuadBatch, x1, y1, x2, y2, thickness float64, col color2.Color) {
	rg := pixelRegion()
	if rg == nil || b == nil {
		return
	}

	dx := x2 - x1
	dy := y2 - y1
	length := math.Hypot(dx, dy)
	if length <= 0 {
		return
	}

	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d((x1+x2)/2, (y1+y2)/2))
	b.SetScale(length/2, thickness/2)
	b.SetRotation(math.Atan2(dy, dx))
	b.DrawUnit(*rg)
}

// getHUDFont returns the HUD font, or nil if not loaded.
func getHUDFont() *font.Font {
	return font.GetFont(hudFontName)
}

// DrawTextCentered draws text centered horizontally and vertically at
// (cx, cy). Silently does nothing if the font is not loaded.
func DrawTextCentered(b *batch.QuadBatch, text string, cx, cy, size float64, col color2.Color) {
	drawTextOrigin(b, text, cx, cy, size, col, vector.Centre)
}

// DrawTextLeft draws text with its left edge at (x, y), vertically centered.
func DrawTextLeft(b *batch.QuadBatch, text string, x, y, size float64, col color2.Color) {
	drawTextOrigin(b, text, x, y, size, col, vector.CentreLeft)
}

// DrawTextRight draws text with its right edge at (x, y), vertically centered.
func DrawTextRight(b *batch.QuadBatch, text string, x, y, size float64, col color2.Color) {
	drawTextOrigin(b, text, x, y, size, col, vector.CentreRight)
}

func drawTextOrigin(b *batch.QuadBatch, text string, x, y, size float64, col color2.Color, origin vector.Vector2d) {
	f := getHUDFont()
	if f == nil || b == nil || text == "" {
		return
	}

	b.ResetTransform()
	b.SetColorM(color2.NewL(1))
	f.DrawOriginRotationColor(b, x, y, origin, size, 0, false, col, text)
}

// DrawSkinTexture draws a named osu! skin texture centered at (cx, cy) scaled
// to (w, h) with tint col. Returns true if the texture exists in the active
// skin (so callers can fall back to vector shapes when false).
func DrawSkinTexture(b *batch.QuadBatch, name string, cx, cy, w, h float64, col color2.Color) bool {
	return DrawSkinTextureRot(b, name, cx, cy, w, h, 0, col)
}

// DrawSkinTextureRot draws a named osu! skin texture centered at (cx, cy)
// scaled to (w, h) with rotation rot (radians) and tint col.
func DrawSkinTextureRot(b *batch.QuadBatch, name string, cx, cy, w, h, rot float64, col color2.Color) bool {
	if b == nil || name == "" || w <= 0 || h <= 0 {
		return false
	}
	rg := skin.GetTexture(name)
	if rg == nil {
		return false
	}

	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d(cx, cy))
	b.SetScale(w/2, h/2)
	b.SetRotation(rot)
	b.DrawUnit(*rg)
	return true
}

// DrawSkinTextureFit draws a named osu! skin texture centered at (cx, cy),
// scaled proportionally to fit within maxW x maxH without stretching.
func DrawSkinTextureFit(b *batch.QuadBatch, name string, cx, cy, maxW, maxH float64, col color2.Color) bool {
	return DrawSkinTextureFitFlip(b, name, cx, cy, maxW, maxH, false, col)
}

// DrawSkinTextureFitFlip draws a named osu! skin texture centered at (cx, cy),
// scaled proportionally to fit within maxW x maxH, optionally mirrored horizontally.
func DrawSkinTextureFitFlip(b *batch.QuadBatch, name string, cx, cy, maxW, maxH float64, flipX bool, col color2.Color) bool {
	if b == nil || name == "" || maxW <= 0 || maxH <= 0 {
		return false
	}
	rg := skin.GetTexture(name)
	if rg == nil || rg.Width <= 0 || rg.Height <= 0 {
		return false
	}

	s := math.Min(maxW/float64(rg.Width), maxH/float64(rg.Height))
	w := float64(rg.Width) * s
	h := float64(rg.Height) * s
	sx := w / 2
	if flipX {
		sx = -sx
	}

	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d(cx, cy))
	b.SetScale(sx, h/2)
	b.SetRotation(0)
	b.DrawUnit(*rg)
	return true
}

// DrawSkinTextureRect draws a named osu! skin texture inside top-left rect (x, y, w, h).
func DrawSkinTextureRect(b *batch.QuadBatch, name string, x, y, w, h float64, col color2.Color) bool {
	return DrawSkinTexture(b, name, x+w/2, y+h/2, w, h, col)
}

// ModAcronym returns the short osu! acronym for a full mod name (e.g.
// "Mirror" -> "MR", "FadeIn" -> "FI", "Random" -> "RD"). It is used as a text
// fallback when the active skin lacks the corresponding selection-mod icon.
func ModAcronym(fullName string) string {
	switch fullName {
	case "NoFail":
		return "NF"
	case "Easy":
		return "EZ"
	case "TouchDevice":
		return "TD"
	case "Hidden":
		return "HD"
	case "HardRock":
		return "HR"
	case "SuddenDeath":
		return "SD"
	case "DoubleTime":
		return "DT"
	case "Relax":
		return "RX"
	case "HalfTime":
		return "HT"
	case "Nightcore":
		return "NC"
	case "Flashlight":
		return "FL"
	case "Autoplay":
		return "AT"
	case "SpunOut":
		return "SO"
	case "AutoPilot":
		return "AP"
	case "Perfect":
		return "PF"
	case "Key4":
		return "K4"
	case "Key5":
		return "K5"
	case "Key6":
		return "K6"
	case "Key7":
		return "K7"
	case "Key8":
		return "K8"
	case "FadeIn":
		return "FI"
	case "Random":
		return "RD"
	case "Cinema":
		return "CN"
	case "Target":
		return "TG"
	case "Key9":
		return "K9"
	case "KeyCoop":
		return "CP"
	case "Key1":
		return "K1"
	case "Key3":
		return "K3"
	case "Key2":
		return "K2"
	case "ScoreV2":
		return "V2"
	case "LastMod":
		return "LM"
	case "Daycore":
		return "DC"
	case "Lazer":
		return "LZ"
	case "Classic":
		return "CL"
	case "DifficultyAdjust":
		return "DA"
	case "Mirror":
		return "MR"
	case "Traceable":
		return "TC"
	}

	return ""
}

// GetSkinTextureSize returns the pixel dimensions of a named skin texture.
func GetSkinTextureSize(name string) (float64, float64, bool) {
	if name == "" {
		return 0, 0, false
	}
	rg := skin.GetTexture(name)
	if rg == nil || rg.Width <= 0 || rg.Height <= 0 {
		return 0, 0, false
	}
	return float64(rg.Width), float64(rg.Height), true
}

// DrawSkinTextureByWidth draws a named osu! skin texture centered at (cx, cy)
// scaled to width w while preserving its exact native aspect ratio.
func DrawSkinTextureByWidth(b *batch.QuadBatch, name string, cx, cy, w float64, col color2.Color) (bool, float64) {
	if b == nil || name == "" || w <= 0 {
		return false, 0
	}
	rg := skin.GetTexture(name)
	if rg == nil || rg.Width <= 0 || rg.Height <= 0 {
		return false, 0
	}
	h := w * (float64(rg.Height) / float64(rg.Width))
	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d(cx, cy))
	b.SetScale(w/2, h/2)
	b.SetRotation(0)
	b.DrawUnit(*rg)
	return true, h
}

// DrawSkinTextureBottomAligned draws a named osu! skin texture with its bottom
// edge at bottomY and horizontal center at cx, scaled to width w preserving aspect ratio.
func DrawSkinTextureBottomAligned(b *batch.QuadBatch, name string, cx, bottomY, w float64, col color2.Color) bool {
	if b == nil || name == "" || w <= 0 {
		return false
	}
	rg := skin.GetTexture(name)
	if rg == nil || rg.Width <= 0 || rg.Height <= 0 {
		return false
	}
	h := w * (float64(rg.Height) / float64(rg.Width))
	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d(cx, bottomY-h/2))
	b.SetScale(w/2, h/2)
	b.SetRotation(0)
	b.DrawUnit(*rg)
	return true
}

// DrawSkinTextureTopAligned draws a named osu! skin texture with its top
// edge at topY and horizontal center at cx, scaled to width w preserving aspect ratio.
func DrawSkinTextureTopAligned(b *batch.QuadBatch, name string, cx, topY, w float64, col color2.Color) bool {
	if b == nil || name == "" || w <= 0 {
		return false
	}
	rg := skin.GetTexture(name)
	if rg == nil || rg.Width <= 0 || rg.Height <= 0 {
		return false
	}
	h := w * (float64(rg.Height) / float64(rg.Width))
	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d(cx, topY+h/2))
	b.SetScale(w/2, h/2)
	b.SetRotation(0)
	b.DrawUnit(*rg)
	return true
}

// DrawSkinTextureSubRect draws a UV sub-rectangle [u0Frac..u1Frac, v0Frac..v1Frac]
// of tex inside the top-left screen rectangle (x, y, w, h), optionally flipped vertically.
func DrawSkinTextureSubRect(b *batch.QuadBatch, tex *texture.TextureRegion, x, y, w, h, u0Frac, v0Frac, u1Frac, v1Frac float64, flipY bool, col color2.Color) bool {
	if b == nil || tex == nil || tex.Texture == nil || w <= 0 || h <= 0 {
		return false
	}

	u0 := mutils.Clamp(u0Frac, 0, 1)
	v0 := mutils.Clamp(v0Frac, 0, 1)
	u1 := mutils.Clamp(u1Frac, 0, 1)
	v1 := mutils.Clamp(v1Frac, 0, 1)

	sub := *tex
	du := tex.U2 - tex.U1
	dv := tex.V2 - tex.V1
	sub.U1 = tex.U1 + du*float32(u0)
	sub.U2 = tex.U1 + du*float32(u1)
	sub.V1 = tex.V1 + dv*float32(v0)
	sub.V2 = tex.V1 + dv*float32(v1)
	if flipY {
		sub.V1, sub.V2 = sub.V2, sub.V1
	}

	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d(x+w/2, y+h/2))
	b.SetScale(w/2, h/2)
	b.SetRotation(0)
	b.DrawUnit(sub)
	return true
}

// DrawSkinTextureFlipped draws tex inside the top-left screen rectangle (x, y, w, h)
// with optional horizontal and vertical mirroring.
func DrawSkinTextureFlipped(b *batch.QuadBatch, tex *texture.TextureRegion, x, y, w, h float64, flipX, flipY bool, col color2.Color) bool {
	if b == nil || tex == nil || tex.Texture == nil || w <= 0 || h <= 0 {
		return false
	}

	sub := *tex
	if flipX {
		sub.U1, sub.U2 = sub.U2, sub.U1
	}
	if flipY {
		sub.V1, sub.V2 = sub.V2, sub.V1
	}

	b.SetColorM(col)
	b.SetSubScale(1, 1)
	b.SetTranslation(vector.NewVec2d(x+w/2, y+h/2))
	b.SetScale(w/2, h/2)
	b.SetRotation(0)
	b.DrawUnit(sub)
	return true
}

// DrawSkinTextureManiaKey draws a mania key receptor anchored to the screen edge
// (bottom=screenH for downscroll, top=0 for upscroll) using osu!stable's exact
// 768p-to-screenH vertical scale (width = column width w, height = rg.Height * screenH / 768).
// Upscroll receptors are flipped vertically to match osu!stable.
func DrawSkinTextureManiaKey(b *batch.QuadBatch, name string, cx, screenH, w float64, upscroll bool, col color2.Color) bool {
	return DrawSkinTextureManiaKeyFlipped(b, name, cx, screenH, w, upscroll, upscroll, col)
}

// DrawSkinTextureManiaKeyFlipped draws a mania key receptor anchored to the screen edge
// with explicit vertical mirroring control.
func DrawSkinTextureManiaKeyFlipped(b *batch.QuadBatch, name string, cx, screenH, w float64, upscroll, flipY bool, col color2.Color) bool {
	if b == nil || name == "" || w <= 0 || screenH <= 0 {
		return false
	}
	rg := skin.GetTexture(name)
	if rg == nil || rg.Width <= 0 || rg.Height <= 0 {
		return false
	}
	h := float64(rg.Height) * (screenH / 768.0)
	y := screenH - h
	if upscroll {
		y = 0
	}
	return DrawSkinTextureFlipped(b, rg, cx-w/2, y, w, h, false, flipY, col)
}
