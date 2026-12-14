#!/usr/bin/env python3
"""Agent 安装包「分片续传上传」端到端冒烟测试。

针对 cmdb-server 的 /api/agents/binary/upload/* 通道，验证：
  init → 上传前若干分片 → (模拟中断) status 返回已收分片 → 带 upload_id 恢复仅补传缺失分片
  → complete 拼装入库 → 下载校验字节数/MD5 一致 → 清理测试产物。

仅使用一次性平台(linux/386)，测完自动删除，不影响真实产物与全局版本。
依赖标准库，无需第三方包。需 Python 3.7+。

用法：
  # 方式一：直接提供 token
  python3 agent_upload_smoke_test.py --token <ADMIN_TOKEN>
  # 方式二：提供账号密码（调用 /api/auth/login 换取）
  python3 agent_upload_smoke_test.py --base http://127.0.0.1:5003 --username admin --password 'xxxxxx'
退出码 0 表示全部通过，非 0 表示有断言失败。
"""
import argparse
import hashlib
import json
import math
import os
import sys
import urllib.error
import urllib.request

TEST_OS, TEST_ARCH = "linux", "386"
FILE_SIZE = 17 * 1024 * 1024  # 17MB -> 3 个 8MB 分片
CHUNK = 8 * 1024 * 1024


class Client:
    def __init__(self, base, token):
        self.base = base.rstrip("/")
        self.token = token

    def _call(self, method, path, *, body=None, ctype="application/json", raw=False):
        url = self.base + path
        data = body
        if data is not None and not isinstance(data, bytes):
            data = json.dumps(data).encode()
        req = urllib.request.Request(url, data=data, method=method)
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
        if data is not None:
            req.add_header("Content-Type", ctype if raw else "application/json")
        try:
            resp = urllib.request.urlopen(req, timeout=120)
            return resp.status, resp.read()
        except urllib.error.HTTPError as e:
            return e.code, e.read()

    def get(self, path):
        return self._call("GET", path)

    def post(self, path, body=None):
        return self._call("POST", path, body=body)

    def put_chunk(self, uid, seq, data):
        return self._call("POST",
                          f"/api/agents/binary/upload/chunk?upload_id={uid}&seq={seq}",
                          body=data, ctype="application/octet-stream", raw=True)

    def download(self, os_, arch):
        return self._call("GET", f"/api/agents/download?os={os_}&arch={arch}")


def login(base, username, password):
    c = Client(base, None)
    st, b = c.post("/api/auth/login", {"username": username, "password": password})
    d = json.loads(b or b"{}")
    if st != 200 or not d.get("token"):
        raise SystemExit(f"登录失败 (HTTP {st}): {d.get('error') or b[:200]!r}")
    return d["token"]


def make_test_file(path):
    h = hashlib.md5()
    with open(path, "wb") as f:
        for i in range(math.ceil(FILE_SIZE / 4096)):
            blk = bytes([i % 251]) * 4096
            h.update(blk)
            f.write(blk)
    # 精确截断到 FILE_SIZE
    with open(path, "r+b") as f:
        f.truncate(FILE_SIZE)
    with open(path, "rb") as f:
        return hashlib.md5(f.read()).hexdigest()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="http://127.0.0.1:5003")
    ap.add_argument("--token")
    ap.add_argument("--username", default="admin")
    ap.add_argument("--password")
    args = ap.parse_args()

    token = args.token or (login(args.base, args.username, args.password)
                           if args.password else None)
    if not token:
        raise SystemExit("请通过 --token 或 --username/--password 提供凭据")
    c = Client(args.base, token)

    failures = []

    def check(cond, msg):
        mark = "PASS" if cond else "FAIL"
        print(f"  [{mark}] {msg}")
        if not cond:
            failures.append(msg)

    path = os.path.join("/tmp", f"smoke-agent-{TEST_OS}-{TEST_ARCH}")
    expect_md5 = make_test_file(path)
    total = math.ceil(FILE_SIZE / CHUNK)
    print(f"准备测试文件 {FILE_SIZE} bytes，{total} 个分片，md5={expect_md5}")

    uid = None
    try:
        print("\n== 1. 初始化上传会话 ==")
        st, b = c.post("/api/agents/binary/upload/init", {
            "filename": f"cmdb-agent-{TEST_OS}-{TEST_ARCH}",
            "os": TEST_OS, "arch": TEST_ARCH, "version": "",
            "size": FILE_SIZE, "chunk_size": CHUNK, "upload_id": "",
        })
        init = json.loads(b)
        check(st == 200 and init.get("upload_id"), f"init 返回 upload_id (HTTP {st})")
        check(init.get("total_chunks") == total, f"total_chunks == {total} (got {init.get('total_chunks')})")
        check(init.get("received") == [], "全新会话 received 为空")
        uid = init["upload_id"]

        print("\n== 2. 上传前两个分片后模拟中断 ==")
        with open(path, "rb") as f:
            for i in range(min(2, total - 1)):
                f.seek(i * CHUNK); data = f.read(CHUNK)
                s2, _ = c.put_chunk(uid, i, data)
                check(s2 == 200, f"chunk {i} 上传成功 (HTTP {s2})")
        print("  ...（此处模拟浏览器刷新/断线，停止上传）")

        print("\n== 3. 恢复后查询进度 ==")
        st, b = c.get(f"/api/agents/binary/upload/status?upload_id={uid}")
        sstat = json.loads(b)
        check(st == 200 and set(sstat.get("received", [])) == {0, 1},
              f"status 返回已收分片 [0,1] (HTTP {st}, got {sstat.get('received')})")
        check(sstat.get("status") == "uploading", "会话状态为 uploading")

        print("\n== 4. 带 upload_id 恢复并仅补传缺失分片 ==")
        st, b = c.post("/api/agents/binary/upload/init", {
            "filename": f"cmdb-agent-{TEST_OS}-{TEST_ARCH}",
            "os": TEST_OS, "arch": TEST_ARCH, "version": "",
            "size": FILE_SIZE, "chunk_size": CHUNK, "upload_id": uid,
        })
        reinit = json.loads(b)
        check(st == 200 and reinit.get("resumed") is True, "恢复同一会话 (resumed=true)")
        recv = set(reinit.get("received", []))
        missing = [i for i in range(reinit["total_chunks"]) if i not in recv]
        check(missing == [2], f"仅需补传缺失分片 {missing}")
        with open(path, "rb") as f:
            for i in missing:
                f.seek(i * CHUNK); data = f.read(CHUNK)
                s2, _ = c.put_chunk(uid, i, data)
                check(s2 == 200, f"补传 chunk {i} 成功 (HTTP {s2})")

        print("\n== 5. 完成拼装入库 ==")
        st, b = c.post(f"/api/agents/binary/upload/complete?upload_id={uid}")
        fin = json.loads(b)
        check(st == 200 and fin.get("success"), f"complete 成功 (HTTP {st})")

        print("\n== 6. 下载校验内容一致 ==")
        st, data = c.download(TEST_OS, TEST_ARCH)
        check(st == 200, f"download 返回 200 (HTTP {st})")
        check(len(data) == FILE_SIZE, f"下载字节数一致 {len(data)} == {FILE_SIZE}")
        got_md5 = hashlib.md5(data).hexdigest()
        check(got_md5 == expect_md5, f"下载 MD5 一致 {got_md5}")

        print("\n== 7. 清理暂存（会话完成后分片应已删除）==")
        st, b = c.get(f"/api/agents/binary/upload/status?upload_id={uid}")
        check(st == 200 and json.loads(b).get("status") == "finalized",
              "会话标记为 finalized")

    finally:
        # 清理：删除一次性产物 + 尽力 abort 会话
        print("\n== 8. 清理测试产物 ==")
        st, _ = c._call("DELETE", f"/api/agents/binary?os={TEST_OS}&arch={TEST_ARCH}")
        print(f"  删除测试二进制 {TEST_OS}/{TEST_ARCH} (HTTP {st})")
        if uid:
            c.post(f"/api/agents/binary/upload/abort?upload_id={uid}")
        try:
            os.remove(path)
        except OSError:
            pass

    print("\n================ 结果 ================")
    if failures:
        print(f"❌ 失败 {len(failures)} 项：")
        for m in failures:
            print("   - " + m)
        sys.exit(1)
    print("✅ 全部通过")


if __name__ == "__main__":
    main()
