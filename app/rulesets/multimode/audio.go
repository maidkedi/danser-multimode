package multimode

import (
	"github.com/wieku/danser-go/app/audio"
	"github.com/wieku/danser-go/app/beatmap"
)

// AudioEnabled can be disabled during headless/seek/unit-test runs so that no
// samples are touched before the audio backend has been initialised.
var AudioEnabled = true

func playHitSoundScaled(bMap *beatmap.BeatMap, time float64, hitSound int, objNum int64, xPos float64, scale float64) {
	if !AudioEnabled || bMap == nil || bMap.Timings == nil || !bMap.Timings.HasPoints() || scale <= 0 {
		return
	}

	pt := bMap.Timings.GetPointAt(time)

	sampleSet := pt.SampleSet
	if sampleSet <= 0 {
		sampleSet = 1
	}

	sampleIdx := pt.SampleIndex

	vol := pt.SampleVolume
	if vol <= 0 {
		vol = 1.0
	}

	vol *= scale

	defer func() {
		_ = recover()
	}()

	audio.PlaySample(sampleSet, sampleSet, hitSound, sampleIdx, vol, objNum, xPos)
}

// PlayHitSound plays a raw stable hitsound bitmask (normal=0/1, whistle=2, finish=4, clap=8).
func PlayHitSound(bMap *beatmap.BeatMap, time float64, hitSound int, objNum int64, xPos float64) {
	playHitSoundScaled(bMap, time, hitSound, objNum, xPos, 1.0)
}

// PlayTaikoHit plays don (normal) or rim (whistle), with finish for big notes.
func PlayTaikoHit(bMap *beatmap.BeatMap, time float64, isKat, isBig bool, objNum int64) {
	hs := 0

	if isKat {
		hs |= 2
	}

	if isBig {
		hs |= 4
	}

	if hs == 0 {
		hs = 1
	}

	PlayHitSound(bMap, time, hs, objNum, 0.5)
}

// PlayCatchHit plays the standard catch hit sound, quieter for droplets.
func PlayCatchHit(bMap *beatmap.BeatMap, time float64, isDroplet bool, objNum int64, xNorm float64) {
	scale := 1.0
	if isDroplet {
		scale = 0.6
	}

	playHitSoundScaled(bMap, time, 1, objNum, xNorm, scale)
}

// PlayManiaHit plays the given hitsound bitmask, panned by the pressed column.
func PlayManiaHit(bMap *beatmap.BeatMap, time float64, hitSound int, objNum int64, col, keyCount int) {
	if keyCount < 1 {
		keyCount = 1
	}

	if col < 0 {
		col = 0
	} else if col >= keyCount {
		col = keyCount - 1
	}

	xNorm := (float64(col) + 0.5) / float64(keyCount)

	if hitSound == 0 {
		hitSound = 1
	}

	PlayHitSound(bMap, time, hitSound, objNum, xNorm)
}
