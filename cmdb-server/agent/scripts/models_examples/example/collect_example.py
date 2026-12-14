#!/usr/bin/env python3
"""
模型采集示例（不会被自动采集，仅作参考）：

该文件位于 models/example/ 目录下。collector 只扫描 models 目录的顶层脚本，
不会进入 example/ 子目录，因此不会与真实的模型采集脚本（collect_<模型id>.py）冲突。

真实脚本请放在 models/ 顶层，或由前端“配置采集模型”下发，输出格式必须为：
{
    "model": "HOST",
    "datas": [
        {"name": "...", "age": "...", "address": "...", "sex": "..."},
        ...
    ]
}

datas 中的每个元素是一个模型实例，字段名需与 CMDB 中 HOST 模型定义的字段保持一致，
服务端会根据 model 名称/ID 匹配模型定义，再按字段写入模型数据（增删改查接口）。
"""

import json
import platform


def collect():
    return {
        "name": platform.node(),
        "age": "",
        "address": "",
        "sex": "",
    }


def main():
    result = {
        "model": "HOST",
        "datas": [collect()],
    }
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
