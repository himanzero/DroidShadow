# Dev Log: Custom macOS Status Bar Template Icon

- **Timestamp**: 2026-11-27T23:41:00+08:00
- **Author / Agent**: Antigravity

## Context & Motivation
Replace the generic SF Symbols (`externaldrive.badge.checkmark` / `arrow.triangle.2.circlepath`) in `macos/DriodShadowMenuBar.swift` with a distinctive, brand-consistent macOS menu bar icon derived from the DriodShadow app icon's silhouette (tilted smartphone + offset protection shield + angled orbital ring).

## Technical Decisions Made
- **Pure CoreGraphics / AppKit Vector Template Icon (`makeStatusBarIcon(syncing:)`)**:
  - Rendered dynamically at `18x18` pt with `isTemplate = true` so macOS automatically handles Retina (`@2x`/`@3x`) rasterization, Light/Dark Mode adaptation, menu bar vibrancy, and inactive display dimming.
  - Preserves the three signature silhouette elements from `macos/AppIcon.iconset/icon_512x512.png`:
    1. Foreground tilted smartphone (`-21°`) with a subtle translucent screen fill and top speaker pill.
    2. Background protection shield peeking out at the bottom-right with a clean knockout gap separating it from the phone.
    3. Angled orbital ring (`38°`) passing behind the upper phone and sweeping in front of the lower phone.
  - **Syncing State**: Breaks the orbital ring into dual directional sync arcs with arrowheads while keeping the core DriodShadow silhouette intact.

## Files Created or Modified
- `macos/DriodShadowMenuBar.swift` (Modified — added `makeStatusBarIcon(syncing:)` and updated `updateStatusBarIcon(syncing:)`)
- `docs/ARCHITECTURE.md` (Modified — documented the custom vector template status bar icon)
- `dev_logs/2026-11-27_macos_statusbar_custom_icon.md` (Created)

## Verification & Testing Results
- `./scripts/build_macos_app.sh --skip-web`: Compiled `DriodShadowMenuBar.swift` and Go server binary into `build/DriodShadow.app` with zero errors or warnings.
- `codesign --verify --deep --strict ./build/DriodShadow.app`: Passed.
- `git status -s`: Confirmed only `macos/DriodShadowMenuBar.swift`, `docs/ARCHITECTURE.md`, and `dev_logs/2026-11-27_macos_statusbar_custom_icon.md` are modified/untracked.
