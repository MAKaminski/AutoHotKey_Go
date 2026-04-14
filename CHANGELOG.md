# Changelog

All notable changes to this project are documented here.

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Versioning follows [Semantic Versioning](https://semver.org/).

---

## [7.0.0] — Open-Source Rebuild

### Overview

Complete rebuild of the codebase to remove company-specific hardcoding, fix
bugs, address security issues, and prepare the project for open-source
distribution. The application is functionally equivalent to v6 for users who
configure it correctly but is now environment-agnostic.

### Added

- **MIT License** (`LICENSE`) for open-source use.
- **`.gitignore`** — excludes build artifacts, `config.json` (contains
  environment-specific paths), and log files from version control.
- **GitHub Actions CI** (`.github/workflows/build.yml`) — validates the Go
  build on every push and pull request.
- **`config.json` validation at startup** — the app now shows a clear error
  dialog if the config file is missing, malformed, or missing required fields,
  instead of silently misbehaving.
- **Disk logging** — the `error_logging` section of config is now fully
  implemented; all UI messages are written to dated `.log` files, and old logs
  are automatically pruned according to `retention_days`.
- **Phone number sanitization** — digits are extracted from lookup results
  before being passed to the dialer PowerShell script, mitigating command
  injection risk.
- **`sync.Mutex` on frequency log writes** — prevents a race condition where
  two rapid dial clicks could both pass the frequency check before either
  writes its log file.
- **Optional phone-system recency check** (`recent_called_check_exe`) — the
  external EXE is now configurable and skipped when the field is empty, making
  the file-based check the standalone default.
- **Configurable dialer app title** (`dialer_app_title`) for targeting
  different phone platform windows.
- **Configurable account prefix** (`account_prefix`) — previously hardcoded to
  a single specific leading character.
- **Dynamic phone button rendering** — buttons are only shown for field keys
  that are present in `config.json`, so missing CRM fields don't produce dead
  buttons.
- **`CHANGELOG.md`** — this file, for sharing change history with the team.

### Changed

- **Config struct fully expanded** — all previously hardcoded values are now
  loaded from `config.json`:
  - Agent office locations and hour offsets (`locations[]`)
  - CRM systems, window titles, and scrape modes (`systems[]`)
  - Phone field keys (`fields` map)
  - Timezone calling windows (`timezone_call_windows`)
  - Timezone lookup field (`timezone_field`)
  - Dialer call code (`call_code`)
  - Image viewer URL (`image_url`)
  - Repo hold email (`repo_hold_email`)
- **ComboBox bindings fixed** — the Location and System dropdowns now correctly
  update the active values via `OnCurrentIndexChanged`. Previously, changing
  these dropdowns had no effect on program behaviour.
- **Always-on-top applied at startup** — the window is now set always-on-top
  when the app launches (using `Create()` + `Run()` instead of the combined
  `.Run()`). Previously the checkbox was checked but the Win32 call was never
  made.
- **File permissions hardened** — all `os.WriteFile` calls changed from
  `0666` (world-writable) to `0644` (owner read/write, others read-only).
- **Error handling added throughout** — `json.Unmarshal`, `cmd.Run()`,
  `os.WriteFile()`, and `clipboard.ReadAll()` failures are now logged to the
  UI and disk instead of being silently discarded.
- **`go.mod` module name corrected** — changed from `backend-toolbar` to
  `github.com/makaminski/autohotkey_go` to match the repository.
- **`go` directive updated** — changed from `1.26.1` to `1.22` (the minimum
  version that provides all features used and is widely available in CI).
- **`isSafeToCall` signature simplified** — location parameter removed; the
  function now reads `vLocation` directly, consistent with other functions.
- **`scrapeAccount` window title injection hardened** — single quotes in
  `WindowTitle` are now escaped before interpolation into the PowerShell string.
- **README rewritten** — all company-specific references removed; added Build,
  Configuration, Lookup Interface, Scrape Modes, and Extending sections.
- **`config.json.template` rewritten** — now valid, consistently formatted
  JSON with all required and optional fields, generic placeholder values, and
  all six standard US timezone codes in the call window map.

### Removed

- **Hardcoded office location names** (`"Houston"`, `"Phoenix"`, `"Atlanta"`)
  — replaced by the configurable `locations[]` array.
- **Hardcoded timezone code map** — replaced by the configurable
  `timezone_call_windows` map.
- **Hardcoded account-prefix check** (`strings.HasPrefix(acct, "5")`) — now
  the configurable `account_prefix` field (empty = no check).
- **Hardcoded intranet image URL** — now `image_url` in config.
- **Hardcoded repo hold email template** — now `repo_hold_email` in config.
- **Hardcoded CRM field names** (e.g., `fic-time-zone-ind`,
  `FIC-OL-ALPHANUM03`, `USER-ALPHA-30-11`) — now in the `fields` map.
- **Hardcoded call code** (`"013"`) — now `call_code` in config.
- **`hotscripts.ini` feature** — `ensureIniExists()` created the file at
  startup but nothing ever read it; removed to eliminate dead code. Can be
  re-added as a proper custom-script panel in a future version.
- **`statusLabel` global** — declared as `*walk.StatusBarItem` but never
  initialized or used; removed.
- **`main.exe.manifest`** — byte-for-byte duplicate of
  `GenesysToolbar.exe.manifest`; removed.
- **All company-specific references** — internal system names, `\\fifsfiles\`
  UNC paths, and proprietary field names removed from all source files.

### Security

- **PowerShell injection mitigated**: phone numbers are stripped to digits only
  before script interpolation; dialer window title single-quotes are escaped.
- **Log files no longer world-writable**: `0666` → `0644` on all written files.
- **Race condition addressed**: in-process mutex guards the frequency log
  read-check-write sequence.

---

## [6.0.0] — Initial Migration (AutoHotKey → Go)

Original migration from legacy AutoHotKey scripts to a compiled Go application.
Established the core architecture: Win32 UI via `lxn/walk`, clipboard-based
account scraping via PowerShell, file-based frequency logging on a shared drive,
and SendKeys-based dialer integration.
