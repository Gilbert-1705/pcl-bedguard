# Changelog

All notable changes to this extension. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Fixed

- 0.1.5: only the sheet counts, no longer the gantry above it or the waste box in
  front of it, whose contents change with every print: CORE One with the Buddy3D
  camera in its own mount, bed at Z 40, and a reference on which the print along
  the rear edge can be read. Any other reference is compared as before. The tab
  outlines what is compared. References stay valid.
- 0.1.2: the comparison looks at colour. Up to 0.1.1 it compared brightness only
  and did not see a part as bright as the sheet, such as orange on gold.

### Added

- 0.1.8: material check at a print start (setting `material_check`, on by
  default): PETG or flexible filament on the smooth sheet warns or pauses, as
  `action` says. It needs the permission given on the tab, and the new host call
  `core-device.files`.
- The tab says so when pausing is allowed but `action` is `warn`.
- 0.1.7: a thin thread of filament, 3 to 4 pixels wide in the picture, is found
  too, from a length of nearly 3 cm at the front of the sheet.
- 0.1.6: something small on the sheet, such as a strip of filament, fails a check
  on its own. A cell averages over far more than its width and did not see it.
  Looked for in blocks of about 4 mm on the whole visible sheet, under the same
  conditions as "only the sheet counts", when the comparison passes. Filament as
  bright as the sheet around it is not seen. New glue can fail a check once.
- 0.1.4: the purge line of an earlier print, left on the front edge of the sheet,
  fails a check on its own. It is looked for at its fixed place, whatever
  `region` says: CORE One with the Buddy3D camera in its own mount, bed at Z 40.
  White filament on the white print of the sheet is not seen, and very light
  filament can be missed when the line is short (no MMU).
- The tab marks the line, and asks before a picture with one becomes a reference.
- 0.1.3: the type of a Prusa sheet (Smooth PEI, Textured, Satin, PP, PA Nylon)
  is read from the print along its rear edge: CORE One with the Buddy3D camera
  in its own mount, bed at Z 40. New references are named by it; the tab asks
  when the same type looks different. A print that is not fully legible is not
  guessed.
- Sheets can be renamed. A bed that matches a reference is not stored again.
- 0.1.1: several references for each printer (up to 12), each under the name of
  a print sheet. The best match counts, so a sheet that looks different when it
  is turned around no longer fails once both sides were shown.
- Every check names the sheet it recognised, and says so when another one looks
  nearly the same.
- "Move the bed and take a reference" (CORE One): after a confirmation the
  printer homes and lowers the bed to Z 40, the height of the check.
- A false alarm can be kept as another reference with one click.
- The tab marks references taken at a height at which prints are never checked.
- The single reference of 0.1.0 is taken over without a name.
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
