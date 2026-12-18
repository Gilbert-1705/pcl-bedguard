# Changelog

All notable changes to this project are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.3] - 2026-12-18

### Fixed
- One unusable controller address no longer stops the whole extension. Only that controller is left out: its strips stay dark, the other controllers keep working, and saving strips on them still works. Before, a single typo in `controller_1` … `controller_8` kept the extension from starting at all.

### Added
- `GET /setup` lists such controllers under `refused`, with a short reason (for example `scheme` or `port`) and never the address. The settings page and the printer card show what is wrong and which option to fix; a strip on such a controller says why it stays dark.
- The extension logs one warning per unusable controller at start, with the option name and the reason, not the address.

## [0.2.2] - 2026-12-18

The first stable release. No new features; it updates the toolchain and build tools behind 0.2.1, which Prusa approved in the beta channel.

### Security
- Go 1.26.12 (was 1.26.11). It fixes GO-2026-7049, GO-2026-7051 and GO-2026-7052 in `net/http`, which `govulncheck` reported as reachable, and GO-2026-7037/GO-2026-7039.
- Vite 8.3.8 (was 8.3.4), with the fix for GHSA-p4f5-76q4-ffq7 in the dev server. Vite only builds the settings page; the dev server is not part of the extension.
- `minimatch` 11 through a pnpm override (GHSA-g3hv-75wg-m249, GHSA-c859-jr93-m5j4). It is pulled in by the lint tooling only and is not part of the extension.

### Changed
- README: installation from the Plugin Marketplace (community extensions), and what the demo G-code does with cold extrusion.

## [0.2.1] - 2026-12-07

Fixes from the Plugin Marketplace review of 0.2.0.

### Fixed
- `DELETE /orphans` refuses a request that names no person (403). Before, such a request could remove the strips of removed printers from `printers.json`.
- The gap between slots is bounded to 0 … 1000 LEDs. A very large gap overflowed the sum of the gaps, passed the check and gave LED ranges outside the printer's strip.

## [0.2.0] - 2026-12-06

First public release.

### Added
- A "Spool lights" card on each printer's Printer tab that assigns the printer to a controller and cuts its strip into slots, with presets, a preview of the cut and a test button per slot, and an overview with the setup steps on the extension's settings page. Both show and change only printers the person may observe.
- Up to eight controllers (`controller_1` … `controller_8`); any number of printers, several on one controller. The strips are kept in `printers.json` in the module's data directory.
- While the printer reports an MMU command, the slot that was loaded pulses. A hook is ready for the target slot once the printer reports it.
- After a finished print the whole strip shows `finished_color` until the printer leaves that state (`off` turns it off).
- Publishing through the Prusa Plugin Marketplace builder (`release.yml`, pinned to v1.0.2) and a dry run of the builder on every pull request (`release-check.yml`).
- A demo G-code for a CORE One with MMU3 (`docs/demo/`) that changes through all slots without heating or extruding, to try the strip without printing.
- `idle_color` (white or a colour) and `idle_brightness`; with `follow_chamber` the idle slots dim with the CORE One's chamber light.

### Fixed (review of 6 December 2026)
- A strip whose controller option was emptied no longer blocks saving for everyone (SG-01). Strips of printers removed from Prusa Connect are counted on the overview and can be removed there.
- A controller that does not answer no longer holds up other strips, the settings page or the printer card: colours are sent outside the painter's lock, one sender per strip (SG-02).
- Several printers on one controller no longer send at the same time; each controller gets one request at a time, in order (R-01).
- A strip that is moved to another controller or cut shorter switches its old LEDs off (R-02).
- The security notes say what the 422 answer reveals about strips a person cannot see (SG-03).
- Routes with a body take only `application/json` (SG-04).

### Known limitations
- Tool changes during a print do not pulse. The printer firmware sends `mmu_command_in_progress` only while an MMU dialog is shown on the printer (for example loading from the menu), and it reports the new slot only once the change is done, so the strip switches straight from the old slot to the new one.

### Changed
- The option texts for `idle_color`, `active_color` and `finished_color` are quoted, so Prusa Connect Local no longer cuts them off at `#`.
- The per-printer options `printer_<n>`, `printer_<n>_wled`, `_leds`, `_first`, `_gap` and `_reverse` are replaced by the controller options and the card on each printer. `idle_white` is now `idle_brightness`.

### Added in 0.1.0
- Hardware guide (English and German): parts, sizing the strip, power, wiring, WLED setup, a test before mounting, mounting and troubleshooting.
- First version (0.1.0, not released): follows every printer's MMU through Prusa Connect Local's event stream and paints the slot in use on an LED strip through a WLED controller; the other slots are lit white.
- Up to four printers (0.1.0), each with its own controller address, LED count, first LED, gap between slots and direction. Two printers can share one controller.
- Filament colour reported by the printer as the colour of the active slot (optional), RGBW and RGB strips, periodic refresh for controllers that restarted.
