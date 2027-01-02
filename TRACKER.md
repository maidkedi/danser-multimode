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

- [ ] Overlapping skin elements & z-order audit (Taiko/Catch/Mania): receptors, notes, drum/catcher, combo, judgement, lighting, barlines, HP bar, Pippidon/flower, StageLight/StageBottom/StageHint
- [ ] Animations: combo bursts/milestones, kiai glows, hit explosions, slider/LN alignment, judgement pop/fade, HP bar transitions, fail/clear states
- [ ] Skin.ini parity: fallbacks, `@2x` scaling, `AnimationFramerate`, `HitPosition`, `ColumnWidth`, `ColumnSpacing`, `SplitStages`, `SpecialStyle`, `NoteBodyStyle`, `KeysUnderNotes`, `UpsideDown`, `HyperDash*`, `ComboColors`, placeholder 1x1 textures
- [ ] Frame-vs-video evidence recorded for each visual fix (FFmpeg extracts vs danser `-record`)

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

- [ ] Profile PBO readback (async ring, glReadPixels stalls), RGB→YUV conversion (libyuv/shader), FFmpeg stdin pipe buffer/write contention
- [ ] Audit NVENC flags (preset/multipass/lookahead/CQ/pix_fmt/threading) in `app/ffmpeg/`
- [ ] Reduce per-frame allocations in Taiko/Catch/Mania renderers
- [ ] Before/after benchmarks on identical replays recorded below; revert non-improvements

### Benchmark table (baseline BEFORE optimization @ eeecd549)

Settings: 1920x1080 @ 60fps, h264_nvenc, 20s window (1200 frames), `-start 15 -end 35 -record`.

| Replay | Mode | Wall (s) | Render FPS | Realtime × | MP4 size | Peak RAM | Notes |
|---|---|---|---|---|---|---|---|
| silent world Ura Oni (`- YUGEN FINAL WS -`) | Taiko | 11.84 | 101.4 | 1.69× | 21.9 MB | 233 MB | baseline (confirmed) |
| solo-replay-fruits_4347186 (`Motionctb+(white)`) | Catch | 12.38 | 96.9 | 1.62× | 46.0 MB | 246 MB | baseline (confirmed) |
| ggeexx1 Mario Paint D-ANOTHER (`- YUGEN FINAL WS -`) | Mania | 11.82 | 101.5 | 1.69× | 33.4 MB | 241 MB | baseline (confirmed) |

## E. Final Verification & Cleanup

- [ ] Delete temp mp4/png/log/settings files
- [ ] `git status` clean, atomic commits done
- [ ] Full `verify_cmd` passes (last run: PASS — build ✓, tests ✓, vet ✓, parity ✓)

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
| (pending) | Add TRACKER.md |
