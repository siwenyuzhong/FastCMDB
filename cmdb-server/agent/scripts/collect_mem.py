import platform
import subprocess
import re
import json


def get_total_memory() -> dict:
    """
    获取整机物理内存总大小，跨平台兼容 Linux/macOS/Windows
    返回: {bytes: 总字节, mb: 总兆, gb: 总G}
    """
    os_name = platform.system()
    total_bytes = 0

    try:
        if os_name == "Linux":
            # Linux 读取 /proc/meminfo
            with open("/proc/meminfo", "r", encoding="utf-8") as f:
                for line in f:
                    if line.startswith("MemTotal:"):
                        mem_kb = int(line.split()[1])
                        total_bytes = mem_kb * 1024
                        break

        elif os_name == "Darwin":
            # macOS sysctl 获取内存
            res = subprocess.check_output(["sysctl", "-n", "hw.memsize"], text=True)
            total_bytes = int(res.strip())

        elif os_name == "Windows":
            # Windows wmic 查询物理内存
            cmd = [
                "wmic",
                "ComputerSystem",
                "get",
                "TotalPhysicalMemory",
                "/value"
            ]
            res = subprocess.check_output(cmd, text=True)
            match = re.search(r"TotalPhysicalMemory=(\d+)", res)
            if match:
                total_bytes = int(match.group(1))

    except Exception as e:
        print(f"内存采集异常: {str(e)}")

    # 单位换算
    total_mb = round(total_bytes / 1024 / 1024, 2)
    total_gb = round(total_bytes / 1024 / 1024 / 1024, 2)

    return {
        "os": os_name,
        "bytes": total_bytes,
        "mb": total_mb,
        "gb": total_gb
    }


mem_info = get_total_memory()
print(json.dumps({
    "memory_size_gb": mem_info['gb']
}))

