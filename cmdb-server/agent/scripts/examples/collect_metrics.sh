#!/bin/bash
# Example script: collect system metrics
# This script can be executed locally or remotely via the agent

echo "=== System Metrics ==="
echo "Hostname: $(hostname)"
echo "Date: $(date)"
echo "Uptime: $(uptime)"
echo ""

echo "=== CPU Usage ==="
top -bn1 | grep "Cpu(s)" | awk '{print $2}' | cut -d'%' -f1

echo ""
echo "=== Memory Usage ==="
free -h

echo ""
echo "=== Disk Usage ==="
df -h | grep -vE '^Filesystem|tmpfs|cdrom'

echo ""
echo "=== Network Connections ==="
netstat -tuln | head -20
