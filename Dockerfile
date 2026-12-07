# ============================================================
# Multi-Stage Dockerfile für Uptime Kuma Topstatus mit React
# Frontend in: frontend/src/
# ============================================================

# ============================================================
# Stage 1: React Frontend Builder
# ============================================================
FROM node:26-alpine AS frontend-builder

# Metadata
LABEL description="React Frontend Builder Stage"

# Arbeitsverzeichnis setzen
WORKDIR /app

# Package files kopieren
COPY package.json package-lock.json ./

# Dependencies installieren
RUN npm ci --prefer-offline --no-audit

# Build Config Dateien kopieren
COPY vite.config.js ./

# Frontend Source kopieren (frontend/src structure)
COPY frontend/ ./frontend/

# Static Assets kopieren (für Favicons)
COPY frontend/static/ ./static/

# React App bauen
# Output: /app/dist (wegen outDir: '../dist' in vite.config.js)
RUN npm run build

# Verify build output
RUN ls -la /app/dist && \
    test -f /app/dist/index.html || (echo "Build failed: index.html not found" && exit 1)

# ============================================================
# Stage 2: Production - Finale schlanke Image
# ============================================================
FROM node:26-alpine AS production

# Metadata
LABEL maintainer="Noschvie"
LABEL description="Uptime Kuma Topstatus Dashboard - React + Node.js"
LABEL version="3.0.0"

# System-Dependencies für Production
RUN apk add --no-cache curl tzdata

# Arbeitsverzeichnis setzen
WORKDIR /app

# Package files kopieren und nur Production Dependencies installieren
COPY package.json package-lock.json ./
RUN npm ci --only=production --prefer-offline --no-audit

# Backend-Dateien kopieren
COPY --chown=node:node backend/ ./backend/

# React Build aus Frontend-Builder kopieren
COPY --from=frontend-builder --chown=node:node /app/dist ./dist/

# Static Assets (Favicons, etc.) kopieren
COPY --from=frontend-builder --chown=node:node /app/static ./static/

# Logs Verzeichnis erstellen mit korrekten Berechtigungen
RUN mkdir -p /app/logs
RUN chown -R node:node /app

# Wechsle zum nicht-root Benutzer
USER node

# Expose Web-Port
EXPOSE 5000

# Healthcheck
HEALTHCHECK --interval=30s --timeout=10s --start-period=10s --retries=3 \
    CMD curl -f http://localhost:5000/api/health || exit 1

# Environment
ENV NODE_ENV=production

# Starte Backend (serviert auch React Build)
CMD ["node", "backend/src/server.js"]