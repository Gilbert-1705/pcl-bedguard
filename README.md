# MMU Spool Lights for Prusa Connect Local

*Deutsche Fassung: [README.de.md](README.de.md)*

An extension for [Prusa Connect Local](https://github.com/prusa3d/prusa-connect), the self-hosted Prusa Connect server. It lights up the spool your MMU3 is printing from: an LED strip in front of the spools shows the slot in use in colour and the other slots in white, and turns green when a print is done. The strip is driven by a [WLED](https://kno.wled.ge/) controller (for example an ESP32). The repository is `pcl-spoolglow`.

Status: **0.2.3**. Built against Prusa Connect Local **v0.1.0-beta.3**. Tested on a CORE One with MMU3 and one WLED controller.

## How it works

1. The extension follows every printer through Prusa Connect Local's event stream. The printer reports which MMU slot is loaded, whether the MMU is changing filament, its state and its chamber light; Prusa Connect Local keeps that in the printer's state.
2. When something changes, the extension sends the new colours to the WLED controller of that printer:
   - the slot in use in `active_color` (or the filament colour the printer reports),
   - the other slots in `idle_color` at `idle_brightness`, dimmed with the chamber light when `follow_chamber` is on,
   - the LEDs between slots off.
3. While the printer reports that the MMU is running a command, the slot that was loaded pulses. Current firmware reports this only while an MMU dialog is open on the printer (for example loading or ejecting from the menu), not for tool changes during a print; there the strip switches straight from the old slot to the new one.
4. After a print has finished, the whole strip shows `finished_color` until the printer leaves that state.
5. Every `refresh` all strips are painted again, so a controller that restarted shows the spools again.

The extension only reads printer state. It never operates a printer.

## Requirements

- Prusa Connect Local v0.1.0-beta.3 or newer.
- A printer with an MMU3 that reports its active slot (tested target: Prusa CORE One with MMU3).
- A WLED controller in the same network as the server, reachable over plain HTTP on port 80.
- An addressable LED strip (SK6812 RGBW recommended, WS281x/SK6812 RGB works with `white: mixed`).

## Setting up WLED

The [hardware guide](docs/hardware.md) walks through all of this step by step. In short:


1. Flash WLED onto the ESP32 (for example with the web installer at install.wled.me) and connect it to your network.
2. **LED Preferences:** LED type and colour order of your strip, the number of LEDs, the data pin, and a current limit that fits your power supply.
3. For RGBW strips set **White management → Auto-calculate white channel to "None"**. In any other mode WLED computes the white channel itself and overwrites the white the extension sends.
4. Keep **one segment (segment 0) that covers the whole strip**. The extension paints LED ranges inside segment 0.
5. Protect the controller: give it a fixed address in your router, set a settings PIN and the OTA lock (Config → Security & Updates) and change the WLED access point password (Config → WiFi Setup). WLED's API has no login; anyone in your network can change the colours.

Parts, sizing, power, wiring, a test before mounting and troubleshooting: see the **[hardware guide](docs/hardware.md)**.

## Installation

From the Prusa Plugin Marketplace under **Settings → Extensions** (it is a community extension: switch on **Show community extensions** under **Marketplace settings** there). Since Prusa Connect Local v0.1.0-beta.3, installing and updating an extension takes the admin role of the organization.

To try a change, build a release folder and install it on the server (needs Go 1.26, Node 22 and pnpm):

```bash
make core       # fetches the Prusa Connect Local source tree into .core and builds its UI libraries
make test
make release    # builds release/spoolglow/ and release/spoolglow-<version>.tar.gz
prusa-connect module add github.com/gilbert-1705/pcl-spoolglow@0.2.3 -from release/spoolglow -approve
```

Releases are built and published by the Prusa Plugin Marketplace builder from a GitHub release tagged `v<version>` (`.github/workflows/release.yml`). Every pull request runs the same builder as a dry run (`.github/workflows/release-check.yml`), which builds and checks everything but uploads nothing. Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## Settings

Setting up takes two steps:

1. **Options** (Settings → Extensions → MMU Spool Lights): the addresses of up to eight WLED controllers and how the strips look.
2. **On each printer** (the printer's Printer tab, card "Spool lights"), the same way a camera is set up on its printer: whether the printer has a strip, on which controller it hangs and how it is cut into slots. The card has:
   - controller, number of LEDs, first LED, gap between slots, slot 1 at the far end;
   - presets for the strips from the hardware guide (42 cm and 52 cm at 144 LEDs/m);
   - a preview of how the strip is cut;
   - test buttons that light one slot for five seconds.

The extension's own page (Settings → Spool lights) gives the steps and an overview of which printer hangs on which controller.

Several printers can share one controller (with different first LEDs), and there is no limit on printers beyond the eight controllers.

### Options

| Option | Default | Meaning |
|---|---|---|
| `controller_1` … `controller_8` | empty | Address of a WLED controller, for example `http://wled-spools.local`. Only `http://` on port 80. Empty leaves it unused. An address that is not usable leaves only this controller out; the settings page and the printer card say why, and the other controllers keep working. |
| `brightness` | 128 | Brightness of the strips, 1–255. |
| `idle_color` | `white` | Colour of the spools not in use: `white` or `#rrggbb`. |
| `idle_brightness` | 40 | How bright the spools not in use are lit, 0 (off) to 255. |
| `white` | `channel` | `channel`: the strip's own white LEDs (RGBW). `mixed`: white from red, green and blue (RGB). |
| `follow_chamber` | true | Dim the spools not in use with the printer's chamber light (CORE One), when the printer reports it. The spool in use stays lit. |
| `active_color` | `#FF6A00` | Colour of the spool in use. It pulses while the printer reports an MMU command. |
| `filament_color` | true | Use the filament colour the printer reports for the slot in use, when it reports one. |
| `finished_color` | `#00CC44` | Colour of the whole strip after a print has finished. `off` keeps the normal view. |
| `refresh` | 30s | How often every strip is painted again (5 s to 10 min). |

The five slots share the LEDs that are left after the gaps as evenly as possible. Example: 59 LEDs without gaps give slots of 12, 12, 12, 12 and 11 LEDs.

The chamber light has no colour Prusa Connect Local reports, only its brightness in percent. `follow_chamber` therefore takes over the brightness; the colour stays `idle_color`.

## Trying it without printing

[docs/demo/spoolglow-demo-mmu3-coreone.gcode](docs/demo/spoolglow-demo-mmu3-coreone.gcode) is a short G-code for a CORE One with MMU3. It changes through all five slots and unloads again, without heating, moving an axis or extruding through the nozzle, so you can watch the strip follow the slots and show the finished colour. Before you start, fill all five slots and unload the nozzle from the printer menu. The file allows cold extrusion (`M302 S0`) for the MMU's short moves and turns the protection back on at the end; if you stop it early, send `M302 S170` or restart the printer. The file explains each step.

## Network and security

- The only connections the extension makes outside Prusa Connect are HTTP requests to the WLED controllers in `controller_1` … `controller_8` (declared under `egress` in `module.yaml`). It sends LED positions, colours and brightness, no print data.
- The printer card and the overview show, change and test only printers you may see in Prusa Connect. They never show the controller addresses.
- Addresses with another scheme, port, a user, a path or a query are refused. Redirects are not followed, proxy settings are ignored, every request times out after 3 seconds.
- Details for reviewers: [docs/security-notes.md](docs/security-notes.md). Reporting vulnerabilities: [SECURITY.md](SECURITY.md).

## Limitations and plans

- Tool changes during a print do not pulse: the printer firmware (checked against Prusa-Firmware-Buddy, December 2026) sends `mmu_command_in_progress` only while an MMU dialog is shown, and it reports the new slot only once the change is done. The target slot is not reported at all. The extension is prepared for both and shows them once the printer reports them.
- At most eight controllers, because every controller address is declared as its own egress entry. One controller can serve several printers.
- Planned: filament data from Spoolman.

## Licence

MIT, see [LICENSE](LICENSE).
