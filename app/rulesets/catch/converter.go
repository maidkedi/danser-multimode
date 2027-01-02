// Package catch implements the osu!stable osu!catch ruleset: beatmap conversion,
// the LegacyRandom position/hyperdash pass, judgement/scoring helpers and a
// minimal playfield renderer, built on the shared multimode infrastructure.
package catch

import (
	"math"
	"sort"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/beatmap/objects"
)

// CatchObjectType distinguishes the converted catch object kinds.
type CatchObjectType int

const (
	ObjFruit CatchObjectType = iota
	ObjDroplet
	ObjTinyDroplet
	ObjBanana
)

// CatchObject is a single converted catch hit object.
type CatchObject struct {
	Index           int
	Type            CatchObjectType
	Time            float64
	X               float64
	HyperDash       bool
	DistanceToHyper float64
	ColorIndex      int
	HitSound        int
	NewCombo        bool
	StreamGroup     int     // >0 for objects belonging to the same JuiceStream (shifted together under HR)
	Rotation        float64 // deterministic osu!stable visual tilt (radians)
	SpinRate        float64 // continuous fall spin rate (radians per fall, used by bananas)
	ScaleMult       float64 // per-object scale variation (used by bananas)
	CatchOffsetX    float64 // o.X - catcherX at catch time (playfield px)
	CatchOffsetY    float64 // stacked height above plate surface (playfield px)
	Judged          bool
	Caught          bool
	CatchTime       float64
}

const (
	playfieldWidth    = 512.0
	catcherBaseSize   = 106.75
	allowedCatchRange = 0.8
	tailLeniency      = -36.0
	maxLength         = 100000.0
	tinyGapThreshold  = 80.0
	tinyIntervalLimit = 100.0
	hyperDashSpeed    = 1.0
	// hyperDashBufferMs is the 1/4-frame (1000/60/4 ms) tolerance buffer added
	// to the reach distance in the osu!stable hyperdash check.
	hyperDashBufferMs = 1000.0 / 60.0 / 4.0
	// hrWalkStep is the per-anchor random walk step of the osu!stable catch
	// HardRock horizontal jitter (deterministically seeded with 1337).
	hrWalkStep = 12.0
)

// LegacyRandom is the osu!stable xorshift128 PRNG (FastRandom). Every uint32 op
// wraps like C# uint; Next() masks to the positive int half, NextDouble scales by
// 1/(int.MaxValue+1). The draw ORDER is load-bearing: one instance is shared
// across the whole conversion pass.
type LegacyRandom struct {
	x, y, z, w uint32
}

// NewLegacyRandom seeds the stream ((uint)seed, y/z/w are the stable constants).
func NewLegacyRandom(seed uint32) *LegacyRandom {
	return &LegacyRandom{x: seed, y: 842502087, z: 3579807591, w: 273326509}
}

// NextUInt is the core xorshift step, range [0, 2^32).
func (r *LegacyRandom) NextUInt() uint32 {
	t := r.x ^ (r.x << 11)
	r.x = r.y
	r.y = r.z
	r.z = r.w
	r.w = (r.w ^ (r.w >> 19)) ^ (t ^ (t >> 8))
	return r.w
}

// Next returns (int)(int_mask & NextUInt()), range [0, 2^31).
func (r *LegacyRandom) Next() uint32 {
	return r.NextUInt() & 0x7fffffff
}

// NextDouble is Next() * (1 / (int.MaxValue+1)), range [0, 1).
func (r *LegacyRandom) NextDouble() float64 {
	return float64(r.Next()) / 2147483648.0
}

// NextIntRange truncates toward zero, reproducing C#'s (int) cast.
func (r *LegacyRandom) NextIntRange(lo, hi int) int {
	return int(math.Trunc(float64(lo) + r.NextDouble()*float64(hi-lo)))
}

// NextRange is the double-overloaded Next(lo, hi).
func (r *LegacyRandom) NextRange(lo, hi float64) float64 {
	return math.Trunc(lo + r.NextDouble()*(hi-lo))
}

func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	return math.Max(lo, math.Min(hi, v))
}

func sanitizeX(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return playfieldWidth / 2
	}
	return clamp(x, 0, playfieldWidth)
}

// catchScale is LegacyRulesetExtensions.CalculateScaleFromCircleSize for catch
// using float32 arithmetic matching osu!stable.
func catchScale(cs float64) float64 {
	s := (float32(1.0) - float32(0.7)*(float32(cs)-5.0)/5.0) / 2.0
	return float64(s)
}

// CatcherWidth is Catcher.CalculateCatchWidth using float32 arithmetic matching osu!stable:
// 106.75f * |catchScale(cs)*2| * 0.8f.
func CatcherWidth(cs float64) float64 {
	s := float32(math.Abs(catchScale(cs) * 2.0))
	return float64(float32(catcherBaseSize) * s * float32(allowedCatchRange))
}

// effectiveCS applies the osu!stable Catch circle-size mod scaling: EZ halves CS,
// HR multiplies by 1.3 and caps at 10 (the min(10, cs*1.3) clamp), then clamps
// into [0, 10].
func effectiveCS(bMap *beatmap.BeatMap, mods difficulty.Modifier) float64 {
	if bMap == nil || bMap.Diff == nil {
		return 5.0
	}
	cs := bMap.Diff.GetCS()
	if mods.Active(difficulty.HardRock) {
		cs *= 1.3
	} else if mods.Active(difficulty.Easy) {
		cs *= 0.5
	}
	return clamp(cs, 0, 10)
}

type sliderEvent struct {
	time     float64
	progress float64
	tiny     bool
}

// generateSliderEvents mirrors SliderEventGenerator.Generate: head, then per span
// the ticks (reversed on odd spans) and a repeat unless final, then the legacy
// last tick and the tail. LegacyLastTick yields no object but seeds the final
// tiny-droplet segment.
func generateSliderEvents(startTime, spanDuration, velocity, tickDistance, totalDistance float64, spanCount int) []sliderEvent {
	events := []sliderEvent{{time: startTime, progress: 0}}
	length := math.Min(maxLength, totalDistance)
	td := clamp(tickDistance, 0, length)
	minFromEnd := velocity * 10

	for span := 0; span < spanCount; span++ {
		spanStart := startTime + float64(span)*spanDuration
		reversed := span%2 == 1

		var ticks []sliderEvent
		if td != 0 {
			for d := td; d <= length; d += td {
				if d >= length-minFromEnd {
					break
				}
				p := d / length
				tp := p
				if reversed {
					tp = 1 - p
				}
				ticks = append(ticks, sliderEvent{time: spanStart + tp*spanDuration, progress: p})
			}
		}
		if reversed {
			for i, j := 0, len(ticks)-1; i < j; i, j = i+1, j-1 {
				ticks[i], ticks[j] = ticks[j], ticks[i]
			}
		}
		events = append(events, ticks...)

		if span < spanCount-1 {
			events = append(events, sliderEvent{time: spanStart + spanDuration, progress: float64((span + 1) % 2)})
		}
	}

	total := spanDuration * float64(spanCount)
	lastSpanStart := startTime + float64(spanCount-1)*spanDuration
	lastTickTime := math.Max(startTime+total/2, lastSpanStart+spanDuration+tailLeniency)
	lastTickProgress := (lastTickTime - lastSpanStart) / spanDuration
	if spanCount%2 == 0 {
		lastTickProgress = 1 - lastTickProgress
	}
	events = append(events, sliderEvent{time: lastTickTime, progress: lastTickProgress, tiny: true})
	events = append(events, sliderEvent{time: startTime + total, progress: float64(spanCount % 2)})
	return events
}

// pathRelativeX is SliderPath.PositionAt(progress).X relative to the slider head.
func pathRelativeX(s *objects.Slider, headX, startTime, spanDuration, velocity, progress float64) float64 {
	p := clamp(progress, 0, 1)
	t := startTime + p*spanDuration/velocity
	if t > s.GetEndTime() {
		t = s.GetEndTime()
	}
	return float64(s.GetPositionAt(t).X) - headX
}

func addCircle(o *objects.Circle, colorIdx int, newCombo bool, out *[]*CatchObject) {
	*out = append(*out, &CatchObject{
		Type:       ObjFruit,
		Time:       o.GetStartTime(),
		X:          sanitizeX(float64(o.GetStartPosition().X)),
		ColorIndex: colorIdx,
		HitSound:   o.HitSound,
		NewCombo:   newCombo,
	})
}

// addSlider converts a slider into a JuiceStream: head/tail/repeat fruits, tick
// droplets along the path, and interpolated tiny droplets in the gaps.
func addSlider(bMap *beatmap.BeatMap, s *objects.Slider, rng *LegacyRandom, colorIdx int, newCombo bool, out *[]*CatchObject) {
	startTime := s.GetStartTime()
	endTime := s.GetEndTime()
	totalDuration := endTime - startTime
	if math.IsNaN(startTime) || math.IsNaN(endTime) || math.IsInf(totalDuration, 0) || totalDuration <= 0 {
		*out = append(*out, &CatchObject{
			Type:       ObjFruit,
			Time:       startTime,
			X:          sanitizeX(float64(s.GetStartPosition().X)),
			ColorIndex: colorIdx,
			NewCombo:   newCombo,
		})
		return
	}

	spans := int(s.RepeatCount)
	if spans < 1 {
		spans = 1
	}
	spanDuration := totalDuration / float64(spans)

	// Build ordered slider events matching osu!stable JuiceStream:
	// Head -> per-span Ticks (ObjDroplet) & Repeats (ObjFruit) ->
	// LegacyLastTick (tiny-droplet terminator only, no object) -> Tail (ObjFruit).
	type evKind int
	const (
		evHead evKind = iota
		evTick
		evRepeat
		evLegacyLastTick
		evTail
	)
	type ev struct {
		time float64
		kind evKind
	}

	events := make([]ev, 0, len(s.ScorePoints)+3)
	events = append(events, ev{time: startTime, kind: evHead})

	lastTickTime := math.Max(startTime+totalDuration/2, endTime+tailLeniency)

	if len(s.ScorePoints) > 0 {
		for _, sp := range s.ScorePoints {
			switch {
			case sp.LastPoint:
				events = append(events, ev{time: lastTickTime, kind: evLegacyLastTick})
				events = append(events, ev{time: sp.Time, kind: evTail})
			case sp.IsReverse:
				events = append(events, ev{time: sp.Time, kind: evRepeat})
			default:
				events = append(events, ev{time: sp.Time, kind: evTick})
			}
		}
	} else {
		baseBeatLen := 500.0
		tickRate := 1.0
		if bMap != nil && bMap.Timings != nil {
			if bMap.Timings.HasPoints() {
				pt := bMap.Timings.GetPointAt(startTime)
				if bl := pt.GetBaseBeatLength(); !math.IsNaN(bl) && !math.IsInf(bl, 0) && bl > 0 {
					baseBeatLen = bl
				}
			}
			if tr := bMap.Timings.TickRate; !math.IsNaN(tr) && !math.IsInf(tr, 0) && tr > 0 {
				tickRate = tr
			}
		}
		tickInterval := baseBeatLen / tickRate
		if math.IsNaN(tickInterval) || math.IsInf(tickInterval, 0) || tickInterval < 10 {
			tickInterval = 10
		}

		const maxFallbackTicks = 10000
		tickCount := 0
		for span := 0; span < spans; span++ {
			spanStart := startTime + float64(span)*spanDuration
			spanEnd := spanStart + spanDuration
			for t := spanStart + tickInterval; t < spanEnd-10 && tickCount < maxFallbackTicks; t += tickInterval {
				events = append(events, ev{time: t, kind: evTick})
				tickCount++
			}
			if span < spans-1 {
				events = append(events, ev{time: spanEnd, kind: evRepeat})
			} else {
				events = append(events, ev{time: lastTickTime, kind: evLegacyLastTick})
				events = append(events, ev{time: spanEnd, kind: evTail})
			}
		}
	}

	posXAt := func(t float64) float64 {
		ct := clamp(t, startTime, endTime)
		x := float64(s.GetPositionAt(ct).X)
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return sanitizeX(float64(s.GetStartPosition().X))
		}
		return clamp(x, 0, playfieldWidth)
	}

	var lastEvent *ev
	for i := range events {
		e := &events[i]
		// osu!stable generates tiny droplets before Tick, Repeat, and
		// LegacyLastTick — never between LegacyLastTick and Tail.
		if lastEvent != nil && e.kind != evTail {
			gap := math.Trunc(e.time) - math.Trunc(lastEvent.time)
			if !math.IsNaN(gap) && !math.IsInf(gap, 0) && gap > tinyGapThreshold {
				step := gap
				for step > tinyIntervalLimit {
					step /= 2
				}
				if step > 0 {
					for dt := step; dt < gap; dt += step {
						tt := lastEvent.time + dt
						x := clamp(posXAt(tt)+rng.NextRange(-20, 20), 0, playfieldWidth)
						*out = append(*out, &CatchObject{Type: ObjTinyDroplet, Time: tt, X: x, ColorIndex: colorIdx})
					}
				}
			}
		}
		lastEvent = e

		switch e.kind {
		case evHead:
			*out = append(*out, &CatchObject{Type: ObjFruit, Time: e.time, X: posXAt(e.time), ColorIndex: colorIdx, NewCombo: newCombo})
		case evTick:
			rng.Next() // osu!stable retrieves a random droplet rotation from the shared RNG stream
			*out = append(*out, &CatchObject{Type: ObjDroplet, Time: e.time, X: posXAt(e.time), ColorIndex: colorIdx})
		case evRepeat, evTail:
			*out = append(*out, &CatchObject{Type: ObjFruit, Time: e.time, X: posXAt(e.time), ColorIndex: colorIdx})
		case evLegacyLastTick:
			// Seeds tiny droplets only; yields no catch object.
		}
	}
}

func spanCountSpans(s *objects.Slider) int { return s.RepeatCount + 1 }

func spanTimeForSpan(s *objects.Slider, startTime, spanDuration float64, spans int) float64 {
	return startTime + spanDuration*float64(spans-1)
}

// addSpinner converts a spinner into a BananaShower: bananas spaced across the
// duration, each with a random playfield X.
func addSpinner(o *objects.Spinner, rng *LegacyRandom, colorIdx int, out *[]*CatchObject) {
	start := math.Trunc(o.GetStartTime())
	end := math.Trunc(o.GetEndTime())
	spacing := o.GetEndTime() - o.GetStartTime()
	if math.IsNaN(spacing) || math.IsInf(spacing, 0) || spacing <= 0 {
		return
	}
	for spacing > tinyIntervalLimit {
		spacing /= 2
	}
	if spacing <= 0 {
		return
	}
	const maxBananas = 20000
	count := 0
	for t := start; t <= end && count < maxBananas; t += spacing {
		x := float64(float32(rng.NextDouble() * playfieldWidth))
		rng.Next() // osu!stable random banana type
		rng.Next() // osu!stable random banana rotation
		rng.Next() // osu!stable random banana colour
		*out = append(*out, &CatchObject{Type: ObjBanana, Time: t, X: clamp(x, 0, playfieldWidth), ColorIndex: colorIdx})
		count++
	}
}

// ConvertBeatmap converts a beatmap to catch objects (native Mode == 2 or
// osu!standard converts), then applies the mod offsets and the hyperdash pass,
// and stamps stable time-ordered indices.
func ConvertBeatmap(bMap *beatmap.BeatMap, mods difficulty.Modifier) []*CatchObject {
	if bMap == nil {
		return nil
	}
	cs := effectiveCS(bMap, mods)
	_ = catchScale(cs)

	rng := NewLegacyRandom(1337)
	out := make([]*CatchObject, 0, len(bMap.HitObjects)*8)
	streamID := 0

	for _, obj := range bMap.HitObjects {
		colorIdx := int(obj.GetComboSet())
		if colorIdx < 0 {
			colorIdx = 0
		}
		startIdx := len(out)
		switch o := obj.(type) {
		case *objects.Circle:
			addCircle(o, colorIdx, obj.IsNewCombo(), &out)
		case *objects.Slider:
			streamID++
			addSlider(bMap, o, rng, colorIdx, obj.IsNewCombo(), &out)
			for j := startIdx; j < len(out); j++ {
				out[j].StreamGroup = streamID
				if out[j].HitSound == 0 {
					out[j].HitSound = o.HitSound
				}
			}
		case *objects.Spinner:
			addSpinner(o, rng, colorIdx, &out)
		}
	}

	applyModOffsets(&out, mods)
	if mods.Active(difficulty.HardRock) {
		// osu!stable HR offset pass: shares the conversion LegacyRandom(1337) stream
		// and shifts entire JuiceStreams together rather than jittering each droplet.
		applyHRHorizontalWalk(&out, rng)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time < out[j].Time })
	applyHyperDash(&out, CatcherWidth(cs))

	lastNonBananaColor := -1
	for i, o := range out {
		o.Index = i
		// Deterministic osu!stable-style visual tilt per fruit/droplet.
		h := uint32(i)*2654435761 ^ uint32(math.Round(o.Time))*2246822519
		u := float64(h&0xffff)/32767.5 - 1.0 // [-1, 1]
		switch o.Type {
		case ObjTinyDroplet:
			o.Rotation = u * 0.85
		case ObjDroplet:
			o.Rotation = u * 0.45
		case ObjBanana:
			o.Rotation = u * 0.70
			dir := 1.0
			if (h>>16)&1 == 0 {
				dir = -1.0
			}
			o.SpinRate = dir * (1.8 + float64((h>>17)&0xff)/255.0*2.0)
			o.ScaleMult = 0.88 + float64((h>>25)&0x7f)/127.0*0.24
			o.ColorIndex = int(h % 3)
		default:
			o.Rotation = u * 0.28
		}
		if o.Type != ObjBanana {
			if lastNonBananaColor >= 0 && o.Type == ObjFruit && o.ColorIndex != lastNonBananaColor {
				o.NewCombo = true
			}
			lastNonBananaColor = o.ColorIndex
		}
	}
	return out
}

// applyModOffsets is reserved for beatmap-level mod adjustments. Note that
// Easy only halves CS/AR/OD/HP in osu!stable (never object timestamps), and
// HardRock's horizontal offset is handled in applyHRHorizontalWalk.
func applyModOffsets(out *[]*CatchObject, mods difficulty.Modifier) {
	_ = out
	_ = mods
}

// applyHRHorizontalWalk reproduces the osu!stable osu!catch HardRock playfield
// offset pass using the shared LegacyRandom(1337) stream: offsets scale with dt
// and shift entire JuiceStreams uniformly so droplets stay aligned to the path.
func applyHRHorizontalWalk(out *[]*CatchObject, rng *LegacyRandom) {
	var lastPos float64
	hasLast := false
	lastTime := 0.0
	objs := *out

	for i := 0; i < len(objs); {
		o := objs[i]
		if o.Type == ObjBanana {
			i++
			continue
		}

		// Collect the contiguous JuiceStream group (or single fruit).
		end := i + 1
		if o.StreamGroup > 0 {
			for end < len(objs) && objs[end].StreamGroup == o.StreamGroup {
				end++
			}
		}

		if !hasLast {
			lastPos = o.X
			lastTime = o.Time
			hasLast = true
			i = end
			continue
		}

		dt := math.Max(0, o.Time-lastTime)
		maxOffset := math.Min(64.0, dt*0.25)
		if maxOffset > 1.0 {
			offset := rng.NextRange(0, maxOffset)
			if rng.Next()%2 == 0 {
				offset = -offset
			}
			// Clamp offset so every object in the group remains within [0, playfieldWidth].
			minX, maxX := objs[i].X, objs[i].X
			for j := i + 1; j < end; j++ {
				if objs[j].X < minX {
					minX = objs[j].X
				}
				if objs[j].X > maxX {
					maxX = objs[j].X
				}
			}
			if minX+offset < 0 {
				offset = -minX
			}
			if maxX+offset > playfieldWidth {
				offset = playfieldWidth - maxX
			}
			for j := i; j < end; j++ {
				objs[j].X = clamp(objs[j].X+offset, 0, playfieldWidth)
			}
		}
		_ = lastPos

		lastPos = objs[end-1].X
		lastTime = objs[end-1].Time
		i = end
	}
}

// applyHyperDash marks combo-granting paletted objects (ObjFruit and ObjDroplet,
// skipping ObjTinyDroplet and ObjBanana per osu!stable) whose successor is out
// of normal dash reach, and records the remaining margin in DistanceToHyper
// (<= 0 triggers HyperDash; 0 < DistanceToHyper <= 20 is an edge-dash).
func applyHyperDash(out *[]*CatchObject, catchWidth float64) {
	half := catchWidth / 2
	// Collect indices of paletted objects (fruits and large droplets only).
	paletted := make([]int, 0, len(*out))
	for i, o := range *out {
		o.HyperDash = false
		o.DistanceToHyper = math.Inf(1)
		if o.Type == ObjFruit || o.Type == ObjDroplet {
			paletted = append(paletted, i)
		}
	}

	lastDir := 0
	lastExcess := half
	for k := 0; k+1 < len(paletted); k++ {
		o := (*out)[paletted[k]]
		next := (*out)[paletted[k+1]]
		dt := next.Time - o.Time
		if dt <= 0 {
			continue
		}

		dir := 0
		if next.X > o.X {
			dir = 1
		} else if next.X < o.X {
			dir = -1
		}

		dist := math.Abs(next.X - o.X)
		reach := lastExcess
		if dir != lastDir {
			reach = half
		}

		distToHyper := (dt*hyperDashSpeed + hyperDashBufferMs + reach) - dist
		if distToHyper <= 0 {
			o.HyperDash = true
			o.DistanceToHyper = 0
			lastExcess = half
		} else {
			o.HyperDash = false
			o.DistanceToHyper = math.Max(1e-6, distToHyper)
			lastExcess = clamp(distToHyper, 0, half)
		}
		lastDir = dir
	}
}
