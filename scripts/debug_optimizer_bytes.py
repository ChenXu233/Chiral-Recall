#!/usr/bin/env python3
"""
调试脚本：打印优化器开/关时发给上游的字节，对比差异。
只跑 T1-T5，然后从磁盘读 blob 文件对比 raw vs optimized。
"""

import subprocess, os, time, uuid, json, requests, shutil, string, random

ROOT = os.path.dirname(os.path.abspath(__file__))


def load_env():
    """从 scripts/.env 读配置"""
    env = {}
    env_path = os.path.join(ROOT, ".env")
    if not os.path.exists(env_path):
        print(f"错误：找不到 {env_path}")
        print("请复制 scripts/.env 并填入 API_KEY")
        raise SystemExit(1)
    with open(env_path, "r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            if "=" in line:
                k, v = line.split("=", 1)
                env[k.strip()] = v.strip()
    if "API_KEY" not in env or env["API_KEY"].startswith("sk-在这里"):
        print(f"错误：请在 {env_path} 中填入真实的 API_KEY")
        raise SystemExit(1)
    return env

CFG = load_env()
API_KEY = CFG["API_KEY"]
UPSTREAM_URL = CFG.get("UPSTREAM_URL", "http://ai.api.chenxu233.cn:3000")
MODEL = CFG.get("MODEL", "deepseek-v4-flash")
PROVIDER = CFG.get("PROVIDER", "anthropic")
PORT = int(CFG.get("PORT", "9881"))
PROXY = f"http://localhost:{PORT}"
DATA_DIR = os.path.abspath(os.path.join(ROOT, "..", "data"))

def start_proxy(optimizer=False):
    if os.path.exists(DATA_DIR):
        shutil.rmtree(DATA_DIR)
    proc = subprocess.Popen(
        ["go", "run", "./cmd/proxy"],
        cwd=os.path.join(ROOT, ".."),
        env={
            **os.environ,
            "PROVIDER": PROVIDER,
            "UPSTREAM_URL": UPSTREAM_URL,
            "PORT": str(PORT),
            "DATA_DIR": DATA_DIR,
            "ENABLE_OPTIMIZER": "true" if optimizer else "false",
        },
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    for _ in range(30):
        try:
            requests.get(f"{PROXY}/health", timeout=2)
            return proc
        except requests.exceptions.RequestException:
            time.sleep(1)
    raise RuntimeError("proxy failed to start")


def send(messages, system, tools, tag):
    payload = {"model": MODEL, "max_tokens": 100, "messages": messages}
    if system: payload["system"] = system
    if tools:  payload["tools"] = tools
    resp = requests.post(
        f"{PROXY}/v1/messages",
        headers={"Content-Type": "application/json", "x-api-key": API_KEY,
                 "anthropic-version": "2023-06-01", "X-Request-ID": str(uuid.uuid4())},
        json=payload, timeout=180,
    )
    usage = resp.json().get("usage", {}) if resp.status_code == 200 else {}
    cache_hit = usage.get("cache_read_input_tokens", 0) > 0
    print(f"  [{tag}] HTTP {resp.status_code} | {'HIT' if cache_hit else 'MISS'} | in={usage.get('input_tokens','?')}")
    return cache_hit


def dump_blobs_from_disk(label):
    """从磁盘读 blob 文件，打印 raw vs optimized"""
    print(f"\n  === {label}: 从磁盘读 blob ===")
    blobs_dir = os.path.join(DATA_DIR, "blobs")
    if not os.path.exists(blobs_dir):
        print("  (blobs dir not found)")
        return
    for sess_dir in sorted(os.listdir(blobs_dir)):
        sess_path = os.path.join(blobs_dir, sess_dir)
        if not os.path.isdir(sess_path):
            continue
        print(f"\n  Session: {sess_dir}")
        for fname in sorted(os.listdir(sess_path)):
            fpath = os.path.join(sess_path, fname)
            with open(fpath, "r", encoding="utf-8") as f:
                content = f.read()
            # 美化 JSON
            try:
                parsed = json.loads(content)
                pretty = json.dumps(parsed, indent=2, ensure_ascii=False)
            except (json.JSONDecodeError, ValueError):
                pretty = content
            print(f"\n  --- {fname} ({len(content)} bytes) ---")
            # 只打印前 1200 字符
            if len(pretty) > 1200:
                print(pretty[:1200])
                print(f"  ... ({len(pretty) - 1200} more chars)")
            else:
                print(pretty)


def run_round(optimizer, prefix):
    label = "优化器=ON" if optimizer else "优化器=OFF"
    print(f"\n{'═'*60}\n  Round: {label} (prefix={prefix})\n{'═'*60}")

    proc = start_proxy(optimizer)
    SYS = f"[{prefix}] Python expert. Reply with code only."

    tools_ab = [
        {"name": "alpha_tool", "description": "Alpha", "input_schema": {"type": "object", "properties": {"x": {"type": "string"}}}},
        {"name": "beta_tool", "description": "Beta", "input_schema": {"type": "object", "properties": {"y": {"type": "string"}}}},
    ]
    tools_ba = [
        {"name": "beta_tool", "description": "Beta", "input_schema": {"type": "object", "properties": {"y": {"type": "string"}}}},
        {"name": "alpha_tool", "description": "Alpha", "input_schema": {"type": "object", "properties": {"x": {"type": "string"}}}},
    ]

    # T1
    print(f"\nT1: 冷启动")
    msgs = [{"role": "user", "content": f"[{prefix}] Write a Python URL shortener."}]
    send(msgs, SYS, tools_ab, "T1")

    # T2
    print(f"\nT2: 追加")
    msgs.append({"role": "assistant", "content": f"[{prefix}] Here is the code."})
    msgs.append({"role": "user", "content": f"[{prefix}] Add Flask API."})
    send(msgs, SYS, tools_ab, "T2")

    # T3
    print(f"\nT3: 继续追加")
    msgs.append({"role": "assistant", "content": f"[{prefix}] Flask added."})
    msgs.append({"role": "user", "content": f"[{prefix}] Add rate limiting."})
    send(msgs, SYS, tools_ab, "T3")

    # T4: tools reorder
    print(f"\nT4: Tools 换序 (alpha,beta → beta,alpha)")
    send(msgs, SYS, tools_ba, "T4")

    # T5: history time change
    print(f"\nT5: 历史 time 变更")
    msgs[0] = {"role": "user", "content": f"[{prefix}] Write a Python URL shortener. Updated at {time.strftime('%H:%M:%S')}."}
    send(msgs, SYS, tools_ba, "T5")

    time.sleep(3)  # 等 backfill
    dump_blobs_from_disk(label)

    proc.terminate()
    try:
        proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        proc.kill()
    # Windows: go run 启动子进程 proxy.exe，terminate 只杀 go
    time.sleep(1)
    subprocess.run(["taskkill", "/F", "/IM", "proxy.exe"],
                   capture_output=True)


def main():
    pfx1 = "OFF-" + ''.join(random.choices(string.ascii_lowercase, k=6))
    run_round(False, pfx1)
    time.sleep(2)
    pfx2 = "ON-" + ''.join(random.choices(string.ascii_lowercase, k=6))
    run_round(True, pfx2)


if __name__ == "__main__":
    main()
