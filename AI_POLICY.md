# KI-Richtlinie

Hier steht, wie dieses Projekt KI einsetzt und was gilt, wenn du mit KI etwas beiträgst.

## Wie dieses Projekt KI einsetzt

Große Teile dieses Projekts sind mit einem KI-Assistenten entstanden, angeleitet und geprüft vom Betreuer des Projekts, der für das Ergebnis verantwortlich ist. Wenn dir etwas falsch vorkommt, eröffne bitte ein Issue.

## Mit KI beitragen

Beiträge, die mit KI entstanden sind, sind willkommen, egal mit welchem Werkzeug. Dabei gilt:

- **Du bist der Autor.** Du hast jede Zeile gelesen, die du einreichst, und kannst sie im Review erklären.
- **Teste selbst.** KI schreibt Code, der richtig aussieht und falsch ist. Lies den Diff und führe die Prüfungen unten aus, bevor du den Pull Request öffnest.
- **Gib an, dass du KI benutzt hast.** Schreib es in den Pull Request und dazu, wie du das Ergebnis geprüft hast. Das ist Pflicht, zählt aber nicht gegen dich.
- **Bleib beim Thema.** Eine Änderung pro Pull Request, ohne fachfremde Umbauten, Umbenennungen oder Neuformatierungen.
- **Achte auf Lizenz und Herkunft.** Du stellst sicher, dass der Beitrag unter der [MIT-Lizenz](LICENSE) des Projekts stehen darf und nichts aus Quellen kopiert ist, die das nicht erlauben.
- **Keine Zugangsdaten oder persönlichen Daten** in Prompts oder im Code.

Speziell für dieses Projekt:

- **Keine echten Kontodaten** in Tests, Beispielen, Protokollen oder Issues. Nimm erfundene Werte.
- **Der Server bleibt nur lesend.** Tools, die bei Finanzfluss etwas anlegen, ändern oder löschen, werden nicht angenommen.

Die Prüfungen:

```sh
gofmt -l .      # darf nichts ausgeben
go vet ./...
go test ./...
```

## Issues und Sicherheitsmeldungen

Melde nur, was du selbst nachgestellt hast. Eine KI darf dir beim Finden und Formulieren helfen, aber Schritte, Versionen und Protokolle müssen echt sein.

## Autonome Agenten

Keine Pull Requests oder Issues von KI-Agenten ohne einen Menschen, der sie geprüft hat und dafür geradesteht. Bots, die der Betreuer selbst eingerichtet hat, sind ausgenommen.

## Was sonst passiert

Beiträge und Meldungen, die erkennbar ungeprüfte KI-Ausgabe sind, werden ohne ausführliche Prüfung geschlossen. Mit einer geprüften Fassung kannst du gern wiederkommen.
