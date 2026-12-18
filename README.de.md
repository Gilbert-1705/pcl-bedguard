# MMU Spool Lights für Prusa Connect Local

*English version: [README.md](README.md)*

Eine Erweiterung für [Prusa Connect Local](https://github.com/prusa3d/prusa-connect), den selbst betriebenen Prusa-Connect-Server. Sie zeigt an, von welcher Spule die MMU3 gerade druckt: Ein LED-Streifen vor den Spulen leuchtet am aktiven Slot farbig, an den übrigen Slots weiß und wird grün, wenn ein Druck fertig ist. Den Streifen steuert ein [WLED](https://kno.wled.ge/)-Controller (zum Beispiel ein ESP32). Das Repository heißt `pcl-spoolglow`.

Stand: **0.2.3**. Gebaut gegen Prusa Connect Local **v0.1.0-beta.3**. Getestet an einem CORE One mit MMU3 und einem WLED-Controller.

## Funktionsweise

1. Die Erweiterung folgt allen Druckern über den Ereignisstrom von Prusa Connect Local. Der Drucker meldet, welcher MMU-Slot geladen ist, ob die MMU gerade Filament wechselt, seinen Zustand und seine Kammerbeleuchtung; Prusa Connect Local hält das im Zustand des Druckers.
2. Ändert sich etwas, schickt die Erweiterung die neuen Farben an den WLED-Controller des Druckers:
   - aktiver Slot in `active_color` (oder in der Filamentfarbe, die der Drucker meldet),
   - übrige Slots in `idle_color` mit Stärke `idle_brightness`, bei eingeschaltetem `follow_chamber` mit der Kammerbeleuchtung gedimmt,
   - LEDs zwischen den Slots aus.
3. Solange der Drucker meldet, dass die MMU einen Befehl ausführt, pulsiert der bisher geladene Slot. Die aktuelle Firmware meldet das nur, solange am Drucker ein MMU-Dialog offen ist (zum Beispiel Laden oder Auswerfen über das Menü), nicht bei Werkzeugwechseln im Druck; dort springt der Streifen direkt vom alten auf den neuen Slot.
4. Nach einem fertigen Druck leuchtet der ganze Streifen in `finished_color`, bis der Drucker diesen Zustand verlässt.
5. Alle `refresh` werden alle Streifen neu gesetzt, damit ein neu gestarteter Controller wieder die Spulen zeigt.

Die Erweiterung liest nur den Druckerzustand. Sie steuert keinen Drucker.

## Voraussetzungen

- Prusa Connect Local v0.1.0-beta.3 oder neuer.
- Ein Drucker mit MMU3, der seinen aktiven Slot meldet (Ziel: Prusa CORE One mit MMU3).
- Ein WLED-Controller im selben Netz wie der Server, erreichbar per HTTP auf Port 80.
- Ein adressierbarer LED-Streifen (empfohlen SK6812 RGBW; WS281x/SK6812 RGB geht mit `white: mixed`).

## WLED einrichten

Die [Hardware-Anleitung](docs/hardware.de.md) führt Schritt für Schritt durch alles. Kurz:


1. WLED auf den ESP32 flashen (zum Beispiel mit dem Web-Installer unter install.wled.me) und ins Netz bringen.
2. **LED Preferences:** LED-Typ und Farbreihenfolge des Streifens, Anzahl der LEDs, Datenpin und eine Strombegrenzung passend zum Netzteil.
3. Bei RGBW-Streifen **White management → Auto-calculate white channel auf „None“** stellen. In jedem anderen Modus berechnet WLED den Weiß-Kanal selbst und überschreibt das Weiß, das die Erweiterung schickt.
4. **Ein Segment (Segment 0) über den ganzen Streifen** behalten. Die Erweiterung setzt LED-Bereiche innerhalb von Segment 0.
5. Controller absichern: feste Adresse im Router, Einstellungs-PIN und OTA-Sperre (Config → Security & Updates), eigenes Passwort für den WLED-Hotspot (Config → WiFi Setup). Die WLED-API hat keine Anmeldung; jeder im Netz kann die Farben ändern.

Teile, Bemessung, Strom, Verkabelung, Test vor der Montage und Fehlersuche: siehe **[Hardware-Anleitung](docs/hardware.de.md)**.

## Installation

Über den Prusa Plugin Marketplace unter **Settings → Extensions** (sie ist eine Community-Erweiterung: dort unter **Marketplace settings** den Schalter **Show community extensions** einschalten). Seit Prusa Connect Local v0.1.0-beta.3 braucht das Installieren und Aktualisieren einer Erweiterung die Admin-Rolle der Organisation.

Um eine Änderung auszuprobieren, einen Release-Ordner bauen und auf dem Server installieren (braucht Go 1.26, Node 22 und pnpm):

```bash
make core       # holt den Quellbaum von Prusa Connect Local nach .core und baut dessen UI-Bibliotheken
make test
make release    # baut release/spoolglow/ und release/spoolglow-<version>.tar.gz
prusa-connect module add github.com/gilbert-1705/pcl-spoolglow@0.2.3 -from release/spoolglow -approve
```

Releases baut und veröffentlicht der Builder des Prusa Plugin Marketplace aus einem GitHub-Release mit dem Tag `v<version>` (`.github/workflows/release.yml`). Jeder Pull Request lässt denselben Builder als Probelauf laufen (`.github/workflows/release-check.yml`): Er baut und prüft alles, lädt aber nichts hoch. Änderungen stehen im [CHANGELOG.md](CHANGELOG.md).

## Einstellungen

Die Einrichtung hat zwei Schritte:

1. **Optionen** (Einstellungen → Erweiterungen → MMU Spool Lights): die Adressen von bis zu acht WLED-Controllern und wie die Streifen aussehen.
2. **Am Drucker** (Reiter „Printer“ des Druckers, Karte „Spool lights“), so wie eine Kamera an ihrem Drucker eingerichtet wird: ob der Drucker einen Streifen hat, an welchem Controller er hängt und wie er in Slots geteilt wird. Die Karte hat:
   - Controller, Anzahl LEDs, erste LED, Lücke zwischen den Slots, Slot 1 am fernen Ende;
   - Vorlagen für die Streifen aus der Hardware-Anleitung (42 cm und 52 cm bei 144 LEDs/m);
   - einer Vorschau, wie der Streifen geteilt wird;
   - Testknöpfen, die einen Slot fünf Sekunden leuchten lassen.

Die eigene Seite der Erweiterung (Einstellungen → Spool lights) nennt die Schritte und zeigt, welcher Drucker an welchem Controller hängt.

Mehrere Drucker können sich einen Controller teilen (mit unterschiedlicher erster LED). Über die acht Controller hinaus gibt es keine Grenze für Drucker.

Ist eine Controller-Adresse nicht verwendbar (zum Beispiel `https://` oder ein anderer Port als 80), bleibt nur dieser Controller außen vor: Seine Streifen bleiben dunkel, die anderen Controller arbeiten weiter. Die Seite der Erweiterung und die Karte am Drucker sagen, was an der Adresse nicht stimmt und welche Option zu korrigieren ist.

Die Beschreibungen der Optionen in Prusa Connect sind englisch; die Bedeutung steht in der Tabelle der [englischen README](README.md#options). Die Kammerbeleuchtung meldet Prusa Connect Local nur als Helligkeit in Prozent, ohne Farbe. `follow_chamber` übernimmt deshalb die Helligkeit; die Farbe bleibt `idle_color`.

Die fünf Slots teilen sich die LEDs, die nach den Lücken übrig bleiben, so gleichmäßig wie möglich. Beispiel: 59 LEDs ohne Lücken ergeben Slots mit 12, 12, 12, 12 und 11 LEDs.

## Ohne Druck ausprobieren

[docs/demo/spoolglow-demo-mmu3-coreone.gcode](docs/demo/spoolglow-demo-mmu3-coreone.gcode) ist ein kurzer G-Code für einen CORE One mit MMU3. Er wechselt durch alle fünf Slots und entlädt wieder, ohne zu heizen, eine Achse zu bewegen oder durch die Düse zu extrudieren. So sieht man, wie der Streifen den Slots folgt und am Ende die Fertig-Farbe zeigt. Vorher alle fünf Slots bestücken und die Düse über das Druckermenü entladen. Die Datei erlaubt für die kurzen Bewegungen der MMU kaltes Extrudieren (`M302 S0`) und schaltet den Schutz am Ende wieder ein; wer sie vorher abbricht, sendet `M302 S170` oder startet den Drucker neu. Die Datei erklärt jeden Schritt (auf Englisch).

## Netz und Sicherheit

- Die einzigen Verbindungen außerhalb von Prusa Connect sind HTTP-Anfragen an die WLED-Controller aus `controller_1` … `controller_8` (in `module.yaml` unter `egress` angegeben). Gesendet werden LED-Positionen, Farben und Helligkeit, keine Druckdaten.
- Die Karte am Drucker und die Übersicht zeigen, ändern und testen nur Drucker, die du in Prusa Connect sehen darfst. Die Controller-Adressen zeigen sie nie.
- Adressen mit anderem Schema, Port, Benutzer, Pfad oder Query werden abgelehnt. Weiterleitungen werden nicht verfolgt, Proxy-Einstellungen ignoriert, jede Anfrage bricht nach 3 Sekunden ab.
- Details für Prüfer: [docs/security-notes.md](docs/security-notes.md). Schwachstellen melden: [SECURITY.md](SECURITY.md).

## Grenzen und Pläne

- Werkzeugwechsel im Druck pulsieren nicht: Die Drucker-Firmware (geprüft an Prusa-Firmware-Buddy, Dezember 2026) schickt `mmu_command_in_progress` nur, solange ein MMU-Dialog angezeigt wird, und meldet den neuen Slot erst, wenn der Wechsel fertig ist. Den Ziel-Slot meldet sie gar nicht. Die Erweiterung ist auf beides vorbereitet und zeigt es, sobald der Drucker es meldet.
- Höchstens acht Controller, weil jede Controller-Adresse als eigener Egress-Eintrag angegeben ist. Ein Controller kann mehrere Drucker bedienen.
- Geplant: Filamentdaten aus Spoolman.

## Lizenz

MIT, siehe [LICENSE](LICENSE).
