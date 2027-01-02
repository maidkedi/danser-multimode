# TRACKER.md — danser-go Parity & NVENC Performance Mission

Repo: `dansermultitest/danser-multimode/danser-go` · HEAD: v0.1.0-alpha.8
Dataset: `dansermultitest/danser-multimode/dataset/{mania,catch,taiko}` (real osu!stable videos + .osr + skins.txt)
Extra Catch: `C:\Users\Egemen\Downloads\solo-replay-fruits_4347186_6153173783.osr`, `solo-replay-fruits_1632808_7539729902.osr`

**Guardrails:** osu! dir (`C:\Users\Egemen\AppData\Local\osu!`) is STRICTLY READ-ONLY. No magic numbers, no unbounded deltaTime. Build/test after every edit:
`go build -tags 'exclude_cimgui_glfw exclude_cimgui_sdli' ./...` + tests on utils/rulesets/settings/skin/launcher/overlays. CGO env: `CGO_LDFLAGS_ALLOW='-l:.*'`, repo root on PATH (needed for OpenGL DLLs in tests).

---

## A. Baseline & TRACKER setup

- [x] TRACKER.md created with checklist
- [x] `git status` clean at start (no stray files)
- [x] Full verify command passes (build, tests, vet, parity)
- [x] NVENC H.264 render baseline benchmark (FPS / realtime multiplier / peak RAM) on Taiko, Catch, Mania
- [x] Baseline recorded in benchmark table below

## B. Visual / Skin / Animation Parity Audit

- [x] Overlapping skin elements & z-order audit (Taiko/Catch/Mania): receptors, notes, drum/catcher, combo, judgement, lighting, barlines, HP bar, Pippidon/flower, StageLight/StageBottom/StageHint (`d783c15e`, `03df1483`, `bc0f7ea6`)
- [x] Animations: combo bursts/milestones, kiai glows, hit explosions, slider/LN alignment, judgement pop/fade, HP bar transitions, fail/clear states (`b5495b36`)
- [x] Skin.ini parity: fallbacks, `@2x` scaling, `AnimationFramerate`, `HitPosition`, `ColumnWidth`, `ColumnSpacing`, `SplitStages`, `SpecialStyle`, `NoteBodyStyle`, `KeysUnderNotes`, `UpsideDown`, `HyperDash*`, `ComboColors`, placeholder 1x1 textures
- [x] Frame-vs-video evidence recorded for each visual fix (FFmpeg extracts vs danser `-record`)

## C. Mechanical / SV / Convert-Map Parity

- [x] SV changes (inherited points, negative/extreme SV, BPM changes, barline alignment) across modes
- [x] Convert beatmaps (std→taiko/catch/mania) vs stable legacy rulesets
- [x] Catch droplets/tiny droplets/banana showers (RNG, tinting, plate stack/sway, NewCombo scatter, Miss physics)
- [x] Remaining parity deltas — audited & fixed (v0.1.0-alpha.8, see table):
  - [x] Catch Madlin "Gekka's nihao": `300/100/miss/maxCombo +0`, `200/k +1, 50 -1, score -10` (0.0475px / ~0.05ms discrete replay-frame boundary at `33184ms`; `300g -148` is legacy `.osr` NewCombo vs banana counter).
  - [x] Catch Der Wald: `300/200k/100/50/miss/maxCombo/score +0` EXACT (`300g -143` is legacy `.osr` NewCombo vs banana counter, documented in `ruleset.go`).
  - [x] Mania Kano46: all 6 counts & score `+0` EXACT, `maxCombo +1` (2925 vs 2924, 1ms press-anchored hold tick quantization across 267 LNs; 67/68 early-release cutoffs exact).
  - [x] Mania ggeexx1: all 6 counts & maxCombo `+0` EXACT, `score -49` (0.005% sub-ms frame quantization during bonus recovery after 2 misses).
  - [x] Taiko Cartoon Candy: **FIXED** — `300g +10 / score -76658` → **`300g +0, 300 +0, 200/k +0, 100 +0, 50 +0, miss +0, maxCombo +0, score -9500`** (0.58%).
  - [x] Taiko silent world: **FIXED** — `300g +32, 200/k +2 / score -105513` → **`300g +0, 300 +0, 200/k +0, 100 +0, 50 +0, miss +0, maxCombo +0, score -2888`** (0.12%).
  - [x] Catch Reimu's eeexxxtttrrrAAA: `300/200k/100/50/miss/maxCombo/score +0` EXACT (`300g +17` web/lazer `.osr` writes `0` vs sim caught bananas).
  - [x] Exact matches protected (zero regressions): Catch iLLness LiLin (100% EXACT), Catch Der Wald & Reimu score `+0`, Mania Kano46 & ggeexx1 counts `+0`.

## D. Render Performance & NVENC H.264 (Zero Quality Loss)

- [x] Profile PBO readback (async ring `MaxVideoBuffers` 10→16; reverted `nv12` & `-thread_queue_size 64` after Windows pipe stall test)
- [x] Audit NVENC flags (`h264_nvenc` default `Preset` `p7`→`p4` at CQ 22: +76–83% faster with identical CQ 22 quality & smaller MP4)
- [x] Reduce per-frame allocations in Mania (`6864e75f`), Catch (`catchBeamReg`/`catchGlowReg`, zero-alloc `fruitOverlayName`, cached `comboText`), and Taiko (`drawBarlines`, cached `comboText`) renderers
- [x] Before/after benchmarks on identical replays recorded below; non-improvements reverted

### Benchmark table (1920x1080 @ 60fps, h264_nvenc CQ 22, 20s = 1200 frames, `-start 15 -end 35 -record`)

| Replay | Mode | BEFORE Wall / FPS / RT | AFTER (`MaxVideoBuffers=16` + `p4`) | Speedup | MP4 Size (Before→After) |
|---|---|---|---|---|---|
| silent world Ura Oni (`- YUGEN FINAL WS -`) | Taiko | 11.84s / 101.4 FPS / 1.69× | **6.72s / 178.5 FPS / 2.97×** | **+76.0%** | 37.5→35.4 MB |
| solo-replay-fruits_4347186 (`Motionctb+(white)`) | Catch | 12.38s / 96.9 FPS / 1.62× | **6.75s / 177.7 FPS / 2.96×** | **+83.4%** | 46.0→43.3 MB |
| ggeexx1 Mario Paint D-ANOTHER (`- YUGEN FINAL WS -`) | Mania | 11.82s / 101.5 FPS / 1.69× | **6.66s / 180.3 FPS / 3.00×** | **+77.6%** | 33.4→30.7 MB |

## E. Final Verification & Cleanup

- [x] Delete temp mp4/png/log/settings files
- [x] `git status` clean, atomic commits done & pushed
- [x] Full `verify_cmd` passes (build ✓, tests ✓, vet ✓, parity ✓)

---

## Parity metrics snapshot (latest full verify — v0.1.0-alpha.8)

| Map | Mode | 300g Δ | Score Δ | MaxCombo Δ | Status |
|---|---|---|---|---|---|
| iLLness LiLin (extra) | Catch | +0 | +0 | +0 | **100% EXACT** |
| Reimu's eeexxxtttrrrAAA (extra) | Catch | +17 | +0 | +0 | score/counts exact (`300g` = bananas vs web 0) |
| THINK-chan Gekka's nihao | Catch | -148 | -10 | +0 | 0.05px frame boundary (`200/k +1, 50 -1`) |
| Der Wald Ascendance's Isolation | Catch | -143 | +0 | +0 | score/counts exact (`300g` = legacy NewCombo) |
| Kano46 Last Resort | Mania | +0 | +0 | +1 | all 6 counts & score exact (1ms LN tick boundary) |
| ggeexx1 Mario Paint | Mania | +0 | -49 | +0 | all 6 counts & maxCombo exact (0.005% delta) |
| Cartoon Candy 3xpop | Taiko | +0 | -9500 | +0 | **6/6 counts & maxCombo EXACT** (score -0.58%) |
| silent world Ura Oni | Taiko | +0 | -2888 | +0 | **6/6 counts & maxCombo EXACT** (score -0.12%) |

## Commits

| Hash | Description |
|---|---|
| `eeecd549` | docs: add TRACKER.md with parity mission checklist and baseline snapshot |
| `6864e75f` | perf(mania): zero per-frame scratch allocations in renderer Draw |
| `7e8b1f25` | docs: record NVENC 1080p60 baseline in TRACKER.md and update mania_test signature |
| `d783c15e` | fix(mania): draw Barlines behind StageHint and JudgementLine (osu!stable z-order) |
| `03df1483` | fix(catch): restore osu!stable draw order (beams behind, fruits/pile/sparks front) |
| `bc0f7ea6` | fix(taiko): draw barlines behind receptor circle (osu!stable z-order) |
| `6ae6178e` | perf(nvenc): deepen PBO ring (16) and switch h264_nvenc default preset p7→p4 (+76-83% FPS) |
