package skin

import (
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wieku/danser-go/app/settings"
	"github.com/wieku/danser-go/framework/assets"
	"github.com/wieku/danser-go/framework/bass"
	"github.com/wieku/danser-go/framework/env"
	"github.com/wieku/danser-go/framework/graphics/font"
	"github.com/wieku/danser-go/framework/graphics/texture"
	"github.com/wieku/danser-go/framework/math/color"
)

var stagedLibAssets string

func TestMain(m *testing.M) {
	code := m.Run()
	if stagedLibAssets != "" {
		runtime.GC()
		_ = os.RemoveAll(stagedLibAssets)
	}
	os.Exit(code)
}

func resetSkinStateForTest() {
	info = nil
	skinPathCache = nil
	fallbackPathCache = nil
	CurrentSkin = defaultName
	FallbackSkin = defaultName
	animationCache = make(map[string][]*texture.TextureRegion)
	skinCache = make(map[string]*texture.TextureRegion)
	fallbackCache = make(map[string]*texture.TextureRegion)
	defaultCache = make(map[string]*texture.TextureRegion)
	sourceCache = make(map[*texture.TextureRegion]Source)
	fontCache = make(map[string]*font.Font)
	sampleCache = make(map[string]*bass.Sample)
}

func approxEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-4
}

func colorApproxEqual(a, b color.Color) bool {
	return approxEqual(float64(a.R), float64(b.R)) &&
		approxEqual(float64(a.G), float64(b.G)) &&
		approxEqual(float64(a.B), float64(b.B)) &&
		approxEqual(float64(a.A), float64(b.A))
}

func TestLoadInfoEdgeCases(t *testing.T) {
	ini := `
[General]
Name: Test: Skin: Name
Version: latest

[Mania]
ColumnStart: 250
Colour1: 10,20,30,128
Colour2: 40,50,60,255
Colour3: 70,80,90
Colour4: 100,110,120,0
ColourLight1: 255,0,0,0
ColourLight2: 0,255,0,200
ColourBarline: 0,255,0,0
ColourBreak: 0,0,20,0
ColourHold: 255,255,255,128
ColourColumnLine: 10,20,30,40
ColourJudgementLine: 50,60,70,80
Keys: 4
ColumnWidth: 72.5,72.5,72.5,72.5
ColumnSpacing: 2,4,6
ColumnLineWidth: 0,1,2,1,0
WidthForNoteHeightScale: 48
LightPosition: 400
LightFramePerSecond: 0
NoteBodyStyle: RepeatTop
StageBottom: Mania\Stage\Bottom.PNG
NoteImage0: Mania\1 ) Circle\1.png
NoteImage1: Mania\1 ) Circle\2.PNG
NoteImage2T: Mania\LN\LNC.png
KeyImage0: Mania\Receptor\Key.png
KeyImage0D: Mania\Receptor\KeyD
Hit300g: Mania\Hit\300g.png

[Mania]
Keys: 4
ColumnStart: 999
Colour1: 255,0,0,255
NoteImage0: Wrong\ShouldNotOverwrite.png

[Mania]
Keys: 0
ColumnStart: 888

[Mania]
Keys: 19
ColumnStart: 777

[Mania]
Keys: 7
ColumnStart: 220
ColumnWidth: 60,60,60,60,60,60,60
NoteBodyStyle: 0

[Mania]
ColumnStart: 123
// Section ends without Keys: line

[Mania]
Keys: 18
ColumnStart: 210
`

	parsed, err := parseSkinInfo(strings.NewReader(ini))
	if err != nil {
		t.Fatalf("parseSkinInfo failed: %v", err)
	}

	if parsed.Name != "Test: Skin: Name" {
		t.Fatalf("expected Name 'Test: Skin: Name', got %q", parsed.Name)
	}

	m4 := parsed.GetManiaInfo(4)
	if m4 == nil {
		t.Fatal("expected Keys: 4 section")
	}

	// Duplicate Keys:4 and invalid Keys:0/19 must not mutate first Keys:4
	if !m4.ColumnStartSet || m4.ColumnStart != 250 {
		t.Fatalf("expected ColumnStart 250 (set=true), got %v (set=%v)", m4.ColumnStart, m4.ColumnStartSet)
	}

	// 1-indexed Colour1..4 -> 0-indexed ColumnColors[0..3] with RGBA alpha
	wantC0 := color.NewIRGBA(10, 20, 30, 128)
	wantC1 := color.NewIRGBA(40, 50, 60, 255)
	wantC2 := color.NewIRGBA(70, 80, 90, 255)
	wantC3 := color.NewIRGBA(100, 110, 120, 0)
	if !colorApproxEqual(m4.ColumnColors[0], wantC0) ||
		!colorApproxEqual(m4.ColumnColors[1], wantC1) ||
		!colorApproxEqual(m4.ColumnColors[2], wantC2) ||
		!colorApproxEqual(m4.ColumnColors[3], wantC3) {
		t.Fatalf("unexpected ColumnColors: %+v", m4.ColumnColors)
	}

	// 1-indexed ColourLight1..2 -> 0-indexed ColumnLightColors[0..1]
	if !m4.ColumnLightColorsSet[0] || !m4.ColumnLightColorsSet[1] || m4.ColumnLightColorsSet[2] || m4.ColumnLightColorsSet[3] {
		t.Fatalf("unexpected ColumnLightColorsSet: %+v", m4.ColumnLightColorsSet)
	}
	if m4.ColumnLightColors[0].A != 0 || !colorApproxEqual(m4.ColumnLightColors[1], color.NewIRGBA(0, 255, 0, 200)) {
		t.Fatalf("unexpected ColumnLightColors: %+v", m4.ColumnLightColors)
	}

	if !colorApproxEqual(m4.ColourBarline, color.NewIRGBA(0, 255, 0, 0)) {
		t.Fatalf("expected ColourBarline alpha=0, got %+v", m4.ColourBarline)
	}
	if !colorApproxEqual(m4.ColourBreak, color.NewIRGBA(0, 0, 20, 0)) {
		t.Fatalf("expected ColourBreak 0,0,20,0, got %+v", m4.ColourBreak)
	}
	if !colorApproxEqual(m4.ColourHold, color.NewIRGBA(255, 255, 255, 128)) {
		t.Fatalf("expected ColourHold alpha=128, got %+v", m4.ColourHold)
	}
	if !colorApproxEqual(m4.ColourColumnLine, color.NewIRGBA(10, 20, 30, 40)) {
		t.Fatalf("expected ColourColumnLine 10,20,30,40, got %+v", m4.ColourColumnLine)
	}
	if !colorApproxEqual(m4.ColourJudgementLine, color.NewIRGBA(50, 60, 70, 80)) {
		t.Fatalf("expected ColourJudgementLine 50,60,70,80, got %+v", m4.ColourJudgementLine)
	}

	if len(m4.ColumnSpacing) != 3 || m4.ColumnSpacing[0] != 2 || m4.ColumnSpacing[1] != 4 || m4.ColumnSpacing[2] != 6 {
		t.Fatalf("unexpected ColumnSpacing: %+v", m4.ColumnSpacing)
	}
	if !m4.ColumnLineWidthSet || len(m4.ColumnLineWidth) != 5 || m4.ColumnLineWidth[2] != 2 {
		t.Fatalf("unexpected ColumnLineWidth: %+v (set=%v)", m4.ColumnLineWidth, m4.ColumnLineWidthSet)
	}
	if m4.WidthForNoteHeightScale != 48 {
		t.Fatalf("expected WidthForNoteHeightScale 48, got %v", m4.WidthForNoteHeightScale)
	}
	if m4.LightPosition != 400 {
		t.Fatalf("expected LightPosition 400, got %v", m4.LightPosition)
	}
	if m4.LightFramePerSecond != 24 {
		t.Fatalf("expected LightFramePerSecond <= 0 to default to 24, got %d", m4.LightFramePerSecond)
	}
	if m4.NoteBodyStyle != 2 {
		t.Fatalf("expected NoteBodyStyle RepeatTop=2, got %d", m4.NoteBodyStyle)
	}

	// Path normalization & .png stripping
	if m4.StageBottom != "Mania/Stage/Bottom" {
		t.Fatalf("expected StageBottom 'Mania/Stage/Bottom', got %q", m4.StageBottom)
	}
	if m4.NoteImages[0] != "Mania/1 ) Circle/1" || m4.NoteImages[1] != "Mania/1 ) Circle/2" {
		t.Fatalf("unexpected NoteImages: %+v", m4.NoteImages)
	}
	if m4.NoteImagesT[2] != "Mania/LN/LNC" {
		t.Fatalf("unexpected NoteImagesT[2]: %q", m4.NoteImagesT[2])
	}
	if m4.KeyImages[0] != "Mania/Receptor/Key" || m4.KeyImagesD[0] != "Mania/Receptor/KeyD" {
		t.Fatalf("unexpected KeyImages: %+v / %+v", m4.KeyImages, m4.KeyImagesD)
	}
	if m4.HitImages["300g"] != "Mania/Hit/300g" {
		t.Fatalf("unexpected HitImages[300g]: %q", m4.HitImages["300g"])
	}

	// Keys: 7 must not inherit Colour1..4 from Keys: 4, and must default ColumnColors to opaque black
	m7 := parsed.GetManiaInfo(7)
	if m7 == nil {
		t.Fatal("expected Keys: 7 section")
	}
	if m7.ColumnStart != 220 || m7.NoteBodyStyle != 0 {
		t.Fatalf("unexpected Keys:7 properties: start=%v bodyStyle=%d", m7.ColumnStart, m7.NoteBodyStyle)
	}
	if len(m7.ColumnLineWidth) != 8 || m7.ColumnLineWidthSet {
		t.Fatalf("unexpected Keys:7 default ColumnLineWidth: %+v (set=%v)", m7.ColumnLineWidth, m7.ColumnLineWidthSet)
	}
	for c := 0; c < 7; c++ {
		if !colorApproxEqual(m7.ColumnColors[c], color.NewIRGBA(0, 0, 0, 255)) {
			t.Fatalf("expected Keys:7 col %d default color opaque black, got %+v", c, m7.ColumnColors[c])
		}
		if m7.NoteImages[c] != "" {
			t.Fatalf("expected Keys:7 NoteImages[%d] empty, got %q", c, m7.NoteImages[c])
		}
	}

	// Keys: 18 must parse cleanly and not be affected by preceding section without Keys:
	m18 := parsed.GetManiaInfo(18)
	if m18 == nil || m18.ColumnStart != 210 {
		t.Fatalf("expected Keys: 18 ColumnStart=210, got %+v", m18)
	}
	if parsed.GetManiaInfo(0) != nil || parsed.GetManiaInfo(19) != nil {
		t.Fatal("invalid Keys 0/19 should not exist")
	}
}

func TestParseVoidveilSkinIni(t *testing.T) {
	p := `C:\Users\Egemen\AppData\Local\osu!\Skins\VOIDVEIL\skin.ini`
	if _, err := os.Stat(p); os.IsNotExist(err) {
		t.Skip("VOIDVEIL skin not present on machine")
	}

	parsed, err := LoadInfo(p, false)
	if err != nil {
		t.Fatalf("LoadInfo VOIDVEIL failed: %v", err)
	}

	m4 := parsed.GetManiaInfo(4)
	m7 := parsed.GetManiaInfo(7)
	if m4 == nil || m7 == nil {
		t.Fatalf("expected both 4K and 7K sections, got m4=%v m7=%v", m4, m7)
	}

	if !m4.ColumnStartSet || m4.ColumnStart != 282 || m4.ColumnWidth[0] != 72.5 {
		t.Fatalf("unexpected VOIDVEIL 4K layout: start=%v (set=%v) widths=%v", m4.ColumnStart, m4.ColumnStartSet, m4.ColumnWidth)
	}
	if !m7.ColumnStartSet || m7.ColumnStart != 220 || m7.ColumnWidth[0] != 60 {
		t.Fatalf("unexpected VOIDVEIL 7K layout: start=%v (set=%v) widths=%v", m7.ColumnStart, m7.ColumnStartSet, m7.ColumnWidth)
	}
	if m4.HitPosition != 444 || m7.HitPosition != 444 {
		t.Fatalf("expected HitPosition 444, got 4K=%v 7K=%v", m4.HitPosition, m7.HitPosition)
	}
	if !colorApproxEqual(m4.ColourBarline, color.NewIRGBA(0, 255, 0, 0)) {
		t.Fatalf("expected VOIDVEIL 4K ColourBarline alpha=0, got %+v", m4.ColourBarline)
	}
	for c := 0; c < 4; c++ {
		if !colorApproxEqual(m4.ColumnColors[c], color.NewIRGBA(0, 0, 0, 255)) {
			t.Fatalf("expected VOIDVEIL 4K col %d opaque black, got %+v", c, m4.ColumnColors[c])
		}
	}
	if m7.NoteImages[0] != "Mania/1 ) Circle/1" || m7.NoteImages[3] != "Mania/1 ) Circle/4" {
		t.Fatalf("unexpected VOIDVEIL 7K NoteImages: %+v", m7.NoteImages)
	}
	if m7.NoteImagesL[0] != "Mania/LN/LNB" || m7.NoteImagesT[0] != "Mania/LN/LNC" {
		t.Fatalf("unexpected VOIDVEIL 7K LN paths: L=%q T=%q", m7.NoteImagesL[0], m7.NoteImagesT[0])
	}
	if m4.StageLeft != "Mania/Stage/StageLeft" || m4.StageBottom != "Mania/Stage/StageBottom" {
		t.Fatalf("unexpected VOIDVEIL 4K stage paths: left=%q bottom=%q", m4.StageLeft, m4.StageBottom)
	}
}

func TestParseTesotraSkinIni(t *testing.T) {
	p := `C:\Users\Egemen\AppData\Local\osu!\Skins\Tesotra's Circles\skin.ini`
	if _, err := os.Stat(p); os.IsNotExist(err) {
		t.Skip("Tesotra's Circles skin not present on machine")
	}

	parsed, err := LoadInfo(p, false)
	if err != nil {
		t.Fatalf("LoadInfo Tesotra's Circles failed: %v", err)
	}

	m4 := parsed.GetManiaInfo(4)
	if m4 == nil {
		t.Fatal("expected Tesotra 4K section")
	}
	if m4.HitPosition != 480 || !m4.JudgementLine || m4.BarlineHeight != 0 {
		t.Fatalf("unexpected Tesotra 4K settings: hitPos=%v judgeLine=%v barline=%v", m4.HitPosition, m4.JudgementLine, m4.BarlineHeight)
	}
	if m4.NoteImages[0] != "mania/note1" || m4.KeyImages[0] != "mania/key1" {
		t.Fatalf("unexpected Tesotra 4K paths: note=%q key=%q", m4.NoteImages[0], m4.KeyImages[0])
	}

	m5 := parsed.GetManiaInfo(5)
	if m5 == nil || !colorApproxEqual(m5.ColourColumnLine, color.NewIRGBA(0, 0, 0, 0)) {
		t.Fatalf("unexpected Tesotra 5K ColourColumnLine: %+v", m5)
	}
	if !colorApproxEqual(m5.ColourBarline, color.NewIRGBA(50, 50, 50, 255)) {
		t.Fatalf("expected Tesotra 5K ColourBarline 50,50,50,255, got %+v", m5.ColourBarline)
	}

	m8 := parsed.GetManiaInfo(8)
	if m8 == nil || len(m8.ColumnLineWidth) != 9 || m8.ColumnLineWidth[3] != 3 || m8.ColumnLineWidth[8] != 2 {
		t.Fatalf("unexpected Tesotra 8K ColumnLineWidth: %+v", m8)
	}

	m16 := parsed.GetManiaInfo(16)
	m18 := parsed.GetManiaInfo(18)
	if m16 == nil || m18 == nil {
		t.Fatalf("expected both Keys:16 and Keys:18, got m16=%v m18=%v", m16, m18)
	}
	if m16.ColumnStart != 220 || m18.ColumnStart != 210 {
		t.Fatalf("Keys:18 corrupted Keys:16: m16.ColumnStart=%v m18.ColumnStart=%v", m16.ColumnStart, m18.ColumnStart)
	}
}

func TestSkinOptionsIncludesOsuDefault(t *testing.T) {
	env.Init("danser")

	opts := settings.DefaultsFactory.SkinOptions()
	if len(opts) < 2 {
		t.Fatalf("expected at least 2 skin options, got %v", opts)
	}
	if opts[0] != "default" || opts[1] != "osu-default" {
		t.Fatalf("expected [default osu-default ...], got %v", opts[:2])
	}
}

func TestOsuDefaultSkinBundleAndResolution(t *testing.T) {
	env.Init("danser")

	repoAssets := filepath.Join("..", "..", "assets", "osu-default-skin")
	iniPath := filepath.Join(repoAssets, "skin.ini")
	parsed, err := LoadInfo(iniPath, false)
	if err != nil {
		t.Fatalf("expected bundled osu-default-skin/skin.ini to load: %v", err)
	}
	if parsed.Version != 2.7 {
		t.Fatalf("expected osu-default-skin Version 2.7, got %v", parsed.Version)
	}

	requiredFiles := []string{
		"mania-note1.png",
		"mania-note1@2x.png",
		"mania-note1L-0.png",
		"mania-key1.png",
		"mania-key1D.png",
		"mania-stage-left.png",
		"mania-stage-right.png",
		"mania-stage-hint.png",
		"mania-stage-light.png",
		"mania-hit300g-0.png",
		"lightingN.png",
		"lightingL-0.png",
		"scorebar-bg.png",
		"scorebar-colour.png",
		"scorebar-marker.png",
		"normal-hitnormal.wav",
		"combobreak.mp3",
	}
	for _, f := range requiredFiles {
		if _, err := os.Stat(filepath.Join(repoAssets, f)); err != nil {
			t.Fatalf("missing bundled osu-default-skin asset %s: %v", f, err)
		}
	}

	// Stage minimal assets once per test process into env.LibDir()/assets if not already present;
	// cleaned up in TestMain so -count=N repeat runs can reuse process-global assets.Init(true).
	libAssets := filepath.Join(env.LibDir(), "assets")
	if _, err := os.Stat(libAssets); os.IsNotExist(err) {
		stagedLibAssets = libAssets
		osuDest := filepath.Join(libAssets, "osu-default-skin")
		defDest := filepath.Join(libAssets, "default-skin")
		if err := os.MkdirAll(osuDest, 0755); err != nil {
			t.Fatalf("mkdir osuDest: %v", err)
		}
		if err := os.MkdirAll(defDest, 0755); err != nil {
			t.Fatalf("mkdir defDest: %v", err)
		}

		copyFile := func(src, dst string) {
			in, err := os.Open(src)
			if err != nil {
				t.Fatalf("open %s: %v", src, err)
			}
			defer in.Close()
			out, err := os.Create(dst)
			if err != nil {
				t.Fatalf("create %s: %v", dst, err)
			}
			defer out.Close()
			if _, err := io.Copy(out, in); err != nil {
				t.Fatalf("copy %s -> %s: %v", src, dst, err)
			}
		}

		copyFile(filepath.Join(repoAssets, "skin.ini"), filepath.Join(osuDest, "skin.ini"))
		copyFile(filepath.Join(repoAssets, "mania-note1.png"), filepath.Join(osuDest, "mania-note1.png"))
		copyFile(filepath.Join(repoAssets, "mania-note1@2x.png"), filepath.Join(osuDest, "mania-note1@2x.png"))
		copyFile(filepath.Join(repoAssets, "normal-hitnormal.wav"), filepath.Join(osuDest, "normal-hitnormal.wav"))
		copyFile(filepath.Join("..", "..", "assets", "default-skin", "skin.ini"), filepath.Join(defDest, "skin.ini"))
	}

	assets.Init(true)
	t.Cleanup(resetSkinStateForTest)

	// 1. Direct CurrentSkin = "osu-default"
	resetSkinStateForTest()
	tryLoadSkin(osuDefaultName, defaultName)
	if CurrentSkin != osuDefaultName || GetInfo().Name != "osu! default" {
		t.Fatalf("expected osu-default skin loaded, got CurrentSkin=%q InfoName=%q", CurrentSkin, GetInfo().Name)
	}
	pm, err := getPixmap("mania-note1.png", SKIN)
	if err != nil || pm == nil || pm.Width <= 0 {
		t.Fatalf("expected osu-default getPixmap(SKIN) to succeed, got pm=%v err=%v", pm, err)
	}
	pm.Dispose()

	if data, err := assets.GetBytes(filepath.Join("assets", "osu-default-skin", "normal-hitnormal.wav")); err != nil || len(data) == 0 {
		t.Fatalf("expected osu-default normal-hitnormal.wav bytes, got len=%d err=%v", len(data), err)
	}
	// Nil-guard check: calling getSample/getPixmap when caches are nil must not panic
	if _, err := getPixmap("missing.png", FALLBACK); err == nil {
		t.Fatal("expected error for missing fallback pixmap with nil cache")
	}
	if s := getSample("missing.wav", FALLBACK); s != nil {
		t.Fatal("expected nil sample for missing fallback with nil cache")
	}

	// 2. FallbackSkin = "osu-default"
	resetSkinStateForTest()
	CurrentSkin = "NonExistentCustomSkin"
	FallbackSkin = osuDefaultName
	pmFb, err := getPixmap("mania-note1@2x.png", FALLBACK)
	if err != nil || pmFb == nil || pmFb.Width <= 0 {
		t.Fatalf("expected osu-default getPixmap(FALLBACK) to succeed, got pm=%v err=%v", pmFb, err)
	}
	pmFb.Dispose()

	// 3. normalizeTextureName check
	if got := normalizeTextureName(`Mania\1 ) Circle\1.PNG`); got != "Mania/1 ) Circle/1" {
		t.Fatalf("unexpected normalizeTextureName: %q", got)
	}
}

func TestClampPixmapForTexture(t *testing.T) {
	// Tall vertical LN strip (128x40000 -> 128x16384 at 1x)
	strip := texture.NewPixMapC(128, 40000, 4)
	strip.Data[0] = 200
	strip.Data[1] = 150
	strip.Data[2] = 100
	strip.Data[3] = 255
	cropped, rw, rh := clampPixmapForTexture(strip, 16384, 1)
	defer cropped.Dispose()
	if cropped.Width != 128 || cropped.Height != 16384 {
		t.Fatalf("expected 128x16384 cropped strip, got %dx%d", cropped.Width, cropped.Height)
	}
	if rw != 128 || rh != 16384 {
		t.Fatalf("expected region 128x16384, got %vx%v", rw, rh)
	}
	if cropped.Data[0] != 200 || cropped.Data[1] != 150 || cropped.Data[2] != 100 || cropped.Data[3] != 255 {
		t.Fatalf("expected top-row pixel fidelity preserved")
	}

	// Tall vertical @2x LN strip (256x40000 -> 256x16384, logical 128x8192)
	strip2x := texture.NewPixMapC(256, 40000, 4)
	cropped2x, rw2x, rh2x := clampPixmapForTexture(strip2x, 16384, 2)
	defer cropped2x.Dispose()
	if cropped2x.Width != 256 || cropped2x.Height != 16384 || rw2x != 128 || rh2x != 8192 {
		t.Fatalf("unexpected @2x strip result: %dx%d region=%vx%v", cropped2x.Width, cropped2x.Height, rw2x, rh2x)
	}

	// Non-strip oversized texture (4096x2048 at 2x -> downscaled to 1024x512, logical 2048x1024)
	big := texture.NewPixMapC(4096, 2048, 4)
	scaled, srw, srh := clampPixmapForTexture(big, 1024, 2)
	defer scaled.Dispose()
	if scaled.Width != 1024 || scaled.Height != 512 {
		t.Fatalf("expected 1024x512 scaled pixmap, got %dx%d", scaled.Width, scaled.Height)
	}
	if srw != 2048 || srh != 1024 {
		t.Fatalf("expected original 1x logical region 2048x1024, got %vx%v", srw, srh)
	}

	// Two-stage upload re-clamp: initial 16384 clamp followed by realMax=8192 re-clamp updates regW/regH
	twoStage1x := texture.NewPixMapC(128, 30000, 4)
	img1x, rw1, rh1 := clampPixmapForTexture(twoStage1x, defaultMaxTextureSize, 1)
	if rw1 != 128 || rh1 != 16384 {
		img1x.Dispose()
		t.Fatalf("expected initial 1x region 128x16384, got %vx%v", rw1, rh1)
	}
	img1x, rw1, rh1 = clampPixmapForTexture(img1x, 8192, 1)
	defer img1x.Dispose()
	if img1x.Width != 128 || img1x.Height != 8192 || rw1 != 128 || rh1 != 8192 {
		t.Fatalf("expected re-clamped 1x region 128x8192, got pixmap=%dx%d region=%vx%v", img1x.Width, img1x.Height, rw1, rh1)
	}

	twoStage2x := texture.NewPixMapC(256, 30000, 4)
	img2x, rw2, rh2 := clampPixmapForTexture(twoStage2x, defaultMaxTextureSize, 2)
	if rw2 != 128 || rh2 != 8192 {
		img2x.Dispose()
		t.Fatalf("expected initial 2x region 128x8192, got %vx%v", rw2, rh2)
	}
	img2x, rw2, rh2 = clampPixmapForTexture(img2x, 4096, 2)
	defer img2x.Dispose()
	if img2x.Width != 256 || img2x.Height != 4096 || rw2 != 128 || rh2 != 2048 {
		t.Fatalf("expected re-clamped 2x region 128x2048, got pixmap=%dx%d region=%vx%v", img2x.Width, img2x.Height, rw2, rh2)
	}
}

func TestGetFontDirectVsGetFont(t *testing.T) {
	resetSkinStateForTest()
	t.Cleanup(resetSkinStateForTest)

	CurrentSkin = "test-font-skin"
	FallbackSkin = defaultName
	info = newDefaultInfo()
	// Simulate skin.ini where [Fonts] sets ScorePrefix/ScoreOverlap/ComboOverlap but omits ComboPrefix (stays "score")
	info.ScorePrefix = "score/score"
	info.ScoreOverlap = 4
	info.ComboOverlap = 2

	populateFontDigits := func(prefix string, w, h float32) {
		for d := '0'; d <= '9'; d++ {
			key := prefix + "-" + string(d)
			skinCache[key] = &texture.TextureRegion{Width: w, Height: h}
		}
		for _, suffix := range []string{"-comma", "-dot", "-percent", "-x"} {
			key := prefix + suffix
			skinCache[key] = nil
			defaultCache[key] = nil
		}
	}

	populateFontDigits("combo", 20, 40)
	populateFontDigits("score", 30, 50)
	populateFontDigits("score/score", 36, 60)

	// Mark missing prefix digits as nil in both skin and default caches so GetTexture does not invoke main thread
	for d := '0'; d <= '9'; d++ {
		key := "missing-" + string(d)
		skinCache[key] = nil
		defaultCache[key] = nil
	}

	// GetFont("combo") must still map through info.ComboPrefix ("score")
	comboViaInfo := GetFont("combo")
	if comboViaInfo == nil {
		t.Fatal("expected GetFont(\"combo\") to resolve via info.ComboPrefix")
	}
	if comboViaInfo.GetSize() != 50 || comboViaInfo.Overlap != 2 {
		t.Fatalf("expected GetFont(\"combo\") size=50 overlap=2, got size=%v overlap=%v", comboViaInfo.GetSize(), comboViaInfo.Overlap)
	}

	// GetFontDirect("combo") must load "combo-0..9" directly without colliding with fontCache["combo"]
	comboDirect := GetFontDirect("combo")
	if comboDirect == nil {
		t.Fatal("expected GetFontDirect(\"combo\") to resolve combo-0..9")
	}
	if comboDirect == comboViaInfo {
		t.Fatal("expected GetFontDirect(\"combo\") and GetFont(\"combo\") to be distinct fonts")
	}
	if comboDirect.GetSize() != 40 || comboDirect.Overlap != 2 {
		t.Fatalf("expected GetFontDirect(\"combo\") size=40 overlap=2, got size=%v overlap=%v", comboDirect.GetSize(), comboDirect.Overlap)
	}
	if fontCache["direct:combo"] != comboDirect || fontCache["combo"] != comboViaInfo {
		t.Fatal("expected distinct cache keys \"direct:combo\" and \"combo\"")
	}

	// GetFont("score") maps via info.ScorePrefix ("score/score"), while GetFontDirect("score") loads "score-0..9" with ScoreOverlap
	scoreViaInfo := GetFont("score")
	scoreDirect := GetFontDirect("score")
	if scoreViaInfo == nil || scoreDirect == nil {
		t.Fatalf("expected both score fonts non-nil, got viaInfo=%v direct=%v", scoreViaInfo, scoreDirect)
	}
	if scoreViaInfo.GetSize() != 60 || scoreViaInfo.Overlap != 4 {
		t.Fatalf("expected GetFont(\"score\") size=60 overlap=4, got size=%v overlap=%v", scoreViaInfo.GetSize(), scoreViaInfo.Overlap)
	}
	if scoreDirect.GetSize() != 50 || scoreDirect.Overlap != 4 {
		t.Fatalf("expected GetFontDirect(\"score\") size=50 overlap=4, got size=%v overlap=%v", scoreDirect.GetSize(), scoreDirect.Overlap)
	}

	// Missing prefix (zero digits resolved) and empty prefix must return nil
	if got := GetFontDirect("missing"); got != nil {
		t.Fatalf("expected nil for missing prefix, got %v", got)
	}
	if cached, exists := fontCache["direct:missing"]; !exists || cached != nil {
		t.Fatalf("expected cached nil entry for direct:missing, got exists=%v val=%v", exists, cached)
	}
	if got := GetFontDirect(""); got != nil {
		t.Fatalf("expected nil for empty prefix, got %v", got)
	}
}

// TestManiaNewKeysParsing covers the osu!stable [Mania] keys added for
// stable-compat rendering: SplitStages, StageSeparation, SpecialStyle,
// BarlineHeight, UpsideDown, ColourHold, ColourBreak, NoteBodyStyle
// (numeric 0/1/2 and string aliases), KeysUnderNotes, LightingN/L and the
// Stage* sprite paths — plus their defaults when omitted.
func TestManiaNewKeysParsing(t *testing.T) {
	ini := `
[General]
Name: New Keys Test
Author: tester
Version: latest

[Mania]
Keys: 4
SplitStages: true
StageSeparation: 64
SpecialStyle: 1
BarlineHeight: 2.5
UpsideDown: true
ColourHold: 10,20,30,40
ColourBreak: 200,100,50,255
NoteBodyStyle: 0
KeysUnderNotes: true
LightingN: Mania\Lighting\N
LightingL: Mania\Lighting\L-0.png
StageLeft: Mania\Stage\Left.PNG
StageRight: Mania\Stage\Right
StageHint: Mania\Stage\Hint
StageLight: Mania\Stage\Light
StageBottom: Mania\Stage\Bottom

[Mania]
Keys: 7
UpsideDown: 1
NoteBodyStyle: 1
ColourHold: 1,2
StageSeparation: -5
SpecialStyle: true

[Mania]
Keys: 8
NoteBodyStyle: 2

[Mania]
Keys: 9
NoteBodyStyle: Cascade
SpecialStyle: garbage

[Mania]
Keys: 10
NoteBodyStyle: RepeatTop
UpsideDown: 0

[Mania]
Keys: 11
NoteBodyStyle: 9
`

	parsed, err := parseSkinInfo(strings.NewReader(ini))
	if err != nil {
		t.Fatalf("parseSkinInfo failed: %v", err)
	}

	m4 := parsed.GetManiaInfo(4)
	if m4 == nil {
		t.Fatal("expected Keys: 4 section")
	}
	if !m4.SplitStages {
		t.Fatal("expected SplitStages=true for Keys: 4")
	}
	if m4.StageSeparation != 64 {
		t.Fatalf("expected explicit StageSeparation 64, got %v", m4.StageSeparation)
	}
	if m4.SpecialStyle != 1 {
		t.Fatalf("expected SpecialStyle 1, got %d", m4.SpecialStyle)
	}
	if math.Abs(m4.BarlineHeight-2.5) > 1e-9 {
		t.Fatalf("expected BarlineHeight 2.5, got %v", m4.BarlineHeight)
	}
	if !m4.UpsideDown {
		t.Fatal("expected UpsideDown=true (string form)")
	}
	if !m4.KeysUnderNotes {
		t.Fatal("expected KeysUnderNotes=true")
	}
	if !colorApproxEqual(m4.ColourHold, color.NewIRGBA(10, 20, 30, 40)) {
		t.Fatalf("expected ColourHold 10,20,30,40, got %+v", m4.ColourHold)
	}
	if !colorApproxEqual(m4.ColourBreak, color.NewIRGBA(200, 100, 50, 255)) {
		t.Fatalf("expected ColourBreak 200,100,50,255, got %+v", m4.ColourBreak)
	}
	if m4.NoteBodyStyle != 0 {
		t.Fatalf("expected NoteBodyStyle 0 (Stretch), got %d", m4.NoteBodyStyle)
	}

	// Path normalization: backslashes -> forward slashes, .png/.PNG stripped.
	if m4.LightingN != "Mania/Lighting/N" {
		t.Fatalf("expected LightingN 'Mania/Lighting/N', got %q", m4.LightingN)
	}
	if m4.LightingL != "Mania/Lighting/L-0" {
		t.Fatalf("expected LightingL 'Mania/Lighting/L-0', got %q", m4.LightingL)
	}
	if m4.StageLeft != "Mania/Stage/Left" || m4.StageRight != "Mania/Stage/Right" ||
		m4.StageHint != "Mania/Stage/Hint" || m4.StageLight != "Mania/Stage/Light" ||
		m4.StageBottom != "Mania/Stage/Bottom" {
		t.Fatalf("unexpected Stage* paths: left=%q right=%q hint=%q light=%q bottom=%q",
			m4.StageLeft, m4.StageRight, m4.StageHint, m4.StageLight, m4.StageBottom)
	}

	// Keys: 7 — numeric bool, invalid colour kept as default, negative separation ignored,
	// bool-form SpecialStyle, and all remaining defaults.
	m7 := parsed.GetManiaInfo(7)
	if m7 == nil {
		t.Fatal("expected Keys: 7 section")
	}
	if !m7.UpsideDown {
		t.Fatal("expected UpsideDown=true via integer form (1)")
	}
	if m7.NoteBodyStyle != 1 {
		t.Fatalf("expected NoteBodyStyle 1, got %d", m7.NoteBodyStyle)
	}
	if !colorApproxEqual(m7.ColourHold, color.NewIRGBA(255, 199, 51, 255)) {
		t.Fatalf("expected invalid ColourHold to keep default 255,199,51,255, got %+v", m7.ColourHold)
	}
	if m7.StageSeparation != 40 {
		t.Fatalf("expected negative StageSeparation to be ignored (default 40), got %v", m7.StageSeparation)
	}
	if m7.SpecialStyle != 1 {
		t.Fatalf("expected SpecialStyle 1 via bool form (true), got %d", m7.SpecialStyle)
	}
	if m7.SplitStages {
		t.Fatal("expected SplitStages default false")
	}
	if math.Abs(m7.BarlineHeight-1.2) > 1e-9 {
		t.Fatalf("expected default BarlineHeight 1.2, got %v", m7.BarlineHeight)
	}
	if !m7.JudgementLine {
		t.Fatal("expected default JudgementLine true")
	}
	if m7.KeysUnderNotes {
		t.Fatal("expected default KeysUnderNotes false")
	}
	if m7.LightingN != "" || m7.LightingL != "" || m7.StageLeft != "" || m7.StageRight != "" ||
		m7.StageHint != "" || m7.StageLight != "" || m7.StageBottom != "" {
		t.Fatalf("expected default empty sprite paths, got N=%q L=%q Left=%q Right=%q Hint=%q Light=%q Bottom=%q",
			m7.LightingN, m7.LightingL, m7.StageLeft, m7.StageRight, m7.StageHint, m7.StageLight, m7.StageBottom)
	}
	if !colorApproxEqual(m7.ColourBreak, color.NewIRGBA(255, 0, 0, 255)) {
		t.Fatalf("expected default ColourBreak 255,0,0,255, got %+v", m7.ColourBreak)
	}

	// Keys: 8 — numeric NoteBodyStyle 2 (RepeatTop).
	if m8 := parsed.GetManiaInfo(8); m8 == nil || m8.NoteBodyStyle != 2 {
		t.Fatalf("expected Keys: 8 NoteBodyStyle 2, got %+v", m8)
	}

	// Keys: 9 — string alias "Cascade" -> 1; invalid SpecialStyle keeps 0.
	m9 := parsed.GetManiaInfo(9)
	if m9 == nil || m9.NoteBodyStyle != 1 {
		t.Fatalf("expected NoteBodyStyle 'Cascade' -> 1, got %+v", m9)
	}
	if m9.SpecialStyle != 0 {
		t.Fatalf("expected invalid SpecialStyle to keep 0, got %d", m9.SpecialStyle)
	}

	// Keys: 10 — "RepeatTop" alias -> 2; UpsideDown integer 0 -> false.
	m10 := parsed.GetManiaInfo(10)
	if m10 == nil || m10.NoteBodyStyle != 2 {
		t.Fatalf("expected NoteBodyStyle 'RepeatTop' -> 2, got %+v", m10)
	}
	if m10.UpsideDown {
		t.Fatal("expected UpsideDown=false via integer form (0)")
	}

	// Keys: 11 — out-of-range numeric NoteBodyStyle 9 must be rejected (stays unset -1).
	if m11 := parsed.GetManiaInfo(11); m11 == nil || m11.NoteBodyStyle != -1 {
		t.Fatalf("expected invalid NoteBodyStyle 9 to stay unset (-1), got %+v", m11)
	}

	// Defaults straight from newManiaKeyInfo for a fresh section.
	fresh := newManiaKeyInfo(4)
	if fresh.SplitStages || math.Abs(fresh.StageSeparation-40) > 1e-9 || fresh.SpecialStyle != 0 ||
		math.Abs(fresh.BarlineHeight-1.2) > 1e-9 || fresh.UpsideDown || fresh.KeysUnderNotes ||
		fresh.NoteBodyStyle != -1 || !fresh.JudgementLine {
		t.Fatalf("unexpected fresh ManiaKeyInfo defaults: %+v", fresh)
	}
}

// ensureMinimalSkinAssets stages the bundled default-skin/osu-default-skin
// skin.ini files into env.LibDir()/assets (once per process; cleaned up by
// TestMain) so checkInit/tryLoadSkin can resolve them without a real osu!
// installation.
func ensureMinimalSkinAssets(t *testing.T) {
	t.Helper()

	libAssets := filepath.Join(env.LibDir(), "assets")
	osuDest := filepath.Join(libAssets, "osu-default-skin")
	defDest := filepath.Join(libAssets, "default-skin")

	needed := []struct{ src, dst string }{
		{filepath.Join("..", "..", "assets", "osu-default-skin", "skin.ini"), filepath.Join(osuDest, "skin.ini")},
		{filepath.Join("..", "..", "assets", "default-skin", "skin.ini"), filepath.Join(defDest, "skin.ini")},
	}
	for _, n := range needed {
		if _, err := os.Stat(n.dst); err == nil {
			continue
		}
		if stagedLibAssets == "" {
			stagedLibAssets = libAssets
		}
		if err := os.MkdirAll(filepath.Dir(n.dst), 0755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(n.dst), err)
		}
		in, err := os.Open(n.src)
		if err != nil {
			t.Fatalf("open %s: %v", n.src, err)
		}
		out, err := os.Create(n.dst)
		if err != nil {
			in.Close()
			t.Fatalf("create %s: %v", n.dst, err)
		}
		if _, err := io.Copy(out, in); err != nil {
			in.Close()
			out.Close()
			t.Fatalf("copy %s -> %s: %v", n.src, n.dst, err)
		}
		in.Close()
		out.Close()
	}

	assets.Init(true)
}

// TestOsuDefaultFallbackRecognition verifies that the special skin name
// "osu-default" is recognized both by settings.SkinOptions() and by the
// skin fallback resolution logic (checkInit/tryLoadSkin).
func TestOsuDefaultFallbackRecognition(t *testing.T) {
	env.Init("danser")
	ensureMinimalSkinAssets(t)

	// 1. settings.SkinOptions() must always offer "osu-default".
	opts := settings.DefaultsFactory.SkinOptions()
	found := false
	for _, o := range opts {
		if o == "osu-default" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected SkinOptions() to include \"osu-default\", got %v", opts)
	}

	origCurrent, origFallback := settings.Skin.CurrentSkin, settings.Skin.FallbackSkin
	t.Cleanup(func() {
		settings.Skin.CurrentSkin, settings.Skin.FallbackSkin = origCurrent, origFallback
		resetSkinStateForTest()
	})

	// 2. FallbackSkin = "osu-default" with a valid CurrentSkin must be accepted
	// without error (loadDefault normalizes FallbackSkin back to "default").
	resetSkinStateForTest()
	settings.Skin.CurrentSkin = "default"
	settings.Skin.FallbackSkin = osuDefaultName
	checkInit()
	if CurrentSkin != "default" {
		t.Fatalf("expected CurrentSkin=default, got %q", CurrentSkin)
	}
	if FallbackSkin != defaultName && FallbackSkin != osuDefaultName {
		t.Fatalf("unexpected FallbackSkin %q after osu-default fallback was accepted", FallbackSkin)
	}
	if info == nil || info.Name == "" {
		t.Fatal("expected default skin info to load with osu-default fallback recognized")
	}

	// 3. A missing custom skin must fall back to the "osu-default" bundle:
	// tryLoadSkin resolves the chain down to the osu-default assets, proving
	// "osu-default" is recognized as a fallback target (otherwise the chain
	// would have ended on the plain "default" skin instead).
	resetSkinStateForTest()
	settings.Skin.CurrentSkin = "DanserTestMissingSkin12345"
	settings.Skin.FallbackSkin = osuDefaultName
	checkInit()
	if CurrentSkin != osuDefaultName {
		t.Fatalf("expected missing skin to resolve to osu-default, got CurrentSkin=%q FallbackSkin=%q", CurrentSkin, FallbackSkin)
	}
	if FallbackSkin != defaultName {
		t.Fatalf("expected final fallback to be \"default\", got %q", FallbackSkin)
	}
	if info == nil || info.Name != "osu! default" {
		t.Fatalf("expected the bundled osu-default skin.ini after fallback resolution, got %+v", info)
	}

	// 4. A missing custom fallback skin degrades to "default" (no panic, no
	// fallback path cache left dangling).
	resetSkinStateForTest()
	settings.Skin.CurrentSkin = "default"
	settings.Skin.FallbackSkin = "DanserTestMissingFallback98765"
	checkInit()
	if CurrentSkin != "default" || FallbackSkin != defaultName {
		t.Fatalf("expected missing fallback to degrade to default, got %q/%q", CurrentSkin, FallbackSkin)
	}
}

func TestCatchTheBeatAndMalformedColoursParsing(t *testing.T) {
	ini := `
[General]
Name: CTB Test
Version: 2.5

[Colours]
Combo1: 10,20,30
Combo2: not-a-color
InputOverlayText: 255, 255, 255

[CatchTheBeat]
hyperdash: 12, 34, 56
HyperDashFruit: 99, 88, 77
HyperDashAfterImage: invalid
`
	parsed, err := parseSkinInfo(strings.NewReader(ini))
	if err != nil {
		t.Fatalf("parseSkinInfo failed: %v", err)
	}
	if len(parsed.ComboColors) != 1 || !colorApproxEqual(parsed.ComboColors[0], color.NewIRGB(10, 20, 30)) {
		t.Fatalf("unexpected ComboColors: %+v", parsed.ComboColors)
	}
	if !colorApproxEqual(parsed.HyperDashColor, color.NewIRGB(12, 34, 56)) {
		t.Fatalf("unexpected HyperDashColor: %+v", parsed.HyperDashColor)
	}
	// HyperDashAfterImage was invalid, so it keeps the inherited HyperDash color.
	if !colorApproxEqual(parsed.HyperDashAfterImageColor, color.NewIRGB(12, 34, 56)) {
		t.Fatalf("unexpected HyperDashAfterImageColor: %+v", parsed.HyperDashAfterImageColor)
	}
	if !colorApproxEqual(parsed.HyperDashFruitColor, color.NewIRGB(99, 88, 77)) {
		t.Fatalf("unexpected HyperDashFruitColor: %+v", parsed.HyperDashFruitColor)
	}
}

func TestGetFramesDashCacheIsolation(t *testing.T) {
	resetSkinStateForTest()
	t.Cleanup(resetSkinStateForTest)

	CurrentSkin = "test-frames-skin"
	FallbackSkin = defaultName
	info = newDefaultInfo()

	fDash0 := &texture.TextureRegion{Width: 10, Height: 10}
	fDash1 := &texture.TextureRegion{Width: 10, Height: 10}
	fNoDash0 := &texture.TextureRegion{Width: 20, Height: 20}

	skinCache["anim"] = nil
	defaultCache["anim"] = nil
	skinCache["anim-0"] = fDash0
	skinCache["anim-1"] = fDash1
	skinCache["anim-2"] = nil
	defaultCache["anim-0"] = nil
	defaultCache["anim-1"] = nil
	defaultCache["anim-2"] = nil
	sourceCache[fDash0] = SKIN
	sourceCache[fDash1] = SKIN

	skinCache["anim0"] = fNoDash0
	skinCache["anim1"] = nil
	defaultCache["anim0"] = nil
	defaultCache["anim1"] = nil
	sourceCache[fNoDash0] = SKIN

	dashFrames := GetFrames("anim", true)
	noDashFrames := GetFrames("anim", false)
	if len(dashFrames) != 2 || dashFrames[0] != fDash0 || dashFrames[1] != fDash1 {
		t.Fatalf("unexpected dash frames: %+v", dashFrames)
	}
	if len(noDashFrames) != 1 || noDashFrames[0] != fNoDash0 {
		t.Fatalf("unexpected no-dash frames (cache collision?): %+v", noDashFrames)
	}
}
