# 🔧 Log Permission Fix

## Problem
```
PermissionError: [Errno 13] Permission denied: '/app/logs/uptime-kuma-topstatus.log'
```

## Ursache
Der Container läuft als User `appuser` (UID 1000), aber das Volume `/app/logs` hat falsche Permissions vom Host.

## ✅ Lösung

### Schritt 1: Alte Struktur aufräumen
```bash
# Stoppe Container
docker-compose down

# Lösche altes logs Verzeichnis
rm -rf app/logs

# Erstelle neues logs Verzeichnis (im Root)
mkdir -p logs
chmod 755 logs
```

### Schritt 2: Neue Projektstruktur
```
uptime-kuma-topstatus/
├── main.py
├── requirements.txt
├── Dockerfile
├── docker-compose.yml
├── .env
├── templates/
│   └── index.html
├── static/
│   ├── favicon.ico
│   ├── favicon-16x16.png
│   ├── favicon-32x32.png
│   └── apple-touch-icon.png
└── logs/                    ← NEU: Direkt im Root!
    └── (wird automatisch erstellt)
```

### Schritt 3: Container neu bauen
```bash
# Neu bauen
docker-compose build --no-cache

# Starten
docker-compose up -d

# Logs prüfen
docker logs -f uptime-kuma-topstatus
```

### Schritt 4: Verifizieren
```bash
# Warte 10 Sekunden, dann:
ls -lh logs/

# Sollte zeigen:
# -rw-r--r-- 1 user user 1.2K Nov 15 16:30 uptime-kuma-topstatus.log

# Log-Inhalt anzeigen
tail -f logs/uptime-kuma-topstatus.log
```

## 🔍 Alternative: Permissions manuell fixen

Falls es immer noch nicht geht:

### Option A: Ownership ändern
```bash
# Setze Owner auf UID 1000 (appuser im Container)
sudo chown -R 1000:1000 logs/
chmod 755 logs/
```

### Option B: 777 Permissions (nicht empfohlen, aber funktioniert)
```bash
chmod 777 logs/
```

### Option C: Host-User anpassen
Wenn dein Host-User nicht UID 1000 ist:

```bash
# Finde deine UID
id -u

# Beispiel: Wenn UID = 1001
# In docker-compose.yml ändern:
user: "1001:1001"
```

## 🐛 Troubleshooting

### Container startet nicht?
```bash
# Logs checken
docker logs uptime-kuma-topstatus

# Container Shell öffnen (als root)
docker run -it --rm --entrypoint /bin/bash uptime-kuma-topstatus

# Im Container prüfen:
ls -la /app/
ls -la /app/logs/
whoami  # Sollte "appuser" sein
id      # Sollte "uid=1000(appuser)" sein
```

### Logs werden nicht erstellt?
```bash
# Prüfe ob Volume korrekt gemountet ist
docker inspect uptime-kuma-topstatus | grep -A 10 Mounts

# Sollte zeigen:
# "Source": "/dein/pfad/logs",
# "Destination": "/app/logs",
```

### Permission denied bleibt?
```bash
# Als letzter Ausweg: Logging in main.py auf stdout umstellen

# In main.py ändern:
logging.basicConfig(
    level=logging.DEBUG,
    format='%(asctime)s - %(levelname)s - %(message)s',
    handlers=[
        logging.StreamHandler()  # Nur Console, keine Datei
    ]
)

# Dann logs via:
docker logs -f uptime-kuma-topstatus
```

## ✅ Empfohlene finale Konfiguration

**docker-compose.yml:**
```yaml
volumes:
  - ./logs:/app/logs
user: "1000:1000"
```

**Host:**
```bash
mkdir -p logs
chmod 755 logs
# Optional: chown 1000:1000 logs
```

**Dockerfile:**
```dockerfile
RUN mkdir -p /app/logs && \
    chown -R appuser:appuser /app
USER appuser
```

Nach diesen Schritten sollte alles funktionieren! 🚀