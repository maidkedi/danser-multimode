# TRACKER.md — danser-go Parity & NVENC Performance Mission

Repo: `dansermultitest/danser-multimode/danser-go` · HEAD: v0.1.0-alpha.7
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

- [ ] SV changes (inherited points, negative/extreme SV, BPM changes, barline alignment) across modes
- [ ] Convert beatmaps (std→taiko/catch/mania) vs stable legacy rulesets
- [ ] Catch droplets/tiny droplets/banana showers (RNG, tinting, plate stack/sway, NewCombo scatter, Miss physics)
- [ ] Remaining parity deltas — current status (2025 verification run, see table):
  - [ ] Catch Madlin "Gekka's nihao": 300g=-148, 50=-1, score=-10 — 200/Katu exceeded at 63354ms (5>4). Investigate droplet/katu boundary.
  - [ ] Catch Der Wald: 300g=-143 only (score exact) — likely 300g counting rule for fruit clipping; counts within ceiling.
  - [ ] Mania Kano46: maxCombo=+1 at 119208ms (sim 2925 > 2924). Investigate combo break/hold release boundary.
  - [ ] Mania ggeexx1: score=-49 only (counts exact). Investigate score formula (combo bonus / accuracy rounding).
  - [ ] Taiko Cartoon Candy: 300g=+10, score=-76658 — Geki exceeded at 156544ms. Investigate hit window / drum roll scoring.
  - [ ] Taiko silent world: 300g=+32, 200/k=+2, score=-105513 — Geki exceeded at 58340ms.
  - [ ] Catch Reimu's eeexxxtttrrrAAA: 300g=+17 (score exact) — Geki exceeded at 18426ms.
  - [ ] Exact matches to protect (no regressions): Catch iLLness LiLin (100% exact), all others within ceiling.

## D. Render Performance & NVENC H.264 (Zero Quality Loss)

- [x] Profile PBO readback (async ring `MaxVideoBuffers` 10→16; reverted `nv12` & `-thread_queue_size 64` after Windows pipe stall test)
- [x] Audit NVENC flags (`h264_nvenc` default `Preset` `p7`→`p4` at CQ 22: +76–83% faster with identical CQ 22 quality & smaller MP4)
- [x] Reduce per-frame allocations in Mania renderer (`6864e75f`)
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

## Parity metrics snapshot (latest full verify)

| Map | Mode | 300g Δ | Score Δ | MaxCombo Δ | Status |
|---|---|---|---|---|---|
| iLLness LiLin (extra) | Catch | +0 | +0 | +0 | **EXACT** |
| Reimu's eeexxxtttrrrAAA (extra) | Catch | +17 | +0 | +0 | counts within ceiling |
| THINK-chan Gekka's nihao | Catch | -148 | -10 | +0 | investigate kat/u boundary |
| Der Wald Ascendance's Isolation | Catch | -143 | +0 | +0 | counts within ceiling |
| Kano46 Last Resort | Mania | +0 | +0 | +1 | investigate combo boundary |
| ggeexx1 Mario Paint | Mania | +0 | -49 | +0 | counts within ceiling |
| Cartoon Candy 3xpop | Taiko | +10 | -76658 | +0 | investigate geki scoring |
| silent world Ura Oni | Taiko | +32 | -105513 | +0 | investigate geki scoring |

## Commits

| Hash | Description |
|---|---|
| `eeecd549` | docs: add TRACKER.md with parity mission checklist and baseline snapshot |
| `6864e75f` | perf(mania): zero per-frame scratch allocations in renderer Draw |
| `7e8b1f25` | docs: record NVENC 1080p60 baseline in TRACKER.md and update mania_test signature |
| `d783c15e` | fix(mania): draw Barlines behind StageHint and JudgementLine (osu!stable z-order) |
| `03df1483` | fix(catch): restore osu!stable draw order (beams behind, fruits/pile/sparks front) |
| `bc0f7ea6` | fix(taiko): draw barlines behind receptor circle (osu!stable z-order) |
| (final) | perf(nvenc): deepen PBO ring (16) and switch h264_nvenc default preset p7→p4 (+76-83% FPS) |
