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

// HitErrorEvent represents one judged hit timing offset (ms) at a song time.
type HitErrorEvent struct {
	Time  float64
	Delta float64
}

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

	// PerfectCombo is true when no combo break / missed droplet / LN drop occurred.
	PerfectCombo bool

	KeyLabels      []string
	KeyStates      []bool
	KeyPressCounts []int64

	// ScoreTime is the replay timestamp (or time.Now() for live plays).
	ScoreTime time.Time

	// LastHitTime/LastHitDelta describe the most recent hit event so the shared
	// HUD can feed play.HitErrorMeter. HitEventSeq advances by one per hit and
	// lets the overlay detect new events without re-feeding old ones.
	// PendingHitErrors holds all hit events accumulated since the previous
	// GetHUDState/Consume call so simultaneous chords are never dropped.
	LastHitTime      float64
	LastHitDelta     float64
	HitEventSeq      int64
	PendingHitErrors []HitErrorEvent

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
// GradeFromCounts returns the exact osu!stable letter grade using judgement
// counts (required for osu!taiko's Great-ratio rule and exact 100% SS checks).
func GradeFromCounts(mode int64, count300, countGeki, count100, countKatu, count50, misses int64, acc float64, silver bool) string {
	var grade string

	switch mode {
	case ModeTaiko:
		total := count300 + count100 + misses
		if total <= 0 {
			grade = "SS"
		} else {
			greatRatio := float64(count300) / float64(total)
			switch {
			case count100 == 0 && misses == 0:
				grade = "SS"
			case greatRatio > 0.9 && misses == 0:
				grade = "S"
			case (greatRatio > 0.8 && misses == 0) || greatRatio > 0.9:
				grade = "A"
			case (greatRatio > 0.7 && misses == 0) || greatRatio > 0.8:
				grade = "B"
			case greatRatio > 0.6:
				grade = "C"
			default:
				grade = "D"
			}
		}
	case ModeMania:
		total := countGeki + count300 + countKatu + count100 + count50 + misses
		pct := acc * 100
		switch {
		case total == 0 || (countKatu == 0 && count100 == 0 && count50 == 0 && misses == 0):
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
	case ModeCatch:
		total := count300 + count100 + count50 + countKatu + misses
		pct := acc * 100
		switch {
		case total == 0 || (countKatu == 0 && misses == 0):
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
	default:
		return GradeFromAcc(acc, misses, silver, mode)
	}

	if silver {
		switch grade {
		case "SS":
			grade = "Silver SS"
		case "S":
			grade = "Silver S"
		}
	}

	return grade
}

func GradeFromAcc(acc float64, misses int64, silver bool, mode int64) string {
	// Percent accuracy.
	pct := acc * 100
	exactSS := acc >= 1.0-1e-9 && misses == 0

	var grade string

	if mode == ModeMania {
		switch {
		case exactSS:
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
		case exactSS:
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
		// Fallback when only accuracy is provided (prefer GradeFromCounts for Taiko).
		switch {
		case exactSS:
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
		case exactSS:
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
