#!/usr/bin/env python3
"""
scripts/download-libs.py
Downloads external JavaScript libraries for local hosting
Usage: python scripts/download-libs.py
"""

import os
import sys
import urllib.request
import hashlib
from pathlib import Path

# Konfiguration
STATIC_DIR = Path("frontend/static/js")
LIBRARIES = [
    {
        "name": "Socket.io",
        "version": "4.8.3",
        "url": "https://cdn.socket.io/4.8.3/socket.io.min.js",
        "filename": "socket.io.min.js",
        # Optional: SHA256 Checksumme zur Verifikation
        # "sha256": "..."
    }
]

# ANSI Farben für Terminal-Output
class Colors:
    BLUE = '\033[94m'
    GREEN = '\033[92m'
    RED = '\033[91m'
    YELLOW = '\033[93m'
    END = '\033[0m'
    BOLD = '\033[1m'

def print_colored(text, color=""):
    """Print text with optional color"""
    if sys.platform == "win32":
        # Windows unterstützt ANSI Codes in neueren Versionen
        try:
            os.system('')  # Aktiviert ANSI Support
        except:
            pass
    print(f"{color}{text}{Colors.END}")

def download_file(url, dest_path, name):
    """Download a file with progress indication"""
    try:
        print_colored(f"⬇️  Downloading {name}...", Colors.BLUE)

        # Download mit urllib - mit User-Agent Header
        req = urllib.request.Request(
            url,
            headers={
                'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36'
            }
        )
        with urllib.request.urlopen(req) as response:
            content = response.read()

        # Speichern
        with open(dest_path, 'wb') as f:
            f.write(content)

        # Dateigröße anzeigen
        size_kb = len(content) / 1024
        print_colored(f"✅ {name} downloaded successfully ({size_kb:.1f} KB)", Colors.GREEN)

        return True

    except Exception as e:
        print_colored(f"❌ Failed to download {name}: {str(e)}", Colors.RED)
        return False

def verify_checksum(filepath, expected_sha256):
    """Verify SHA256 checksum of downloaded file"""
    sha256_hash = hashlib.sha256()
    with open(filepath, "rb") as f:
        for byte_block in iter(lambda: f.read(4096), b""):
            sha256_hash.update(byte_block)

    actual = sha256_hash.hexdigest()
    if actual == expected_sha256:
        print_colored(f"✅ Checksum verified", Colors.GREEN)
        return True
    else:
        print_colored(f"❌ Checksum mismatch!", Colors.RED)
        print_colored(f"   Expected: {expected_sha256}", Colors.YELLOW)
        print_colored(f"   Actual:   {actual}", Colors.YELLOW)
        return False

def main():
    """Main function"""
    print_colored("=" * 50, Colors.BLUE)
    print_colored("📦 JavaScript Library Downloader", Colors.BOLD + Colors.BLUE)
    print_colored("=" * 50, Colors.BLUE)
    print()

    # Erstelle Verzeichnis falls nicht vorhanden
    if not STATIC_DIR.exists():
        print_colored(f"📁 Creating directory: {STATIC_DIR}", Colors.BLUE)
        STATIC_DIR.mkdir(parents=True, exist_ok=True)

    # Download alle Libraries
    success_count = 0
    for lib in LIBRARIES:
        dest_path = STATIC_DIR / lib["filename"]

        print()
        print_colored(f"Processing: {lib['name']} ({lib['version']})", Colors.BOLD)

        if download_file(lib["url"], dest_path, lib["name"]):
            # Optional: Checksum verifizieren
            if "sha256" in lib:
                if not verify_checksum(dest_path, lib["sha256"]):
                    print_colored(f"⚠️  Warning: Checksum verification failed for {lib['name']}", Colors.YELLOW)
            success_count += 1

    # Zusammenfassung
    print()
    print_colored("=" * 50, Colors.BLUE)
    if success_count == len(LIBRARIES):
        print_colored(f"✅ All {success_count} libraries downloaded successfully!", Colors.GREEN)
    else:
        print_colored(f"⚠️  Downloaded {success_count}/{len(LIBRARIES)} libraries", Colors.YELLOW)
    print_colored("=" * 50, Colors.BLUE)

    # Dateien auflisten
    print()
    print(f"Files in {STATIC_DIR}:")
    print("-" * 50)
    for file in sorted(STATIC_DIR.glob("*.js")):
        size_kb = file.stat().st_size / 1024
        print(f"  {file.name:<30} {size_kb:>8.1f} KB")

    # Nächste Schritte
    print()
    print_colored("💡 Next steps:", Colors.BLUE)
    print("   1. Reference the downloaded libraries in your HTML:")
    print('      <script src="/static/js/socket.io.min.js"></script>')
    print("   2. Rebuild your Docker image if needed")
    print()

    return 0 if success_count == len(LIBRARIES) else 1

if __name__ == "__main__":
    sys.exit(main())
