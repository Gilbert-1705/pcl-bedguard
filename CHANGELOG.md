# Changelog

All notable changes to this extension. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), versions follow
[Semantic Versioning](https://semver.org/).

## [0.1.11] - 2026-12-28

- An exact printer ID in the setting `printer` now comes before names. Before, a
  second printer named like that ID stopped the check: no print was checked or
  paused. The page "Options" follows the same rule.
- When two printers have the name in the setting, the log says so instead of "no
  printer is called".

## [0.1.10] - 2026-12-24

First release.

- Checks the bed with the camera when a print starts: a few frames from an RTSP
  stream (ffmpeg) or a JPEG snapshot address, compared with reference pictures
  of the empty bed. It waits until the bed stands at the height a reference was
  taken at. The best frame and the best reference count.
- A failed check warns (default) or pauses the print, as `action` says. Pausing
  needs a permission that a person who administers the printer gives on the tab.
  When the printer does not take the pause yet, it is tried again for up to 15
  minutes. A camera error, a missing reference, a late start and a check by hand
  never pause.
- Printer tab "Bed Guard": up to 12 references for each printer, each under the
  name of a print sheet, check now, the last check with what differed marked,
  and one click to keep a false alarm as another reference.
- CORE One: moves the bed to the height of the check before a reference is taken,
  after a confirmation.
- CORE One with the Buddy3D camera in its own mount: reads the type of a Prusa
  sheet from the print along its rear edge, compares only the sheet, and finds
  the purge line of an earlier print, scraps and thin threads of filament.
- Material check (`material_check`, on by default): PETG or flexible filament on
  the smooth sheet, which can damage it.
- Page "Options" beside the settings of the extension, with choices, a switch and
  sliders for the settings that take only some values.
- Texts in English and German.

What it does not see is listed in the README and in `docs/security-notes.md`.
