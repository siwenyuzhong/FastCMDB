#!/usr/bin/env python3
"""
Example script: collect and process system data
This script demonstrates how to use environment variables for parameters
"""

import os
import json
import platform
import datetime

# Get parameters from environment (set by agent)
output_format = os.environ.get('PARAM_format', 'json')
include_processes = os.environ.get('PARAM_include_processes', 'false').lower() == 'true'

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
    """Collect running processes (optional)"""
    import subprocess
    
    try:
        result = subprocess.run(['ps', 'aux'], capture_output=True, text=True, timeout=5)
        lines = result.stdout.strip().split('\n')
        processes = []
        for line in lines[1:]:  # Skip header
            parts = line.split(None, 10)
            if len(parts) >= 11:
                processes.append({
                    'user': parts[0],
                    'pid': int(parts[1]),
                    'cpu': float(parts[2]),
                    'mem': float(parts[3]),
                    'command': parts[10]
                })
        return processes[:20]  # Limit to top 20
    except Exception as e:
        return {'error': str(e)}

def main():
    data = collect_system_info()
    
    if include_processes:
        data['processes'] = collect_processes()
    
    if output_format == 'json':
        print(json.dumps(data, indent=2, ensure_ascii=False))
    else:
        for key, value in data.items():
            print(f"{key}: {value}")

if __name__ == '__main__':
    main()
