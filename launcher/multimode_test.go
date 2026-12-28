package launcher

import (
	"slices"
	"testing"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
)

func TestModeIncompatibleMods(t *testing.T) {
	// Mania key mods must be mutually exclusive with each other.
	keyMods := []difficulty.Modifier{
		difficulty.Key4, difficulty.Key5, difficulty.Key6,
		difficulty.Key7, difficulty.Key8, difficulty.Key9,
	}
	for _, a := range keyMods {
		incompat := modeIncompatibleMods(a, GameModeMania, false)
		for _, b := range keyMods {
			if a == b {
				if incompat&b != 0 {
					t.Errorf("Mania %v should not conflict with itself", a)
				}
			} else if incompat&b == 0 {
				t.Errorf("Mania %v must conflict with %v", a, b)
			}
		}
	}

	// Mania: Mirror conflicts with Random, but NOT HardRock.
	mrMania := modeIncompatibleMods(difficulty.Mirror, GameModeMania, false)
	if mrMania&difficulty.Random == 0 {
		t.Error("Mania Mirror must conflict with Random")
	}
	if mrMania&difficulty.HardRock != 0 {
		t.Error("Mania Mirror must not conflict with HardRock")
	}
	if modeIncompatibleMods(difficulty.HardRock, GameModeMania, false)&difficulty.Mirror != 0 {
		t.Error("Mania HardRock must not conflict with Mirror")
	}
	if modeIncompatibleMods(difficulty.Random, GameModeMania, false)&difficulty.Mirror == 0 {
		t.Error("Mania Random must conflict with Mirror")
	}

	// Standard: Mirror still conflicts with HardRock.
	if modeIncompatibleMods(difficulty.Mirror, GameModeStandard, false)&difficulty.HardRock == 0 {
		t.Error("Standard Mirror must conflict with HardRock")
	}

	// All modes: Autoplay conflicts with NoFail/SuddenDeath/Perfect and vice versa.
	for _, gm := range gameModes {
		atIncompat := modeIncompatibleMods(difficulty.Autoplay, gm, false)
		for _, failMod := range []difficulty.Modifier{difficulty.NoFail, difficulty.SuddenDeath, difficulty.Perfect} {
			if atIncompat&failMod == 0 {
				t.Errorf("%v Autoplay must conflict with %v", gm, failMod)
			}
			if modeIncompatibleMods(failMod, gm, false)&difficulty.Autoplay == 0 {
				t.Errorf("%v %v must conflict with Autoplay", gm, failMod)
			}
		}
	}
}

func TestBuilderArgumentsIncludeGameMode(t *testing.T) {
	prevCfg := launcherConfig
	t.Cleanup(func() { launcherConfig = prevCfg })

	launcherConfig = &launcherConf{
		CurrentMode:     DanserReplay,
		CurrentPMode:    Watch,
		CurrentGameMode: GameModeMania,
	}

	bMap := beatmap.NewBeatMap()
	bMap.MD5 = "deadbeef"
	bMap.Diff = difficulty.NewDifficulty(5, 8, 4, 8)

	bld := newBuilder()
	bld.setMap(bMap)
	args := bld.getArguments()

	idx := slices.Index(args, "-mode")
	if idx < 0 || idx+1 >= len(args) || args[idx+1] != "3" {
		t.Fatalf("expected -mode 3 in args, got %v", args)
	}
}

func TestGameModeTagAndManiaTooltipKeyCount(t *testing.T) {
	if gameModeTag(0) != "[STD]" || gameModeTag(1) != "[TAIKO]" || gameModeTag(2) != "[CATCH]" || gameModeTag(3) != "[MANIA]" {
		t.Fatalf("unexpected gameModeTag outputs")
	}

	bMap := beatmap.NewBeatMap()
	bMap.Mode = 3
	bMap.Diff = difficulty.NewDifficulty(5, 7, 8, 8)
	if got := maniaTooltipKeyCount(bMap); got != 7 {
		t.Fatalf("native 7K maniaTooltipKeyCount = %d, want 7", got)
	}
}

func TestClampManiaScrollSpeed(t *testing.T) {
	if got := clampManiaScrollSpeed(0); got != 1 {
		t.Fatalf("clampManiaScrollSpeed(0) = %v, want 1", got)
	}
	if got := clampManiaScrollSpeed(26.5); got != 26.5 {
		t.Fatalf("clampManiaScrollSpeed(26.5) = %v, want 26.5", got)
	}
	if got := clampManiaScrollSpeed(99); got != 40 {
		t.Fatalf("clampManiaScrollSpeed(99) = %v, want 40", got)
	}
}
