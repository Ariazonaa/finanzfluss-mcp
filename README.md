# finanzfluss-mcp

Ein inoffizieller, nur lesender MCP-Server, mit dem KI-Assistenten (z. B. Claude) auf deine Konten, Depots und Budgets im Finanzfluss Copilot zugreifen können.

> **Hinweis:** Dieses Projekt ist inoffiziell und nicht mit Finanzfluss bzw. der Finflow GmbH verbunden. Es nutzt eine undokumentierte API, die sich jederzeit ändern kann, sodass der Server ohne Vorwarnung nicht mehr funktioniert. Die Nutzung erfolgt auf eigene Verantwortung. Der Server liest ausschließlich Daten; er legt nichts an, ändert nichts und löscht nichts.

## Hinweis an die Finflow GmbH

Wenn dieses Tool für die Finflow GmbH bzw. Finanzfluss ein Problem darstellt, schreibt bitte eine E-Mail an **contact@ariazonaa.net** – ich werde dann handeln.

## Installation

1. Lade auf der Seite [Releases](https://github.com/Ariazonaa/finanzfluss-mcp/releases) das Archiv für dein System herunter (Windows, Linux oder macOS; jeweils `amd64` oder `arm64`) und entpacke es.
2. Lege die Datei `finanzfluss-mcp` (unter Windows `finanzfluss-mcp.exe`) an einen festen Ort. Unter Linux und macOS ggf. ausführbar machen: `chmod +x finanzfluss-mcp`.
3. Prüfe mit `finanzfluss-mcp version`, ob das Programm startet. Die Prüfsummen stehen in `checksums.txt` bei jedem Release.

**Windows:** Beim ersten Start zeigt SmartScreen eine Warnung, weil die Datei nicht signiert ist. Klicke auf „Weitere Informationen“ und dann auf „Trotzdem ausführen“.

**macOS:** Entferne die Quarantäne-Markierung, bevor du die Datei startest:

```sh
xattr -d com.apple.quarantine finanzfluss-mcp
```

Alternativ kannst du den Server selbst bauen (Go 1.27 oder neuer): `go install github.com/Ariazonaa/finanzfluss-mcp@latest`

## Anmeldung

```sh
finanzfluss-mcp login
```

Der Befehl fragt E-Mail-Adresse und Passwort deines Finanzfluss-Kontos ab, prüft sie und speichert sie im Schlüsselbund deines Betriebssystems. Danach meldet sich der Server bei Bedarf selbst neu an.

```sh
finanzfluss-mcp logout
```

entfernt Zugangsdaten und Tokens wieder aus dem Schlüsselbund.

Alternativ kannst du die Zugangsdaten über die Umgebungsvariablen `FINANZFLUSS_EMAIL` und `FINANZFLUSS_PASSWORD` übergeben (siehe Beispiel unten). Sie haben Vorrang vor dem Schlüsselbund; die Tokens liegen dann nur im Arbeitsspeicher.

**Zwei-Faktor-Anmeldung (2FA) wird noch nicht unterstützt.** Konten mit aktivierter 2FA können sich derzeit nicht anmelden.

## Einrichtung

### Claude Code

```sh
claude mcp add finanzfluss -- /pfad/zu/finanzfluss-mcp
```

### Claude Desktop

Trage den Server in die Datei `claude_desktop_config.json` ein (in Claude Desktop unter Einstellungen → Entwickler → Konfiguration bearbeiten):

```json
{
  "mcpServers": {
    "finanzfluss": {
      "command": "/pfad/zu/finanzfluss-mcp"
    }
  }
}
```

Unter Windows den Pfad mit doppelten Backslashes angeben, z. B. `C:\Programme\finanzfluss-mcp\finanzfluss-mcp.exe`. Wenn du die Zugangsdaten nicht im Schlüsselbund ablegen möchtest, ergänze einen `env`-Block:

```json
{
  "mcpServers": {
    "finanzfluss": {
      "command": "/pfad/zu/finanzfluss-mcp",
      "env": {
        "FINANZFLUSS_EMAIL": "name@example.com",
        "FINANZFLUSS_PASSWORD": "dein-passwort"
      }
    }
  }
}
```

Danach Claude Desktop neu starten. Du kannst dann z. B. fragen: „Wie viel habe ich insgesamt auf meinen Konten?“ oder „Wie hat sich mein Depot im letzten Jahr entwickelt?“

## Tools

| Tool | Beschreibung | Wichtige Parameter |
| --- | --- | --- |
| `list_accounts` | Konten und Depots mit Saldo, Bank, letzter Synchronisierung und Verbindungsstatus | `include_hidden` |
| `get_holdings` | aktuelle Depotpositionen mit Stückzahl, Kurs, Marktwert, Kaufwert, Gewinn/Verlust und Dividenden | `account_ids` |
| `get_gainers_losers` | Positionen mit der größten Tagesveränderung (Gewinner oder Verlierer) | `mode` (`gainers`/`losers`), `account_ids` |
| `get_performance` | Wertentwicklung der Depots im Zeitraum (u. a. TWROR, Zeitreihe) | `from`, `to`, `account_ids`, `include_cash`, `include_dividends`, `max_points` |
| `list_transactions` | Kontoumsätze (neueste zuerst), seitenweise | `account_ids`, `from`, `to`, `page`, `per_page` |
| `list_bookings` | Depotbuchungen (Käufe, Verkäufe, Dividenden usw.), seitenweise | `depot_ids`, `from`, `to`, `page`, `per_page` |
| `get_cashflow` | Einnahmen, Ausgaben und Sparbetrag je Monat (Standard: letzte 12 Monate) | `from`, `to`, `account_ids` |
| `get_budget` | Budget-Monatsübersicht mit Budgetsumme, Ausgaben und Kategorien | `month` (`JJJJ-MM`) |

Datumsangaben haben das Format `JJJJ-MM-TT`. Ohne Angabe von Konto-IDs werden alle sichtbaren Konten verwendet. Alle Tools sind als nur lesend gekennzeichnet.

## Datenschutz

- E-Mail-Adresse, Passwort und Tokens liegen ausschließlich im Schlüsselbund deines Betriebssystems (oder, bei Nutzung der Umgebungsvariablen, nur im Arbeitsspeicher). Sie erscheinen weder in Logs noch in Fehlermeldungen oder Tool-Antworten.
- Der Server sendet Daten ausschließlich an `hippoverse.finanzfluss.de`, den Dienst, den auch die Finanzfluss-App nutzt. Es gibt keine Telemetrie und keine weiteren Verbindungen.
- Was ein Tool zurückgibt, sieht der KI-Assistent, den du anbindest. Bedenke das, bevor du Kontodaten in einem Dienst verwendest, dem du nicht vertraust.

## Lizenz

[MIT](LICENSE)
