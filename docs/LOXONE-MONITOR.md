# Loxone-Monitoring

Das optionale Loxone-Monitoring fragt Loxone Miniserver im LAN über ihre HTTP(S)-Webservices ab, **nur lesend**, und zeigt sie in einer Standortübersicht (`/loxone`) und einem Dashboard je Standort (`/loxone/{standort}`). Hintergrund und Entscheidungen: [Design](design/loxone-monitor.md).

## Funktionsumfang

- Je Miniserver jede Minute: CPU, Heap, Temperatur, Tasks und die Busfehler-Zähler (`/jdev/sys/*`, `/jdev/bus/*`). Erreichbar gilt ein Miniserver, wenn die CPU-Abfrage gelingt.
- Die Temperatur (`/jdev/sys/temperature`) ist kein dokumentierter Webservice von Loxone; die Miniserver liefern sie in der Regel nicht. Kachel und Verlauf „Temperature“ erscheinen deshalb erst, wenn ein Wert gelesen wurde. Der Speicher wird ganzzahlig in Prozent angezeigt.
- Stündlich die Firmware (`/jdev/cfg/version`), alle 5 Minuten der Projektstand (`/jdev/sps/LoxAPPversion3`). `LoxAPP3.json` wird nur beim Start und bei neuem Projektstand gelesen; behalten werden Name, Seriennummer, Typ, Projekt, Ort, Raumnamen und die UUID des Message Centers.
- Alle 5 Minuten die offenen Einträge des Message Centers (`getEntries/2`); erledigte (`isHistoric`) fallen weg.
- Antwortet ein Endpunkt mit 400 oder 404, wird er 24 Stunden nicht mehr abgefragt (außer CPU).
- Die Abfragen eines Miniservers laufen nacheinander über eine Keep-alive-Verbindung. Ein Ausfall eines Miniservers beeinflusst die anderen nicht.
- Verlauf: ein Punkt je Abfrage, 24 Stunden im Speicher. Nach einem Neustart beginnt er leer.

## Ampel

| Zustand | Miniserver |
|---|---|
| Fehler | seit mehr als `offlineAfterMinutes` (Standard 15) keine erfolgreiche Abfrage (seit dem Start, falls es noch keine gab), Anmeldung abgelehnt (HTTP 401/403) oder offene Meldung mit Schwere ≥ 3 |
| Warnung | letzte Abfrage fehlgeschlagen, Meldung mit Schwere 2, CPU über `cpuWarnPercent` (90), Temperatur über `temperatureWarnC` (70), Busfehler gestiegen, oder ein Teil der Werte nicht lesbar |
| Info | nur offene Meldungen mit Schwere < 2 |
| OK | sonst |

Ein Standort hat den schlechtesten Zustand seiner Miniserver und mindestens Warnung, solange nicht alle erreichbar sind. Deaktivierte Miniserver (`"enabled": false`) zählen nicht.

## Konfiguration

`config/loxone.json` wird von Docker Compose schreibgeschützt unter `/app/config/loxone.json` eingebunden. Sind keine Miniserver eingetragen, ist das Monitoring aus und der Menüpunkt fehlt.

```json
{
  "sites": [
    { "id": "wohnhaus", "name": "Wohnhaus" },
    { "id": "werkstatt", "name": "Werkstatt" }
  ],
  "miniservers": [
    {
      "id": "ms-wohnhaus",
      "site": "wohnhaus",
      "baseUrl": "https://192.168.10.77",
      "username": "topstatus",
      "passwordEnv": "LOXONE_WOHNHAUS_PASSWORD"
    },
    {
      "id": "ms-werkstatt",
      "site": "werkstatt",
      "baseUrl": "https://192.168.20.77",
      "username": "topstatus",
      "passwordEnv": "LOXONE_WERKSTATT_PASSWORD",
      "tlsInsecureSkipVerify": true
    }
  ]
}
```

Optional je Miniserver: `name`, `enabled`, `pollIntervalSeconds` (60), `timeoutMs`, `caCertPath`, `tlsInsecureSkipVerify`, `allowHttp`, `offlineAfterMinutes`, `cpuWarnPercent`, `temperatureWarnC`.

| Variable | Beschreibung | Standard |
|---|---|---|
| `LOXONE_CONFIG_FILE` | Pfad zur Konfiguration | in der Compose-Vorlage `/app/config/loxone.json` |
| `LOXONE_TIMEOUT_MS` | HTTP-Timeout je Abfrage | `5000` |
| `LOXONE_CA_CERT_PATH` | PEM-Datei mit der CA der Miniserver-Zertifikate | leer |
| `LOXONE_TLS_INSECURE` | Zertifikatsprüfung für alle Miniserver abschalten | `false` |

Die Passwörter stehen nur in `.env` unter dem Namen aus `passwordEnv`; fehlt eines, startet der Service nicht. Sie erscheinen nie im Log, in der API oder im Viewer.

## Sicherheit

- Eigener Benutzer für den Service; Admin-Rechte sind für Schritt 1 nicht vorgesehen (noch am echten Miniserver zu bestätigen).
- Nur private LAN-Adressen: `baseUrl` und die aufgelöste Adresse eines Hostnamens müssen in einem privaten Netz liegen.
- HTTPS ist Standard. Das Zertifikat eines Gen 2 ist nicht für seine LAN-Adresse ausgestellt; dann entweder die CA hinterlegen oder die Prüfung ausdrücklich abschalten.
- `http://` nur mit `"allowHttp": true` (Gen 1); Basic Auth geht dann im Klartext durchs LAN.

## API

- `GET /api/loxone/sites`: `{"success", "enabled", "sites", "timestamp"}`, jeder Standort mit seinen Miniservern.
- `GET /api/loxone/miniservers/{id}/history`: Verlauf der letzten 24 Stunden.
- WebSocket-Ereignis `loxone_sites_update` nach jeder Abfrage.

> **Hinweis:** Das Antwortformat von `/jdev/sys/heap` und von `getEntries/2` ist von Loxone nicht vollständig dokumentiert. Der Parser akzeptiert die bekannten Varianten; Abweichungen an einem echten Miniserver bitte als Issue mit anonymisierter Antwort melden.
