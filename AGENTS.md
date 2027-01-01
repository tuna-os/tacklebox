# AGENTS.md — agent guide for tuna-os/tacklebox

Tacklebox builds **multi-boot media** — a loop `.img`, a real block device, or
a UEFI ISO — from one or more bootc images, on a shared store with a single
`systemd-boot` ESP.

Read [`ARCHITECTURE.md`](ARCHITECTURE.md) first: it has the code layout, the
target/install abstractions and the on-media layout. [`README.md`](README.md)
covers features and usage, [`TODO.md`](TODO.md) known bugs,
[`CONTRIBUTING.md`](CONTRIBUTING.md) the local validation commands. This file
is about the things that are only learnable by getting them wrong.

## Root context decides what the code does

`rootContext()` in `internal/install` is the switch under a lot of behaviour:
when EUID is 0 (or `TACKLEBOX_CONTEXT=root`), container work runs directly
against root's store; otherwise, and with `SUDO_USER` set, commands drop back
to that user with `sudo -u … -H --preserve-env=…`. `TACKLEBOX_CONTEXT=user`
forces the legacy drop.

That matters for testing: **`go test` behaves differently depending on who
runs it.** Any test asserting the drop must pin `TACKLEBOX_CONTEXT`
explicitly, or it silently tests the other branch. Running as root is normal
here — tacklebox itself is invoked under `sudo` — so do not assume a green
suite on CI means a green suite locally.

## What CI actually gates, and what it costs

| Job | Trigger | Cost | What it proves |
|---|---|---|---|
| `lint-test` | every PR | ~2 min | `gofmt`, `golangci-lint`, `go vet`, `go test`, `go build`, integration `Help` tests, `GOOS=js GOARCH=wasm` build and tests of `cmd/tbwasm` (`just wasm`), every `examples/`+`fixtures/` recipe parses, shellcheck on the dracut modules and `scripts/test-boot.sh` |
| `verify-smoke` | after `lint-test`, if it sets `heavy` | ≤25 min | 2-env block image → `verify` → `update` → `add`/`remove` → QEMU boot |
| `iso-smoke` | after `lint-test`, if it sets `heavy` | ≤60 min | per-env, dedup, 6-env dedup, delta and offline-store ISOs, each QEMU-booted |
| `customize-sandbox` | after `lint-test`, if it sets `heavy` | ≤15 min | a flatpak `apply_extra` sandbox runs inside the `customize-live` container on an AppArmor host |
| `cross-platform-smoke` | a PR or push that changes `pkg/blockdev/**`, `justfile`, `go.mod`, `go.sum` or the workflow file; weekly (Monday 05:41 UTC) | — | darwin and Windows disk paths execute on real macOS and Windows runners |

`ci.yml` also runs on a daily schedule (04:20 UTC), deliberately: base images
drift under this repo (dracut, systemd, bootc), and a broken live boot should
page here rather than a downstream.

The two disk smokes do not run on every PR. The `lint-test` step "Decide
whether the disk smokes run" sets `heavy=false`, and both smokes skip, when
one of these is true:

- The PR is a draft. Mark it ready for review to run the smokes.
- Each changed path is prose (`*.md`, `*.mdx`, `docs/*`,
  `LICENSE`, `.github/CODEOWNERS`) or a workflow file other than `ci.yml`.

A skipped smoke is not a pass. If a change to a skipped path can affect a
built image, do not use the skip as evidence. Push events to `main` also skip
the smokes, because the PR run and the daily schedule cover `main`.

Two structural notes:

- **There is no `required-checks` aggregator job.** Most tuna-os repos have
  one (`if: always()` + `test "${{ needs.X.result }}" = success`) so a
  skipped or cancelled job reports failure instead of an absent check. If
  branch protection or agent auto-merge is ever pointed at this repo, that
  gap needs closing first.
- **`iso-smoke` uses the standard GitHub-hosted `ubuntu-26.04` VM.**
  Run 41274469507 waited for the obsolete RunsOn `build-amd64` label;
  the organization has no such runners. The job runs on 26.04 while the
  Kubic package source in `ci-podman-kubic` is still `xUbuntu_24.04`.
  The Podman replacement and runtime
  check still apply (tunaOS#1893). `ci-iso-host` reports actual memory, CPU,
  disk space, tools and firmware before the build. Four concurrent boot
  guests use 8 GiB in total; the separate live boot uses 3 GiB. Keep all
  smoke cases and their time limits intact when the runner changes.

The `concurrency` group is load-bearing, not tidiness: without it, 26 stale
runs piled up on 2026-07-20 (mostly Renovate rebases) and saturated the shared
macOS/Windows pool for hours.

## Podman is the recurring source of CI breakage

Three separate incidents are pinned open in `ci.yml`, and all three look like
tacklebox bugs from the log:

- **podman ≥ 5 + crun ≤ 1.14**: podman stamps `ociVersion: 1.2.0`, crun
  rejects anything that is not `1.0.x`, every `podman run` dies with
  "unknown version specified" (exit 126). Worked around by pointing podman at
  `runc` for exactly that pairing.
- **podman 5.8.4**: the customize commit wedges and `podman build` fails with
  "cannot re-exec process". The ISO job installs podman 6.x from Kubic
  unstable and removes the image's non-apt podman shadow from
  `/usr/local/bin` so the pinned one wins on `PATH`.
- **conmon 2.1.10 without journald**: dies on the customize run. Forced to the
  `k8s-file` log driver.

Before assuming a red `iso-smoke` is your change, check `podman --version` /
`crun --version` in the log against those notes.

## CI runs through the justfile, and cleans up after itself

Workflow steps with real logic call `just ci-*` recipes (`just --list`); the
YAML keeps only thin wrappers (checkout, setup, upload, publish). Two sets of
recipes keep the runners and the Actions queue from filling up:

- **`just ci-cleanup`** — the last step of every job that creates containers,
  images, loop devices, QEMU or large scratch (`if: always()`). It removes
  only what *that job* created, proven by ownership rather than guessed:
  directories carry a `.ci-owner` marker written by `just ci-claim` /
  `ci-prepare-out`; podman images and containers carry the
  `io.tunaos.tacklebox.ci-owner=$CI_OWNER` label (`ci-fixture-images`) or sit
  in the pulled-images ledger (`ci-pull-images`); loop devices and mounts are
  owned by living under a claimed directory. It refuses (exit 1) a directory
  claimed by another owner. It never runs `podman system prune`, and it keeps
  `initramfs-cache/` and `squashfs-cache/` because `actions/cache` saves them
  in its post step, but first prunes files in them older than the `.ci-owner`
  marker (restored, not used or created by this job; tacklebox touches the
  mtime on a cache hit). `CI_PRUNE_CACHES=0` disables the prune.
- **`just ci-reap-stale`** — run daily by `ci-reaper.yml`: cancels runs queued
  or in progress longer than `STALE_QUEUED_HOURS` (6), deletes completed runs
  and expired artifacts older than `KEEP_RUN_DAYS` (14). It never touches the
  newest run of a workflow+branch, a default-branch push younger than the
  bound, or itself. `DRY_RUN=1` prints only; manual dispatch defaults to it.

Both are tested in `internal/cirecipes` against fake `podman`/`losetup`/
`umount`/`gh` binaries, so `go test ./...` covers them without privileges.
`just ci-claim` refuses a non-empty unmarked directory: if a job's output base
already holds content it did not create, cleanup could not prove it owned it.

Deliberately not routed through the justfile: `release*.yml` publishing/
signing/attestation (behaviour cannot be exercised locally), the PowerShell
steps of `cross-platform-smoke` (no `just` on the Windows leg), and the
`apt-get install` steps (a few lines, different per job).

## Checks

```bash
just check                       # gofmt, golangci-lint, go vet, go test, every example/fixture recipe parses
just fmt                         # reformat Go code with gofmt
just build && just test          # go build -o tacklebox ./cmd/tacklebox; go test ./...
go vet ./...
go test -tags=integration -run='Help' ./...
just wasm                        # GOOS=js GOARCH=wasm build and tests of cmd/tbwasm (tests need Node.js)
for r in examples/*.json fixtures/*.json; do python3 -m json.tool "$r" >/dev/null; done
```

CI and `just check` enforce `gofmt` (`just fmt-check`) and `golangci-lint`
(`just lint`, all linters except `errcheck`, repo-wide). CI also runs an
`errcheck` ratchet on new code only: `just lint-new <base>` uses
`--new-from-merge-base=origin/<base>`. Format code with `just fmt` before you
commit.

Two tests are environment-gated rather than skipped, so a local `go test ./...`
can be red for reasons that are not your change: `purefs`
`TestIso9660ExternalTools` loop-mounts the built ISO when EUID is 0 (it needs
real mount privileges — and note it never runs on CI, where the runner user is
not root), and the `internal/install` SUDO_USER tests depend on the root
context described above.

## Don'ts

- **Don't commit built binaries.** `go build ./cmd/<name>` drops output at the
  repo root; a 10 MB `purebuild` binary landed in `d860815` and had to be
  removed in `b0f18a1`, and the blob is still in every clone's history.
  `/purebuild`, `/tacklebox` and `/tbwasm` are ignored for that reason.
- **Don't hand-prepare initramfs images.** Tacklebox probes each image and
  rebuilds with the image's own dracut inside a privileged container,
  injecting its embedded `tbox-root` / `tbox-live` modules — that is what
  makes live ISOs work from any distro's bootc image without
  `dracut-live`-style packages. Set `skip_initramfs_rebuild` per environment
  only when the image genuinely already ships the modules.
- **Don't delete the build caches to "clean up" CI.** `initramfs-cache/` and
  `squashfs-cache/` are keyed by image ID, so a stale restore is harmless
  (changed images simply miss) and a warm cache saves ~2-3 min per env. The
  only deletion is `ci-cleanup`'s prune of entries the job did not use.
- **Never put `github.run_id` in a cache key.** The `actions/cache` step comes
  after the image pull and uses `<prefix>-<content key>` from
  `just ci-cache-key` / `ci-cache-key-recipe` (sha256 of the pulled image IDs
  plus `CACHE_SALT`, a `hashFiles` of `internal/install/**`, `go.sum` and the
  recipe), with the bare prefix as `restore-keys`. Unchanged images hit
  exactly and nothing is saved; changed images restore the newest entry, the
  prune drops stale files, and one entry is saved.
- **Don't relax the ISO size assertions** in `iso-smoke` — the dedup and
  delta bounds are deliberately loose so they catch "dedup silently did
  nothing" without being flaky about compression noise. A failure there means
  the layout regressed, not that the bound is wrong.

## Working alongside Hive

This repository is worked by Hive, an automated agent fleet that claims
issues labelled `stage/010-actionable` + `approved-direction`. If you are
an agent that is not Hive, feed and unblock that pipeline rather than
running a parallel one. Canonical guidance:
<https://github.com/tuna-os/.github/blob/main/AGENTS.md#working-alongside-hive>

- Don't implement or open a PR covering a `stage/010-actionable` +
  `approved-direction` issue unless James explicitly directs you to;
  skip anything with a live `hive:claim`, `stage/020-claimed`, or
  `stage/030-pr-in-progress`.
- Shape Hive-ready issues (problem, evidence, scope, acceptance
  checklist) instead of writing parallel PRs, and never add
  `approved-direction` to your own filings — that is a human signal.
- An open PR covering an issue locks Hive out of it
  (`stage/040-covered-by-pr`), even if red or abandoned: land promptly
  or close it and release the issue. Resolve review threads promptly.
- Be CI-light: never re-run a full suite to check greenness (cancelled
  ≠ failed), don't push no-op branch updates, batch related changes.
- Label honestly (`epic` is never-claim; `stage/045-needs-decision`
  parks for a maintainer ruling) and don't strip Hive's `stage/*`,
  `agent/*`, or `hive/*` labels.
- Security-sensitive work (auth, crypto, canonicalisation,
  account-recovery, sec-check findings) stays human-gated: shape the
  issue, flag the risk, and stop.
