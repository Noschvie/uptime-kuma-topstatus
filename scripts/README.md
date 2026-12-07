# JavaScript Libraries Download Scripts

Dieses Verzeichnis enthält Scripts zum Herunterladen externer JavaScript-Libraries für lokales Hosting.

## 📋 Verfügbare Scripts

### 1. Python Script (empfohlen - plattformunabhängig)
```bash
python scripts/download-libs.py
```
- ✅ Funktioniert auf allen Plattformen (Windows, Linux, Mac)
- ✅ Fortschrittsanzeige und Fehlerbehandlung
- ✅ Optional: Checksum-Verifikation

### 2. Bash Script (Linux/Mac)
```bash
chmod +x scripts/download-libs.sh
./scripts/download-libs.sh
```

### 3. Batch Script (Windows)
```cmd
scripts\download-libs.cmd
```

## 📦 Heruntergeladene Libraries

Die Scripts laden folgende Libraries herunter:

| Library | Version | Größe | Ziel |
|---------|---------|-------|------|
| Socket.io | 4.8.3 | ~34 KB | `frontend/static/js/socket.io.min.js` |

## 🚀 Verwendung

### Schritt 1: Libraries herunterladen

```bash
# Option A: Python (empfohlen)
python scripts/download-libs.py

# Option B: Bash (Linux/Mac)
./scripts/download-libs.sh

# Option C: Batch (Windows)
scripts\download-libs.cmd
```

### Schritt 2: HTML anpassen (nur template/index.html)

Ändere die Script-Links in `frontend/templates/index.html` (Legacy-Template):

```html
<script src="/static/js/socket.io.min.js"></script>
```

**Hinweis**: Das aktuelle React Frontend (`frontend/src/`) verwendet diese Libraries nicht und ist nicht erforderlich.

### Schritt 3: Docker Image neu bauen

```bash
docker-compose build
```

Das Dockerfile kopiert automatisch alle Dateien aus `frontend/static/` in den Container.

## 📁 Verzeichnisstruktur

```
projektroot/
├── scripts/
│   ├── download-libs.py       # Python Script (plattformunabhängig)
│   ├── download-libs.sh       # Bash Script (Linux/Mac)
│   ├── download-libs.cmd      # Batch Script (Windows)
│   └── README.md              # Diese Datei
├── frontend/
│   ├── static/
│   │   ├── js/
│   │   │   └── socket.io.min.js    # ⬅️ Wird heruntergeladen
│   │   ├── favicon.ico
│   │   └── ...
│   ├── templates/
│   │   └── index.html         # Legacy Template
│   └── src/                   # React Frontend (aktiv)
└── Dockerfile
```

## ⚙️ Git-Konfiguration

### Option A: JS-Dateien ins Repository committen (empfohlen)
**Vorteile:** Vollständig offline-fähig, kein Download beim Klonen nötig

Keine Änderungen an `.gitignore` erforderlich.

### Option B: JS-Dateien nicht committen
**Vorteile:** Kleineres Repository, keine Binary-Dateien

Füge zu `.gitignore` hinzu:
```gitignore
# JavaScript Libraries (werden durch Script heruntergeladen)
frontend/static/js/socket.io.min.js
# Aber nicht das gesamte Verzeichnis ignorieren
!frontend/static/js/.gitkeep
```

Erstelle `.gitkeep`:
```bash
touch frontend/static/js/.gitkeep
```

## 🔄 Updates

Wenn du die Library-Versionen aktualisieren möchtest:

1. Bearbeite die URLs in den Scripts
2. Führe das Script erneut aus
3. Teste die Anwendung
4. Committe die neuen Versionen (falls Option A)

## 🐛 Fehlerbehebung

### "curl: command not found" (Windows)
- curl ist ab Windows 10 (Build 1803) verfügbar
- Alternativ: Verwende das Python-Script

### "Permission denied" (Linux/Mac)
```bash
chmod +x scripts/download-libs.sh
```

### Download schlägt fehl
- Überprüfe Internetverbindung
- Teste die URLs im Browser:
  - https://cdn.socket.io/4.8.3/socket.io.min.js
- Prüfe Firewall/Proxy-Einstellungen

## 📝 Anmerkungen

- Die Scripts überschreiben existierende Dateien ohne Warnung
- Derzeit wird nur Socket.io heruntergeladen (Tailwind wurde durch manuelle CSS-Klassen ersetzt)
- Das aktuelle React Frontend (`frontend/src/`) ist das Haupt-Frontend und benötigt diese Libraries nicht
