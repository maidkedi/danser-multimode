package skin

import (
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/wieku/danser-go/framework/assets"
	"github.com/wieku/danser-go/framework/files"
	"github.com/wieku/danser-go/framework/math/color"
)

const latestVersion = 2.7

type colorI struct {
	index int
	color color.Color
}

type SkinInfo struct {
	Name   string
	Author string

	Version float64

	AnimationFramerate float64

	SpinnerFadePlayfield     bool
	SpinnerNoBlink           bool
	SpinnerFrequencyModulate bool

	LayeredHitSounds bool

	//skipping combo bursts

	CursorCentre bool
	CursorExpand bool
	CursorRotate bool

	ComboColors []color.Color

	DefaultSkinFollowpointBehavior bool

	//slider style unnecessary

	SliderBallTint bool
	SliderBallFlip bool

	//hit circle font settings
	HitCirclePrefix             string
	HitCircleOverlap            float64
	HitCircleOverlayAboveNumber bool

	//score font settings
	ScorePrefix  string
	ScoreOverlap float64

	//combo font settings
	ComboPrefix  string
	ComboOverlap float64

	Colors map[Color]color.Color

	// [CatchTheBeat] hyperdash colours (osu!stable skin.ini).
	HyperDashColor           color.Color
	HyperDashAfterImageColor color.Color
	HyperDashFruitColor      color.Color

	ManiaKeys map[int]*ManiaKeyInfo
}

// ManiaKeyInfo contains osu! skin.ini [Mania] section settings for a specific key count.
// All positions/sizes are in 480p osu! coordinates.
type ManiaKeyInfo struct {
	Keys int
	// leftmost x of the playfield
	ColumnStart float64
	// true when ColumnStart was specified in skin.ini
	ColumnStartSet bool
	// per-column widths in 480p osu! coordinates
	ColumnWidth []float64
	// spacing between columns in 480p osu! coordinates (size keys-1)
	ColumnSpacing []float64
	// per-column line widths in 480p osu! coordinates (size keys+1)
	ColumnLineWidth []float64
	// true when ColumnLineWidth was specified in skin.ini
	ColumnLineWidthSet bool
	// note width override used to calculate note height when > 0
	WidthForNoteHeightScale float64
	// y of the hit zone (default 402 out of 480)
	HitPosition float64
	// y of the score (default 325)
	ScorePosition float64
	// y of the combo counter (default 111)
	ComboPosition float64
	// y of the column light (default 413)
	LightPosition float64
	// frame rate for animated stage lights (default 60; <= 0 becomes 24)
	LightFramePerSecond int
	// note body style (-1=unset, 0=Stretch, 1=Cascade/Repeat, 2=RepeatTop, 3=RepeatBottom, 4=RepeatTopAndBottom)
	NoteBodyStyle int
	// true = upscroll
	UpsideDown bool
	// true = flip keys vertically when UpsideDown/upscroll (default true)
	KeyFlipWhenUpsideDown bool
	// true = flip notes vertically when UpsideDown/upscroll (default true)
	NoteFlipWhenUpsideDown bool
	// optional per-column LightingN / LightingL widths in 480p osu! coordinates
	LightingNWidth []float64
	LightingLWidth []float64
	// height of the column barlines (default 1.2)
	BarlineHeight float64
	// true = judgement line is drawn (default true)
	JudgementLine bool
	// true = keys drawn under notes (default false in osu!stable)
	KeysUnderNotes bool
	// true = playfield is split into left and right stages (osu!stable SplitStages)
	SplitStages bool
	// width of the gap between the left and right stage halves in 480p osu! coordinates (default 40)
	StageSeparation float64
	// osu!stable SpecialStyle flag (0 = off, 1 = on)
	SpecialStyle int
	// combo font
	FontCombo string

	ColumnColors         []color.Color
	ColumnLightColors    []color.Color
	ColumnLightColorsSet []bool

	ColourHold          color.Color
	ColourBreak         color.Color
	ColourBarline       color.Color
	ColourColumnLine    color.Color
	ColourJudgementLine color.Color

	NoteImages  []string
	NoteImagesH []string
	NoteImagesL []string
	NoteImagesT []string
	KeyImages   []string
	KeyImagesD  []string

	// hit image paths by judgement ("300g", "300", "200", "100", "50", "0")
	HitImages map[string]string

	LightingN string
	LightingL string

	StageLeft   string
	StageRight  string
	StageHint   string
	StageLight  string
	StageBottom string
}

func newManiaKeyInfo(keys int) *ManiaKeyInfo {
	widths := make([]float64, keys)
	for i := range widths {
		widths[i] = 30
	}

	spacingCount := 0
	if keys > 1 {
		spacingCount = keys - 1
	}

	colColors := make([]color.Color, keys)
	for i := range colColors {
		colColors[i] = color.NewIRGBA(0, 0, 0, 255)
	}

	return &ManiaKeyInfo{
		Keys:                    keys,
		ColumnStart:             136,
		ColumnStartSet:          false,
		ColumnWidth:             widths,
		ColumnSpacing:           make([]float64, spacingCount),
		ColumnLineWidth:         make([]float64, keys+1),
		ColumnLineWidthSet:      false,
		WidthForNoteHeightScale: 0,
		HitPosition:             402,
		ScorePosition:           325,
		ComboPosition:           111,
		LightPosition:           413,
		LightFramePerSecond:     60,
		NoteBodyStyle:           -1,
		UpsideDown:              false,
		KeyFlipWhenUpsideDown:   true,
		NoteFlipWhenUpsideDown:  true,
		LightingNWidth:          make([]float64, keys),
		LightingLWidth:          make([]float64, keys),
		BarlineHeight:           1.2,
		JudgementLine:           true,
		SplitStages:             false,
		StageSeparation:         40,
		SpecialStyle:            0,
		FontCombo:               "",
		ColumnColors:            colColors,
		ColumnLightColors:       make([]color.Color, keys),
		ColumnLightColorsSet:    make([]bool, keys),
		ColourHold:              color.NewIRGBA(255, 199, 51, 255),
		ColourBreak:             color.NewIRGBA(255, 0, 0, 255),
		ColourBarline:           color.NewIRGBA(255, 255, 255, 255),
		ColourColumnLine:        color.NewIRGBA(255, 255, 255, 255),
		ColourJudgementLine:     color.NewIRGBA(255, 255, 255, 255),
		NoteImages:              make([]string, keys),
		NoteImagesH:             make([]string, keys),
		NoteImagesL:             make([]string, keys),
		NoteImagesT:             make([]string, keys),
		KeyImages:               make([]string, keys),
		KeyImagesD:              make([]string, keys),
		HitImages:               make(map[string]string),
	}
}

func newDefaultInfo() *SkinInfo {
	return &SkinInfo{
		Name:                     "",
		Author:                   "",
		Version:                  latestVersion,
		AnimationFramerate:       -1,
		SpinnerFadePlayfield:     true,
		SpinnerNoBlink:           false,
		SpinnerFrequencyModulate: true,
		LayeredHitSounds:         true,
		CursorCentre:             true,
		CursorExpand:             true,
		CursorRotate:             true,
		ComboColors: []color.Color{
			color.NewIRGB(255, 192, 0),
			color.NewIRGB(0, 202, 0),
			color.NewIRGB(18, 124, 255),
			color.NewIRGB(242, 24, 57),
		},
		SliderBallTint: false,
		SliderBallFlip: false,
		Colors: map[Color]color.Color{
			SliderBorder:     color.NewL(1),
			InputOverlayText: color.NewL(0),
		},
		HitCirclePrefix:             "default",
		HitCircleOverlap:            -2,
		HitCircleOverlayAboveNumber: false,
		ScorePrefix:                 "score",
		ScoreOverlap:                0,
		ComboPrefix:                 "score",
		ComboOverlap:                0,
		HyperDashColor:              color.NewIRGB(255, 0, 0),
		HyperDashAfterImageColor:    color.NewIRGB(255, 0, 0),
		HyperDashFruitColor:         color.NewIRGB(255, 0, 0),
		ManiaKeys:                   make(map[int]*ManiaKeyInfo),
	}
}

// GetManiaInfo returns the [Mania] skin info for the given key count,
// or nil if not specified in skin.ini.
func (info *SkinInfo) GetManiaInfo(keys int) *ManiaKeyInfo {
	return info.ManiaKeys[keys]
}

func (info *SkinInfo) GetFrameTime(frames int) float64 {
	if info.AnimationFramerate > 0 {
		return 1000.0 / info.AnimationFramerate
	}

	return 1000.0 / float64(frames)
}

func tokenize(line, delimiter string) []string {
	line = strings.TrimSpace(line)

	if index := strings.Index(line, "//"); index > -1 {
		line = line[:index]
	}

	if strings.HasPrefix(line, "//") || !strings.Contains(line, delimiter) {
		return nil
	}

	divided := strings.SplitN(line, delimiter, 2)
	for i, a := range divided {
		divided[i] = strings.TrimSpace(a)
	}

	return divided
}

func ParseFloat(text, errType string) float64 {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		log.Println(fmt.Sprintf("SkinManager: Unable to parse %s: %s. Using default value 0", errType, text))
		return 0
	}

	return value
}

func ParseBool(text, errType string, target *bool) bool {
	if trueVal := strings.EqualFold(text, "true"); trueVal || strings.EqualFold(text, "false") { // We can't use strconv.ParseBool since it won't match osu!'s/.net behavior
		*target = trueVal
	} else {
		value, err := strconv.Atoi(text)
		if err != nil {
			log.Println(fmt.Sprintf("SkinManager: Unable to parse %s: %s. Using default value", errType, text))
		} else {
			*target = value != 0
		}
	}

	return *target
}

func ParseColor(text, errType string) color.Color {
	clr := color.NewL(1)

	divided := strings.Split(text, ",")
	for i, a := range divided {
		divided[i] = strings.TrimSpace(a)
	}

	for i, v := range divided {
		switch i {
		case 0:
			clr.R = float32(ParseFloat(v, errType+".R")) / 255
		case 1:
			clr.G = float32(ParseFloat(v, errType+".G")) / 255
		case 2:
			clr.B = float32(ParseFloat(v, errType+".B")) / 255
			//case 3:
			//	clr.A = float32(ParseFloat(v, errType+".A")) / 255
		}
	}

	return clr
}

func LoadInfo(path string, local bool) (*SkinInfo, error) {
	var file io.ReadCloser
	var err error

	if local {
		file, err = assets.Open(path)
	} else {
		file, err = os.Open(path)
	}

	if err != nil {
		return nil, err
	}

	defer file.Close()

	return parseSkinInfo(file)
}

func parseSkinInfo(r io.Reader) (*SkinInfo, error) {
	scanner := files.NewScanner(r)

	info := newDefaultInfo()

	versionPresent := false
	sliderBallFlipPresent := false

	colorsI := make([]colorI, 0)

	section := ""
	var mania *ManiaKeyInfo
	maniaInvalid := false
	var pendingLines [][]string
	hasHyperDashAfterImage := false
	hasHyperDashFruit := false

	for scanner.Scan() {
		line := scanner.Text()

		trimmed := strings.TrimPrefix(strings.TrimSpace(line), "\ufeff")

		if strings.HasPrefix(trimmed, "[") {
			end := strings.Index(trimmed, "]")

			if end > -1 {
				section = strings.TrimSpace(trimmed[1:end])
				mania = nil
				maniaInvalid = false
				pendingLines = nil
				continue
			}
		}

		tokenized := tokenize(line, ":")

		if tokenized == nil {
			continue
		}

		if strings.EqualFold(section, "CatchTheBeat") {
			switch strings.ToLower(tokenized[0]) {
			case "hyperdash":
				if clr, ok := safeParseColor(tokenized[1]); ok {
					info.HyperDashColor = clr
					if !hasHyperDashAfterImage {
						info.HyperDashAfterImageColor = info.HyperDashColor
					}
					if !hasHyperDashFruit {
						info.HyperDashFruitColor = info.HyperDashColor
					}
				}
			case "hyperdashafterimage":
				if clr, ok := safeParseColor(tokenized[1]); ok {
					info.HyperDashAfterImageColor = clr
					hasHyperDashAfterImage = true
				}
			case "hyperdashfruit":
				if clr, ok := safeParseColor(tokenized[1]); ok {
					info.HyperDashFruitColor = clr
					hasHyperDashFruit = true
				}
			}
			continue
		}

		if strings.EqualFold(section, "Mania") {
			if tokenized[0] == "Keys" {
				mania = parseManiaSetting(tokenized, mania, &info.ManiaKeys)
				if mania == nil {
					maniaInvalid = true
					pendingLines = nil
				} else {
					maniaInvalid = false
					for _, pl := range pendingLines {
						mania = parseManiaSetting(pl, mania, &info.ManiaKeys)
					}
					pendingLines = nil
				}
			} else if maniaInvalid {
				continue
			} else if mania == nil {
				pendingLines = append(pendingLines, tokenized)
			} else {
				mania = parseManiaSetting(tokenized, mania, &info.ManiaKeys)
			}
			continue
		}

		switch tokenized[0] {
		case "Name":
			info.Name = tokenized[1]
		case "Author":
			info.Author = tokenized[1]
		case "Version":
			if tokenized[1] == "latest" {
				info.Version = latestVersion
			} else {
				info.Version = ParseFloat(tokenized[1], tokenized[0])
			}

			versionPresent = true
		case "AnimationFramerate":
			info.AnimationFramerate = ParseFloat(tokenized[1], tokenized[0])
		case "SpinnerFadePlayfield":
			ParseBool(tokenized[1], tokenized[0], &info.SpinnerFadePlayfield)
		case "SpinnerNoBlink":
			ParseBool(tokenized[1], tokenized[0], &info.SpinnerNoBlink)
		case "SpinnerFrequencyModulate":
			ParseBool(tokenized[1], tokenized[0], &info.SpinnerFrequencyModulate)
		case "LayeredHitSounds":
			ParseBool(tokenized[1], tokenized[0], &info.LayeredHitSounds)
		case "CursorCentre":
			ParseBool(tokenized[1], tokenized[0], &info.CursorCentre)
		case "CursorExpand":
			ParseBool(tokenized[1], tokenized[0], &info.CursorExpand)
		case "CursorRotate":
			ParseBool(tokenized[1], tokenized[0], &info.CursorRotate)
		case "DefaultSkinFollowpointBehavior":
			ParseBool(tokenized[1], tokenized[0], &info.DefaultSkinFollowpointBehavior)
		case "AllowSliderBallTint":
			ParseBool(tokenized[1], tokenized[0], &info.SliderBallTint)
		case "SliderBallFlip":
			ParseBool(tokenized[1], tokenized[0], &info.SliderBallFlip)
			sliderBallFlipPresent = true
		case "HitCirclePrefix":
			info.HitCirclePrefix = tokenized[1]
		case "HitCircleOverlap":
			info.HitCircleOverlap = ParseFloat(tokenized[1], tokenized[0])
		case "HitCircleOverlayAboveNumber", "HitCircleOverlayAboveNumer":
			ParseBool(tokenized[1], tokenized[0], &info.HitCircleOverlayAboveNumber)
		case "ScorePrefix":
			info.ScorePrefix = tokenized[1]
		case "ScoreOverlap":
			info.ScoreOverlap = ParseFloat(tokenized[1], tokenized[0])
		case "ComboPrefix":
			info.ComboPrefix = tokenized[1]
		case "ComboOverlap":
			info.ComboOverlap = ParseFloat(tokenized[1], tokenized[0])
		case "InputOverlayText":
			if clr, ok := safeParseColor(tokenized[1]); ok {
				info.Colors[InputOverlayText] = clr
			}
		case "SliderBorder":
			if clr, ok := safeParseColor(tokenized[1]); ok {
				info.Colors[SliderBorder] = clr
			}
		case "SliderTrackOverride":
			if clr, ok := safeParseColor(tokenized[1]); ok {
				info.Colors[SliderTrackOverride] = clr
			}
		case "SliderBall":
			if clr, ok := safeParseColor(tokenized[1]); ok {
				info.Colors[SliderBall] = clr
			}
		case "Combo1", "Combo2", "Combo3", "Combo4", "Combo5", "Combo6", "Combo7", "Combo8":
			index, _ := strconv.ParseInt(strings.TrimPrefix(tokenized[0], "Combo"), 10, 64)
			if clr, ok := safeParseColor(tokenized[1]); ok {
				colorsI = append(colorsI, colorI{
					index: int(index),
					color: clr,
				})
			}
		}
	}

	if !versionPresent {
		info.Version = 1.0
	}
	// osu!stable defaults SliderBallFlip to true on skin.ini Version >= 2.0.
	if !sliderBallFlipPresent && info.Version >= 2.0 {
		info.SliderBallFlip = true
	}

	if len(colorsI) > 0 {
		sort.SliceStable(colorsI, func(i, j int) bool {
			return colorsI[i].index <= colorsI[j].index
		})

		info.ComboColors = make([]color.Color, 0)

		for _, c := range colorsI {
			info.ComboColors = append(info.ComboColors, c.color)
		}
	}

	return info, nil
}

func safeParseFloat(text string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return value, err == nil
}

func safeParseInt(text string) (int, bool) {
	value, err := strconv.Atoi(strings.TrimSpace(text))
	return value, err == nil
}

func safeParseColor(text string) (color.Color, bool) {
	clr := color.NewL(1)

	divided := strings.Split(text, ",")
	if len(divided) < 3 {
		return clr, false
	}

	for i, v := range divided {
		if i > 3 {
			break
		}

		value, ok := safeParseFloat(v)
		if !ok || value < 0 || value > 255 {
			return clr, false
		}

		switch i {
		case 0:
			clr.R = float32(value) / 255
		case 1:
			clr.G = float32(value) / 255
		case 2:
			clr.B = float32(value) / 255
		case 3:
			clr.A = float32(value) / 255
		}
	}

	return clr, true
}

// normalizeManiaPath converts osu!'s backslash separated paths into
// forward slash separated ones and strips any trailing .png suffix
// so they can be resolved by skin.GetTexture.
func normalizeManiaPath(path string) string {
	p := strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
	if len(p) >= 4 && strings.EqualFold(p[len(p)-4:], ".png") {
		p = p[:len(p)-4]
	}

	return p
}

func parseNoteBodyStyle(value string) (int, bool) {
	trimmed := strings.TrimSpace(value)
	if n, ok := safeParseInt(trimmed); ok {
		if n >= 0 && n <= 4 {
			return n, true
		}
		return 0, false
	}

	switch strings.ToLower(trimmed) {
	case "stretch":
		return 0, true
	case "cascade", "repeat":
		return 1, true
	case "repeattop", "cascadefromtop":
		return 2, true
	case "repeatbottom", "cascadefrombottom":
		return 3, true
	case "repeattopandbottom":
		return 4, true
	}

	return 0, false
}

// maniaHitImageKey returns the judgement name of a Hit image key
// ("300g", "300", "200", "100", "50", "0").
func maniaHitImageKey(key string) (string, bool) {
	switch key {
	case "Hit300g":
		return "300g", true
	case "Hit300":
		return "300", true
	case "Hit200":
		return "200", true
	case "Hit100":
		return "100", true
	case "Hit50":
		return "50", true
	case "Hit0":
		return "0", true
	}

	return "", false
}

func splitManiaIndex(key string, prefix string) (int, string, bool) {
	rest := strings.TrimPrefix(key, prefix)

	index := 0
	digits := 0

	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		index = index*10 + int(rest[digits]-'0')
		digits++
	}

	if digits == 0 || index < 0 {
		return 0, "", false
	}

	return index, rest[digits:], true
}

// parseManiaSetting parses a single key:value pair of the [Mania] section.
// Returns the active ManiaKeyInfo (a new one is created when "Keys" is encountered).
func parseManiaSetting(tokenized []string, mania *ManiaKeyInfo, maniaKeys *map[int]*ManiaKeyInfo) *ManiaKeyInfo {
	key := tokenized[0]
	value := tokenized[1]

	if key == "Keys" {
		keys, ok := safeParseInt(value)
		if !ok || keys < 1 || keys > 18 {
			log.Println(fmt.Sprintf("SkinManager: Unable to parse Mania %s: %s. Ignoring [Mania] section", key, value))
			return nil
		}

		if _, present := (*maniaKeys)[keys]; present {
			return nil
		}

		newInfo := newManiaKeyInfo(keys)
		(*maniaKeys)[keys] = newInfo

		return newInfo
	}

	if mania == nil {
		return nil
	}

	if judgement, ok := maniaHitImageKey(key); ok {
		if mania.HitImages == nil {
			mania.HitImages = make(map[string]string)
		}

		mania.HitImages[judgement] = normalizeManiaPath(value)

		return mania
	}

	switch {
	case key == "ColumnStart":
		if v, ok := safeParseFloat(value); ok {
			mania.ColumnStart = v
			mania.ColumnStartSet = true
		}
	case key == "ColumnWidth":
		divided := strings.Split(value, ",")

		for i, d := range divided {
			if i >= mania.Keys {
				break
			}

			v, ok := safeParseFloat(d)
			if !ok {
				log.Println(fmt.Sprintf("SkinManager: Unable to parse Mania %s element %d: %s", key, i, d))
				continue
			}

			mania.ColumnWidth[i] = v
		}
	case key == "ColumnSpacing":
		divided := strings.Split(value, ",")

		for i, d := range divided {
			if i >= len(mania.ColumnSpacing) {
				break
			}

			v, ok := safeParseFloat(d)
			if !ok {
				log.Println(fmt.Sprintf("SkinManager: Unable to parse Mania %s element %d: %s", key, i, d))
				continue
			}

			mania.ColumnSpacing[i] = v
		}
	case key == "ColumnLineWidth":
		divided := strings.Split(value, ",")

		for i, d := range divided {
			if i >= len(mania.ColumnLineWidth) {
				break
			}

			v, ok := safeParseFloat(d)
			if !ok {
				log.Println(fmt.Sprintf("SkinManager: Unable to parse Mania %s element %d: %s", key, i, d))
				continue
			}

			mania.ColumnLineWidth[i] = v
		}

		mania.ColumnLineWidthSet = true
	case key == "WidthForNoteHeightScale":
		if v, ok := safeParseFloat(value); ok {
			mania.WidthForNoteHeightScale = v
		}
	case key == "HitPosition":
		if v, ok := safeParseFloat(value); ok {
			mania.HitPosition = v
		}
	case key == "ScorePosition":
		if v, ok := safeParseFloat(value); ok {
			mania.ScorePosition = v
		}
	case key == "ComboPosition":
		if v, ok := safeParseFloat(value); ok {
			mania.ComboPosition = v
		}
	case key == "LightPosition":
		if v, ok := safeParseFloat(value); ok {
			mania.LightPosition = v
		}
	case key == "LightFramePerSecond":
		if v, ok := safeParseInt(value); ok {
			if v <= 0 {
				v = 24
			}
			mania.LightFramePerSecond = v
		} else if vf, ok := safeParseFloat(value); ok {
			v := int(vf)
			if v <= 0 {
				v = 24
			}
			mania.LightFramePerSecond = v
		}
	case key == "NoteBodyStyle":
		if v, ok := parseNoteBodyStyle(value); ok {
			mania.NoteBodyStyle = v
		}
	case key == "KeyFlipWhenUpsideDown":
		ParseBool(value, key, &mania.KeyFlipWhenUpsideDown)
	case key == "NoteFlipWhenUpsideDown":
		ParseBool(value, key, &mania.NoteFlipWhenUpsideDown)
	case key == "LightingNWidth":
		for i, d := range strings.Split(value, ",") {
			if i >= len(mania.LightingNWidth) {
				break
			}
			if v, ok := safeParseFloat(d); ok {
				mania.LightingNWidth[i] = v
			}
		}
	case key == "LightingLWidth":
		for i, d := range strings.Split(value, ",") {
			if i >= len(mania.LightingLWidth) {
				break
			}
			if v, ok := safeParseFloat(d); ok {
				mania.LightingLWidth[i] = v
			}
		}
	case key == "UpsideDown":
		ParseBool(value, key, &mania.UpsideDown)
	case key == "BarlineHeight":
		if v, ok := safeParseFloat(value); ok {
			mania.BarlineHeight = v
		}
	case key == "JudgementLine":
		ParseBool(value, key, &mania.JudgementLine)
	case key == "KeysUnderNotes":
		ParseBool(value, key, &mania.KeysUnderNotes)
	case key == "SplitStages":
		ParseBool(value, key, &mania.SplitStages)
	case key == "StageSeparation":
		if v, ok := safeParseFloat(value); ok && v >= 0 {
			mania.StageSeparation = v
		}
	case key == "SpecialStyle":
		if v, ok := safeParseInt(value); ok {
			mania.SpecialStyle = v
		} else {
			var b bool
			ParseBool(value, key, &b)
			if b {
				mania.SpecialStyle = 1
			}
		}
	case key == "FontCombo":
		mania.FontCombo = normalizeManiaPath(value)
	case key == "LightingN":
		mania.LightingN = normalizeManiaPath(value)
	case key == "LightingL":
		mania.LightingL = normalizeManiaPath(value)
	case key == "StageLeft":
		mania.StageLeft = normalizeManiaPath(value)
	case key == "StageRight":
		mania.StageRight = normalizeManiaPath(value)
	case key == "StageHint":
		mania.StageHint = normalizeManiaPath(value)
	case key == "StageLight":
		mania.StageLight = normalizeManiaPath(value)
	case key == "StageBottom":
		mania.StageBottom = normalizeManiaPath(value)
	case key == "ColourHold":
		if clr, ok := safeParseColor(value); ok {
			mania.ColourHold = clr
		}
	case key == "ColourBreak":
		if clr, ok := safeParseColor(value); ok {
			mania.ColourBreak = clr
		}
	case key == "ColourBarline":
		if clr, ok := safeParseColor(value); ok {
			mania.ColourBarline = clr
		}
	case key == "ColourColumnLine":
		if clr, ok := safeParseColor(value); ok {
			mania.ColourColumnLine = clr
		}
	case key == "ColourJudgementLine":
		if clr, ok := safeParseColor(value); ok {
			mania.ColourJudgementLine = clr
		}
	case strings.HasPrefix(key, "ColourLight"):
		if index, suffix, ok := splitManiaIndex(key, "ColourLight"); ok && suffix == "" {
			col := index - 1
			if col >= 0 && col < mania.Keys {
				if clr, ok2 := safeParseColor(value); ok2 {
					mania.ColumnLightColors[col] = clr
					mania.ColumnLightColorsSet[col] = true
				}
			}
		}
	case strings.HasPrefix(key, "Colour"):
		if index, suffix, ok := splitManiaIndex(key, "Colour"); ok && suffix == "" {
			col := index - 1
			if col >= 0 && col < mania.Keys {
				if clr, ok2 := safeParseColor(value); ok2 {
					mania.ColumnColors[col] = clr
				}
			}
		}
	case strings.HasPrefix(key, "NoteImage"):
		index, suffix, ok := splitManiaIndex(key, "NoteImage")
		if !ok || index < 0 || index >= mania.Keys {
			return mania
		}

		p := normalizeManiaPath(value)

		switch suffix {
		case "":
			mania.NoteImages[index] = p
		case "H":
			mania.NoteImagesH[index] = p
		case "L":
			mania.NoteImagesL[index] = p
		case "T":
			mania.NoteImagesT[index] = p
		}
	case strings.HasPrefix(key, "KeyImage"):
		index, suffix, ok := splitManiaIndex(key, "KeyImage")
		if !ok || index < 0 || index >= mania.Keys {
			return mania
		}

		p := normalizeManiaPath(value)

		switch suffix {
		case "":
			mania.KeyImages[index] = p
		case "D":
			mania.KeyImagesD[index] = p
		}
	}

	return mania
}
