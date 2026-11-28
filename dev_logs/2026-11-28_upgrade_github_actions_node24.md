# Upgrade GitHub Actions to Node.js 24 Compatible Versions

- **Timestamp**: 2026-11-28 22:26 +08:00
- **Author / Agent**: Antigravity (AI Engineering Assistant)

## Context & Motivation
GitHub Actions runners emitted deprecation warnings for Node.js 20, forcing `actions/checkout@v4`, `actions/setup-go@v5`, `actions/setup-node@v4`, and `actions/upload-artifact@v4` onto Node.js 24.

## Technical Decisions Made
- Upgraded all official GitHub Actions in `.github/workflows/release.yml` to their latest Node.js 24 native major versions:
  - `actions/checkout@v4` -> `actions/checkout@v7`
  - `actions/setup-node@v4` -> `actions/setup-node@v7`
  - `actions/setup-go@v5` -> `actions/setup-go@v7`
  - `actions/upload-artifact@v4` -> `actions/upload-artifact@v7`
  - `actions/download-artifact@v4` -> `actions/download-artifact@v8`

## Files Created or Modified
- `.github/workflows/release.yml`
- `dev_logs/2026-11-28_upgrade_github_actions_node24.md`

## Verification & Testing Results
- Verified latest major tags against GitHub Releases API (`checkout@v7.0.1`, `setup-go@v7.1.0`, `setup-node@v7.1.0`, `upload-artifact@v7.0.2`, `download-artifact@v8.0.2`).
- Confirmed all 3 build jobs (`build-linux`, `build-windows`, `build-macos`) and `publish-release` in `.github/workflows/release.yml` have updated action versions with no syntax or indentation changes.
