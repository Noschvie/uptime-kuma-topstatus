# Loxone-Monitoring – Design (Schritt 1)

**Stand:** 2026-12-17 · **Version:** 0.2 (Entscheidungen vom 17.12. eingearbeitet) · **Autor:** Noschvie
**Grundlage:** SmartFleet-Gateway Analyse Iststand (Kap. 4), Tasmota Fleet-Gateway Design (Kap. 6.1), [pfSense-Monitoring](../PFSENSE-MONITOR.md) als Vorbild im Service

> **Ziel**
> Topstatus überwacht Loxone Miniserver und zeigt sie in zwei neuen Ansichten: einer **Standortübersicht** mit der Ampel jedes Standorts und einem **Dashboard je Standort** mit Kennzahlen, Identität und offenen Meldungen der Miniserver. Die Abfrage ist **nur lesend**. Topstatus schickt keine Befehle an einen Miniserver.

---

## 1. Umfang

### 1.1 Schritt 1 (dieses Dokument)

| Bereich | Inhalt |
|---|---|
| Datenquelle | Topstatus fragt die Miniserver direkt im LAN über ihre HTTP(S)-Webservices ab, wie beim pfSense-Monitoring |
| Standortübersicht | Statuskarten je Ampelzustand, Tabelle aller Standorte |
| Dashboard je Standort | je Miniserver: Erreichbarkeit, Kennzahlen, Identität, offene Meldungen, Verlauf der letzten 24 h |
| Verlauf | im Speicher, 24 h, geht bei einem Neustart verloren |
| API und Live-Updates | `GET /api/loxone/sites`, WebSocket-Ereignis `loxone_sites_update` |
| Konfiguration | `config/loxone.json`, Passwörter in `.env` |

### 1.2 Nicht in Schritt 1

| Thema | Warum später |
|---|---|
| Verlauf über 24 h hinaus, Verlauf über einen Neustart | braucht eine Ablage auf Platte; Schritt 1 hält 24 h im Speicher |
| Gerätestatus (Tree, Air, Netzwerk) | `/data/status` unterscheidet sich zwischen Gen 1 und Gen 2, eigene Ansicht |
| Charts von Bausteinausgängen | braucht eine Auswahl der Bausteine und Verlauf |
| Backup, Projektdatei | braucht Admin-Rechte und Ablage, gehört ins Gateway-Konzept |
| Meldungen quittieren, Alarmregeln, E-Mail | braucht Persistenz und einen Benachrichtigungsweg |
| MQTT (Ampel je Standort, z. B. für Home Assistant) | Entscheidung 17.12.: später |
| Karte der Standorte | Entscheidung 17.12.: nicht gewünscht |
| Tasmota Fleet-Gateway als Quelle | das Gateway existiert noch nicht; das Modell in Kap. 3 ist so geschnitten, dass es später als zweite Quelle andocken kann |

---

## 2. Standorte und Miniserver

Ein **Standort** ist eine Gruppe von Miniservern mit gemeinsamem Namen und gemeinsamer Ampel. Für den Start gibt es **zwei Standorte mit je einem Miniserver Gen 2** (Entscheidung 17.12.). Die Konfiguration erlaubt trotzdem mehrere Miniserver je Standort, damit ein späterer Client-Gateway-Verbund ohne Umbau passt.

Ist bei einem Standort kein Name gesetzt, gilt der Name des ersten Miniservers aus `LoxAPP3.json`.

---

## 3. Architektur im Service

```
 config/loxone.json ──► internal/config (Laden, Prüfen)
                              │
                              ▼
 Miniserver 1..n ◄── HTTP(S) ── internal/loxone
   (nur lesend)                  ├── Collector je Miniserver (eigener Takt, eigener Timeout)
                                 ├── Normalisierung → Snapshot je Miniserver
                                 └── Ampel je Standort (Kap. 5)
                                         │
                ┌────────────────────────┼─────────────────────────┐
                ▼                        ▼                         ▼
       GET /api/loxone/sites    WS loxone_sites_update     internal/viewer
                                                           /loxone, /loxone/{site}
```

- Neues Paket `internal/loxone`, aufgebaut wie `internal/pfsense`: ein Collector je Miniserver, die nächste Abfrage startet erst nach Abschluss der vorherigen, ein Ausfall eines Miniservers beeinflusst die anderen nicht.
- Das Paket liefert `Snapshots()` mit einem anbieterunabhängigen Modell. Der Viewer und die API sehen nie Zugangsdaten oder Roh-Antworten.
- **Schnittstelle für eine spätere zweite Quelle:** Der Collector schreibt Snapshots über eine kleine Schnittstelle (`Source` liefert `Snapshot`). Ein späterer MQTT-Empfänger für die `fleet/…`-Topics des Gateways kann dieselben Snapshots liefern, ohne dass sich Ampel, API oder Viewer ändern.

### 3.1 Snapshot je Miniserver

| Feld | Herkunft | Hinweis |
|---|---|---|
| `id`, `siteId`, `name` | Konfiguration, sonst `msInfo.msName` | |
| `status` | Collector | `online`, `unreachable`, `unauthorized`, `disabled` |
| `lastSuccess`, `lastError`, `responseTimeMs` | Collector | wie bei pfSense |
| `identity` | `LoxAPP3.json` → `msInfo`, `/jdev/cfg/version` | Seriennummer, Typ (Gen 1/Gen 2/Go/Compact), Firmware, Projektname, Ort, Projektstand |
| `metrics.cpuPercent` | `/jdev/sys/cpu` | |
| `metrics.heapUsedKB`, `heapTotalKB` | `/jdev/sys/heap` | Auslastung in % daraus |
| `metrics.temperatureC` | `/jdev/sys/temperature` | nicht jedes Modell liefert sie, dann „—“ |
| `metrics.tasks` | `/jdev/sys/numtasks` | |
| `metrics.busErrors` | `/jdev/bus/receiveerrors`, `/frameerrors`, `/overruns`, `/parityerrors` | Zähler; angezeigt wird der Zuwachs seit dem letzten Lauf |
| `messages[]` | Message Center, `getEntries` | nur offene Einträge: Schwere, Titel, betroffenes Gerät, Raum, seit |
| `history` | Collector | Ringpuffer der letzten 24 h, siehe Kap. 3.2 |

Wie beim pfSense-Monitoring gilt: Ein fehlender oder ungültiger Wert ist `null` und erscheint als „—“, nie als 0. Nach einem Fehler bleiben der letzte gültige Snapshot und sein Zeitstempel erhalten und werden als veraltet gekennzeichnet.

### 3.2 Verlauf im Speicher (24 h)

- Je Miniserver ein Ringpuffer mit einem Punkt je Systemwert-Abfrage: Zeit, CPU %, Speicher %, Temperatur, Busfehler-Zuwachs, Antwortzeit, erreichbar ja/nein.
- Bei 60 s Takt sind das 1440 Punkte je Miniserver. Mit sieben Werten zu je 8 Byte bleibt das unter 100 KB je Miniserver.
- Punkte älter als 24 h fallen heraus. Fehlgeschlagene Abfragen ergeben einen Punkt mit `erreichbar = nein` und ohne Werte, damit die Lücke im Diagramm sichtbar ist.
- Bei einem Neustart des Service ist der Verlauf leer. Das Dashboard zeigt dann „Verlauf seit <Startzeit>“.
- API: `GET /api/loxone/miniservers/{id}/history` liefert den Puffer. Der WebSocket schickt nur den neuen Punkt mit, nicht den ganzen Verlauf.

---

## 4. Abfragen

| Bereich | Endpunkt | Takt (Standard) |
|---|---|---|
| Erreichbarkeit, Antwortzeit | jede Abfrage | mit den Systemwerten |
| Systemwerte | `/jdev/sys/cpu`, `/heap`, `/numtasks`, `/temperature` | 60 s |
| Busfehler | `/jdev/bus/receiveerrors`, `/frameerrors`, `/overruns`, `/parityerrors` | 60 s |
| Firmware | `/jdev/cfg/version` | stündlich |
| Projektstand | `/jdev/sps/LoxAPPversion3` | 5 min |
| Identität | `/data/LoxAPP3.json` | beim Start und nur bei neuem Projektstand |
| Message Center | `/jdev/sps/io/<uuid>/getEntries/2` | 5 min |

- Die UUID des Message Centers steht in `LoxAPP3.json`. Ohne Message Center im Projekt bleibt die Liste leer, und das Dashboard sagt das.
- Pfade sind fest im Code. Aus der Konfiguration kommen nur Adresse, Benutzer und Takt.
- Antwortet ein Endpunkt mit 400 oder 404, wird er wie bei SmartFleet 24 h nicht mehr abgefragt. Ausgenommen sind CPU und Heap.
- Eine HTTP-Verbindung mit Keep-alive je Miniserver, damit nicht jede Abfrage einen TLS-Handshake kostet.
- `LoxAPP3.json` kann mehrere MB groß sein. Der Service liest sie gestreamt und behält nur `msInfo` und die UUID des Message Centers.

---

## 5. Ampel

### 5.1 Zustand je Miniserver

| Zustand | Bedingung |
|---|---|
| **Fehler** | seit mehr als `offlineAfterMinutes` (Standard 15) keine erfolgreiche Abfrage, Anmeldung abgelehnt, oder offene Meldung mit Schwere ≥ 3 |
| **Warnung** | letzte Abfrage fehlgeschlagen (aber noch innerhalb der 15 min), offene Meldung mit Schwere 2, CPU oder Temperatur über Grenzwert, Busfehler gestiegen |
| **Info** | nur offene Meldungen mit Schwere < 2 |
| **OK** | alles andere |

Die Schwere übernimmt die Zuordnung aus SmartFleet: ≥ 3 Fehler, 2 Warnung, sonst Info. Grenzwerte (`cpuWarnPercent` Standard 90, `temperatureWarnC` Standard 70) sind je Miniserver überschreibbar.

### 5.2 Zustand je Standort

Der schlechteste Zustand seiner Miniserver. Zusätzlich steht ein Standort auf **Warnung**, wenn nicht alle seine Miniserver erreichbar sind, aber noch keiner die Fehlerschwelle erreicht hat. Die Backup-Regel von SmartFleet entfällt, weil Schritt 1 kein Backup kennt.

---

## 6. Ansichten

Beide Ansichten folgen dem TasmoFleet-Stil des Viewers ([tasmofleet-reference.md](tasmofleet-reference.md)): Breite 1200 px, für das iPad ausgelegt, Statusfarben `--bad`, `--warn`, `--info`, `--good`. Die Navigation bekommt einen fünften Eintrag **Loxone**.

### 6.1 Standortübersicht `/loxone`

```
┌────────────┬────────────┬────────────┬────────────┐
│ ● Fehler 0 │ ● Warnung 1│ ● Info 0   │ ● OK 1     │   Statuskarten, Klick filtert
└────────────┴────────────┴────────────┴────────────┘
┌───────────────────────────────────────────────────────────────────────────┐
│ Standort      Ort         Miniserver  Meldungen  Firmware     Letzter Kontakt│
│ ● Wohnhaus    Wien        1/1         –          15.3.x       vor 40 s       │
│ ● Werkstatt   Wien        1/1         1 Warnung  14.7.x       vor 35 s       │
└───────────────────────────────────────────────────────────────────────────┘
```

- Die vier Statuskarten zählen Standorte je Zustand, wie die Karten von Uptime Kuma: Punkt und Zahl in der Statusfarbe, Tönung nur bei einer Zahl über 0. Ein Klick filtert die Tabelle, ein zweiter hebt den Filter auf.
- Die Tabelle ist sortierbar wie die Tasmota-Tabelle. Standard: schlechtester Zustand zuerst, dann Name.
- Spalte „Miniserver“ zeigt erreichbar/gesamt. „Firmware“ zeigt die älteste Version am Standort.
- Ein Klick auf eine Zeile öffnet das Dashboard des Standorts.

### 6.2 Dashboard je Standort `/loxone/{site}`

```
← Standorte    ● Werkstatt · Wien                         1 Warnung
┌──────────────────────────────────────────────────────────────────────┐
│ Miniserver Werkstatt                      ● Online · 38 ms · vor 35 s │
│ Gen 2 · 504F94xxxxxx · Firmware 14.7.x · Projekt „Werkstatt“ (12.12.) │
│ ┌────────┬──────────┬────────────┬────────────┬─────────┐            │
│ │ CPU    │ Speicher │ Temperatur │ Busfehler  │ Tasks   │            │
│ │ 23 %   │ 61 %     │ 48 °C      │ +0         │ 412     │            │
│ └────────┴──────────┴────────────┴────────────┴─────────┘            │
│ Offene Meldungen                                                     │
│ ⚠ Batterie schwach: Fensterkontakt Bad · Bad · seit 15.12. 08:10     │
│ Verlauf 24 h                                                         │
│ CPU ▁▂▁▁▃▂▁▁   Speicher ▅▅▅▆▅▅   Temperatur ▃▃▄▄▃▃   Antwort ▁▁█▁▁   │
└──────────────────────────────────────────────────────────────────────┘
```

- Je Miniserver ein Panel: Kopfzeile mit Name, Zustand, Antwortzeit und letztem Kontakt; darunter die Identität; dann fünf Kennzahlen als Kacheln; darunter die offenen Meldungen, schwerste zuerst; zuletzt der Verlauf.
- **Verlauf 24 h:** je Kennzahl ein kleines Liniendiagramm (CPU, Speicher, Temperatur, Antwortzeit) als inline SVG, vom Server gerendert, ohne Chart-Bibliothek. Ausfälle erscheinen als rot markierte Lücke. Grenzwerte als gestrichelte Linie. Beim Antippen zeigt ein Tooltip Zeit und Wert.
- Eine Kennzahl über ihrem Grenzwert bekommt die Farbe `--warn`.
- Bei einem Fehler: Hinweis (`.notice bad`) mit dem letzten Fehler; die Kennzahlen bleiben mit dem Zeitstempel des letzten Erfolgs sichtbar und sind als veraltet markiert.
- Auf dem iPad hochkant stehen die Kacheln 3 + 2, auf dem Telefon untereinander.

### 6.3 Live-Updates

Wie bei den anderen Ansichten: Der Service sendet nach jeder Änderung `loxone_sites_update` über `/ws`, der Viewer lädt die Fragmente `/ui/loxone` bzw. `/ui/loxone/{site}` per htmx nach.

---

## 7. Konfiguration

`config/loxone.json`, schreibgeschützt eingebunden wie `config/pfsense.json`:

```json
{
  "sites": [
    { "id": "wohnhaus",  "name": "Wohnhaus" },
    { "id": "werkstatt", "name": "Werkstatt" }
  ],
  "miniservers": [
    {
      "id": "ms-wohnhaus",
      "site": "wohnhaus",
      "baseUrl": "https://192.168.10.77",
      "username": "topstatus",
      "passwordEnv": "LOXONE_WOHNHAUS_PASSWORD",
      "pollIntervalSeconds": 60
    },
    {
      "id": "ms-werkstatt",
      "site": "werkstatt",
      "baseUrl": "https://192.168.20.77",
      "username": "topstatus",
      "passwordEnv": "LOXONE_WERKSTATT_PASSWORD"
    }
  ]
}
```

| Variable | Beschreibung | Standard |
|---|---|---|
| `LOXONE_CONFIG_FILE` | Pfad zur Konfiguration | in der Compose-Vorlage `/app/config/loxone.json` |
| `LOXONE_TIMEOUT_MS` | HTTP-Timeout, je Miniserver mit `timeoutMs` überschreibbar | `5000` |
| `LOXONE_CA_CERT_PATH` | CA für die Zertifikate der Miniserver | leer |
| `LOXONE_TLS_INSECURE` | Zertifikatsprüfung für alle abschalten (nur ausdrücklich) | `false` |

Optional je Miniserver: `name`, `enabled`, `timeoutMs`, `caCertPath`, `tlsInsecureSkipVerify`, `allowHttp`, `offlineAfterMinutes`, `cpuWarnPercent`, `temperatureWarnC`. IDs nur `[A-Za-z0-9_-]`, eindeutig. Ohne `LOXONE_CONFIG_FILE` ist das Monitoring aus, und der Menüpunkt erscheint nicht.

---

## 8. Sicherheit

- **Eigener Benutzer ohne Admin-Rechte.** SmartFleet verlangt Admin-Rechte, weil es Backups zieht. Schritt 1 liest nur Systemwerte, Struktur und Meldungen; ob das mit einem normalen Benutzer vollständig geht, ist der erste Test (Kap. 11).
- **Passwörter nur in `.env`.** Nie in der JSON-Datei, im Log, in der API oder im Viewer.
- **HTTPS bevorzugt.** Gen 2 kann HTTPS, das Zertifikat stammt aber nicht aus einer öffentlichen CA. Wie bei pfSense: CA-Datei oder ausdrückliches Abschalten der Prüfung, kein stilles Abschalten.
- **HTTP nur mit `allowHttp`.** Beide Miniserver sind Gen 2 und werden über HTTPS abgefragt. `allowHttp` bleibt nur für einen Gen 1, der kein HTTPS kann; dann geht Basic Auth im Klartext durchs LAN, und der Viewer zeigt das als Hinweis an.
- **Nur private Adressen.** `baseUrl` muss auf eine RFC-1918-Adresse oder einen Hostnamen im LAN zeigen; öffentliche IPs und Loxone Remote Connect werden abgelehnt.
- **Keine Befehle.** Der Code kennt nur die festen Lesepfade aus Kap. 4.

---

## 9. Umsetzung in PRs

| PR | Inhalt |
|---|---|
| 1 | `internal/loxone` (Collector, Normalisierung, Ampel, Verlauf 24 h), Konfiguration, `GET /api/loxone/sites`, `…/history`, WS-Ereignis, Tests mit einem nachgebauten Miniserver (`httptest`), `docs/LOXONE-MONITOR.md` |
| 2 | Viewer: Standortübersicht `/loxone`, Dashboard `/loxone/{site}` mit Verlaufsdiagrammen, Navigation, Screenshots hell/dunkel/iPad/Telefon |

Wie bisher: PRs gegen `development`, lokal getestet, Merge durch Noschvie.

---

## 10. Entscheidungen (17.12.2026)

- [x] Zwei Standorte mit je einem Miniserver
- [x] Beide Miniserver sind Gen 2: Abfrage über HTTPS
- [x] Keine Karte der Standorte
- [x] Verlauf im Speicher für 24 h
- [x] MQTT erst später

## 11. Offene Punkte

- [ ] Test: reichen die Rechte eines normalen Benutzers für `/jdev/sys/*`, `LoxAPP3.json` und das Message Center?
- [ ] Liefert `/jdev/sys/temperature` auf beiden Gen 2 einen Wert?
- [ ] Zertifikat der Miniserver: Loxone-CA als PEM ablegen oder Prüfung ausdrücklich abschalten?
- [ ] Antwortformat von `getEntries/2` an einem echten Miniserver aufnehmen und als Testdaten ablegen (anonymisiert)
