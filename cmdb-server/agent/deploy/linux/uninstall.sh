#!/bin/bash

set -e

SERVICE_NAME="cmdb-agent"
INSTALL_DIR="/opt/cmdb-agent"
CONFIG_DIR="/etc/cmdb-agent"

echo "Uninstalling CMDB Agent..."

if [ "$EUID" -ne 0 ]; then
    echo "Please run as root"
    exit 1
fi

systemctl stop ${SERVICE_NAME} 2>/dev/null || true
systemctl disable ${SERVICE_NAME} 2>/dev/null || true

rm -f /etc/systemd/system/${SERVICE_NAME}.service
systemctl daemon-reload

rm -rf "$INSTALL_DIR"
rm -rf "$CONFIG_DIR"

echo "CMDB Agent uninstalled successfully!"
