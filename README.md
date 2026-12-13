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

entfernt Zugangsdaten und Tokens wieder aus dem Schlüsselbund. Beende danach laufende Server (Claude Desktop bzw. Claude-Code-Sitzungen neu starten): Sie melden sich nicht mehr neu an und antworten mit „keine Zugangsdaten“.

Alternativ kannst du die Zugangsdaten über die Umgebungsvariablen `FINANZFLUSS_EMAIL` und `FINANZFLUSS_PASSWORD` übergeben (siehe Beispiel unten). Sie haben Vorrang vor dem Schlüsselbund; die Tokens liegen dann nur im Arbeitsspeicher. **Achtung:** Trägst du die Variablen in die MCP-Konfiguration ein, steht dein Passwort im Klartext in dieser Datei (`claude_desktop_config.json` bzw. `~/.claude.json`). Empfohlen ist daher `finanzfluss-mcp login`.

**Falsches Passwort:** Lehnt Finanzfluss die Zugangsdaten ab, versucht ein laufender Server keine weitere Anmeldung, bis du `finanzfluss-mcp login` erneut ausführst oder den Server neu startest. Schlägt die Anmeldung aus einem anderen Grund fehl (z. B. Finanzfluss nicht erreichbar), wartet er 5 Minuten bis zum nächsten Versuch.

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

Unter Windows den Pfad mit doppelten Backslashes angeben, z. B. `"C:\\Program Files\\finanzfluss-mcp\\finanzfluss-mcp.exe"`. Wenn du die Zugangsdaten nicht im Schlüsselbund ablegen möchtest, ergänze einen `env`-Block (das Passwort steht dann im Klartext in der Datei, siehe [Anmeldung](#anmeldung)):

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
| `list_transactions` | Kontoumsätze (neueste zuerst) mit Kategorie, Oberkategorie und Kennzeichen für Umbuchungen zwischen eigenen Konten, seitenweise | `account_ids`, `from`, `to`, `page`, `per_page` |
| `list_bookings` | Depotbuchungen (Käufe, Verkäufe, Dividenden usw.), seitenweise | `depot_ids`, `from`, `to`, `page`, `per_page` |
| `get_cashflow` | Einnahmen, Ausgaben, Angelegtes und Sparbetrag je Monat, selbst aus den Kontoumsätzen gerechnet, ohne Umbuchungen zwischen eigenen Konten (auch per Paarabgleich erkannt; Standard: letzte 12 Monate) | `from`, `to`, `account_ids` |
| `get_budget` | Budget-Monatsübersicht mit Budgetsumme, Ausgaben und Kategorien | `month` (`JJJJ-MM`) |

Datumsangaben haben das Format `JJJJ-MM-TT`. Ohne Angabe von IDs verwenden die Tools alle sichtbaren Konten, `list_bookings` alle sichtbaren Depots. Alle Tools sind als nur lesend gekennzeichnet.

## Datenschutz

- Nach `finanzfluss-mcp login` liegen E-Mail-Adresse, Passwort und Tokens im Schlüsselbund deines Betriebssystems. Mit den Umgebungsvariablen stehen E-Mail-Adresse und Passwort dort, wo du sie setzt (in der MCP-Konfiguration im Klartext); die Tokens liegen dann nur im Arbeitsspeicher.
- Passwort und Tokens werden nicht protokolliert. Tokens und Refresh-URLs werden aus Fehlermeldungen entfernt; schlägt die Anmeldung fehl, meldet der Server nur den HTTP-Status. Protokolle gehen nur auf stderr.
- Der Server ruft nur die fest eingetragene Adresse `https://hippoverse.finanzfluss.de/api/` auf, die undokumentierte Schnittstelle des Finanzfluss Copilot, und folgt keinen Weiterleitungen. Der Code enthält keine Telemetrie.
- Was ein Tool zurückgibt, sieht der KI-Assistent, den du anbindest. Bedenke das, bevor du Kontodaten in einem Dienst verwendest, dem du nicht vertraust.

## Mitmachen

Issues und Pull Requests sind willkommen. Wenn du KI benutzt, lies bitte vorher die [KI-Richtlinie](AI_POLICY.md).

## Lizenz

[MIT](LICENSE)
