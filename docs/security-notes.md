# Security notes

For operators and reviewers: what this extension runs, where it connects, what
it reads and writes, and why. The line numbers move; search for the names.

## What it may do

`module.yaml` lists the permissions `observe` and `operate`.

- **observe:** follow the starts of prints (`device.job.started`) and read the
  printer list, to find the printer the camera looks at.
- **operate:** the ceiling for pausing a print as the extension itself. The
  install gives it on no printer. A person who administers a printer gives it
  from the Bed Guard tab ("Allow the extension to pause this printer"), which
  writes one grant: `operator` on that printer for this instance
  (`ui/src/grants.ts`, the same way as the core's simple-queue extension). The
  tab says that the grant allows every printer command and offers to take it
  back. The process sends one command: `core.command.pause_print`
  (`guard.go`, `verbPause`), only after a failed check at a print start, and
  only when the setting `action` is `pause`. A printer takes a pause only while
  it says `PRINTING`, so a refused one is tried again (`guard.pause`): first at
  once, then every 2 seconds while the printer prints, for at most 15 minutes. It ends
  when the print is paused by anybody or over, when the permission is missing,
  and when another print starts.
- **The Options page** (`ui/src/instance.ts`) reads this extension's own instance
  and writes its configuration through the core's `put-resource`, from the
  browser, under the name and the rights of the person on the page. The process
  has no part in it and needs no permission. The core refuses a person who may
  not configure extensions (403) and a write on top of another change (412,
  `If-Match`). Only the settings that were changed are replaced; everything else
  goes back as it was read. The camera password never reaches the browser: the
  core sends a marker for it and keeps the stored one when that comes back.
- **Asking about the print file** (`material.go`, setting `material_check`): at a
  print start, and only when a sheet with a rule is on the bed, the process asks
  the printer about the file of that print (`device.files`, one path, the one the
  start named). The core takes `operate` for it, because it puts a question on
  the printer's line. Used are the name and the material the slicer wrote. No
  file content is read. The materials are shown to whoever may observe the
  printer, on the tab and in `GET /status`.
- **Never paused:** a camera that does not answer, a picture that cannot be
  compared, a missing reference, a check by hand (`POST /test`), a print
  start that arrives more than two minutes late, and a print whose bed does
  not reach the height of a reference within 15 minutes or that ends first.
- **Bed height:** the process reads the printer's `/axis/z` with `observe`
  (`height.go`), once a second while a print start waits, and stores the
  height of every reference in `references.json` (mode 0600).
- **Moving the bed (CORE One only):** the tab can home the printer and lower the
  bed before a reference is taken (`ui/src/position.ts`). The commands go from
  the browser through the core's own API, under the name and the rights of the
  person on the page; the process sends none of them and the extension needs no
  further permission. A dialog asks first whether the plate is clear. Two verbs
  are sent: `core.command.home`, then `core.command.move_z` with a distance
  above 0 and at most 40 mm, which moves the bed away from the nozzle. Nothing
  is sent unless the printer rests, and the drive ends when the state changes to
  anything but rest or `BUSY`, or when the page is left. A home command already
  sent runs to its end.

### Who sets the limits

- **Who gives the right to operate:** only a person with `administer` on that
  printer, for one printer at a time, on the tab. The core decides and stores
  it; the same switch takes it back, as does the core's own page for grants.
- **What the right would allow:** every command to that printer. The core has no
  narrower grant. That only `pause_print` is sent, and only the file of the
  print that started is asked for, is a limit of this extension's code
  (`guard.go`, `material.go`), not one the core enforces. The tab says so
  before the switch is used.
- **What happens without it:** the check runs and warns; pausing is refused by
  the core and the material check says it may not ask.
- **Whose rights a check at a print start uses:** those of this instance. No
  person is involved, and it acts only on the one printer of the setting
  `printer`.
- **No other access:** the process holds no token for Prusa Connect Local and
  calls it only through the host connection the core opened.

## Network: only the camera

One egress entry: the host in the setting `camera_url`, from the process, on
ports 554, 8554, 322, 80, 8080 and 443.

- **Why:** at a print start, and when a person takes a reference or checks by
  hand, the extension reads a few frames (default 4) from the camera that looks
  at the bed. RTSP (`rtsp://`, `rtsps://`) is a live stream, HTTP(S) a snapshot
  address that answers one JPEG.
- **What is sent:** the RTSP or HTTP request, with the camera username and
  password when they are set. No print data, nothing from Prusa Connect.
- **Enforced, not only declared** (`camera.go`, `checkCameraURL`): the settings
  are refused unless `camera_url` has one of the four schemes, a host and a
  port from exactly the declared list. `TestTheDeclaredCameraPortsAreTheEnforcedOnes`
  keeps `module.yaml` and the code in step.
- **Redirects:** the snapshot client (`cameraClient`) follows a redirect only to
  the same scheme, host and port, at most twice.
- **RTSP:** ffmpeg is started with `-rtsp_transport tcp` and
  `-protocol_whitelist rtsp,rtp,tcp,udp,tls` (`grab.go`, `grabArgs`).
- **RTSP redirects (known limit):** ffmpeg's RTSP client follows a 3xx answer of
  the camera, and ffmpeg has no option to turn that off. The whitelist keeps
  such a redirect on RTSP, but not on the host in `camera_url`, and the
  credentials may go along. Only the camera itself can send such an answer; use
  a camera account that can only view the stream.

There is no other connection: no update check, no telemetry, no third-party
service.

## The ffmpeg child process

| Where | What | Input | Output |
|---|---|---|---|
| `grab.go`, `ffmpegCamera.grab` | reads up to 10 frames, two a second, and stops | `camera_url` | JPEGs on stdout |
| `ffmpegcheck.go`, `checkFFmpeg` | `ffmpeg -hide_banner -version`, to show a missing ffmpeg on the tab | none | first line |

- **No shell.** `exec.CommandContext(path, args...)` only.
- **Fixed arguments.** The only value from settings besides the address is the
  number of frames, an integer checked to be 1 to 10.
- **The address cannot become an option:** it is checked to start with one of
  the four schemes, so it never starts with `-`.
- **The program** comes from the admin-only setting `ffmpeg`; `checkFFmpeg`
  resolves it with `exec.LookPath`.
- **Bounded:** each grab ends after 20 seconds (`grabTimeout`); a JPEG is at
  most 16 MiB, a picture at most 8192 × 8192 pixels before it is decoded.

## Logs and messages

ffmpeg and the HTTP client repeat the address they were given in their errors.
Every line is passed through `redact.go` before it reaches the log: of an
address only scheme and host stay, so a key in its path or query is gone as
well. The tab and `GET /status` get a plain reason without the address
(`grab.go`, `plainProblem`), because everybody who may observe the printer
reads it. The process logs the device id and the share of the bed that
differed, never the credentials.

## Data it keeps

In its own data directory, per printer: up to 12 `reference-<id>.jpg` (taken or
accepted by a person who may operate the printer), `references.json` with the
sheet name, type, height and time of each, `last.jpg` (the frame of the last
check) and `next.jpg` (the last picture taken for a reference), each written atomically with mode 0600 into a folder named after the checked
device id (`store.go`, pattern `^[A-Za-z0-9_-]{1,128}$`; reference ids are random and
match `^[0-9a-f]{8}$`, sheet names never become part of a path). The pictures show the
print bed and whatever else the camera sees.

## Routes

The host takes `view_resource` on the instance before a GET and
`operate_resource` before anything else. On top of that, every route takes a
`device` and asks the host about the person on the page (`access.go`):

| Route | Needs on the printer |
|---|---|
| `GET /status`, `GET /picture` | observe |
| `POST /look`, `POST /reference`, `DELETE /reference`, `POST /rename`, `POST /test` | operate |

`GET /picture` answers only files that start like a JPEG, as `image/jpeg` with
`nosniff`. `POST /reference` and `POST /test` read the camera only for the
printer it looks at (setting `printer`), otherwise 409. `POST /reference` with
`check` keeps the picture of the last look or check without reading the camera;
it needs its time, so a newer frame is never accepted unseen.

## Known limits

- **The print names a sheet, it does not clear the bed.** The type read from the
  sheet (`label.go`) is shown and used for names only. Whether a check passes
  is decided by the comparison with the references alone.
- **Only the sheet counts** (`sheet.go`), on a CORE One with the bed at Z 40:
  what lies under the gantry, beside the sheet or on the outermost edge of it is
  not looked at. The outline was measured on one CORE One. It is used only for a
  reference whose print could be read at its fixed place, and never when
  `region` shows next to nothing of the sheet; otherwise the whole region is
  compared.
- **Purge line** (`purge.go`): looked for only on a 16:9 picture with the bed at
  Z 40, at a place measured on one CORE One. Tested with one real line (dark
  filament); other colours were painted into real pictures. White filament is
  not seen. A reference that shows a line hides it from then on; the tab asks
  before it keeps one.
- **Small things** (`scrap.go`): looked for only where the sheet counts alone,
  and only when the comparison passes. Tested with real dark filament (a strip
  and two thin threads, front and rear); other colours and places were painted
  into real pictures. Not seen: crumbs, threads shorter than about 60 pixels,
  light grey on the brightly lit front, the thinnest dark threads on the dim
  rear in part, and anything under the gantry.
- **Material check** (`material.go`): one rule so far, PETG and flexible filament
  on the smooth sheet, as Prusa warns. Glue cannot be seen, so a person decides.
  A file names a material for every tool, not the one that is printed: with
  different ones the tab only tells and nothing is paused. A sheet whose print
  cannot be read, and that matches no reference that shows it, is not checked.
  The smooth sheet was read and reported on one real printer; the other rules
  were tested with drawn pictures. After a pause nothing is
  checked again when the print goes on.
- **Same colour as the sheet.** A part in the colour and brightness of the
  sheet is seen only by its edges and shadow, and can be missed.
- **More references accept more.** A bed passes when it matches any reference at
  that height. A person who accepts a picture with something on the plate makes
  that state pass; the tab shows every reference and can remove it.
- **Not a guarantee.** A picture comparison can miss a thin part or a
  transparent film, and can fail on a changed camera position or light. Bed
  Guard is an extra check, not a reason to start prints unattended.
- **Checked after the start.** Prusa Connect Local has no way for an extension
  to hold a print before it starts. The check runs when the start is reported,
  usually while the printer heats up.
- **Camera password on the command line:** ffmpeg takes RTSP credentials only
  in the address, so they are visible to processes of the same user on the
  same machine while a grab runs (a few seconds).
