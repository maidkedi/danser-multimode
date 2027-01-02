package mania

import (
	"math"
	"sort"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/beatmap/objects"
)

// fastRandom implements a Xorshift128 PRNG matching osu!stable's algorithm.
type fastRandom struct {
	x, y, z, w uint32
}

func newFastRandom(seed int) *fastRandom {
	r := &fastRandom{
		y: 842502087,
		z: 3579807591,
		w: 273326509,
	}
	r.x = uint32(seed)
	return r
}

func (r *fastRandom) nextU32() uint32 {
	t := r.x ^ (r.x << 11)
	r.x = r.y
	r.y = r.z
	r.z = r.w
	r.w ^= r.w >> 19
	r.w ^= t
	return r.w
}

func (r *fastRandom) nextDouble() float64 {
	return float64(r.nextU32()) / 4294967296.0
}

func (r *fastRandom) nextInt(lo, hi int) int {
	if lo >= hi {
		return lo
	}
	return lo + int(r.nextU32()%uint32(hi-lo))
}

// stdConvertKeyCount determines the mania key count for a standard-to-mania conversion.
func stdConvertKeyCount(bMap *beatmap.BeatMap, mods difficulty.Modifier) int {
	k := keyModOverride(mods)
	if k == 0 {
		if bMap == nil || bMap.Diff == nil {
			k = 4
		} else if len(bMap.HitObjects) == 0 {
			// Metadata-only / empty chart fallback: clamp rounded CS to 4..7.
			k = int(math.Round(bMap.Diff.GetCS()))
			if k < 4 {
				k = 4
			}
			if k > 7 {
				k = 7
			}
		} else {
			totalObjects := len(bMap.HitObjects)
			sliderOrSpinner := 0
			for _, o := range bMap.HitObjects {
				switch o.(type) {
				case *objects.Slider, *objects.Spinner:
					sliderOrSpinner++
				}
			}

			pct := float64(sliderOrSpinner) / float64(totalObjects)
			csRounded := int(math.Round(bMap.Diff.GetCS()))
			odRounded := int(math.Round(bMap.Diff.GetOD()))

			switch {
			case pct < 0.2:
				k = 7
			case pct < 0.3 || csRounded >= 5:
				if odRounded > 5 {
					k = 7
				} else {
					k = 6
				}
			case pct > 0.6:
				if odRounded > 4 {
					k = 5
				} else {
					k = 4
				}
			default:
				k = odRounded + 1
				if k < 4 {
					k = 4
				}
				if k > 7 {
					k = 7
				}
			}
		}
	}

	if mods.Active(difficulty.KeyCoop) {
		k *= 2
		if k > 18 {
			k = 18
		}
	}

	return k
}

// convertStandardToMania converts a standard beatmap into mania notes.
func convertStandardToMania(bMap *beatmap.BeatMap, keyCount int) []*ManiaNote {
	if bMap == nil || len(bMap.HitObjects) == 0 {
		return nil
	}
	if keyCount < 1 {
		keyCount = 4
	}

	hp, cs, od, ar := 5.0, 5.0, 5.0, 5.0
	if bMap.Diff != nil {
		hp = bMap.Diff.GetHP()
		cs = bMap.Diff.GetCS()
		od = bMap.Diff.GetOD()
		ar = bMap.Diff.GetAR()
	}

	seed := int(math.Round(hp+cs))*20 + int(od*41.2) + int(math.Round(ar))
	rng := newFastRandom(seed)

	convDiff := (hp + od) / 1.5
	if convDiff < 0 {
		convDiff = 0
	}
	if convDiff > 10 {
		convDiff = 10
	}

	randomStart := 0
	if keyCount == 8 {
		randomStart = 1
	}

	colBusyEnd := make([]float64, keyCount)

	beatLen := MostCommonBeatLength(bMap, nil)
	if beatLen <= 0 {
		beatLen = 500.0
	}

	type convNote struct {
		note *ManiaNote
	}

	var result []*convNote

	stairDir := 1
	lastCol := -1
	jackCount := 0

	findFreeColumn := func(time float64) int {
		bestCol := -1
		bestEnd := math.MaxFloat64
		for c := 0; c < keyCount; c++ {
			if colBusyEnd[c] <= time {
				return c
			}
			if colBusyEnd[c] < bestEnd {
				bestEnd = colBusyEnd[c]
				bestCol = c
			}
		}
		return bestCol
	}

	findFreeColumnAvoiding := func(time float64, avoid int) int {
		for c := 0; c < keyCount; c++ {
			if c == avoid {
				continue
			}
			if colBusyEnd[c] <= time {
				return c
			}
		}
		for c := 0; c < keyCount; c++ {
			if c != avoid {
				return c
			}
		}
		return -1
	}

	getNextStairCol := func(current int) int {
		next := current + stairDir
		if next >= keyCount || next < 0 {
			stairDir = -stairDir
			next = current + stairDir
		}
		if next < 0 {
			next = 0
		}
		if next >= keyCount {
			next = keyCount - 1
		}
		return next
	}

	prevTime := -999.0
	chordNotes := make([]*ManiaNote, 0)

	flushChord := func() {
		for _, cn := range chordNotes {
			result = append(result, &convNote{note: cn})
		}
		chordNotes = chordNotes[:0]
	}

	// Sort hit objects by start time for consistent processing.
	type timedObj struct {
		time float64
		obj  objects.IHitObject
	}
	timed := make([]timedObj, 0, len(bMap.HitObjects))
	for _, o := range bMap.HitObjects {
		if o == nil {
			continue
		}
		timed = append(timed, timedObj{time: o.GetStartTime(), obj: o})
	}
	sort.SliceStable(timed, func(i, j int) bool {
		return timed[i].time < timed[j].time
	})

	for _, t := range timed {
		o := t.obj
		startTime := o.GetStartTime()
		endTime := o.GetEndTime()

		dt := startTime - prevTime

		switch obj := o.(type) {
		case *objects.Circle:
			hitSound := obj.HitSound
			x := float64(obj.GetStartPosition().X)
			baseCol := clampColumn(x, keyCount)

			if dt < 80.0 && lastCol >= 0 {
				// Single note or stair pattern (avoid rapid non-stacked jacks).
				if baseCol == lastCol {
					jackCount++
					if jackCount >= 3 {
						baseCol = getNextStairCol(baseCol)
						jackCount = 0
					}
				} else {
					jackCount = 0
					// Stair: move in current direction.
					stairCol := getNextStairCol(lastCol)
					if stairCol >= 0 && stairCol < keyCount {
						baseCol = stairCol
					}
				}
			} else if dt >= 80.0 && dt < 170.0 {
				// Doubles: use baseCol and a nearby column.
				jackCount = 0
				col2 := (baseCol + keyCount/2) % keyCount
				if col2 != baseCol && colBusyEnd[baseCol] <= startTime && colBusyEnd[col2] <= startTime {
					mn1 := &ManiaNote{
						StartTime: startTime,
						EndTime:   startTime,
						Column:    baseCol,
						HitSound:  hitSound,
					}
					mn2 := &ManiaNote{
						StartTime: startTime,
						EndTime:   startTime,
						Column:    col2,
						HitSound:  hitSound,
					}
					colBusyEnd[baseCol] = startTime + 1
					colBusyEnd[col2] = startTime + 1
					chordNotes = append(chordNotes, mn1, mn2)
					lastCol = baseCol
					prevTime = startTime
					continue
				}
			} else if dt >= 170.0 {
				// Chords: 1-3 notes scaled by convDiff and HitSound.
				jackCount = 0
				numNotes := 1
				if hitSound&4 != 0 { // Finish
					numNotes = 3
				} else if hitSound&8 != 0 { // Clap
					numNotes = 2
				} else if hitSound&2 != 0 { // Whistle
					numNotes = 2
				}

				if convDiff < 4 && numNotes > 1 {
					numNotes = 1
				}
				if convDiff < 7 && numNotes > 2 {
					numNotes = 2
				}
				if numNotes > keyCount {
					numNotes = keyCount
				}

				// Special lane 0 on Finish for 8K.
				firstCol := baseCol
				if keyCount == 8 && hitSound&4 != 0 {
					firstCol = 0
				}

				cols := make([]int, 0, numNotes)
				cols = append(cols, firstCol)
				hasCol := func(c int) bool {
					for _, existing := range cols {
						if existing == c {
							return true
						}
					}
					return false
				}
				for len(cols) < numNotes {
					nextC := (cols[len(cols)-1] + keyCount/numNotes) % keyCount
					for tries := 0; tries < keyCount && hasCol(nextC); tries++ {
						nextC = (nextC + 1) % keyCount
					}
					cols = append(cols, nextC)
				}

				for _, c := range cols {
					mn := &ManiaNote{
						StartTime: startTime,
						EndTime:   startTime,
						Column:    c,
						HitSound:  hitSound,
					}
					colBusyEnd[c] = startTime + 1
					chordNotes = append(chordNotes, mn)
				}

				lastCol = firstCol
				prevTime = startTime
				continue
			} else {
				jackCount = 0
			}

			// Single note fallback.
			col := baseCol
			if randomStart > 0 && rng.nextInt(0, 2) == 0 {
				col = (col + 1) % keyCount
			}
			mn := &ManiaNote{
				StartTime: startTime,
				EndTime:   startTime,
				Column:    col,
				HitSound:  hitSound,
			}
			colBusyEnd[col] = startTime + 1
			result = append(result, &convNote{note: mn})
			lastCol = col
			prevTime = startTime

		case *objects.Slider:
			startX := math.Max(0, math.Min(512, float64(obj.GetStartPosition().X)))
			endX := math.Max(0, math.Min(512, float64(obj.GetEndPosition().X)))
			baseCol := clampColumn(startX, keyCount)
			if endTime < startTime {
				endTime = startTime
			}
			totalDur := endTime - startTime

			spans := int(math.Abs(endX-startX)/512.0*float64(keyCount)) + 1
			if spans > keyCount {
				spans = keyCount
			}
			spanDur := totalDur / float64(spans)

			if spans > 1 && spanDur > 0 && spanDur <= beatLen*0.75 {
				// Multi-span short slider: staggered stair tap notes at each span boundary.
				stairCol := baseCol
				for k := 0; k < spans; k++ {
					t := startTime + float64(k)*spanDur
					mn := &ManiaNote{
						StartTime: t,
						EndTime:   t,
						Column:    stairCol,
						HitSound:  obj.HitSound,
					}
					colBusyEnd[stairCol] = t + 1
					result = append(result, &convNote{note: mn})
					stairCol = (stairCol + stairDir + keyCount) % keyCount
				}
			} else if totalDur < 120.0 && totalDur < beatLen*0.25 {
				// Very short kickslider: single tap note.
				mn := &ManiaNote{
					StartTime: startTime,
					EndTime:   startTime,
					Column:    baseCol,
					HitSound:  obj.HitSound,
				}
				colBusyEnd[baseCol] = startTime + 1
				result = append(result, &convNote{note: mn})
			} else {
				// Longer slider: hold note.
				mn := &ManiaNote{
					StartTime: startTime,
					EndTime:   endTime,
					Column:    baseCol,
					IsHold:    true,
					HitSound:  obj.HitSound,
				}
				colBusyEnd[baseCol] = endTime + 1
				result = append(result, &convNote{note: mn})

				// Optional accompanying chord tap on another free column.
				if convDiff >= 6 && keyCount >= 4 && totalDur >= beatLen {
					chordCol := findFreeColumnAvoiding(startTime, baseCol)
					if chordCol >= 0 && colBusyEnd[chordCol] <= startTime {
						chordMn := &ManiaNote{
							StartTime: startTime,
							EndTime:   startTime,
							Column:    chordCol,
							HitSound:  obj.HitSound,
						}
						colBusyEnd[chordCol] = startTime + 1
						result = append(result, &convNote{note: chordMn})
					}
				}
			}

			lastCol = baseCol
			prevTime = startTime

		case *objects.Spinner:
			// Spinner -> HoldNote on a special/seeded free column (or tap if zero-length).
			col := keyCount / 2
			if rng.nextDouble() < 0.5 {
				candidate := findFreeColumn(startTime)
				if candidate >= 0 {
					col = candidate
				}
			}

			isHold := endTime > startTime
			if !isHold {
				endTime = startTime
			}
			mn := &ManiaNote{
				StartTime: startTime,
				EndTime:   endTime,
				Column:    col,
				IsHold:    isHold,
				HitSound:  obj.HitSound,
			}
			colBusyEnd[col] = endTime + 1
			result = append(result, &convNote{note: mn})
			prevTime = startTime
		}

		flushChord()
	}

	flushChord()

	notes := make([]*ManiaNote, len(result))
	for i, cn := range result {
		cn.note.Index = i
		notes[i] = cn.note
	}

	sort.SliceStable(notes, func(i, j int) bool {
		if notes[i].StartTime != notes[j].StartTime {
			return notes[i].StartTime < notes[j].StartTime
		}
		return notes[i].Column < notes[j].Column
	})

	for i, n := range notes {
		n.Index = i
	}

	return notes
}
