#!/usr/bin/env python3
"""
Example script: collect system information
Output format: JSON with key-value pairs
"""

import os
import json
import platform
import datetime
import subprocess

def collect_system_info():
    """Collect basic system information"""
    info = {
        'hostname': platform.node(),
        'os': platform.system(),
        'os_release': platform.release(),
        'os_version': platform.version(),
        'architecture': platform.machine(),
        'python_version': platform.python_version(),
        'timestamp': datetime.datetime.now().isoformat(),
    }
    return info

def collect_processes():
    """Collect running processes"""
    try:
        result = subprocess.run(['ps', 'aux'], capture_output=True, text=True, timeout=5)
        lines = result.stdout.strip().split('\n')
        processes = []
        for line in lines[1:]:
            parts = line.split(None, 10)
            if len(parts) >= 11:
                processes.append({
                    'user': parts[0],
                    'pid': int(parts[1]),
                    'cpu': float(parts[2]),
                    'mem': float(parts[3]),
                    'command': parts[10]
                })
        return processes[:20]
    except Exception as e:
        return {'error': str(e)}

def main():
    data = collect_system_info()
    data['processes'] = collect_processes()
    print(json.dumps(data, indent=2, ensure_ascii=False))

if __name__ == '__main__':
    main()
