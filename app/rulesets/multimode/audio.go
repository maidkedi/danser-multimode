package multimode

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/wieku/danser-go/app/audio"
	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/settings"
	"github.com/wieku/danser-go/app/skin"
	"github.com/wieku/danser-go/framework/bass"
	"github.com/wieku/danser-go/framework/math/mutils"
)

// AudioEnabled can be disabled during headless/seek/unit-test runs so that no
// samples are touched before the audio backend has been initialised.
var AudioEnabled = true

var (
	customSampleMu    sync.Mutex
	customSampleCache = make(map[string]*bass.Sample)
)

func getCustomBeatmapSample(bMap *beatmap.BeatMap, filename string) *bass.Sample {
	if bMap == nil || filename == "" || settings.Audio.IgnoreBeatmapSamples {
		return nil
	}
	key := filepath.Join(settings.General.GetSongsDir(), bMap.Dir, filename)

	customSampleMu.Lock()
	if s, ok := customSampleCache[key]; ok {
		customSampleMu.Unlock()
		return s
	}
	customSampleMu.Unlock()

	s := bass.NewSample(key)

	customSampleMu.Lock()
	customSampleCache[key] = s
	customSampleMu.Unlock()
	return s
}

func sampleSetName(set int) string {
	switch set {
	case 2:
		return "soft"
	case 3:
		return "drum"
	default:
		return "normal"
	}
}

func playHitSoundFull(bMap *beatmap.BeatMap, time float64, hitSound, objSampleSet, objAdditionSet, objCustomIdx int, customFile string, objNum int64, xNorm float64, scale float64) {
	if !AudioEnabled || bMap == nil || bMap.Timings == nil || !bMap.Timings.HasPoints() || scale <= 0 {
		return
	}

	pt := bMap.Timings.GetPointAt(time)

	sampleSet := objSampleSet
	if sampleSet <= 0 {
		sampleSet = pt.SampleSet
	}
	if sampleSet <= 0 {
		sampleSet = 1
	}

	additionSet := objAdditionSet
	if additionSet <= 0 {
		additionSet = sampleSet
	}

	sampleIdx := objCustomIdx
	if sampleIdx <= 0 {
		sampleIdx = pt.SampleIndex
	}

	vol := pt.SampleVolume
	if vol <= 0 {
		vol = 1.0
	}
	vol *= scale

	// audio.PlaySample expects osu! playfield X in [0, 512] (256 = center).
	xPos := mutils.Clamp(xNorm, 0.0, 1.0) * 512.0

	defer func() {
		_ = recover()
	}()

	if customFile != "" {
		if cs := getCustomBeatmapSample(bMap, customFile); cs != nil {
			bal := 0.0
			if settings.DIVIDES == 1 {
				bal = mutils.Clamp((xPos-256)/512*settings.Audio.HitsoundPositionMultiplier, -1, 1)
			}
			v := vol
			if settings.Audio.IgnoreBeatmapSampleVolume {
				v = 1.0
			}
			cs.PlayRVPos(max(v, 0.08), bal)
			return
		}
	}

	audio.PlaySample(sampleSet, additionSet, hitSound, sampleIdx, vol, objNum, xPos)
}

func playHitSoundScaled(bMap *beatmap.BeatMap, time float64, hitSound int, objNum int64, xNorm float64, scale float64) {
	playHitSoundFull(bMap, time, hitSound, 0, 0, 0, "", objNum, xNorm, scale)
}

// PlayHitSound plays a raw stable hitsound bitmask (normal=0/1, whistle=2, finish=4, clap=8).
func PlayHitSound(bMap *beatmap.BeatMap, time float64, hitSound int, objNum int64, xNorm float64) {
	playHitSoundScaled(bMap, time, hitSound, objNum, xNorm, 1.0)
}

// playTaikoSkinSample tries to play a taiko-* prefixed skin sample (e.g.
// "taiko-normal-hitclap") centered in stereo. Returns true if found and played.
func playTaikoSkinSample(set int, suffix string, vol float64) bool {
	if !AudioEnabled {
		return false
	}
	defer func() {
		_ = recover()
	}()
	name := "taiko-" + sampleSetName(set) + "-" + suffix
	s := skin.GetSample(name)
	if s == nil {
		return false
	}
	if settings.Audio.IgnoreBeatmapSampleVolume {
		vol = 1.0
	}
	s.PlayRVPos(max(vol, 0.08), 0.0)
	return true
}

// PlayTaikoHit plays osu!stable Taiko hitsounds:
// Don = hitnormal (1), Big Don = hitnormal|hitfinish (5),
// Kat = hitclap (8), Big Kat = hitwhistle|hitclap (10).
// Prefers taiko-<set>-<sound> skin samples when present.
func PlayTaikoHit(bMap *beatmap.BeatMap, time float64, isKat, isBig bool, objNum int64) {
	if !AudioEnabled || bMap == nil || bMap.Timings == nil || !bMap.Timings.HasPoints() {
		return
	}

	pt := bMap.Timings.GetPointAt(time)
	sampleSet := pt.SampleSet
	if sampleSet <= 0 {
		sampleSet = 1
	}
	vol := pt.SampleVolume
	if vol <= 0 {
		vol = 1.0
	}

	if isKat {
		played := playTaikoSkinSample(sampleSet, "hitclap", vol*0.85)
		if isBig {
			playedBig := playTaikoSkinSample(sampleSet, "hitwhistle", vol*0.85)
			if played || playedBig {
				return
			}
			PlayHitSound(bMap, time, 2|8, objNum, 0.5)
			return
		}
		if played {
			return
		}
		PlayHitSound(bMap, time, 8, objNum, 0.5)
		return
	}

	// Don
	played := playTaikoSkinSample(sampleSet, "hitnormal", vol*0.8)
	if isBig {
		playedBig := playTaikoSkinSample(sampleSet, "hitfinish", vol)
		if played || playedBig {
			return
		}
		PlayHitSound(bMap, time, 1|4, objNum, 0.5)
		return
	}
	if played {
		return
	}
	PlayHitSound(bMap, time, 1, objNum, 0.5)
}

// PlayTaikoEmptyHit plays drum feedback on empty/off-note Taiko presses.
func PlayTaikoEmptyHit(bMap *beatmap.BeatMap, time float64, isKat bool, objNum int64) {
	PlayTaikoHit(bMap, time, isKat, false, objNum)
}

// PlayCatchHit plays the catch hit sound with its musical hitsound bitmask,
// quieter for droplets.
func PlayCatchHit(bMap *beatmap.BeatMap, time float64, hitSound int, isDroplet bool, objNum int64, xNorm float64) {
	scale := 1.0
	if isDroplet {
		scale = 0.6
	}
	if hitSound == 0 {
		hitSound = 1
	}

	playHitSoundScaled(bMap, time, hitSound, objNum, xNorm, scale)
}

// PlayManiaHit plays the given hitsound bitmask, panned by the pressed column.
func PlayManiaHit(bMap *beatmap.BeatMap, time float64, hitSound int, objNum int64, col, keyCount int) {
	PlayManiaHitWithSample(bMap, time, hitSound, 0, 0, 0, "", objNum, col, keyCount)
}

// PlayManiaHitWithSample plays a Mania note hitsound with optional per-object
// sample set, addition set, custom index, and custom keysound filename.
func PlayManiaHitWithSample(bMap *beatmap.BeatMap, time float64, hitSound, sampleSet, additionSet, customIdx int, customFile string, objNum int64, col, keyCount int) {
	if keyCount < 1 {
		keyCount = 1
	}

	if col < 0 {
		col = 0
	} else if col >= keyCount {
		col = keyCount - 1
	}

	xNorm := (float64(col) + 0.5) / float64(keyCount)

	if hitSound == 0 && strings.TrimSpace(customFile) == "" {
		hitSound = 1
	}

	playHitSoundFull(bMap, time, hitSound, sampleSet, additionSet, customIdx, customFile, objNum, xNorm, 1.0)
}

// PlayComboBreak plays the skin's combobreak sample when breaking a >=20 combo.
func PlayComboBreak() {
	if !AudioEnabled {
		return
	}
	defer func() {
		_ = recover()
	}()
	if s := skin.GetSample("combobreak"); s != nil {
		s.Play()
	}
}
