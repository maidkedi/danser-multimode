// Package taiko implements the osu!stable Taiko ruleset: beatmap conversion,
// judgement/scoring and a minimal playfield renderer, built on the shared
// multimode infrastructure.
package taiko

import (
	"math"
	"sort"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/beatmap/objects"
)

// TaikoNoteType distinguishes the converted Taiko object kinds.
type TaikoNoteType int

const (
	NoteDon TaikoNoteType = iota
	NoteKat
	NoteDrumroll
	NoteSwell
)

// TaikoNote is a single converted Taiko hit object. Don/Kat notes are single
// hits (IsBig marks finishers needing a double hit); drumrolls carry a tick
// timeline; swells carry RequiredHits.
type TaikoNote struct {
	Index            int
	Type             TaikoNoteType
	IsBig            bool
	StartTime        float64
	EndTime          float64
	ScrollSpeed      float64
	StartScroll      float64
	EndScroll        float64
	Ticks            []float64
	RequiredHits     int
	Hits             int
	Judged           bool
	Result           int // 300 / 100 / 0, set once judged
	HitTime          float64
	DoubleHit        bool
	LastSwellKat     bool
	HasSwellHit      bool
	LastSwellHitTime float64
}

// Barline is a rendered barline at a timing point. Major barlines fall on
// signature-4 (or red) timing points.
type Barline struct {
	Time        float64
	Major       bool
	ScrollSpeed float64
	ScrollPos   float64
}

// scrollSegment is one piecewise-linear velocity interval in the beatmap's
// dynamic SV + BPM scroll timeline (in osu!px at 640x480 base space).
type scrollSegment struct {
	time  float64
	pos   float64
	speed float64
}

const (
	hitSoundWhistle = 2
	hitSoundFinish  = 4
	hitSoundClap    = 8

	swellHitMultiplier = 1.65
)

// classifyTaikoHit derives the Taiko colour and finisher status from a
// .osu HitSound bitmask (osu!stable rules): whistle|clap => Kat, else Don;
// finish => Big.
func classifyTaikoHit(hitSound int) (kat bool, big bool) {
	return (hitSound&(hitSoundWhistle|hitSoundClap)) != 0, (hitSound & hitSoundFinish) != 0
}

// difficultyRange mirrors osu!'s linear difficulty range helper.
func difficultyRange(diff, minVal, mid, maxVal float64) float64 {
	if diff > 5 {
		return mid + (maxVal-mid)*(diff-5)/5
	}
	if diff < 5 {
		return mid - (mid-minVal)*(5-diff)/5
	}
	return mid
}

// effectiveOD applies the HR/EZ difficulty adjustment used by the stable
// Taiko hit windows and swell hit counts.
func effectiveOD(bMap *beatmap.BeatMap, mods difficulty.Modifier) float64 {
	od := bMap.Diff.GetOD()

	if mods.Active(difficulty.HardRock) {
		od *= 1.4
	} else if mods.Active(difficulty.Easy) {
		od *= 0.5
	}

	if od > 10 {
		od = 10
	}

	return od
}

// ConvertBeatmap converts a beatmap to Taiko objects. Native Taiko maps
// (bMap.Mode == 1) map sliders to drumrolls and spinners to swells; osu!standard
// converts (bMap.Mode == 0) additionally split short sliders into Don/Kat
// streams, per the stable converter. Barlines are generated along the
// uninherited timing points.
func ConvertBeatmap(bMap *beatmap.BeatMap, mods difficulty.Modifier) ([]*TaikoNote, []Barline) {
	if bMap == nil {
		return nil, nil
	}
	od := effectiveOD(bMap, mods)
	native := bMap.Mode == 1
	tickRate := 1.0
	if bMap.Timings != nil && bMap.Timings.TickRate > 0 && !math.IsNaN(bMap.Timings.TickRate) && !math.IsInf(bMap.Timings.TickRate, 0) {
		tickRate = bMap.Timings.TickRate
	}

	var notes []*TaikoNote

	for _, obj := range bMap.HitObjects {
		switch o := obj.(type) {
		case *objects.Circle:
			kat, big := classifyTaikoHit(o.HitSound)
			notes = append(notes, &TaikoNote{
				Type:        katType(kat),
				IsBig:       big,
				StartTime:   o.StartTime,
				EndTime:     o.StartTime,
				ScrollSpeed: scrollSpeedAt(bMap, o.StartTime),
			})

		case *objects.Slider:
			baseBeatLen := 500.0
			effBeatLen := 500.0
			if bMap.Timings != nil && bMap.Timings.HasPoints() {
				point := bMap.Timings.GetPointAt(o.StartTime)
				if bl := point.GetBaseBeatLength(); bl > 0 {
					baseBeatLen = bl
				}
				if bl := point.GetBeatLength(); bl > 0 {
					effBeatLen = bl
				} else {
					effBeatLen = baseBeatLen
				}
			}

			sm := 1.0
			if bMap.Timings != nil && bMap.Timings.SliderMult > 0 && !math.IsNaN(bMap.Timings.SliderMult) && !math.IsInf(bMap.Timings.SliderMult, 0) {
				sm = bMap.Timings.SliderMult
			}

			// In danser-go, Slider.RepeatCount is the osu! slide (span) count (>= 1).
			spans := float64(o.RepeatCount)
			if spans < 1 {
				spans = 1
			}
			duration := o.GetEndTime() - o.GetStartTime()
			if math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
				if l := float64(o.GetLength()); l > 0 && !math.IsNaN(l) && !math.IsInf(l, 0) {
					duration = l * spans / (100 * sm) * effBeatLen
				}
			}
			if math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 0 {
				duration = 0
			}

			if native {
				notes = append(notes, makeDrumroll(bMap, o, baseBeatLen, tickRate, duration))
				continue
			}

			// Std convert: split short sliders into a Don/Kat stream, keep long
			// ones as drumrolls (mirrors the osu!stable converter split).
			if tickRate <= 0 {
				tickRate = 1
			}
			spacing := baseBeatLen / tickRate
			if spacing < 1.0 || math.IsInf(spacing, 0) || math.IsNaN(spacing) {
				spacing = math.Max(1.0, baseBeatLen)
			}

			if duration < 2*baseBeatLen {
				edgeSamples := o.GetEdgeSamples()
				endLimit := o.StartTime + duration + spacing/8
				idx := 0
				for t := o.StartTime; t <= endLimit && idx < 1024; t += spacing {
					hs := o.HitSound
					if len(edgeSamples) > 0 {
						eIdx := idx
						if eIdx >= len(edgeSamples) {
							eIdx = len(edgeSamples) - 1
						}
						hs = edgeSamples[eIdx]
					}
					kat, big := classifyTaikoHit(hs)
					notes = append(notes, &TaikoNote{
						Type:        katType(kat),
						IsBig:       big,
						StartTime:   t,
						EndTime:     t,
						ScrollSpeed: scrollSpeedAt(bMap, t),
					})
					idx++
				}
			} else {
				notes = append(notes, makeDrumroll(bMap, o, baseBeatLen, tickRate, duration))
			}

		case *objects.Spinner:
			duration := o.EndTime - o.StartTime
			if math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 0 {
				duration = 0
			}
			hitsPerSec := difficultyRange(od, 3, 5, 7.5) * swellHitMultiplier
			required := int(math.Trunc(duration / 1000 * hitsPerSec))
			if required < 1 {
				required = 1
			}

			notes = append(notes, &TaikoNote{
				Type:         NoteSwell,
				StartTime:    o.StartTime,
				EndTime:      math.Max(o.StartTime, o.EndTime),
				ScrollSpeed:  scrollSpeedAt(bMap, o.StartTime),
				RequiredHits: required,
			})
		}
	}

	sort.SliceStable(notes, func(i, j int) bool { return notes[i].StartTime < notes[j].StartTime })

	timeline := buildScrollTimeline(bMap)
	for i, n := range notes {
		n.Index = i
		n.StartScroll = scrollPosAt(timeline, n.StartTime)
		n.EndScroll = scrollPosAt(timeline, n.EndTime)
	}

	var barlines []Barline
	if bMap.Timings == nil {
		return notes, barlines
	}
	origPts := bMap.Timings.OriginalPoints()
	lastEnd := 0.0
	for _, n := range notes {
		if n.EndTime > lastEnd {
			lastEnd = n.EndTime
		}
	}
	for i, p := range origPts {
		baseLen := p.GetBaseBeatLength()
		if math.IsNaN(baseLen) || math.IsInf(baseLen, 0) || baseLen < 1.0 {
			continue
		}
		sig := p.Signature
		if sig <= 0 {
			sig = 4
		} else if sig > 64 {
			sig = 64
		}
		measureLen := baseLen * float64(sig)
		sectionEnd := lastEnd + measureLen
		if i+1 < len(origPts) {
			sectionEnd = origPts[i+1].Time - 1.0
		}
		barIdx := 0
		for t := p.Time; t <= sectionEnd && barIdx < 4096; t += measureLen {
			if barIdx > 0 || !p.OmitFirstBarLine {
				barlines = append(barlines, Barline{
					Time:        t,
					Major:       barIdx%4 == 0,
					ScrollSpeed: scrollSpeedAt(bMap, t),
					ScrollPos:   scrollPosAt(timeline, t),
				})
			}
			barIdx++
		}
	}

	return notes, barlines
}

func katType(kat bool) TaikoNoteType {
	if kat {
		return NoteKat
	}

	return NoteDon
}

func makeDrumroll(bMap *beatmap.BeatMap, o *objects.Slider, beatLength, tickRate, duration float64) *TaikoNote {
	if math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 0 {
		duration = 0
	}
	if tickRate <= 0 || math.IsNaN(tickRate) || math.IsInf(tickRate, 0) {
		tickRate = 4
	}
	if beatLength <= 0 || math.IsNaN(beatLength) || math.IsInf(beatLength, 0) {
		beatLength = 500.0
	}

	interval := beatLength / tickRate

	var ticks []float64
	if interval >= 1.0 && !math.IsNaN(interval) && !math.IsInf(interval, 0) {
		endTime := o.StartTime + duration
		for t := o.StartTime; t < endTime+interval/2 && len(ticks) < 4096; t += interval {
			ticks = append(ticks, t)
		}
	}

	_, big := classifyTaikoHit(o.HitSound)
	return &TaikoNote{
		Type:        NoteDrumroll,
		IsBig:       big,
		StartTime:   o.StartTime,
		EndTime:     o.StartTime + duration,
		ScrollSpeed: scrollSpeedAt(bMap, o.StartTime),
		Ticks:       ticks,
	}
}

func scrollSpeedFromBeatLen(sm, effBeatLen float64) float64 {
	if math.IsNaN(sm) || math.IsInf(sm, 0) || sm <= 0 {
		sm = 1.4
	}
	if sm < 0.05 {
		sm = 0.05
	} else if sm > 50.0 {
		sm = 50.0
	}
	if math.IsNaN(effBeatLen) || math.IsInf(effBeatLen, 0) || effBeatLen <= 0 {
		effBeatLen = 500.0
	}
	if effBeatLen < 30.0 {
		effBeatLen = 30.0
	}
	if effBeatLen > 5000.0 {
		effBeatLen = 5000.0
	}
	return (sm * 175.0) / effBeatLen
}

// scrollSpeedAt returns the osu!stable Taiko scroll velocity in osu!px/ms
// (640x480 space) at the given time: (SliderMult * 175) / (beatLengthBase / SV).
// Note that TimingPoint.GetRatio() is 1/SV, so GetBeatLength() = beatLengthBase / SV.
func scrollSpeedAt(bMap *beatmap.BeatMap, time float64) float64 {
	sm := 1.4
	if bMap != nil && bMap.Timings != nil && bMap.Timings.SliderMult > 0 {
		sm = bMap.Timings.SliderMult
	}
	effBeatLen := 500.0
	if bMap != nil && bMap.Timings != nil && bMap.Timings.HasPoints() {
		point := bMap.Timings.GetPointAt(time)
		if bl := point.GetBeatLength(); bl > 0 && !math.IsNaN(bl) && !math.IsInf(bl, 0) {
			effBeatLen = bl
		}
	}
	return scrollSpeedFromBeatLen(sm, effBeatLen)
}

// buildScrollTimeline integrates scroll velocity across every uninherited and
// inherited timing point so notes and barlines already on screen accelerate
// and decelerate continuously through mid-map SV and BPM changes.
func buildScrollTimeline(bMap *beatmap.BeatMap) []scrollSegment {
	sm := 1.4
	if bMap != nil && bMap.Timings != nil && bMap.Timings.SliderMult > 0 {
		sm = bMap.Timings.SliderMult
	}
	if bMap == nil || bMap.Timings == nil || !bMap.Timings.HasPoints() {
		return []scrollSegment{{time: 0, pos: 0, speed: scrollSpeedFromBeatLen(sm, 500.0)}}
	}

	pts := bMap.Timings.Points()
	segs := make([]scrollSegment, 0, len(pts))
	for _, pt := range pts {
		if math.IsNaN(pt.Time) || math.IsInf(pt.Time, 0) {
			continue
		}
		spd := scrollSpeedFromBeatLen(sm, pt.GetBeatLength())
		if len(segs) > 0 && pt.Time < segs[len(segs)-1].time {
			continue
		}
		if len(segs) > 0 && segs[len(segs)-1].time == pt.Time {
			// Multiple timing points at the exact same timestamp: last one wins.
			segs[len(segs)-1].speed = spd
			if len(segs) == 1 {
				segs[0].pos = pt.Time * spd
			}
			continue
		}
		if len(segs) == 0 {
			segs = append(segs, scrollSegment{
				time:  pt.Time,
				pos:   pt.Time * spd,
				speed: spd,
			})
			continue
		}
		prev := segs[len(segs)-1]
		segs = append(segs, scrollSegment{
			time:  pt.Time,
			pos:   prev.pos + (pt.Time-prev.time)*prev.speed,
			speed: spd,
		})
	}
	if len(segs) == 0 {
		return []scrollSegment{{time: 0, pos: 0, speed: scrollSpeedFromBeatLen(sm, 500.0)}}
	}
	return segs
}

// scrollPosAt returns the cumulative scroll position (in osu!px at 640x480
// space) at song time t using binary search over the piecewise-linear timeline.
func scrollPosAt(segs []scrollSegment, t float64) float64 {
	if len(segs) == 0 {
		return t * ((1.4 * 175.0) / 500.0)
	}
	idx := sort.Search(len(segs), func(i int) bool {
		return t < segs[i].time
	}) - 1
	if idx < 0 {
		idx = 0
	}
	s := segs[idx]
	return s.pos + (t-s.time)*s.speed
}
