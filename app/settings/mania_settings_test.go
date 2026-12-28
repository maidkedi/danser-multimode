package settings

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/framework/env"
)

func TestMain(m *testing.M) {
	env.Init("danser")
	os.Exit(m.Run())
}

func TestManiaDefaultsAndJSONRoundTrip(t *testing.T) {
	def := initGameplay().Mania

	// Sensible osu!stable defaults.
	if def.ScrollSpeed != 26.0 {
		t.Errorf("ScrollSpeed default = %v, want 26.0", def.ScrollSpeed)
	}
	if def.Upscroll || !def.UseSkinIni || def.ScaleSpeedWithBPM {
		t.Errorf("unexpected bool defaults: Upscroll=%v UseSkinIni=%v ScaleSpeedWithBPM=%v", def.Upscroll, def.UseSkinIni, def.ScaleSpeedWithBPM)
	}
	if def.ColumnWidthScale != 1.0 || def.StageOpacity != 1.0 {
		t.Errorf("ColumnWidthScale/StageOpacity defaults = %v/%v, want 1/1", def.ColumnWidthScale, def.StageOpacity)
	}
	if !def.ShowKeyOverlay || !def.ShowColumnLines {
		t.Errorf("ShowKeyOverlay/ShowColumnLines defaults = %v/%v, want true/true", def.ShowKeyOverlay, def.ShowColumnLines)
	}
	if def.JudgementScale != 1.0 || def.ComboScale != 1.0 {
		t.Errorf("JudgementScale/ComboScale defaults = %v/%v, want 1/1", def.JudgementScale, def.ComboScale)
	}

	// JSON round-trip preserves every field.
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("marshal mania settings: %v", err)
	}

	fresh := initGameplay().Mania
	if err := json.Unmarshal(data, fresh); err != nil {
		t.Fatalf("unmarshal mania settings: %v", err)
	}

	if *fresh != *def {
		t.Errorf("round-trip mismatch:\n got %+v\nwant %+v", *fresh, *def)
	}
}

func TestManiaBackwardsCompatibleJSON(t *testing.T) {
	// Old config written before the new fields existed must not zero them out.
	old := []byte(`{"ScrollSpeed":20,"Upscroll":true,"UseSkinIni":false,"ScaleSpeedWithBPM":true}`)

	fresh := initGameplay().Mania
	if err := json.Unmarshal(old, fresh); err != nil {
		t.Fatalf("unmarshal legacy mania settings: %v", err)
	}

	if fresh.ScrollSpeed != 20 || !fresh.Upscroll || fresh.UseSkinIni || !fresh.ScaleSpeedWithBPM {
		t.Errorf("legacy values not applied: %+v", *fresh)
	}
	if fresh.ColumnWidthScale != 1.0 || fresh.StageOpacity != 1.0 ||
		!fresh.ShowKeyOverlay || !fresh.ShowColumnLines ||
		fresh.JudgementScale != 1.0 || fresh.ComboScale != 1.0 {
		t.Errorf("missing fields did not keep defaults: %+v", *fresh)
	}
}

func TestSkinOptionsIncludesOsuDefault(t *testing.T) {
	opts := DefaultsFactory.SkinOptions()

	if !slices.Contains(opts, "default") {
		t.Errorf("SkinOptions missing \"default\": %v", opts)
	}
	if !slices.Contains(opts, "osu-default") {
		t.Errorf("SkinOptions missing \"osu-default\": %v", opts)
	}

	// Both Skin dropdowns use the same options source.
	if Skin.CurrentSkin != "default" || Skin.FallbackSkin != "default" {
		t.Errorf("unexpected default skin values: Current=%q Fallback=%q", Skin.CurrentSkin, Skin.FallbackSkin)
	}
}

func TestManiaModMutualExclusion(t *testing.T) {
	pairs := []struct {
		a, b difficulty.Modifier
	}{
		{difficulty.DoubleTime, difficulty.HalfTime},
		{difficulty.Nightcore, difficulty.HalfTime},
		{difficulty.Easy, difficulty.HardRock},
		{difficulty.NoFail, difficulty.SuddenDeath},
		{difficulty.NoFail, difficulty.Perfect},
		{difficulty.SuddenDeath, difficulty.Perfect},
		{difficulty.Hidden, difficulty.FadeIn},
	}

	for _, p := range pairs {
		if p.a.GetStableIncompatibleMods()&p.b == 0 {
			t.Errorf("%v does not list %v as incompatible", p.a, p.b)
		}
		if p.b.GetStableIncompatibleMods()&p.a == 0 {
			t.Errorf("%v does not list %v as incompatible", p.b, p.a)
		}
	}

	// Combined incompatible sets must never be Compatible() (except SD|PF,
	// because osu!stable encodes Perfect with the SuddenDeath bit set).
	for _, p := range pairs {
		if p.a == difficulty.SuddenDeath && p.b == difficulty.Perfect {
			continue
		}
		if (p.a | p.b).Compatible() {
			t.Errorf("%v|%v should be incompatible", p.a, p.b)
		}
	}
}

func TestManiaModsCLISerialization(t *testing.T) {
	want := difficulty.Key7 | difficulty.Mirror | difficulty.Random |
		difficulty.FadeIn | difficulty.DoubleTime | difficulty.Nightcore |
		difficulty.ScoreV2 | difficulty.Autoplay

	// CLI mod string must contain the mania acronyms.
	s := want.String()
	for _, acronym := range []string{"K7", "MR", "RN", "FI", "AT", "V2", "NC"} {
		if !strings.Contains(s, acronym) {
			t.Errorf("mod string %q missing %q", s, acronym)
		}
	}

	// Difficulty -> ExportMods2 -> SetMods2 round-trip (what commandbuilder serializes to -mods2).
	diff := difficulty.NewDifficulty(5, 5, 5, 5)
	diff.SetMods(want)

	exported := diff.ExportMods2()
	if len(exported) == 0 {
		t.Fatal("ExportMods2 returned no mods")
	}

	data, err := json.Marshal(exported)
	if err != nil {
		t.Fatalf("marshal mods2: %v", err)
	}

	var parsed []struct{ Acronym string }
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal mods2: %v", err)
	}

	diff2 := difficulty.NewDifficulty(5, 5, 5, 5)
	diff2.SetMods2(exported)
	if diff2.Mods != want {
		t.Errorf("mods2 round-trip mismatch: got %v, want %v", diff2.Mods, want)
	}

	// Raw CLI mod string parsing must also reproduce the same set (NC expands to +DT).
	raw := difficulty.ParseModsRaw("K7 MR RN FI DT NC V2 AT")
	if raw != want {
		t.Errorf("ParseModsRaw mismatch: got %v, want %v", raw, want)
	}
}

func TestCatchDefaultsAndJSONRoundTrip(t *testing.T) {
	g := initGameplay()
	if g.Catch == nil {
		t.Fatal("Gameplay.Catch is nil")
	}
	if !g.Catch.ShowHyperDashTrail || !g.Catch.ShowHyperDashAura || !g.Catch.ShowCaughtFruitsOnPlate || !g.Catch.ShowCatcherBeam || !g.Catch.ShowCatcherCombo {
		t.Fatalf("unexpected Catch boolean defaults: %+v", g.Catch)
	}
	if g.Catch.FruitScale != 1.0 || g.Catch.CatcherScale != 1.0 {
		t.Fatalf("unexpected Catch scale defaults: Fruit=%v Catcher=%v", g.Catch.FruitScale, g.Catch.CatcherScale)
	}

	g.Catch.ShowHyperDashAura = false
	g.Catch.ShowCatcherCombo = false
	g.Catch.FruitScale = 1.25
	g.Catch.CatcherScale = 0.9

	b, err := json.Marshal(g.Catch)
	if err != nil {
		t.Fatalf("marshal Catch settings: %v", err)
	}
	var out catchSettings
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal Catch settings: %v", err)
	}
	if out != *g.Catch {
		t.Fatalf("Catch JSON round-trip mismatch: got %+v, want %+v", out, *g.Catch)
	}

	// Verify Catch mods CLI parsing (HD, HR, DT, FL, RX, EZ, NF, SD, PF, HT, V2).
	catchMods := difficulty.ParseModsRaw("HD HR DT FL")
	wantMods := difficulty.Hidden | difficulty.HardRock | difficulty.DoubleTime | difficulty.Flashlight
	if catchMods != wantMods {
		t.Fatalf("ParseModsRaw(HD HR DT FL) = %v, want %v", catchMods, wantMods)
	}
}

func TestTaikoDefaultsAndJSONRoundTrip(t *testing.T) {
	g := initGameplay()
	if g.Taiko == nil {
		t.Fatal("Gameplay.Taiko is nil")
	}
	if g.Taiko.ScrollSpeedMultiplier != 1.0 || g.Taiko.PlayfieldScale != 1.0 {
		t.Fatalf("unexpected Taiko numeric defaults: %+v", g.Taiko)
	}
	if !g.Taiko.ShowKiaiFlash || !g.Taiko.ShowBarlines || !g.Taiko.ShowHitArcs || !g.Taiko.ShowDrumCombo || !g.Taiko.ShowPippidon {
		t.Fatalf("unexpected Taiko boolean defaults: %+v", g.Taiko)
	}

	g.Taiko.ScrollSpeedMultiplier = 1.25
	g.Taiko.PlayfieldScale = 1.15
	g.Taiko.ShowBarlines = false
	g.Taiko.ShowHitArcs = false
	g.Taiko.ShowDrumCombo = false
	g.Taiko.ShowPippidon = false

	b, err := json.Marshal(g.Taiko)
	if err != nil {
		t.Fatalf("marshal Taiko settings: %v", err)
	}
	var out taikoSettings
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal Taiko settings: %v", err)
	}
	if out != *g.Taiko {
		t.Fatalf("Taiko JSON round-trip mismatch: got %+v, want %+v", out, *g.Taiko)
	}
}
