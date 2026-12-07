# Uptime Kuma – Update-Prozedur

Zusammenfassung des Vorgehens für Version-Upgrades von Uptime Kuma (Docker), inkl. Backup, Restore und Testinstanz. Erprobt bei der Update-Kette **2.0.2 → 2.1.3 → 2.2.1 → 2.3.2 → 2.4.0**.

## Grundprinzip

Für jeden Versionssprung:

1. Frisches Backup von Produktiv erstellen
2. Backup auf einer separaten **Testinstanz** einspielen
3. Migration auf der Testinstanz durchführen und prüfen
4. Erst wenn das sauber läuft: gleichen Schritt auf Produktiv wiederholen

So wird jede Migration vorab isoliert getestet, bevor sie das Produktivsystem betrifft.

## Verzeichnisse

- Produktiv: `~/Uptime-kuma/`
- Testinstanz: `~/Uptime-kuma-restore-test/` (wird pro Test-Session neu angelegt/geleert)

## 1. Backup-Script

`backup-uptime-kuma-v1.sh` – liegt in `~/Uptime-kuma/`

Ablauf:
1. Container stoppen (für konsistentes Backup, kein Zugriff während des Packens)
2. **Integritätscheck der DB** (`PRAGMA integrity_check;`) – bricht Fehler nicht sofort ab, warnt aber deutlich
3. `tar czvf` des kompletten Volumes (`kuma.db`, `screenshots/`, `upload/`, `docker-tls/`, `db-config.json`)
4. **Archiv-Verifizierung** (`tar tzf`) – Abbruch mit Fehlercode bei beschädigtem Archiv
5. Prüfung, dass `kuma.db` im Archiv nicht 0 Byte ist
6. Container wieder starten
7. Zusätzlich: Monitore als JSON exportieren (nur zur Ansicht/Diff, kein Ersatz fürs eigentliche Backup)

```bash
cd ~/Uptime-kuma
./backup-uptime-kuma-v1.sh
```

Ergebnis: `uptime-kuma-backup-<timestamp>.tar.gz` + `uptime-kuma-monitors-<timestamp>.json`

## 2. Restore (auf Produktiv, im Ernstfall)

```bash
docker compose stop uptime-kuma
mv ./volumes/uptime-kuma "./volumes/uptime-kuma.old-$(date +%F_%H-%M-%S)"   # alten Stand sichern statt löschen
tar xzvf uptime-kuma-backup-<timestamp>.tar.gz -C ./volumes
docker compose start uptime-kuma
```

## 3. Testinstanz aufsetzen

Separates Verzeichnis, eigener Port, eigener Container-Name – läuft parallel zu Produktiv ohne Kollision:

```bash
mkdir -p ~/Uptime-kuma-restore-test/volumes
cd ~/Uptime-kuma-restore-test
tar xzvf ~/Uptime-kuma/uptime-kuma-backup-<timestamp>.tar.gz -C ./volumes
```

`docker-compose.yml` in `~/Uptime-kuma-restore-test/`:
```yaml
services:
  uptime-kuma-test:
    image: louislam/uptime-kuma:<aktuelle-version>
    container_name: uptime-kuma-test
    volumes:
      - ./volumes/uptime-kuma:/app/data
    ports:
      - "3002:3001"
    restart: unless-stopped
```

```bash
docker compose up -d
```
→ GUI-Test auf `http://<server-ip>:3002`

## 4. Migration auf Testinstanz prüfen

```bash
sed -i 's/louislam\/uptime-kuma:<alt>/louislam\/uptime-kuma:<neu>/' docker-compose.yml
docker compose up -d
docker compose logs -f uptime-kuma-test
```

Prüfpunkte:
- Migrations-Meldungen in den Logs, keine Fehler/Stacktraces
- `docker compose ps` → Status "Up" / "healthy", kein Crashloop
- GUI-Funktionstest: Monitore + Historie vorhanden, Benachrichtigungen/Status-Pages intakt, Login funktioniert

## 5. Gleicher Schritt auf Produktiv

```bash
cd ~/Uptime-kuma
sed -i 's/louislam\/uptime-kuma:<alt>/louislam\/uptime-kuma:<neu>/' docker-compose.yml
docker compose up -d
docker compose logs -f uptime-kuma
```

Gleiche Prüfpunkte wie auf der Testinstanz.

## 6. Nächster Versionssprung

Testinstanz zurücksetzen mit **neuem** Produktiv-Backup (nicht einfach weiter hochziehen, sonst divergiert der Teststand):

```bash
cd ~/Uptime-kuma-restore-test
docker compose down
rm -rf ./volumes/uptime-kuma
mkdir -p ./volumes
tar xzvf ~/Uptime-kuma/uptime-kuma-backup-<neuer-timestamp>.tar.gz -C ./volumes
```

Dann wieder ab Schritt 3/4 fortsetzen.

## 7. Abschluss nach der letzten Version

```bash
# finales Backup auf dem neuen Stand
cd ~/Uptime-kuma
./backup-uptime-kuma-v1.sh

# Testinstanz aufräumen
cd ~/Uptime-kuma-restore-test
docker compose down
cd ~
rm -rf ~/Uptime-kuma-restore-test
```

## 8. Alte Docker Images aufräumen

```bash
docker images louislam/uptime-kuma      # Übersicht
docker rmi louislam/uptime-kuma:<alte-version>   # gezielt entfernen
docker image prune                       # dangling Images
docker system df                         # Kontrolle
```

## Erkenntnisse aus diesem Durchlauf

- Vor jedem Sprung neues Backup ziehen, nicht nur einmal am Anfang.
- Release Notes vor jedem Upgrade kurz prüfen (Breaking Changes, DB-Schema-Änderungen, Sicherheitsfixes).
- Container kurz stoppen für ein konsistentes SQLite-Backup (Alternative ohne Downtime: `sqlite3 kuma.db ".backup kuma.db.bak"`, Online-Backup-API).
- JWT-Token/Login bleibt nach Restore auf der Testinstanz gültig – kein manuelles Re-Login zwingend nötig, aber trotzdem als Funktionstest sinnvoll.
- Testinstanz nach jedem Sprung mit frischem Backup neu aufsetzen statt weiter hochzuziehen, um sauber vom tatsächlichen Produktivstand zu testen.
