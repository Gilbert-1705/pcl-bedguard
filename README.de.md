# Bed Guard für Prusa Connect Local

[English](README.md) (maßgeblich)

Bed Guard prüft beim Druckstart mit deiner Kamera das Druckbett. Fehlt das
Druckblech oder liegt noch etwas darauf, warnt es auf der Seite des Druckers
oder pausiert den Druck.

**Stand:** früh, Version 0.1.11. Die Schwellwerte sind mit
erzeugten Bildern und wenigen echten von einem CORE One geprüft. Bed Guard ist eine zusätzliche Prüfung und keine
Garantie: Verlass dich nicht darauf, um Drucke unbeaufsichtigt zu starten.

Gebaut auf [Prusa Connect Local](https://github.com/prusa3d/prusa-connect) von
Prusa Research a.s.

## So funktioniert es

1. Du nimmst im Tab **Bed Guard** des Druckers **Referenzbilder** des leeren
   Betts auf, eines oder mehrere je Druckblech, jeweils unter dem Namen des
   Blechs. Sieht dasselbe Blech gedreht anders aus, zum Beispiel wegen
   Klebestift, ist das ein weiteres Bild unter demselben Namen.
2. Startet ein Druck (auch am Display des Druckers), wartet Bed Guard, bis das
   Bett auf der Höhe einer Referenz still steht (der Drucker meldet sie). Ein
   Prusa CORE One wartet beim Aufheizen auf Z 40. Dann liest Bed Guard einige
   Bilder im Abstand von einer halben Sekunde. Erreicht das Bett die Höhe nicht
   oder endet der Druck vorher, wird nichts geprüft.
3. Der Bettbereich jedes Bildes wird mit jeder Referenz auf dieser Höhe
   verglichen: beide werden auf ein kleines Farbbild verkleinert, die Helligkeit
   wird angeglichen (höchstens um den Faktor 2, damit ein fehlendes Blech nicht
   „weggerechnet“ wird), und das Bett wird in 12 × 8 Felder geteilt. Die beste
   Übereinstimmung zählt, ein Druckkopf in einem Bild lässt die Prüfung also
   nicht scheitern. Sie **nennt auch das Druckblech** und sagt dazu, wenn zwei
   Bleche fast gleich aussehen.
   Beim CORE One mit der Buddy3D-Kamera in ihrer Halterung und dem Bett auf
   Z 40 zählt nur, was auf dem **Blech** liegt, nicht die X-Achse darüber oder
   der Abfallbehälter davor. Dafür muss der Aufdruck an der Hinterkante in der
   Referenz lesbar sein, sonst wird der ganze Bereich `region` verglichen. Der
   Tab umrandet, was zählt. `region` gilt zusätzlich weiter.
4. Beim CORE One mit der Buddy3D-Kamera in ihrer Halterung sucht Bed Guard
   außerdem die **Purge-Linie** eines früheren Drucks an ihrer festen Stelle
   vorne auf dem Blech, egal was `region` sagt. Die Felder sind dafür zu grob.
   Dunkles und farbiges Filament hebt sich deutlich ab. Weißes Filament wird
   nicht erkannt, sehr helles bei kurzer Linie (ohne MMU) eventuell nicht.
   Passt der Vergleich und zählte nur das Blech (siehe 3), sucht er außerdem
   nach **kleinen Resten** auf dem Blech, egal was `region` sagt: Streifen und
   Stücke von Filament und dünne Fäden, vorne ab knapp 3 cm Länge, hinten etwas
   mehr. Was so hell ist wie das Blech darum herum, wird nicht erkannt, ebenso
   Krümel und alles unter der X-Achse. Neuer
   Klebestift kann einmal gemeldet werden; dann das Bild als Referenz merken.
5. Beim Druckstart prüft er außerdem, ob das **Material das Blech beschädigen
   kann** (Einstellung `material_check`, von Anfang an an): PETG oder flexibles
   Filament auf dem glatten Blech. Das Blech kennt er vom Aufdruck oder von der
   passenden Referenz, das Material aus der Druckdatei. Klebestift sieht er
   nicht: Ist welcher drauf, den Druck einfach fortsetzen. Nennt eine Datei für
   mehrere Werkzeuge verschiedene Materialien, weist der Tab nur darauf hin.
   Unbekanntes Blech oder Material meldet er als nicht geprüft.
6. Weicht mehr vom Bett von jeder Referenz ab, als die Toleranz erlaubt, liegt
   eine Purge-Linie oder ein kleiner Rest auf dem Blech oder kann das Material
   das Blech beschädigen, **warnt** Bed Guard
   (Standard) oder **pausiert** den Druck. Nimmt der Drucker die Pause noch nicht
   an, etwa wegen einer Rückfrage am Display, wird sie bis zu 15 Minuten lang
   wiederholt.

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
     ein Kamera-Konto, das nur den Strom sehen darf. Keine Zugangsdaten in die
     Adresse selbst schreiben.
   - `printer`: Name oder ID des Druckers, auf den die Kamera schaut (bei nur
     einem Drucker leer lassen). Eine genaue ID gilt vor Namen.
3. Im Tab **Bed Guard** des Druckers: Blech auflegen, Platte freiräumen.
   Beim CORE One **Bett anfahren und Referenz aufnehmen**
   wählen: Nach der Bestätigung, dass die Platte frei ist, referenziert der
   Drucker und senkt das Bett auf Z 40. Bei anderen Druckern das Bett auf die
   Höhe fahren, auf der es nach dem Druckstart wartet, dann **Referenz
   aufnehmen**. Für jedes Blech wiederholen, bis zu 12 Bilder.

   **Namen:** Mit der Buddy3D in ihrer eigenen Halterung am CORE One liest Bed
   Guard am Aufdruck der Hinterkante, welches Prusa-Blech es ist (Glatt PEI,
   Texturiert, Satiniert, PP, PA Nylon), und benennt es. Gibt es schon ein Blech
   dieses Typs und dieses sieht anders aus, fragt es nach: dasselbe Blech
   gedreht oder ein neues („Texturiert 2“). Abgenutzter Aufdruck, HighTemp- und
   Decor-Bleche, Bleche anderer Hersteller und andere Drucker bekommen „Blech
   1“, „Blech 2“ oder den Namen, den du eintippst. Umbenennen geht jederzeit. **Jetzt prüfen**
   vergleicht sofort und pausiert nie.

   Ein Fehlalarm lässt sich mit einem Klick als weitere Referenz merken. Vorher
   das Bild ansehen: Was du annimmst, gilt ab dann als in Ordnung.
4. Zeigt das Bild mehr als das Bett, `region` auf das Bett eingrenzen und die
   Referenz neu aufnehmen.
5. Pausieren bei einem Befund: `action` auf `pause` stellen und im Tab
   **Erweiterung darf diesen Drucker pausieren** wählen (nur wer den Drucker
   administriert).

Settings → Extensions → Bed Guard → **Options** bietet Auswahlfelder für Aktion,
Drucker, Material-Check, Toleranz, Empfindlichkeit und Bilder je Prüfung. Im Tab
**Settings** daneben steht jede Einstellung als Text.

Die Einstellungen und Rechte sind in der [englischen README](README.md#settings)
beschrieben; Hinweise für Betreiber und Prüfer:
[docs/security-notes.md](docs/security-notes.md).

## Lizenz

MIT, siehe [LICENSE](LICENSE).
