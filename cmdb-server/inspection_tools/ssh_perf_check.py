#!/usr/bin/env python3
"""
Linux服务器性能检查 - SSH连接脚本
支持单机巡检和批量巡检（通过inventory.json）

使用方法:
  # 单机巡检
  python ssh_perf_check.py <host> <port> <user> <password>

  # 批量巡检（通过服务器清单）
  python ssh_perf_check.py --inventory inventory.json
  python ssh_perf_check.py --inventory inventory.json --workers 5
"""
import paramiko
import sys
import argparse
import json
from concurrent.futures import ThreadPoolExecutor, as_completed

def collect_performance_data(host, port, user, password):
    """收集服务器性能数据"""

    commands = """echo '========================================'
echo '        Linux 服务器性能检查报告'
echo '========================================'
echo ''
echo '【1】系统概览'
echo '----------------------------------------'
hostname
cat /etc/redhat-release 2>/dev/null || cat /etc/os-release | grep PRETTY_NAME
uptime
echo ''
echo '【2】CPU 信息'
echo '----------------------------------------'
cat /proc/cpuinfo | grep "model name" | head -1
echo "CPU核心数: $(nproc)"
echo ''
echo '【3】内存使用情况'
echo '----------------------------------------'
free -h
echo ''
echo '【4】磁盘使用情况'
echo '----------------------------------------'
df -h
echo ''
echo '【5】系统负载'
echo '----------------------------------------'
cat /proc/loadavg
echo ''
echo '【6】TOP 10 进程 (按CPU占用)'
echo '----------------------------------------'
ps aux --sort=-%cpu | head -11
echo ''
echo '【7】内存占用最高的进程'
echo '----------------------------------------'
ps aux --sort=-%mem | head -6
echo ''
echo '========================================'
echo '              检查完成'
echo '========================================'
"""

    try:
        client = paramiko.SSHClient()
        client.set_missing_host_key_policy(paramiko.AutoAddPolicy())
        client.connect(hostname=host, port=port, username=user, password=password, timeout=30)

        stdin, stdout, stderr = client.exec_command(commands, get_pty=False)
        output = stdout.read().decode('utf-8', errors='ignore')
        errors = stderr.read().decode('utf-8', errors='ignore')

        client.close()

        return output, errors

    except paramiko.AuthenticationException:
        return None, "认证失败！请检查用户名和密码是否正确"
    except paramiko.SSHException as e:
        return None, f"SSH错误: {e}"
    except Exception as e:
        return None, f"发生错误: {e}"

def run_single(entry):
    host = entry['host']
    port = entry.get('port', 22)
    user = entry.get('user', 'root')
    password = entry.get('password', '')
    output, errors = collect_performance_data(host, port, user, password)
    print(f"\n===== {host}:{port} =====")
    if output:
        print(output)
    else:
        print(f"错误: {errors}")

def run_batch(inventory_path, workers):
    with open(inventory_path) as f:
        entries = json.load(f)
    with ThreadPoolExecutor(max_workers=workers) as executor:
        futures = {executor.submit(run_single, e): e for e in entries}
        for future in as_completed(futures):
            future.result()

if __name__ == "__main__":
    parser = argparse.ArgumentParser(description='Linux服务器性能检查')
    parser.add_argument('host', nargs='?', help='服务器IP地址')
    parser.add_argument('port', nargs='?', type=int, default=None, help='SSH端口(默认22)')
    parser.add_argument('user', nargs='?', help='用户名')
    parser.add_argument('password', nargs='?', help='密码')
    parser.add_argument('--inventory', help='批量巡检的服务器清单JSON文件路径')
    parser.add_argument('--workers', type=int, default=5, help='并发工作数(默认5)')

    args = parser.parse_args()

    if args.inventory:
        run_batch(args.inventory, args.workers)
    elif args.host and args.user:
        port = args.port if args.port is not None else 22
        password = args.password or ''
        output, errors = collect_performance_data(args.host, port, args.user, password)
        if output:
            print(output)
        else:
            print(f"错误: {errors}")
            sys.exit(1)
    else:
        parser.print_help()
        sys.exit(1)
