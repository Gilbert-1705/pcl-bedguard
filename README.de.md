# Bed Guard für Prusa Connect Local

[English](README.md) (maßgeblich)

Bed Guard prüft beim Druckstart mit deiner Kamera das Druckbett. Fehlt das
Druckblech oder liegt noch etwas darauf, warnt es auf der Seite des Druckers
oder pausiert den Druck.

**Stand:** früh (0.1.0, nicht veröffentlicht). Die Schwellwerte sind nur mit
erzeugten Bildern geprüft. Bed Guard ist eine zusätzliche Prüfung und keine
Garantie: Verlass dich nicht darauf, um Drucke unbeaufsichtigt zu starten.

Gebaut auf [Prusa Connect Local](https://github.com/prusa3d/prusa-connect) von
Prusa Research a.s.

## So funktioniert es

1. Du nimmst im Tab **Bed Guard** des Druckers ein **Referenzbild** auf: leeres
   Bett mit Blech.
2. Startet ein Druck (auch am Display des Druckers), wartet Bed Guard, bis das
   Bett auf der Höhe der Referenz still steht (der Drucker meldet sie). Beim
   Prusa CORE One wartet das Bett beim Aufheizen minutenlang auf Z 40, der Kopf
   ist geparkt: dort die Referenz aufnehmen. Dann liest Bed Guard einige Bilder
   im Abstand von einer halben Sekunde. Erreicht das Bett die Höhe nicht oder
   endet der Druck vorher, wird nichts geprüft.
3. Der Bettbereich jedes Bildes wird mit der Referenz verglichen: beide werden
   auf ein kleines Graubild verkleinert, die Helligkeit wird angeglichen
   (höchstens um den Faktor 2, damit ein fehlendes Blech nicht „weggerechnet“
   wird), und das Bett wird in 12 × 8 Felder geteilt. Das beste Bild zählt, ein
   Druckkopf in einem Bild lässt die Prüfung also nicht scheitern.
4. Weicht mehr vom Bett ab, als die Toleranz erlaubt, **warnt** Bed Guard
   (Standard) oder **pausiert** den Druck.

Prusa Connect Local bietet Erweiterungen keine Möglichkeit, einen Druck vor dem
Start aufzuhalten. Die Prüfung läuft deshalb direkt nach dem Start, meist
während der Drucker aufheizt.

## Voraussetzungen

- Prusa Connect Local 0.1.0-beta.3 oder neuer.
- Eine Kamera, die das Bett sieht: RTSP-Strom (zum Beispiel Prusa Buddy3D) oder
  eine HTTP-Adresse, die ein JPEG liefert.
- Für RTSP: **ffmpeg** auf dem Server, auf dem Prusa Connect Local läuft. Es ist
  nicht Teil von Prusa Connect Local. Unter Debian oder Ubuntu:
  `apt install ffmpeg`. Im offiziellen Docker-Image ein eigenes Image mit
  ffmpeg bauen. Liegt ffmpeg woanders, die Einstellung `ffmpeg` auf den vollen
  Pfad setzen. Der Tab zeigt an, wenn ffmpeg fehlt.

## Einrichtung

1. Erweiterung installieren und Rechte (`observe`, `operate`, siehe unten),
   Kamera-Verbindung und Datenordner bestätigen.
2. Einstellungen → Erweiterungen → Bed Guard:
   - `camera_url`, bei Bedarf `camera_username` / `camera_password`. Am besten
     ein Kamera-Konto, das nur den Strom sehen darf.
   - `printer`: Name oder ID des Druckers, auf den die Kamera schaut (bei nur
     einem Drucker leer lassen).
3. Im Tab **Bed Guard** des Druckers: Blech auflegen, Platte freiräumen, das
   Bett auf die Höhe fahren, auf der es nach dem Druckstart wartet (beim CORE
   One Z 40), dann **Referenz aufnehmen**. Der Tab zeigt die Höhe an. **Jetzt prüfen** vergleicht sofort und pausiert nie.
4. Zeigt das Bild mehr als das Bett, `region` auf das Bett eingrenzen und die
   Referenz neu aufnehmen.
5. Pausieren bei einem Befund: `action` auf `pause` stellen und im Tab
   **Erweiterung darf diesen Drucker pausieren** wählen (nur wer den Drucker
   administriert).

Die Einstellungen und Rechte sind in der [englischen README](README.md#settings)
beschrieben; Hinweise für Betreiber und Prüfer:
[docs/security-notes.md](docs/security-notes.md).

## Lizenz

MIT, siehe [LICENSE](LICENSE).
