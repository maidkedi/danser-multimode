// Package multimode provides shared HUD/state types and drawing helpers for
// the Taiko, Catch the Fruit and Mania rulesets.
package multimode

import (
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/framework/graphics/batch"
)

// Mode identifiers matching osu! .osu/.osr PlayMode values.
const (
	ModeStandard int64 = iota
	ModeTaiko
	ModeCatch
	ModeMania
)

// HUDState is a snapshot of everything a HUD needs to render one frame.
type HUDState struct {
	Mode      int64
	Score     int64
	Combo     int64
	MaxCombo  int64
	Accuracy  float64
	HP        float64
	Grade     string
	PP        float64
	SSPP      float64
	Stars     float64

	Count300  int64
	Count100  int64
	Count50   int64
	CountMiss int64
	CountGeki int64
	CountKatu int64

	PlayerName string
	Mods       difficulty.Modifier
	Failed     bool
	IsAutoplay bool

	KeyLabels []string
	KeyStates []bool

	// ScoreTime is the replay timestamp (or time.Now() for live plays).
	ScoreTime time.Time

	// LastHitTime/LastHitDelta describe the most recent hit event so the shared
	// HUD can feed play.HitErrorMeter. HitEventSeq advances by one per hit and
	// lets the overlay detect new events without re-feeding old ones.
	LastHitTime  float64
	LastHitDelta float64
	HitEventSeq  int64

	// PlayModeLabel is an optional preformatted mode tag (e.g. "[TAIKO]").
	PlayModeLabel string
}

// ModePlayer is implemented by the Taiko, Catch and Mania playfield logic.
type ModePlayer interface {
	Update(time float64)
	Draw(b *batch.QuadBatch, camera mgl32.Mat4, width, height float64, time float64, alpha float64)
	GetHUDState() HUDState
	IsFailed() bool
	Reset()
}

// GradeFromAcc returns the osu!stable Taiko/Catch/Mania letter grade for the
// given accuracy (0..1), miss count and mod settings.
//
// Thresholds (stable Taiko/Catch): SS 100%, S 90%, A 80%, B 70%, C 60%.
// Thresholds (stable Mania): SS 100% (all MAX/300, no 200/100/50/Miss),
// S >= 95% (regardless of misses), A >= 90%, B >= 80%, C >= 70%, D below 70%.
// If silver is true, SS/S/A/B grades are rendered as their silver variants
// ("Silver SS" etc.), which osu!stable shows when Hidden, FadeIn or
// Flashlight is active.
func GradeFromAcc(acc float64, misses int64, silver bool, mode int64) string {
	// Percent accuracy.
	pct := acc * 100

	var grade string

	if mode == ModeMania {
		switch {
		case pct >= 99.995:
			grade = "SS"
		case pct >= 95:
			grade = "S"
		case pct >= 90:
			grade = "A"
		case pct >= 80:
			grade = "B"
		case pct >= 70:
			grade = "C"
		default:
			grade = "D"
		}
	} else if mode == ModeCatch {
		// osu!stable osu!catch grade thresholds:
		// SS: 100%, S: >98%, A: >94%, B: >90%, C: >85%, D: <=85%.
		switch {
		case pct >= 99.995:
			grade = "SS"
		case pct > 98:
			grade = "S"
		case pct > 94:
			grade = "A"
		case pct > 90:
			grade = "B"
		case pct > 85:
			grade = "C"
		default:
			grade = "D"
		}
	} else if mode == ModeTaiko {
		// osu!stable osu!taiko grade thresholds:
		// SS: 100%, S: >90% & 0 miss, A: >80% & 0 miss OR >90%,
		// B: >70% & 0 miss OR >80%, C: >60%, D: <=60%.
		switch {
		case pct >= 99.995:
			grade = "SS"
		case pct > 90 && misses == 0:
			grade = "S"
		case (pct > 80 && misses == 0) || pct > 90:
			grade = "A"
		case (pct > 70 && misses == 0) || pct > 80:
			grade = "B"
		case pct > 60:
			grade = "C"
		default:
			grade = "D"
		}
	} else {
		switch {
		case pct >= 99.995:
			grade = "SS"
		case pct >= 90:
			grade = "S"
		case pct >= 80:
			grade = "A"
		case pct >= 70:
			grade = "B"
		case pct >= 60:
			grade = "C"
		default:
			grade = "D"
		}
	}

	if silver {
		switch grade {
		case "SS":
			grade = "Silver SS"
		case "S":
			grade = "Silver S"
		case "A":
			grade = "Silver A"
		case "B":
			grade = "Silver B"
		}
	}

	return grade
}

// GradeFromAccMods is the same as GradeFromAcc but additionally applies the
// HD/FL/FI full-combo "H" suffix (SSH/SH). Silver grades already encode the
// HD/FI/FL penalty, so they never receive the H suffix on top.
func GradeFromAccMods(acc float64, misses int64, silver bool, mods difficulty.Modifier, mode int64) string {
	grade := GradeFromAcc(acc, misses, silver, mode)

	if misses == 0 && !strings.HasPrefix(grade, "Silver") && (mods.Active(difficulty.Hidden) || mods.Active(difficulty.Flashlight) || mods.Active(difficulty.FadeIn)) {
		switch grade {
		case "SS":
			grade = "SSH"
		case "S":
			grade = "SH"
		}
	}

	return grade
}
