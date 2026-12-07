# Uptime Kuma Topstatus

Eine production-ready Python-Anwendung, die Monitoring-Metriken von Uptime Kuma abruft und über eine Web GUI mit Echtzeit-Updates und MQTT publiziert.

## 📋 Features

- ✅ Automatisches Polling von Uptime Kuma Metrics (konfigurierbar)
- 📊 Aggregierte Status-Übersicht (UP, DOWN, PENDING, MAINTENANCE)
- 🔄 MQTT Publishing mit QoS und Retain-Support
- 💚 Last Will and Testament (LWT) für Verbindungsstatus
- 🔒 Authentifizierung für Uptime Kuma und MQTT
- 🌐 Moderne Web GUI mit Echtzeit-Updates via WebSocket
- 🛡️ Optionales pfSense-Systemmonitoring für mehrere Firewalls (Details: [pfSense-Monitoring](docs/PFSENSE-MONITOR.md))
- 🔧 Production-ready mit Thread-Safety und Auto-Reconnect
- 🐳 Docker-ready mit Non-Root User
- 📝 Umfangreiches Logging mit konfigurierbaren Log-Levels
- ⚡ Exponential Backoff bei MQTT-Reconnects
- 🚀 Graceful Shutdown mit ordentlichem Cleanup

## 🚀 Schnellstart

### Docker Compose

```yaml
services:
  topstatus:
    build: .
    container_name: uptime-kuma-topstatus
    env_file: .env
    ports:
      - "5000:5000"  # Web GUI Port
    volumes:
      - ./logs:/app/logs
    restart: unless-stopped
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:5000/api/health"]
      interval: 30s
      timeout: 10s
      retries: 3
```

## ⚙️ Konfiguration

Erstelle eine `.env` Datei im Projekt-Root:

```bash
# MQTT Configuration
MQTT_BROKER=mqtt.example.com
MQTT_PORT=1883
MQTT_USERNAME=your_mqtt_user
MQTT_PASSWORD=your_mqtt_password
MQTT_KEEPALIVE=60
MQTT_TOPIC=neunzehn/UptimeKumaTopstatus

# Uptime Kuma Configuration
UPTIME_KUMA_URL=https://status.example.com/metrics
UPTIME_KUMA_USERNAME=your_uptime_user
UPTIME_KUMA_PASSWORD=your_uptime_password

# Application Configuration
WEB_PORT=5000
POLL_INTERVAL=30
USE_PRODUCTION_SERVER=true

# Flask Secret Key (Optional - wird automatisch generiert wenn nicht gesetzt)
# Generiere mit: python -c "import secrets; print(secrets.token_hex(32))"
FLASK_SECRET_KEY=your-random-secret-key-here
```

### Umgebungsvariablen

| Variable | Beschreibung | Erforderlich | Standard |
|----------|--------------|--------------|----------|
| `MQTT_BROKER` | MQTT Broker Hostname/IP | ✅ Ja | - |
| `MQTT_PORT` | MQTT Broker Port | ❌ Nein | 1883 |
| `MQTT_USERNAME` | MQTT Benutzername | ✅ Ja | - |
| `MQTT_PASSWORD` | MQTT Passwort | ✅ Ja | - |
| `MQTT_KEEPALIVE` | MQTT Keepalive in Sekunden | ❌ Nein | 60 |
| `MQTT_TOPIC` | Topic für Metrics | ✅ Ja | - |
| `UPTIME_KUMA_URL` | Uptime Kuma Metrics URL | ✅ Ja | - |
| `UPTIME_KUMA_USERNAME` | Uptime Kuma Username | ✅ Ja | - |
| `UPTIME_KUMA_PASSWORD` | Uptime Kuma Passwort | ✅ Ja | - |
| `WEB_PORT` | Port für Web GUI | ❌ Nein | 5000 |
| `POLL_INTERVAL` | Polling-Intervall in Sekunden | ❌ Nein | 30 |
| `USE_PRODUCTION_SERVER` | Production Mode aktivieren | ❌ Nein | false |
| `FLASK_SECRET_KEY` | Flask Secret Key | ❌ Nein | auto-generiert |

## 📊 MQTT Output

Die Anwendung publiziert alle 30 Sekunden (konfigurierbar) JSON-Daten im folgenden Format:

```json
{
  "Timestamp": "14:30:45",
  "UP": 42,
  "DOWN": 2,
  "MAINTENANCE": 1,
  "PENDING": 0
}
```

### MQTT Topics

- **Metrics**: `<MQTT_TOPIC>` (konfigurierbar via .env)
- **LWT Status**: `neunzehn/UptimeKumaTopstatus/status`
  - `online` - Anwendung läuft
  - `offline` - Anwendung gestoppt/getrennt

## 🏠 Home Assistant Integration

```yaml
# configuration.yaml
mqtt:
  sensor:
    - name: "Uptime Kuma - Services UP"
      state_topic: "neunzehn/UptimeKumaTopstatus"
      value_template: "{{ value_json.UP }}"
      unit_of_measurement: "services"
      icon: mdi:check-circle
      
    - name: "Uptime Kuma - Services DOWN"
      state_topic: "neunzehn/UptimeKumaTopstatus"
      value_template: "{{ value_json.DOWN }}"
      unit_of_measurement: "services"
      icon: mdi:alert-circle
      
    - name: "Uptime Kuma - Services Maintenance"
      state_topic: "neunzehn/UptimeKumaTopstatus"
      value_template: "{{ value_json.MAINTENANCE }}"
      unit_of_measurement: "services"
      icon: mdi:wrench
      
    - name: "Uptime Kuma - Services Pending"
      state_topic: "neunzehn/UptimeKumaTopstatus"
      value_template: "{{ value_json.PENDING }}"
      unit_of_measurement: "services"
      icon: mdi:clock-outline
      
  binary_sensor:
    - name: "Uptime Kuma Topstatus Online"
      state_topic: "neunzehn/UptimeKumaTopstatus/status"
      payload_on: "online"
      payload_off: "offline"
      device_class: connectivity
```

## 📁 Projektstruktur

```
uptime-kuma-topstatus/
├── .env                # Umgebungsvariablen (nicht in Git!)
├── .env.example        # Beispiel-Konfiguration
├── .gitignore          # Git Ignore-Datei
├── README.md           # Diese Datei
├── requirements.txt    # Python Dependencies
├── main.py             # Hauptanwendung
├── templates/
│   └── index.html      # Web GUI Template
├── static/
│   └── (CSS/JS)        # Statische Dateien
└── logs/
    └── uptime-kuma-topstatus.log
```

## 🌐 Web GUI

Nach dem Start ist das Dashboard erreichbar unter:

```
http://localhost:5000
```

Oder von anderen Geräten im Netzwerk:

```
http://<host-ip>:5000
```

### ✨ Features der Web GUI

#### 🔴 Real-time Updates
- **WebSocket-Verbindung** für sofortige Updates (Threading-Mode)
- **Live-Status** von MQTT und WebSocket
- **Automatische Reconnects** bei Verbindungsverlust
- **Thread-safe** State-Management

#### 📊 Dashboard-Elemente

1. **Header mit Status-Badges**
   - WebSocket Connection Status (grün/rot)
   - MQTT LWT Status (blau/grau)
   - Last Update Timestamp

2. **Overview Card**
   - Total Services
   - Uptime Percentage
   - Visual Progress Bar

3. **Status Cards** (4 Karten)
   - Services UP (grün)
   - Services DOWN (rot)
   - Services in Maintenance (orange)
   - Services Pending (blau)

4. **Distribution Bars**
   - Prozentuale Verteilung aller Status
   - Animierte Balken

#### 🎨 Design
- Modernes, responsives Design
- Tailwind CSS Framework
- Animationen und Transitions
- Mobile-optimiert

## 📊 API-Endpoints

Die Anwendung stellt folgende REST-Endpoints bereit:

### GET `/`
- **Beschreibung**: Web Dashboard (HTML)
- **Response**: HTML-Seite

### GET `/api/metrics`
- **Beschreibung**: Aktuelle Metriken als JSON
- **Response**:
```json
{
  "metrics": {
    "Timestamp": "14:30:45",
    "UP": 42,
    "DOWN": 2,
    "MAINTENANCE": 1,
    "PENDING": 0
  },
  "mqtt_status": "online",
  "connected": true
}
```

### GET `/api/health`
- **Beschreibung**: Health-Check Endpoint für Monitoring
- **Response**:
```json
{
  "status": "healthy",
  "mqtt_connected": true,
  "timestamp": "2026-01-10T15:30:45.123456"
}
```

### GET `/api/pfsense/devices`
- **Beschreibung**: Status und normalisierte Systemmetriken aller konfigurierten pfSense-Instanzen
- **Konfiguration**: `config/pfsense.json` (per Volume nach `/app/config/pfsense.json` eingebunden); API-Schlüssel werden über Umgebungsvariablen bereitgestellt. Details und Legacy-Konfiguration siehe [pfSense-Monitoring](docs/PFSENSE-MONITOR.md)

### WebSocket Events (Socket.IO)

#### Client → Server
- `connect` - Verbindung hergestellt

#### Server → Client
- `metrics_update` - Neue Metriken verfügbar (Payload: metrics object)
- `mqtt_status` - MQTT-Status geändert (Payload: {status: "online"|"offline"})
- `pfsense_devices_update` - pfSense-Status und Systemmetriken aktualisiert
- `disconnect` - Verbindung getrennt

## 🔧 Konfiguration

### Port ändern

In der `.env` Datei:

```bash
WEB_PORT=8080  # Ändere auf gewünschten Port
```

In `docker-compose.yml`:

```yaml
ports:
  - "8080:8080"  # Host:Container
```

### Polling-Intervall anpassen

```bash
# .env
POLL_INTERVAL=60  # Alle 60 Sekunden (empfohlen: 30-120)
```

### Production Mode aktivieren

```bash
# .env
USE_PRODUCTION_SERVER=true
```

**Hinweis**: Der Production Mode ändert nur das Logging-Verhalten. Die Anwendung verwendet Flask-SocketIO's eingebauten Server (Werkzeug), der für bis zu 10 gleichzeitige WebSocket-Clients perfekt geeignet ist.

### Reverse Proxy (Nginx)

```nginx
server {
    listen 80;
    server_name status.example.com;

    location / {
        proxy_pass http://localhost:5000;
        proxy_http_version 1.1;
        
        # WebSocket Support
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        
        # Timeouts für WebSocket
        proxy_connect_timeout 7d;
        proxy_send_timeout 7d;
        proxy_read_timeout 7d;
    }
}
```

### Reverse Proxy (Traefik)

```yaml
labels:
  - "traefik.enable=true"
  - "traefik.http.routers.topstatus.rule=Host(`status.example.com`)"
  - "traefik.http.services.topstatus.loadbalancer.server.port=5000"
  # WebSocket Support
  - "traefik.http.routers.topstatus.middlewares=websocket-headers"
```

## 🔍 Logging

Logs werden nach geschrieben:
- **Console**: Stdout für Docker/systemd
- **File**: `logs/uptime-kuma-topstatus.log`

Log-Level: `DEBUG` (alle Informationen werden geloggt)

### Log-Formate

```
2026-01-10 15:30:45,123 - INFO - MQTT: Successfully connected to MQTT Broker
2026-01-10 15:30:45,234 - INFO - Processed metrics: UP=42, DOWN=2, PENDING=0, MAINTENANCE=1
2026-01-10 15:30:45,345 - WARNING - MQTT: Cannot publish - not connected
2026-01-10 15:30:45,456 - ERROR - Request error: Connection refused
```

## 🛠 Troubleshooting

### Container startet nicht

```bash
# Logs anzeigen
docker logs uptime-kuma-topstatus

# Umgebungsvariablen prüfen
docker exec uptime-kuma-topstatus env | grep -E 'MQTT|UPTIME'

# Fehlende Environment-Variablen
# Die App zeigt genau welche Variablen fehlen
```

### MQTT Connection Timeout

```bash
# MQTT Broker Erreichbarkeit prüfen
telnet your-mqtt-broker 1883

# Credentials testen
mosquitto_sub -h your-mqtt-broker -u username -P password -t test

# MQTT Reconnect prüfen (exponential backoff)
# Die App versucht automatisch 10x zu reconnecten mit steigenden Intervallen
docker logs -f uptime-kuma-topstatus | grep "MQTT"
```

### Keine Metriken empfangen

- ✅ Uptime Kuma URL korrekt? (sollte auf `/metrics` enden)
- ✅ Credentials für Uptime Kuma korrekt?
- ✅ MQTT Topic korrekt in Home Assistant konfiguriert?
- ✅ Uptime Kuma erreichbar? (HTTP Basic Auth funktioniert?)

### Web GUI lädt nicht

```bash
# Prüfe ob Port frei ist
netstat -tulpn | grep 5000
# oder
ss -tulpn | grep 5000

# Prüfe Container-Logs
docker logs uptime-kuma-topstatus

# Prüfe Health-Status
curl http://localhost:5000/api/health

# Response sollte sein:
# {"status":"healthy","mqtt_connected":true,"timestamp":"..."}
```

### WebSocket verbindet nicht

```bash
# Prüfe ob Socket.IO läuft
curl http://localhost:5000/socket.io/?EIO=4&transport=polling

# Firewall-Regel hinzufügen
sudo ufw allow 5000/tcp

# Browser Console prüfen (F12)
# Sollte zeigen: "Socket.IO connection established"
```

### "RuntimeError: Cannot obtain socket from WSGI environment"

**Ursache**: Dieser Fehler trat auf wenn Waitress als WSGI-Server verwendet wurde. Waitress unterstützt keine WebSockets.

**Lösung**: Die aktuelle Version verwendet Flask-SocketIO's eingebauten Server (Werkzeug), der WebSockets unterstützt. Dieser Fehler sollte nicht mehr auftreten.

### Keine Daten sichtbar

```bash
# Prüfe MQTT-Verbindung im Backend
docker logs uptime-kuma-topstatus | grep "MQTT.*connected"

# Teste API-Endpoint
curl http://localhost:5000/api/metrics

# Sollte aktuelles metrics JSON zurückgeben
```

### Log-Dateien prüfen

```bash
# Im Container
docker exec uptime-kuma-topstatus cat /app/logs/uptime-kuma-topstatus.log

# Lokal
tail -f logs/uptime-kuma-topstatus.log

# Nur Fehler anzeigen
grep ERROR logs/uptime-kuma-topstatus.log

# Nur MQTT-bezogene Logs
grep MQTT logs/uptime-kuma-topstatus.log
```

## 🔒 Sicherheit

### Flask Secret Key

Die Anwendung verwendet einen Secret Key für Flask's Session-Handling (aktuell nicht aktiv genutzt, aber Best Practice).

```bash
# Generiere einen sicheren Key
python -c "import secrets; print(secrets.token_hex(32))"

# Füge in .env hinzu
FLASK_SECRET_KEY=<generierter-key>
```

**Hinweis**: Wenn kein Key gesetzt ist, wird automatisch einer generiert. In Production sollten Sie einen festen Key setzen.

### HTTPS mit Let's Encrypt

```bash
# Certbot installieren
sudo apt install certbot python3-certbot-nginx

# Zertifikat erstellen
sudo certbot --nginx -d status.example.com

# Nginx config wird automatisch angepasst für HTTPS
```

### Basis-Authentifizierung (Optional)

Für zusätzliche Sicherheit können Sie HTTP Basic Auth vor die Anwendung schalten:

**Nginx:**
```nginx
location / {
    auth_basic "Restricted";
    auth_basic_user_file /etc/nginx/.htpasswd;
    
    proxy_pass http://localhost:5000;
    # ... rest der config
}
```

**Traefik:**
```yaml
labels:
  - "traefik.http.middlewares.auth.basicauth.users=user:$$apr1$$..."
  - "traefik.http.routers.topstatus.middlewares=auth"
```

## 📱 Mobile Ansicht

Das Dashboard ist vollständig responsiv und funktioniert auf:
- 📱 Smartphones (iOS/Android)
- 📲 Tablets
- 💻 Desktop-Browsern
- 🖥️ Large Displays

## 🏗️ Architektur & Performance

### Threading Model

Die Anwendung verwendet **Threading Mode** (nicht eventlet/gevent) aus folgenden Gründen:

- ✅ **Maximum Compatibility**: Funktioniert perfekt mit paho-mqtt
- ✅ **No Monkey-Patching**: Vermeidet subtile Bugs durch Patching
- ✅ **Cross-Platform**: Funktioniert auf Windows, Linux, Mac
- ✅ **Sufficient Performance**: Perfekt für 10-50 gleichzeitige WebSocket-Clients

### Thread Safety

- **RLock** for shared state (mqtt_connected, mqtt_status, latest_metrics)
- Thread-safe Properties mit Gettern/Settern
- Keine Race Conditions bei concurrent access

### MQTT Reconnect Strategie

- **Exponential Backoff**: 5s → 7.5s → 11.25s → ... max 60s
- **Max Retries**: 10 Versuche
- **Non-Blocking**: Reconnects laufen in separatem Thread

### Graceful Shutdown

- Proper LWT (Last Will Testament) Handling
- `wait_for_publish()` für finale Messages
- Sauberes Cleanup aller Threads und Connections

## 🧪 Entwicklung & Testing

### Manueller Test

```bash
# MQTT Publish testen
mosquitto_pub -h mqtt-broker -u user -P pass \
  -t neunzehn/UptimeKumaTopstatus \
  -m '{"Timestamp":"15:30:45","UP":10,"DOWN":0,"MAINTENANCE":0,"PENDING":0}'

# Uptime Kuma Metrics abrufen
curl -u username:password https://status.example.com/metrics

# Health Check
curl http://localhost:5000/api/health

# WebSocket Test (benötigt wscat)
npm install -g wscat
wscat -c ws://localhost:5000/socket.io/?EIO=4&transport=websocket
```

### Performance Monitoring

Die Anwendung logged automatisch:
- Request-Zeiten zu Uptime Kuma
- MQTT Publish-Status
- WebSocket Connection Events
- Thread-Anzahl und Status

### Dependencies Update

```bash
# Aktuelle Versionen prüfen
pip list --outdated

# Update durchführen
pip install --upgrade -r requirements.txt

# Neue requirements.txt generieren
pip freeze > requirements.txt
```

## 🚀 Production Deployment

### Docker Production Setup

```yaml
# docker-compose.prod.yml
services:
  topstatus:
    build: .
    container_name: uptime-kuma-topstatus
    restart: unless-stopped
    env_file: .env
    ports:
      - "5000:5000"
    volumes:
      - ./logs:/app/logs:rw
    networks:
      - monitoring
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:5000/api/health"]
      interval: 30s
      timeout: 10s
      retries: 3
      start_period: 40s
    logging:
      driver: "json-file"
      options:
        max-size: "10m"
        max-file: "3"

networks:
  monitoring:
    driver: bridge
```

## 📄 Lizenz

MIT License - siehe LICENSE Datei

## 🤝 Contributing

Pull Requests sind willkommen! Für größere Änderungen bitte zuerst ein Issue öffnen.

### Contribution Guidelines

1. Fork das Repository
2. Erstelle einen Feature Branch (`git checkout -b feature/AmazingFeature`)
3. Commit deine Änderungen (`git commit -m 'Add some AmazingFeature'`)
4. Push zum Branch (`git push origin feature/AmazingFeature`)
5. Öffne einen Pull Request

## 📞 Support

Bei Problemen bitte ein Issue im GitHub Repository erstellen.

## 🔄 Changelog

### Version 2.1.0 (Januar 2026)
- ✨ Thread-safe state management mit RLock
- ✨ Exponential backoff für MQTT reconnects
- ✨ Graceful shutdown mit proper LWT handling
- 🐛 Fix: WebSocket support (entfernt Waitress, nutzt Werkzeug)
- 🐛 Fix: Race conditions in shared state
- 📝 Umfangreiche Dokumentation und Code-Kommentare
- 🔧 Auto-generation von FLASK_SECRET_KEY

### Version 2.0 (Januar 2026)
- ✨ Web GUI mit Echtzeit-Updates
- ✨ REST API Endpoints
- ✨ WebSocket Integration
- 📊 Modernes Dashboard-Design

### Version 1.0
- ✨ Initial Release
- ✨ MQTT Publishing
- ✨ Uptime Kuma Integration

---

**Version**: 2.1.0  
**Autor**: Norbert Schemmer  
**Letzte Aktualisierung**: Januar 2026  
**Python Version**: 3.11+  
**License**: MIT