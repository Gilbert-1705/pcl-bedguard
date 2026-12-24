# Changelog

All notable changes to this extension. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- 0.1.0, first version (not released yet).
- Checks the bed when a print starts: a few frames from an RTSP stream (ffmpeg)
  or a JPEG snapshot address, compared with a reference picture of the empty
  bed in 12 × 8 cells. The best frame counts.
- `action`: `off`, `warn` (default) or `pause`. A camera error, a missing
  reference, a late start and a check by hand never pause.
- Printer tab "Bed Guard": take and remove the reference, check now, the last
  check with the differing cells marked, and a switch that gives or takes back
  the operator grant the extension needs to pause.
- Settings `region`, `tolerance`, `sensitivity` and `frames`.
- A print start waits until the bed stands for 3 s at the height the
  reference was taken at (within 1 mm, at most 15 minutes), then checks. The
  reference keeps its height; the tab and every check show it.
- `sensitivity` uses a log scale: 50 is about 13 brightness steps per cell,
  measured on a CORE One with a Buddy3D (same sheet 0 %, missing sheet 66 %).
- Texts in English and German.
