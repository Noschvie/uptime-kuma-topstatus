#!/bin/bash
set -euo pipefail

BACKUP_FILE="$1"   # z.B. uptime-kuma-backup-2026-07-16_10-00-00.tar.gz
CONTAINER_NAME="uptime-kuma"

if [ -z "$BACKUP_FILE" ] || [ ! -f "$BACKUP_FILE" ]; then
    echo "Nutzung: $0 <backup-datei.tar.gz>"
    exit 1
fi

echo "Stoppe Container..."
docker compose stop "$CONTAINER_NAME"

echo "Sichere aktuelles Volume vorsichtshalber..."
mv ./volumes/uptime-kuma "./volumes/uptime-kuma.old-$(date +%F_%H-%M-%S)"

echo "Entpacke Backup..."
tar xzvf "$BACKUP_FILE" -C ./volumes

echo "Starte Container..."
docker compose start "$CONTAINER_NAME"

echo "Restore abgeschlossen. Altes Volume liegt noch unter uptime-kuma.old-* zur Kontrolle."
