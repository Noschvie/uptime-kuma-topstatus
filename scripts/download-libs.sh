#!/bin/bash
# scripts/download-libs.sh
# Downloads external JavaScript libraries for local hosting
# Usage: ./scripts/download-libs.sh

set -e  # Exit on error

STATIC_DIR="frontend/static/js"

# Farben für Output
GREEN='\033[0;32m'
BLUE='\033[0;34m'
RED='\033[0;31m'
NC='\033[0m' # No Color

echo -e "${BLUE}📦 JavaScript Library Downloader${NC}"
echo -e "${BLUE}================================${NC}"
echo ""

# Erstelle Verzeichnis falls nicht vorhanden
if [ ! -d "$STATIC_DIR" ]; then
    echo -e "${BLUE}📁 Creating directory: $STATIC_DIR${NC}"
    mkdir -p "$STATIC_DIR"
fi

# Socket.io herunterladen
echo -e "${BLUE}⬇️  Downloading Socket.io 4.8.3...${NC}"
if curl -L -f -o "$STATIC_DIR/socket.io.min.js" \
    "https://cdn.socket.io/4.8.3/socket.io.min.js"; then
    echo -e "${GREEN}✅ Socket.io downloaded successfully${NC}"
else
    echo -e "${RED}❌ Failed to download Socket.io${NC}"
    exit 1
fi


echo ""
echo -e "${GREEN}✅ All downloads completed!${NC}"
echo ""
echo "Files downloaded to: $STATIC_DIR"
echo "-----------------------------------"
ls -lh "$STATIC_DIR"/*.js 2>/dev/null || echo "No .js files found"
echo ""
echo -e "${BLUE}💡 Next steps:${NC}"
echo "   1. Reference the downloaded libraries in your HTML:"
echo "      <script src=\"/static/js/socket.io.min.js\"></script>"
echo "   2. Rebuild your Docker image if needed"
