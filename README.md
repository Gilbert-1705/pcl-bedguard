# Bed Guard for Prusa Connect Local

[Deutsch](README.de.md)

Bed Guard checks the print bed with your camera when a print starts. When the
print sheet is missing or something is still lying on it, it warns you on the
printer's page or pauses the print.

**Status:** early, version 0.1.11. Thresholds are tested with synthetic
pictures and a few real ones from one CORE One. Bed Guard is an extra check and no guarantee: do not rely on it
to start prints unattended.

Built on [Prusa Connect Local](https://github.com/prusa3d/prusa-connect) by
Prusa Research a.s.

## How it works

1. On the printer's **Bed Guard** tab you take **reference pictures** of the
   empty bed, one or more for each print sheet, each under the sheet's name.
   The same sheet can look different when it is turned around, for example
   because of glue: that is another picture under the same name.
2. When a print starts (also one started on the printer's own screen), Bed Guard
   waits until the bed stands still at the height a reference was taken at (the
   printer reports it). A Prusa CORE One waits at Z 40 while the bed heats up.
   Then it reads a few frames from the camera, half a second apart. If the bed
   does not reach that height, or the print ends first, nothing is checked.
3. It compares the bed region of each frame with every reference taken at that
   height: both are scaled down to a small colour picture, the brightness is
   matched (at most by a factor of 2, so a missing sheet is not "corrected
   away"), and the bed is cut into 12 × 8 cells. The best match counts, so a
   head that crosses one frame does not fail the check. It also **names the
   sheet** that is on the bed, and says so when two sheets look alike.
   On a CORE One with the Buddy3D camera in its own mount and the bed at Z 40,
   only what lies on the **sheet** counts, not the gantry above it or the waste
   box in front of it. For that, the print along the rear edge of the sheet has
   to be readable in the reference; otherwise the whole `region` is compared.
   The tab outlines what counts. `region` still applies on top.
4. On a CORE One with the Buddy3D camera in its own mount it also looks for the
   **purge line** of an earlier print, at its fixed place along the front edge
   of the sheet, whatever `region` says. The cells are too coarse for it.
   Dark and coloured filament stands out clearly. White filament is not seen,
   very light filament can be missed when the line is short (no MMU).
   If the comparison passes and only the sheet was compared (see 3), it also
   looks for **small things** on the sheet, whatever `region` says: a strip or
   scrap of filament, and thin threads from a length of nearly 3 cm at the front
   and more at the rear. Anything as bright as the sheet around it is not seen,
   nor crumbs, nor what lies under the gantry. New glue can be
   reported once; keep the picture as a reference then.
5. At a print start it also looks whether the **material can damage the sheet**
   (setting `material_check`, on by default): PETG or flexible filament on the
   smooth sheet. The sheet is known from its print or the matching reference, the
   material from the print file. Glue cannot be seen: if there is some, go on
   with the print. When a file names different materials for several tools, the
   tab only tells. An unknown sheet or material is reported as not checked.
6. If more of the bed differs from every reference than the tolerance allows, a purge line or something small is found, or the material can damage the sheet, Bed Guard **warns**
   (default) or **pauses** the print. A printer that does not take the pause yet,
   for example because of a question on its display, is asked again for up to
   15 minutes.

Prusa Connect Local has no way for an extension to hold a print before it
starts, so the check runs right after the start, usually while the printer
heats up.

## Requirements

- Prusa Connect Local 0.1.0-beta.3 or later.
- A camera that sees the bed: an RTSP stream (for example the Prusa Buddy3D) or
  an HTTP address that answers one JPEG.
- For RTSP: **ffmpeg** on the server where Prusa Connect Local runs. It is not
  part of Prusa Connect Local. On Debian or Ubuntu: `apt install ffmpeg`. In the
  official Docker image, build your own image with ffmpeg added. If ffmpeg is
  elsewhere, set the setting `ffmpeg` to its full path. The tab tells you when
  ffmpeg is missing.

## Setup

1. Install the extension and approve its permissions (`observe`, `operate`; see
   below), the camera connection and the data folder.
2. Settings → Extensions → Bed Guard:
   - `camera_url`, and `camera_username` / `camera_password` if needed. Use a
     camera account that can only view the stream. Do not put credentials into
     the address itself.
   - `printer`: name or ID of the printer the camera looks at (empty with a
     single printer).
3. On the printer's **Bed Guard** tab: put the sheet on, clear the plate. On a CORE One press **Move the bed and take a reference**:
   after you confirm that the plate is clear, the printer homes and lowers the
   bed to Z 40. On other printers move the bed to the height where it waits
   after a print starts, then **Take reference**. Repeat for every sheet, up to
   12 pictures.

   **Names:** with the Buddy3D camera in its own mount on a CORE One, Bed Guard
   reads which Prusa sheet it is (Smooth PEI, Textured, Satin, PP, PA Nylon)
   from the print along its rear edge and names it. When a sheet of that type
   is there already and this one looks different, it asks: the same sheet
   turned around, or a new one ("Textured 2"). A worn print, the HighTemp and
   Decor sheets, sheets of other makers and other printers get "Sheet 1",
   "Sheet 2" or the name you type. Sheets can be renamed. **Check now** compares at once and never pauses.

   A failed check that was a false alarm can be kept as another reference with
   one click. Look at the picture first: what you accept passes from then on.
4. Narrow `region` to the bed if the picture shows more than the bed, then
   take the reference again.
5. To pause on a failed check: set `action` to `pause`, and on the tab
   **Allow the extension to pause this printer** (only a person who administers
   the printer can).

## Settings

Settings → Extensions → Bed Guard → **Options** offers choices for `action`,
`printer`, `material_check`, `tolerance`, `sensitivity` and `frames`. The tab
**Settings** beside it holds every setting as text.

| Key | Default | Meaning |
|---|---|---|
| `camera_url` | empty | `rtsp://…`, `rtsps://…`, `http://…` or `https://…` on port 554, 8554, 322, 80, 8080 or 443. Empty checks nothing. |
| `camera_username`, `camera_password` | empty | Camera credentials, if needed. |
| `printer` | empty | Name or ID of the printer the camera looks at. An exact ID comes before names; of two printers with the same name none is chosen, and nothing is checked. |
| `action` | `warn` | `off`, `warn` or `pause`. |
| `material_check` | `true` | Also check at a print start whether the material can damage the sheet. Needs the permission given on the tab. |
| `region` | `0,0,100,100` | Bed region in percent of the picture: left, top, width, height. |
| `tolerance` | `2` | Share of the bed (percent of the cells) that may differ. One cell is about 1 %. |
| `sensitivity` | `50` | 1 (only large changes count) to 100 (small changes count too). 50 is a mean difference of about 13 brightness steps per cell. |
| `frames` | `4` | Frames compared at a print start (1 to 10). |
| `ffmpeg` | `ffmpeg` | Name or path of ffmpeg. |

## Permissions

- **observe:** follow print starts and read the printers.
- **operate:** only as a ceiling. The install gives it on no printer. The tab's
  switch writes the `operator` grant for this extension on one printer. That
  grant would allow every printer command; Bed Guard sends only `pause_print` and,
  for the material check, asks about the print file.

Details for operators and reviewers: [docs/security-notes.md](docs/security-notes.md).

## Build

Needs Go 1.26, Node 22, pnpm 11, git.

```sh
make core      # fetches Prusa Connect Local (pinned commit) into .core
make test      # go vet and tests
make check     # type check of the browser part
make release   # release/bedguard/ and release/bedguard-<version>.tar.gz
```

Install from a release folder:

```sh
prusa-connect module add github.com/gilbert-1705/pcl-bedguard@0.1.11 -from release/bedguard -approve
```

## License

MIT, see [LICENSE](LICENSE).
