package main

import (
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "github.com/mattn/go-sqlite3"

	"github.com/wieku/danser-go/app/beatmap"
	"github.com/wieku/danser-go/app/beatmap/difficulty"
	"github.com/wieku/danser-go/app/rulesets/catch"
	"github.com/wieku/danser-go/app/rulesets/mania"
	"github.com/wieku/danser-go/app/rulesets/multimode"
	"github.com/wieku/danser-go/app/rulesets/taiko"
	"github.com/wieku/danser-go/app/settings"
	"github.com/wieku/danser-go/framework/env"
	rplpa "github.com/wieku/rplpa"
)

type Counts struct {
	Geki     int64 `json:"geki"`
	N300     int64 `json:"n300"`
	Katu     int64 `json:"katu"`
	N100     int64 `json:"n100"`
	N50      int64 `json:"n50"`
	Miss     int64 `json:"miss"`
	MaxCombo int64 `json:"maxCombo"`
	Score    int64 `json:"score"`
}

type ParityReport struct {
	ReplayPath       string  `json:"replayPath"`
	BeatmapPath      string  `json:"beatmapPath"`
	BeatmapTitle     string  `json:"beatmapTitle"`
	Mode             int64   `json:"mode"`
	ModeName         string  `json:"modeName"`
	Mods             string  `json:"mods"`
	Expected         Counts  `json:"expected"`
	Simulated        Counts  `json:"simulated"`
	ExactCounts      bool    `json:"exactCounts"`
	ExactCombo       bool    `json:"exactCombo"`
	ExactScore       bool    `json:"exactScore"`
	FirstDivergeMs   float64 `json:"firstDivergeMs"`
	FirstDivergeWhy  string  `json:"firstDivergeWhy"`
	NearestObjMs     float64 `json:"nearestObjMs"`
	Error            string  `json:"error,omitempty"`
}

func modeName(m int64) string {
	switch m {
	case multimode.ModeTaiko:
		return "Taiko"
	case multimode.ModeCatch:
		return "Catch"
	case multimode.ModeMania:
		return "Mania"
	default:
		return fmt.Sprintf("Mode%d", m)
	}
}

func buildMD5Index(songsDir, dbPath string, needed map[string]bool) map[string]string {
	found := make(map[string]string, len(needed))
	if len(needed) == 0 {
		return found
	}

	// Fast path: query danser.db SQLite index first.
	if dbPath != "" {
		if _, err := os.Stat(dbPath); err == nil {
			if db, err := sql.Open("sqlite3", dbPath); err == nil {
				for hash := range needed {
					var dir, file string
					if err := db.QueryRow("SELECT dir, file FROM beatmaps WHERE md5 = ? LIMIT 1", hash).Scan(&dir, &file); err == nil {
						full := filepath.Join(songsDir, dir, file)
						if _, err := os.Stat(full); err == nil {
							found[hash] = full
						}
					}
				}
				_ = db.Close()
			}
		}
	}

	if len(found) == len(needed) {
		return found
	}

	_ = filepath.WalkDir(songsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".osu") {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		h := md5.New()
		_, _ = io.Copy(h, f)
		_ = f.Close()
		sum := hex.EncodeToString(h.Sum(nil))
		if needed[sum] && found[sum] == "" {
			found[sum] = path
			if len(found) == len(needed) {
				return fs.SkipAll
			}
		}
		return nil
	})
	return found
}

func nearestObjectTime(bMap *beatmap.BeatMap, t float64) float64 {
	if bMap == nil || len(bMap.HitObjects) == 0 {
		return 0
	}
	best := bMap.HitObjects[0].GetStartTime()
	bestDiff := math.Abs(best - t)
	for _, o := range bMap.HitObjects {
		if d := math.Abs(o.GetStartTime() - t); d < bestDiff {
			bestDiff = d
			best = o.GetStartTime()
		}
		if d := math.Abs(o.GetEndTime() - t); d < bestDiff {
			bestDiff = d
			best = o.GetEndTime()
		}
	}
	return best
}

func runReplayParity(osrPath, osuPath string, stepMs float64) ParityReport {
	rep := ParityReport{
		ReplayPath:     osrPath,
		BeatmapPath:    osuPath,
		FirstDivergeMs: -1,
	}

	raw, err := os.ReadFile(osrPath)
	if err != nil {
		rep.Error = fmt.Sprintf("read replay: %v", err)
		return rep
	}
	rp, err := rplpa.ParseReplay(raw)
	if err != nil {
		rep.Error = fmt.Sprintf("parse replay: %v", err)
		return rep
	}

	rep.Mode = int64(rp.PlayMode)
	rep.ModeName = modeName(rep.Mode)
	mods := difficulty.Modifier(rp.Mods)
	rep.Mods = strings.Join(mods.StringFull(), ",")
	if rep.Mods == "" {
		rep.Mods = "NM"
	}

	rep.Expected = Counts{
		Geki:     int64(rp.CountGeki),
		N300:     int64(rp.Count300),
		Katu:     int64(rp.CountKatu),
		N100:     int64(rp.Count100),
		N50:      int64(rp.Count50),
		Miss:     int64(rp.CountMiss),
		MaxCombo: int64(rp.MaxCombo),
		Score:    int64(rp.Score),
	}

	if osuPath == "" {
		rep.Error = fmt.Sprintf("beatmap MD5 %s not found in songs dir", rp.BeatmapMD5)
		return rep
	}

	f, err := os.Open(osuPath)
	if err != nil {
		rep.Error = fmt.Sprintf("open beatmap: %v", err)
		return rep
	}
	bMap := beatmap.ParseBeatMapFile(f)
	_ = f.Close()
	if bMap == nil {
		rep.Error = "ParseBeatMapFile returned nil"
		return rep
	}
	beatmap.ParseTimingPointsAndPauses(bMap)
	beatmap.ParseObjects(bMap, false, false)
	bMap.Diff.SetMods(mods)
	rep.BeatmapTitle = fmt.Sprintf("%s - %s [%s]", bMap.Artist, bMap.Name, bMap.Difficulty)

	multimode.AudioEnabled = false

	var mp multimode.ModePlayer
	switch rep.Mode {
	case multimode.ModeTaiko:
		mp = taiko.NewTaikoPlayer(bMap, rp.ReplayData, rp.Username, mods)
	case multimode.ModeCatch:
		mp = catch.NewCatchPlayer(bMap, rp.ReplayData, rp.Username, mods)
	case multimode.ModeMania:
		mp = mania.NewManiaPlayer(bMap, rp.ReplayData, rp.Username, mods)
	default:
		rep.Error = fmt.Sprintf("unsupported mode %d", rep.Mode)
		return rep
	}

	startT := -1000.0
	endT := 1000.0
	if len(bMap.HitObjects) > 0 {
		if s := bMap.HitObjects[0].GetStartTime() - 1000.0; s < startT {
			startT = s
		}
		for _, o := range bMap.HitObjects {
			if e := o.GetEndTime() + 2000.0; e > endT {
				endT = e
			}
		}
	}

	if stepMs <= 0 {
		stepMs = 1.0
	}

	recordDiverge := func(t float64, reason string) {
		if rep.FirstDivergeMs < 0 {
			rep.FirstDivergeMs = t
			rep.FirstDivergeWhy = reason
			rep.NearestObjMs = nearestObjectTime(bMap, t)
		}
	}

	for t := startT; t <= endT; t += stepMs {
		mp.Update(t)
		hud := mp.GetHUDState()
		if rep.FirstDivergeMs < 0 {
			if hud.CountMiss > rep.Expected.Miss {
				recordDiverge(t, fmt.Sprintf("Miss exceeded expected (%d > %d)", hud.CountMiss, rep.Expected.Miss))
			} else if hud.Count50 > rep.Expected.N50 {
				recordDiverge(t, fmt.Sprintf("50 exceeded expected (%d > %d)", hud.Count50, rep.Expected.N50))
			} else if hud.Count100 > rep.Expected.N100 {
				recordDiverge(t, fmt.Sprintf("100 exceeded expected (%d > %d)", hud.Count100, rep.Expected.N100))
			} else if hud.CountKatu > rep.Expected.Katu {
				recordDiverge(t, fmt.Sprintf("200/Katu exceeded expected (%d > %d)", hud.CountKatu, rep.Expected.Katu))
			} else if hud.Count300 > rep.Expected.N300 {
				recordDiverge(t, fmt.Sprintf("300 exceeded expected (%d > %d)", hud.Count300, rep.Expected.N300))
			} else if hud.CountGeki > rep.Expected.Geki {
				recordDiverge(t, fmt.Sprintf("300g/Geki exceeded expected (%d > %d)", hud.CountGeki, rep.Expected.Geki))
			} else if hud.MaxCombo > rep.Expected.MaxCombo {
				recordDiverge(t, fmt.Sprintf("MaxCombo exceeded expected (%d > %d)", hud.MaxCombo, rep.Expected.MaxCombo))
			}
		}
	}

	finalHUD := mp.GetHUDState()
	rep.Simulated = Counts{
		Geki:     finalHUD.CountGeki,
		N300:     finalHUD.Count300,
		Katu:     finalHUD.CountKatu,
		N100:     finalHUD.Count100,
		N50:      finalHUD.Count50,
		Miss:     finalHUD.CountMiss,
		MaxCombo: finalHUD.MaxCombo,
		Score:    finalHUD.Score,
	}

	// For Taiko, .osr header CountGeki/CountKatu are legacy/unused or big-hit bonus;
	// still compare all 6 buckets directly for full transparency.
	rep.ExactCounts = rep.Simulated.Geki == rep.Expected.Geki &&
		rep.Simulated.N300 == rep.Expected.N300 &&
		rep.Simulated.Katu == rep.Expected.Katu &&
		rep.Simulated.N100 == rep.Expected.N100 &&
		rep.Simulated.N50 == rep.Expected.N50 &&
		rep.Simulated.Miss == rep.Expected.Miss
	rep.ExactCombo = rep.Simulated.MaxCombo == rep.Expected.MaxCombo
	rep.ExactScore = rep.Simulated.Score == rep.Expected.Score

	return rep
}

func collectOSRPaths(inputs []string) []string {
	var out []string
	for _, in := range inputs {
		info, err := os.Stat(in)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			if strings.EqualFold(filepath.Ext(in), ".osr") {
				out = append(out, in)
			}
			continue
		}
		_ = filepath.WalkDir(in, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(d.Name()), ".osr") {
				out = append(out, path)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func main() {
	defaultSongs := filepath.Join(os.Getenv("LOCALAPPDATA"), "osu!", "Songs")
	songsDir := flag.String("songs", defaultSongs, "Path to osu! Songs directory")
	dbPath := flag.String("db", "danser.db", "Path to danser.db SQLite index for fast MD5 lookup")
	stepMs := flag.Float64("step", 1.0, "Simulation step size in ms")
	asJSON := flag.Bool("json", false, "Output JSON report")
	flag.Parse()

	inputs := flag.Args()
	if len(inputs) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: go run ./tools/parity [-songs DIR] [-step 1.0] [-json] <file.osr|dir>...")
		os.Exit(2)
	}

	env.Init("danser")
	settings.General.OsuSongsDir = *songsDir

	osrFiles := collectOSRPaths(inputs)
	if len(osrFiles) == 0 {
		fmt.Fprintln(os.Stderr, "No .osr files found")
		os.Exit(2)
	}

	neededMD5 := make(map[string]bool)
	md5ByOSR := make(map[string]string, len(osrFiles))
	for _, p := range osrFiles {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		rp, err := rplpa.ParseReplay(raw)
		if err != nil {
			continue
		}
		neededMD5[rp.BeatmapMD5] = true
		md5ByOSR[p] = rp.BeatmapMD5
	}

	osuByMD5 := buildMD5Index(*songsDir, *dbPath, neededMD5)

	reports := make([]ParityReport, 0, len(osrFiles))
	for _, p := range osrFiles {
		osuPath := osuByMD5[md5ByOSR[p]]
		reports = append(reports, runReplayParity(p, osuPath, *stepMs))
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(reports)
		return
	}

	for _, r := range reports {
		fmt.Printf("=== [%s] %s (%s) ===\n", r.ModeName, filepath.Base(r.ReplayPath), r.Mods)
		if r.Error != "" {
			fmt.Printf("  ERROR: %s\n\n", r.Error)
			continue
		}
		fmt.Printf("  Map:      %s\n", r.BeatmapTitle)
		fmt.Printf("  OSR:      300g=%d 300=%d 200/k=%d 100=%d 50=%d miss=%d | maxCombo=%d | score=%d\n",
			r.Expected.Geki, r.Expected.N300, r.Expected.Katu, r.Expected.N100, r.Expected.N50, r.Expected.Miss,
			r.Expected.MaxCombo, r.Expected.Score)
		fmt.Printf("  SIM:      300g=%d 300=%d 200/k=%d 100=%d 50=%d miss=%d | maxCombo=%d | score=%d\n",
			r.Simulated.Geki, r.Simulated.N300, r.Simulated.Katu, r.Simulated.N100, r.Simulated.N50, r.Simulated.Miss,
			r.Simulated.MaxCombo, r.Simulated.Score)
		fmt.Printf("  DIFF:     300g=%+d 300=%+d 200/k=%+d 100=%+d 50=%+d miss=%+d | maxCombo=%+d | score=%+d\n",
			r.Simulated.Geki-r.Expected.Geki, r.Simulated.N300-r.Expected.N300, r.Simulated.Katu-r.Expected.Katu,
			r.Simulated.N100-r.Expected.N100, r.Simulated.N50-r.Expected.N50, r.Simulated.Miss-r.Expected.Miss,
			r.Simulated.MaxCombo-r.Expected.MaxCombo, r.Simulated.Score-r.Expected.Score)
		if r.FirstDivergeMs >= 0 {
			fmt.Printf("  DIVERGE:  first at %.1fms (nearest object %.1fms) — %s\n", r.FirstDivergeMs, r.NearestObjMs, r.FirstDivergeWhy)
		} else if r.ExactCounts && r.ExactCombo && r.ExactScore {
			fmt.Printf("  STATUS:   100%% EXACT MATCH\n")
		} else {
			fmt.Printf("  STATUS:   counts within ceiling; score/total delta only\n")
		}
		fmt.Println()
	}
}
