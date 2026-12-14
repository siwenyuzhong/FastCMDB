#!/usr/bin/env python3
import json
import subprocess

# 遍历服务器上所有已挂载文件系统（df -Pk 跨 Linux/macOS 稳定），
# 输出结构与内置 disk 采集器保持一致，前端渲染为 df -h 风格的磁盘列表。
# 同时按根分区给出 disk_total/used/free/usage_percent 汇总值供图表使用。


def main():
    try:
        out = subprocess.check_output(["df", "-Pk"], text=True, stderr=subprocess.DEVNULL)
    except Exception:
        out = ""

    partitions = []
    for i, line in enumerate(out.splitlines()):
        if i == 0:
            continue
        parts = line.split()
        if len(parts) < 6:
            continue
        try:
            total = int(parts[1]) * 1024
            used = int(parts[2]) * 1024
            free = int(parts[3]) * 1024
            pct = float(parts[4].rstrip("%"))
        except ValueError:
            continue
        partitions.append({
            "filesystem": parts[0],
            "mountpoint": " ".join(parts[5:]),
            "size": total,
            "used": used,
            "free": free,
            "usage_percent": pct,
        })

    result = {"disk_partitions": partitions}

    chosen = None
    for p in partitions:
        if p["mountpoint"] == "/":
            chosen = p
            break
    if chosen is None and partitions:
        chosen = max(partitions, key=lambda x: x["size"])
    if chosen:
        result["disk_total"] = chosen["size"]
        result["disk_used"] = chosen["used"]
        result["disk_free"] = chosen["free"]
        result["disk_usage_percent"] = chosen["usage_percent"]

    print(json.dumps(result))


if __name__ == "__main__":
    main()
