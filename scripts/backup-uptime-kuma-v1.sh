#!/bin/bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

VOLUME_DIR="./volumes/uptime-kuma"
DB_FILE="$VOLUME_DIR/kuma.db"
DATE=$(date +%F_%H-%M-%S)
CONTAINER_NAME="uptime-kuma"

if [ ! -d "$VOLUME_DIR" ]; then
    echo "Fehler: $VOLUME_DIR nicht gefunden"
    exit 1
fi

echo "Stoppe Container für konsistentes Backup..."
docker compose stop "$CONTAINER_NAME"

echo "Prüfe Integrität der Datenbank..."
INTEGRITY_RESULT=$(sqlite3 "$DB_FILE" "PRAGMA integrity_check;")
if [ "$INTEGRITY_RESULT" != "ok" ]; then
    echo "WARNUNG: DB-Integritätsprüfung fehlgeschlagen: $INTEGRITY_RESULT"
    echo "Backup wird trotzdem erstellt, aber bitte manuell prüfen!"
else
    echo "DB-Integrität OK."
fi

BACKUP_FILE="uptime-kuma-backup-$DATE.tar.gz"
tar czvf "$BACKUP_FILE" -C ./volumes uptime-kuma
echo "Backup des Volumes erstellt: $BACKUP_FILE"

echo "Verifiziere Archiv..."
if ! tar tzf "$BACKUP_FILE" > /dev/null; then
    echo "FEHLER: Backup-Archiv ist beschädigt! Container wird trotzdem gestartet, aber Backup ist unbrauchbar."
    docker compose start "$CONTAINER_NAME"
    exit 1
fi

# kuma.db im Archiv darf nicht leer sein
DB_SIZE_IN_ARCHIVE=$(tar xzOf "$BACKUP_FILE" uptime-kuma/kuma.db | wc -c)
if [ "$DB_SIZE_IN_ARCHIVE" -eq 0 ]; then
    echo "FEHLER: kuma.db im Archiv ist leer!"
    docker compose start "$CONTAINER_NAME"
    exit 1
fi
echo "Archiv OK, kuma.db Größe im Backup: $DB_SIZE_IN_ARCHIVE Bytes."

echo "Starte Container wieder..."
docker compose start "$CONTAINER_NAME"

if command -v sqlite3 >/dev/null; then
    MONITORS_JSON="uptime-kuma-monitors-$DATE.json"
    sqlite3 "$DB_FILE" <<EOF
.mode json
.headers on
.output $MONITORS_JSON
SELECT * FROM monitor;
.quit
EOF
    echo "Monitore exportiert: $MONITORS_JSON"
fi

echo "Backup abgeschlossen."
