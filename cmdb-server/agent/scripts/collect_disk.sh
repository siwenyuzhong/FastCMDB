#!/bin/bash
# Example script: collect disk usage information
# Output format: JSON with key-value pairs

# Get disk usage for root partition
DISK_USAGE=$(df -h / | tail -1 | awk '{print $5}' | tr -d '%')
DISK_TOTAL=$(df -h / | tail -1 | awk '{print $2}')
DISK_USED=$(df -h / | tail -1 | awk '{print $3}')
DISK_FREE=$(df -h / | tail -1 | awk '{print $4}')

# Get inode usage
INODE_USAGE=$(df -i / | tail -1 | awk '{print $5}' | tr -d '%')

# Get mount point
MOUNT_POINT=$(df -h / | tail -1 | awk '{print $6}')

# Output as JSON
cat <<EOF
{
  "disk_usage_percent": $DISK_USAGE,
  "disk_total": "$DISK_TOTAL",
  "disk_used": "$DISK_USED",
  "disk_free": "$DISK_FREE",
  "inode_usage_percent": $INODE_USAGE,
  "mount_point": "$MOUNT_POINT",
  "timestamp": "$(date -u +"%Y-%m-%dT%H:%M:%SZ")"
}
EOF
