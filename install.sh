#!/bin/sh
# Installs for the current user only; no root needed. Uninstall with: ./install.sh --uninstall
set -e
cd "$(dirname "$0")"
N=kojelauta
BIN="$HOME/.local/bin"; DATA="${XDG_DATA_HOME:-$HOME/.local/share}"; APPS="$DATA/applications"; ICONS="$DATA/icons/hicolor"
# A copy that still runs would keep the port, and the new version could not start.
if pkill -u "$(id -u)" -f "^$BIN/$N( |\$)" 2>/dev/null; then echo "Stopped the running copy."; sleep 1; fi
# Version 1 was a Python script in a folder of its own.
if [ -f "$DATA/$N/kojelauta.py" ]; then
  pkill -u "$(id -u)" -f "$DATA/$N/kojelauta.py" 2>/dev/null || true
  rm -rf "$DATA/$N"
fi
if [ "$1" = "--uninstall" ]; then
  if [ -x "$BIN/$N" ]; then "$BIN/$N" remove || true; fi
  rm -f "$BIN/$N" "$APPS/$N.desktop" "$ICONS/scalable/apps/$N.svg" "$ICONS/256x256/apps/$N.png"
  echo "Removed, also from your games. MSCLoader stays there. Your settings stay in ${XDG_CONFIG_HOME:-$HOME/.config}/$N"
  exit 0
fi
SRC=$N; [ -f "$SRC" ] || SRC=dist/$N
mkdir -p "$BIN" "$APPS" "$ICONS/scalable/apps" "$ICONS/256x256/apps"
install -m 644 icons/$N.svg "$ICONS/scalable/apps/"
install -m 644 icons/$N.png "$ICONS/256x256/apps/"
install -m 755 "$SRC" "$BIN/$N.new"
mv "$BIN/$N.new" "$BIN/$N"
cat > "$APPS/$N.desktop" <<D
[Desktop Entry]
Type=Application
Name=Kojelauta
GenericName=Dashboard for My Summer Car and My Winter Car
Comment=Live gauges and car condition on this PC and on your phone
Icon=$N
Keywords=MSC;MWC;My Summer Car;My Winter Car;Satsuma;Rivett;Gauges;Dashboard;
Exec="$BIN/$N"
Terminal=false
StartupWMClass=$N
Categories=Game;Utility;
D
touch "$ICONS" # lets the desktop notice the new icon
echo
echo "Start Kojelauta from the application menu, or with: $BIN/$N"
if command -v firewall-cmd >/dev/null; then
  echo "Only if the phone cannot connect, open the port:"
  echo "  sudo firewall-cmd --add-port=8808/tcp --permanent && sudo firewall-cmd --reload"
elif command -v ufw >/dev/null; then
  echo "Only if the phone cannot connect, open the port:  sudo ufw allow 8808/tcp"
fi
