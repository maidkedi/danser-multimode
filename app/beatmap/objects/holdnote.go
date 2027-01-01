package objects

import (
	"strconv"
	"strings"

	"github.com/wieku/danser-go/framework/graphics/batch"
	color2 "github.com/wieku/danser-go/framework/math/color"
)

type HoldNote struct {
	*HitObject
}

func NewHoldNote(data []string) *HoldNote {
	hn := &HoldNote{
		HitObject: commonParse(data, 6),
	}

	if len(data) > 5 {
		endTime, rest, ok := strings.Cut(data[5], ":")
		hn.EndTime, _ = strconv.ParseFloat(endTime, 64)
		if ok && rest != "" {
			hn.BasicHitSound = parseExtras([]string{rest}, 0)
		}
	}

	return hn
}

func (hn *HoldNote) GetType() Type {
	return LONGNOTE
}

func (hn *HoldNote) Draw(time float64, color color2.Color, batch *batch.QuadBatch) bool {
	return time >= hn.EndTime
}

func (hn *HoldNote) DrawApproach(time float64, color color2.Color, batch *batch.QuadBatch) {}
