import uuid
import json


def get_mac_by_uuid():
    mac_int = uuid.getnode()
    mac_hex = f"{mac_int:012X}"
    mac_addr = ":".join([mac_hex[i:i + 2] for i in range(0, 12, 2)])
    return mac_addr


print(json.dumps({
    "mac_mac": get_mac_by_uuid(),
    "工作脚本目录": "this is 工作脚本目录 value"
}))