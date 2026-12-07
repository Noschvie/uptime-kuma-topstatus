# Uptime Kuma Topstatus

A production-ready Python application that retrieves monitoring metrics from Uptime Kuma and publishes them through a web GUI with real-time updates and MQTT.

## 📋 Features

- ✅ Automatic polling of Uptime Kuma metrics (configurable)
- 📊 Aggregated status overview (UP, DOWN, PENDING, MAINTENANCE)
- 🔄 MQTT publishing with QoS and retain support
- 💚 Last Will and Testament (LWT) for connection status
- 🔒 Authentication for Uptime Kuma and MQTT
- 🌐 Modern web GUI with real-time updates via WebSocket
- 🛡️ Optional pfSense system monitoring for multiple firewalls (details: [pfSense monitoring](docs/PFSENSE-MONITOR.md))
- 🔧 Production-ready with thread safety and automatic reconnection
- 🐳 Docker-ready with a non-root user
- 📝 Comprehensive logging with configurable log levels
- ⚡ Exponential backoff for MQTT reconnections
- 🚀 Graceful shutdown with proper cleanup

## 🚀 Quick Start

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

## ⚙️ Configuration

Create a `.env` file in the project root:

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

# Flask Secret Key (optional - automatically generated if not set)
# Generate with: python -c "import secrets; print(secrets.token_hex(32))"
FLASK_SECRET_KEY=your-random-secret-key-here
```

### Environment Variables

| Variable | Description | Required | Default |
|----------|--------------|--------------|----------|
| `MQTT_BROKER` | MQTT broker hostname/IP | ✅ Yes | - |
| `MQTT_PORT` | MQTT broker port | ❌ No | 1883 |
| `MQTT_USERNAME` | MQTT username | ✅ Yes | - |
| `MQTT_PASSWORD` | MQTT password | ✅ Yes | - |
| `MQTT_KEEPALIVE` | MQTT keepalive in seconds | ❌ No | 60 |
| `MQTT_TOPIC` | Topic for metrics | ✅ Yes | - |
| `UPTIME_KUMA_URL` | Uptime Kuma metrics URL | ✅ Yes | - |
| `UPTIME_KUMA_USERNAME` | Uptime Kuma username | ✅ Yes | - |
| `UPTIME_KUMA_PASSWORD` | Uptime Kuma password | ✅ Yes | - |
| `WEB_PORT` | Web GUI port | ❌ No | 5000 |
| `POLL_INTERVAL` | Polling interval in seconds | ❌ No | 30 |
| `USE_PRODUCTION_SERVER` | Enable production mode | ❌ No | false |
| `FLASK_SECRET_KEY` | Flask secret key | ❌ No | auto-generated |

## 📊 MQTT Output

The application publishes JSON data every 30 seconds (configurable) in the following format:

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

- **Metrics**: `<MQTT_TOPIC>` (configurable via .env)
- **LWT Status**: `neunzehn/UptimeKumaTopstatus/status`
  - `online` - application is running
  - `offline` - application stopped/disconnected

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

## 📁 Project Structure

```
uptime-kuma-topstatus/
├── .env                # Environment variables (not in Git!)
├── .env.example        # Example configuration
├── .gitignore          # Git ignore file
├── README.md           # This file
├── requirements.txt    # Python Dependencies
├── main.py             # Main application
├── templates/
│   └── index.html      # Web GUI Template
├── static/
│   └── (CSS/JS)        # Static files
└── logs/
    └── uptime-kuma-topstatus.log
```

## 🌐 Web GUI

After startup, the dashboard is available at:

```
http://localhost:5000
```

Or from other devices on the network:

```
http://<host-ip>:5000
```

### ✨ Web GUI Features

#### 🔴 Real-time Updates
- **WebSocket connection** for immediate updates (threading mode)
- **Live status** of MQTT and WebSocket
- **Automatic reconnection** if the connection is lost
- **Thread-safe** state management

#### 📊 Dashboard Elements

1. **Header with status badges**
   - WebSocket Connection Status (green/red)
   - MQTT LWT Status (blue/gray)
   - Last Update Timestamp

2. **Overview Card**
   - Total Services
   - Uptime Percentage
   - Visual Progress Bar

3. **Status Cards** (4 cards)
   - Services UP (green)
   - Services DOWN (red)
   - Services in Maintenance (orange)
   - Services Pending (blue)

4. **Distribution Bars**
   - Percentage distribution of all statuses
   - Animated bars

#### 🎨 Design
- Modern, responsive design
- Tailwind CSS Framework
- Animations and transitions
- Optimized for mobile devices

## 📊 API Endpoints

The application provides the following REST endpoints:

### GET `/`
- **Description**: Web dashboard (HTML)
- **Response**: HTML page

### GET `/api/metrics`
- **Description**: Current metrics as JSON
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
- **Description**: Health-check endpoint for monitoring
- **Response**:
```json
{
  "status": "healthy",
  "mqtt_connected": true,
  "timestamp": "2026-01-10T15:30:45.123456"
}
```

### GET `/api/pfsense/devices`
- **Description**: Status and normalized system metrics for all configured pfSense instances
- **Configuration**: `config/pfsense.json` (mounted as a volume at `/app/config/pfsense.json`); API keys are supplied through environment variables. For details and legacy configuration, see [pfSense monitoring](docs/PFSENSE-MONITOR.md)

### WebSocket Events (Socket.IO)

#### Client → Server
- `connect` - connection established

#### Server → Client
- `metrics_update` - new metrics available (payload: metrics object)
- `mqtt_status` - MQTT status changed (payload: {status: "online"|"offline"})
- `pfsense_devices_update` - pfSense status and system metrics updated
- `disconnect` - connection closed

## 🔧 Configuration

### Change the Port

In the `.env` file:

```bash
WEB_PORT=8080  # Change to the desired port
```

In `docker-compose.yml`:

```yaml
ports:
  - "8080:8080"  # Host:Container
```

### Adjust the Polling Interval

```bash
# .env
POLL_INTERVAL=60  # Every 60 seconds (recommended: 30-120)
```

### Enable Production Mode

```bash
# .env
USE_PRODUCTION_SERVER=true
```

**Note**: Production mode only changes logging behavior. The application uses Flask-SocketIO's built-in server (Werkzeug), which is well suited for up to 10 concurrent WebSocket clients.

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
        
        # Timeouts for WebSocket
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

Logs are written to:
- **Console**: stdout for Docker/systemd
- **File**: `logs/uptime-kuma-topstatus.log`

Log level: `DEBUG` (all information is logged)

### Log Formats

```
2026-01-10 15:30:45,123 - INFO - MQTT: Successfully connected to MQTT Broker
2026-01-10 15:30:45,234 - INFO - Processed metrics: UP=42, DOWN=2, PENDING=0, MAINTENANCE=1
2026-01-10 15:30:45,345 - WARNING - MQTT: Cannot publish - not connected
2026-01-10 15:30:45,456 - ERROR - Request error: Connection refused
```

## 🛠 Troubleshooting

### Container Does Not Start

```bash
# View logs
docker logs uptime-kuma-topstatus

# Check environment variables
docker exec uptime-kuma-topstatus env | grep -E 'MQTT|UPTIME'

# Missing environment variables
# The app shows exactly which variables are missing
```

### MQTT Connection Timeout

```bash
# Check MQTT broker connectivity
telnet your-mqtt-broker 1883

# Test credentials
mosquitto_sub -h your-mqtt-broker -u username -P password -t test

# Check MQTT reconnection (exponential backoff)
# The app automatically attempts to reconnect 10 times with increasing intervals
docker logs -f uptime-kuma-topstatus | grep "MQTT"
```

### No Metrics Received

- ✅ Is the Uptime Kuma URL correct? (It should end in `/metrics`.)
- ✅ Are the Uptime Kuma credentials correct?
- ✅ Is the MQTT topic configured correctly in Home Assistant?
- ✅ Is Uptime Kuma reachable? (Does HTTP Basic Auth work?)

### Web GUI Does Not Load

```bash
# Check whether the port is available
netstat -tulpn | grep 5000
# or
ss -tulpn | grep 5000

# Check container logs
docker logs uptime-kuma-topstatus

# Check health status
curl http://localhost:5000/api/health

# The response should be:
# {"status":"healthy","mqtt_connected":true,"timestamp":"..."}
```

### WebSocket Does Not Connect

```bash
# Check whether Socket.IO is running
curl http://localhost:5000/socket.io/?EIO=4&transport=polling

# Add a firewall rule
sudo ufw allow 5000/tcp

# Check the browser console (F12)
# It should show: "Socket.IO connection established"
```

### "RuntimeError: Cannot obtain socket from WSGI environment"

**Cause**: This error occurred when Waitress was used as the WSGI server. Waitress does not support WebSockets.

**Solution**: The current version uses Flask-SocketIO's built-in server (Werkzeug), which supports WebSockets. This error should no longer occur.

### No Data Visible

```bash
# Check the MQTT connection in the backend
docker logs uptime-kuma-topstatus | grep "MQTT.*connected"

# Test the API endpoint
curl http://localhost:5000/api/metrics

# Should return the current metrics JSON
```

### Check Log Files

```bash
# In the container
docker exec uptime-kuma-topstatus cat /app/logs/uptime-kuma-topstatus.log

# Locally
tail -f logs/uptime-kuma-topstatus.log

# Show only errors
grep ERROR logs/uptime-kuma-topstatus.log

# Show only MQTT-related logs
grep MQTT logs/uptime-kuma-topstatus.log
```

## 🔒 Security

### Flask Secret Key

The application uses a secret key for Flask's session handling (not currently used, but considered a best practice).

```bash
# Generate a secure key
python -c "import secrets; print(secrets.token_hex(32))"

# Add to .env
FLASK_SECRET_KEY=<generated-key>
```

**Note**: If no key is set, one is generated automatically. In production, you should set a fixed key.

### HTTPS with Let's Encrypt

```bash
# Install Certbot
sudo apt install certbot python3-certbot-nginx

# Create a certificate
sudo certbot --nginx -d status.example.com

# The Nginx configuration is automatically updated for HTTPS
```

### Basic Authentication (Optional)

For additional security, you can put HTTP Basic Auth in front of the application:

**Nginx:**
```nginx
location / {
    auth_basic "Restricted";
    auth_basic_user_file /etc/nginx/.htpasswd;
    
    proxy_pass http://localhost:5000;
    # ... rest of the configuration
}
```

**Traefik:**
```yaml
labels:
  - "traefik.http.middlewares.auth.basicauth.users=user:$$apr1$$..."
  - "traefik.http.routers.topstatus.middlewares=auth"
```

## 📱 Mobile View

The dashboard is fully responsive and works on:
- 📱 Smartphones (iOS/Android)
- 📲 Tablets
- 💻 Desktop browsers
- 🖥️ Large Displays

## 🏗️ Architecture & Performance

### Threading Model

The application uses **threading mode** (not eventlet/gevent) for the following reasons:

- ✅ **Maximum Compatibility**: Works seamlessly with paho-mqtt
- ✅ **No Monkey-Patching**: Avoids subtle bugs caused by patching
- ✅ **Cross-Platform**: Works on Windows, Linux, and Mac
- ✅ **Sufficient Performance**: Well suited for 10–50 concurrent WebSocket clients

### Thread Safety

- **RLock** for shared state (mqtt_connected, mqtt_status, latest_metrics)
- Thread-safe properties with getters/setters
- No race conditions during concurrent access

### MQTT Reconnection Strategy

- **Exponential Backoff**: 5s → 7.5s → 11.25s → ... max 60s
- **Max Retries**: 10 attempts
- **Non-Blocking**: Reconnections run in a separate thread

### Graceful Shutdown

- Proper LWT (Last Will Testament) Handling
- `wait_for_publish()` for final messages
- Clean shutdown of all threads and connections

## 🧪 Development & Testing

### Manual Test

```bash
# Test MQTT publishing
mosquitto_pub -h mqtt-broker -u user -P pass \
  -t neunzehn/UptimeKumaTopstatus \
  -m '{"Timestamp":"15:30:45","UP":10,"DOWN":0,"MAINTENANCE":0,"PENDING":0}'

# Retrieve Uptime Kuma metrics
curl -u username:password https://status.example.com/metrics

# Health Check
curl http://localhost:5000/api/health

# WebSocket test (requires wscat)
npm install -g wscat
wscat -c ws://localhost:5000/socket.io/?EIO=4&transport=websocket
```

### Performance Monitoring

The application automatically logs:
- Request times for Uptime Kuma
- MQTT publish status
- WebSocket connection events
- Thread count and status

### Update Dependencies

```bash
# Check current versions
pip list --outdated

# Perform the update
pip install --upgrade -r requirements.txt

# Generate a new requirements.txt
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

## 📄 License

MIT License - see the LICENSE file

## 🤝 Contributing

Pull requests are welcome! For larger changes, please open an issue first.

### Contribution Guidelines

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/AmazingFeature`)
3. Commit your changes (`git commit -m 'Add some AmazingFeature'`)
4. Push to the branch (`git push origin feature/AmazingFeature`)
5. Open a pull request

## 📞 Support

If you encounter problems, please open an issue in the GitHub repository.

## 🔄 Changelog

### Version 2.1.0 (January 2026)
- ✨ Thread-safe state management with RLock
- ✨ Exponential backoff for MQTT reconnects
- ✨ Graceful shutdown with proper LWT handling
- 🐛 Fix: WebSocket support (removed Waitress, uses Werkzeug)
- 🐛 Fix: Race conditions in shared state
- 📝 Comprehensive documentation and code comments
- 🔧 Auto-generation of FLASK_SECRET_KEY

### Version 2.0 (January 2026)
- ✨ Web GUI with real-time updates
- ✨ REST API Endpoints
- ✨ WebSocket Integration
- 📊 Modern dashboard design

### Version 1.0
- ✨ Initial Release
- ✨ MQTT Publishing
- ✨ Uptime Kuma Integration

---

**Version**: 2.1.0<br>
**Author**: Norbert Schemmer<br>
**Last updated**: January 2026<br>
**Python Version**: 3.11+<br>
**License**: MIT