#!/bin/sh
# Removes the program and the service. It never deletes connections,
# passwords or history: it says where they are.
set -eu
[ "$(id -u)" = 0 ] || { echo "run it with sudo" >&2; exit 1; }
if [ -d /run/systemd/system ] && [ -f /etc/systemd/system/sinai.service ]; then
  systemctl disable --now --quiet sinai
  rm -f /etc/systemd/system/sinai.service
  systemctl daemon-reload
fi
rm -f /usr/bin/sinai
rm -f /etc/sudoers.d/sinai
echo "Sinai removed. Still there, for you to keep or delete:"
echo "  /var/lib/sinai   connections and passwords"
echo "  /var/log/sinai   history"
echo "  the user sinai"
