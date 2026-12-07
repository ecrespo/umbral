# Delta `2026-12-about-and-appinfo`

- **Date:** 2026-12-07
- **Status:** Ratified (Tech Lead explicit approval on 2026-12-07: canonical application metadata, copyright, Apache-2.0 license, developer and contact info across `umbral-desktop` via clickable brand logo, `umbral-tui` via `alt+i`/`/about`, and `umb about [--json]`)
- **Scope:**
  1. **Canonical Metadata Package (`internal/appinfo`, `internal/desktop/about.go`):**
     - Pure stdlib leaf package `internal/appinfo` holding canonical name (`Umbral`), reverse-DNS ID (`io.github.ecrespo.Umbral`), tagline, resolved version/commit (`debug.ReadBuildInfo()` fallback), Go/OS/arch runtime details, copyright (`Copyright © 2026 Ernesto Crespo`), license (`Apache-2.0`), developer (`Ernesto Crespo`), contact (`ecrespo@gmail.com`), repository (`https://github.com/ecrespo/umbral`), and issue tracker URL.
     - Exposed to `cmd/umbral-desktop` via `internal/desktop/about.go` façade so `scripts/desktop_imports.sh` boundaries stay intact.
     - Fixes Flatpak metainfo license discrepancy (`MIT` → `Apache-2.0`).
  2. **Desktop About Dialog on Logo Click (`REQ-DSK-010`):**
     - Makes the Umbral logo and brand label in `StatusBar` clickable (`tappableBrand`).
     - Opens a localized (`en`/`es`) About modal with the 64×64 brand icon, resolved version/commit, copyright, Apache-2.0 license, developer, clickable contact/repository URLs, and a "Copy Version Info" diagnostics button, working 100% offline.
  3. **TUI About Overlay (`REQ-TUI-007`):**
     - Adds `alt+i` and `/about` in `umbral-tui`, rendering an About overlay with the Umbral ASCII threshold arch and canonical metadata from `internal/appinfo`, dismissible via `Esc` or `q`.
  4. **CLI `umb about [--json]` (`REQ-CLI-011`):**
     - Adds `umb about [--json]` printing structured human-readable or JSON metadata without breaking `umb version`'s bare-version output contract.
- **Architecture:** `DD-029` in `specs/technical/umbral-architecture.md`. Zero SQLite schema migrations and zero JSON-RPC wire changes required.
- **Tasks:** `T-ABT-01`, `T-ABT-02` in `specs/tasks/umbral-hardening-tasks.md`.
