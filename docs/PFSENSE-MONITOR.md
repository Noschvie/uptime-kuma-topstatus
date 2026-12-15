# pfSense-Monitoring

Das optionale pfSense-Monitoring ergänzt das Topstatus-Dashboard um Systemwerte mehrerer pfSense-Instanzen. Jede Firewall wird unabhängig abgefragt und erhält eine eigene Statuskarte. Die vorhandene Uptime-Kuma-Statusberechnung und das MQTT-Metrikformat bleiben davon unberührt.

## Funktionsumfang

- Das Backend fragt `GET /api/v2/status/system` über HTTPS ab.
- Zusätzlich ermittelt `GET /api/v2/system/packages` installierte Packages und deren Update-Status. Beide Abrufe sind unabhängig; ein Package-Fehler verändert den Systemstatus nicht.
- Die Oberfläche zeigt pro Firewall die Anzahl installierter Packages und verfügbarer Updates, betroffene Packages mit installierter und verfügbarer Version sowie den Zeitpunkt der letzten erfolgreichen Prüfung. Bei Fehlern werden vorhandene ältere Ergebnisse ausdrücklich gekennzeichnet.
- Die Abfrage läuft standardmäßig alle 60 Sekunden mit einem Timeout von 5 Sekunden. Die nächste Abfrage startet erst nach Abschluss der vorherigen.
- Die Oberfläche (`/pfsense`) zeigt den API-Verbindungsstatus, Temperatur, CPU- und RAM-Auslastung, Load Average sowie CPU-Modell und -Anzahl. Swap-, Disk- und MBUF-Auslastung liefert nur `GET /api/pfsense/devices`.
- API-Fehler werden als `unavailable` angezeigt. Der letzte erfolgreiche Messwert und dessen Zeitstempel bleiben für die Diagnose erhalten.
- Nicht verfügbare oder ungültige numerische Werte, einschließlich `null`, erscheinen als „—“ und werden nicht als 0 interpretiert.
- Instanzen werden separat abgefragt. Ein Ausfall einer Firewall beeinflusst nicht den Status der anderen.

Die Daten werden im Backend in ein anbieterunabhängiges Modell normalisiert. Das Frontend erhält keine pfSense-Zugangsdaten.

## Konfiguration

Die Instanzen werden in `config/pfsense.json` konfiguriert. Docker Compose bindet die Datei schreibgeschützt unter `/app/config/pfsense.json` in den Container ein. `PFSENSE_CONFIG_FILE` in `.env` gibt den Container-Pfad an; die Vorlage [`.env.example`](../.env.example) enthält den Compose-Standard bereits. Die API-Schlüssel bleiben als Umgebungsvariablen in `.env`.

| Variable | Beschreibung | Standard |
|---|---|---|
| `PFSENSE_CONFIG_FILE` | Pfad zur JSON-Konfigurationsdatei | in der Compose-Vorlage `/app/config/pfsense.json` |
| `PFSENSE_TIMEOUT_MS` | Standard-HTTP-Timeout in Millisekunden; pro Instanz mit `timeoutMs` überschreibbar | `5000` |
| `PFSENSE_CA_CERT_PATH` | Standardpfad zu einer PEM-Datei mit privater CA; pro Instanz mit `caCertPath` überschreibbar | leer |
| `PFSENSE_INSTANCES` | Legacy: JSON-Array in einer Umgebungsvariable; wird nur verwendet, wenn `PFSENSE_CONFIG_FILE` nicht gesetzt ist | nicht gesetzt |
| `PFSENSE_ENABLED` | Legacy: Einzelinstanz-Monitoring aktivieren, falls weder Konfigurationsdatei noch `PFSENSE_INSTANCES` gesetzt sind | `false` |
| `PFSENSE_NAME` | Legacy: Anzeigename der Einzelinstanz | `pfSense Main` |
| `PFSENSE_BASE_URL` | Legacy: HTTPS-Basis-URL inklusive optionalem Port, ohne API-Pfad | leer |
| `PFSENSE_API_KEY` | Legacy: API-Key der Einzelinstanz | leer |
| `PFSENSE_POLL_INTERVAL_SECONDS` | Legacy: Polling-Intervall der Einzelinstanz in Sekunden | `60` |

Beispiel für `config/pfsense.json` mit drei Firewalls:

```json
{
  "instances": [
    {
      "id": "pfsense-main",
      "name": "pfSense Main",
      "enabled": true,
      "baseUrl": "https://pfsense-main.example.com:8443",
      "apiKeyEnv": "PFSENSE_MAIN_API_KEY",
      "pollIntervalSeconds": 60
    },
    {
      "id": "pfsense-secondary",
      "name": "pfSense Secondary",
      "enabled": true,
      "baseUrl": "https://pfsense-secondary.example.com:8443",
      "apiKeyEnv": "PFSENSE_SECONDARY_API_KEY",
      "pollIntervalSeconds": 60
    },
    {
      "id": "pfsense-third",
      "name": "pfSense Third",
      "enabled": true,
      "baseUrl": "https://pfsense-third.example.com:8443",
      "apiKeyEnv": "PFSENSE_THIRD_API_KEY",
      "pollIntervalSeconds": 60
    }
  ]
}
```

Die referenzierten Schlüssel und optionalen TLS-Einstellungen bleiben in `.env`:

```dotenv
PFSENSE_MAIN_API_KEY=replace-with-main-key
PFSENSE_SECONDARY_API_KEY=replace-with-secondary-key
PFSENSE_THIRD_API_KEY=replace-with-third-key
PFSENSE_TIMEOUT_MS=5000
PFSENSE_CA_CERT_PATH=/app/certs/pfsense-ca.pem
```

`apiKeyEnv` muss auf den Namen einer Umgebungsvariable zeigen; deren Wert wird nicht in der JSON-Datei gespeichert oder an das Frontend übertragen. Pro Instanz sind `enabled` (Standard `true`), `pollIntervalSeconds` (Standard `60`), `timeoutMs` und `caCertPath` optional. IDs müssen eindeutig sein und dürfen nur Buchstaben, Zahlen, `_` und `-` enthalten.

Änderungen an `config/pfsense.json` werden beim Start eingelesen. Nach Änderungen muss der Container neu gestartet werden, zum Beispiel mit `docker compose restart uptime-topstatus`. Die Datei gewinnt Vorrang, wenn gleichzeitig `PFSENSE_INSTANCES` gesetzt ist. Die älteren Variablen `PFSENSE_ENABLED`, `PFSENSE_NAME`, `PFSENSE_BASE_URL` und `PFSENSE_API_KEY` funktionieren weiterhin für eine einzelne Firewall, sofern weder `PFSENSE_CONFIG_FILE` noch `PFSENSE_INSTANCES` gesetzt ist.

Lege echte Schlüssel nicht im Repository ab und beschränke die Berechtigungen der Schlüssel auf die lesenden GET-Endpunkte `/api/v2/status/system` und `/api/v2/system/packages`. HTTP wird nicht unterstützt. Zertifikate werden gegen den System-Truststore oder gegen die konfigurierte CA-PEM-Datei (`caCertPath` bzw. `PFSENSE_CA_CERT_PATH`) geprüft, die dem Container sicher bereitgestellt werden muss. Für ein selbstsigniertes Zertifikat ohne CA kann die Prüfung nur ausdrücklich abgeschaltet werden: pro Instanz mit `"tlsInsecureSkipVerify": true` oder für alle Instanzen mit `PFSENSE_TLS_INSECURE=true`. Die frühere Node.js-Implementierung hatte die Prüfung ohne konfigurierte CA stillschweigend deaktiviert.

## API und Daten

`GET /api/pfsense/devices` liefert jede konfigurierte Instanz in `devices`. Ist keine Instanz konfiguriert, wird `enabled: false` und eine leere Liste zurückgegeben.

```json
{
  "success": true,
  "enabled": true,
  "devices": [
    {
      "id": "pfsense-main",
      "name": "pfSense Main",
      "hostname": "pfsense.example.com:8443",
      "enabled": true,
      "status": "online",
      "lastSuccess": "2026-11-28T15:00:00.000Z",
      "lastError": null,
      "metrics": {
        "temperatureC": 48.1,
        "cpuUsagePercent": 6.75,
        "memoryUsagePercent": 14,
        "swapUsagePercent": 0,
        "diskUsagePercent": 1,
        "mbufUsagePercent": null,
        "cpuLoadAverage": [0.21, 0.17, 0.12],
        "cpuModel": "Intel(R) Celeron(R) J4125 CPU @ 2.00GHz",
        "cpuCount": 4
      },
      "packageUpdates": {
        "status": "online",
        "lastSuccess": "2026-11-28T15:00:00.000Z",
        "lastError": null,
        "data": {
          "timestamp": "2026-11-28T15:00:00.000Z",
          "packages_total": 2,
          "updates_available": 1,
          "packages": [
            {
              "name": "haproxy",
              "version": "0.61",
              "available_version": "0.62",
              "update_available": true
            },
            {
              "name": "pfBlockerNG-devel",
              "version": "3.2",
              "available_version": "3.2",
              "update_available": false
            }
          ]
        }
      }
    }
  ],
  "timestamp": "2026-11-28T15:00:00.000Z"
}
```

Der Service sendet Updates zusätzlich über den WebSocket `GET /ws` als Nachricht vom Typ `pfsense_devices_update`. Der Schlüssel `lastSuccess` bezeichnet die letzte erfolgreiche Messung und ändert sich bei einem Fehler nicht; `status` wechselt dann auf `unavailable`.

`packageUpdates` hat einen eigenen Status und Zeitstempel. Bei einem Fehler bleiben `data` und `lastSuccess` der letzten erfolgreichen Package-Abfrage erhalten, während `status` auf `unavailable` wechselt und `lastError` den Fehler beschreibt. Vor der ersten erfolgreichen Abfrage ist `data` null. Verbraucher müssen daher den Package-Status prüfen und dürfen alte Daten nicht als aktuellen Status interpretieren. Die Liste der betroffenen Packages ergibt sich aus `data.packages` mit `update_available: true`.

Die pfSense REST API liefert `installed_version`, `latest_version` und das boolesche `update_available`; diese werden ohne eigene Versionsvergleiche übernommen. Ein nicht geliefertes `latest_version` wird als `available_version: null` dargestellt. Leere oder ungültige gelieferte Versionsmetadaten, fehlende installierte Versionen oder fehlende beziehungsweise ungültige Update-Flags führen zu `unavailable`. Fehler der API, einschließlich Authentifizierung, Timeout und nicht verfügbarer Repository-Metadaten, werden protokolliert statt als null Updates gewertet. Die Aktualität der Repository-Metadaten hängt vom Cache der pfSense REST API ab; eine erfolgreiche Abfrage erzwingt keine Aktualisierung dieses Caches.

Eine leere Package-Liste gilt als erfolgreich. Wenn die pfSense-API selbst einen Repository-Fehler als gültige leere Liste oder mit plausiblen, aber veralteten Update-Flags meldet, lässt sich dieser Zustand anhand der Antwort nicht erkennen.

## Aktueller Umfang

Mehrere Instanzen werden über Umgebungsvariablen konfiguriert; Instanzverwaltung über die Oberfläche ist nicht implementiert. Warn- und Kritischschwellen, Status `stale` und Speicherung einer Messwert-Historie sind ebenfalls noch nicht enthalten.
