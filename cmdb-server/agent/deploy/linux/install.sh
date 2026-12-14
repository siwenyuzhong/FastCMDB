#!/bin/bash

set -e

AGENT_NAME="cmdb-agent"
INSTALL_DIR="/opt/cmdb-agent"
CONFIG_DIR="/etc/cmdb-agent"
SERVICE_NAME="cmdb-agent"

echo "Installing CMDB Agent..."

if [ "$EUID" -ne 0 ]; then
    echo "Please run as root"
    exit 1
fi

mkdir -p "$INSTALL_DIR"
mkdir -p "$CONFIG_DIR"
mkdir -p "$INSTALL_DIR/logs"
mkdir -p "$INSTALL_DIR/configs"
mkdir -p "$INSTALL_DIR/data"

cp cmdb-agent "$INSTALL_DIR/"
chmod +x "$INSTALL_DIR/cmdb-agent"

# 分发配置模板 / 字段定义 / 采集脚本与示例（若存在），避免用户不知道如何配置
[ -f configs/agent.yaml ] && cp configs/agent.yaml "$CONFIG_DIR/"
[ -f configs/agent.yaml ] && cp configs/agent.yaml "$INSTALL_DIR/configs/"
[ -f configs/fields.json ] && cp configs/fields.json "$INSTALL_DIR/configs/"
[ -d scripts ] && cp -r scripts "$INSTALL_DIR/"

cat > /etc/systemd/system/${SERVICE_NAME}.service << EOF
[Unit]
Description=CMDB Agent
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=$INSTALL_DIR
ExecStart=$INSTALL_DIR/cmdb-agent -config $CONFIG_DIR/agent.yaml
Restart=always
RestartSec=5
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable ${SERVICE_NAME}
systemctl start ${SERVICE_NAME}

echo "CMDB Agent installed successfully!"
echo "Service status: systemctl status ${SERVICE_NAME}"
echo "Config file: $CONFIG_DIR/agent.yaml"
