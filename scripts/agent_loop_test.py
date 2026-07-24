#!/usr/bin/env python3
"""
Chiral-Recall 优化器效果对比测试（修复后版本）

OFF 和 ON 用完全不同的数据集，避免上游缓存污染。
每组跑 T1-T5（冷启动、追加、继续追加、Tools换序、历史time变更）。

修复后的预期：
  T1 冷启动        → MISS / MISS
  T2 追加 msg      → HIT  / HIT
  T3 继续追加      → HIT  / HIT
  T4 Tools 同名换序 → MISS / HIT   (sortTools)
  T5 历史 time 变更 → MISS / HIT   (appendChangedMessages 恢复前缀)
"""

import subprocess
import os
import time
import uuid
import requests
import shutil
import string
import random

ROOT = os.path.dirname(os.path.abspath(__file__))


def load_env():
    env = {}
    env_path = os.path.join(ROOT, ".env")
    if not os.path.exists(env_path):
        print(f"错误：找不到 {env_path}")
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


def stop_proxy(proc):
    proc.terminate()
    try:
        proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        proc.kill()
    time.sleep(1)
    subprocess.run(["taskkill", "/F", "/IM", "proxy.exe"], capture_output=True)


def send(messages, system, tools, tag):
    payload = {"model": MODEL, "max_tokens": 100, "messages": messages}
    if system:
        payload["system"] = system
    if tools:
        payload["tools"] = tools
    resp = requests.post(
        f"{PROXY}/v1/messages",
        headers={
            "Content-Type": "application/json",
            "x-api-key": API_KEY,
            "anthropic-version": "2023-06-01",
            "X-Request-ID": str(uuid.uuid4()),
        },
        json=payload,
        timeout=180,
    )
    data = resp.json() if resp.status_code == 200 else {}
    usage = data.get("usage", {})
    cache_hit = usage.get("cache_read_input_tokens", 0) > 0
    print(
        f"  [{tag}] HTTP {resp.status_code} | {'HIT' if cache_hit else 'MISS'} | "
        f"in={usage.get('input_tokens', '?')}"
    )
    return cache_hit


# --- OFF 数据集：Python URL shortener ---
OFF = {
    "system": "Python expert. Reply with code only, no yapping.",
    "t1": "Write a Python URL shortener with base62 encoding.",
    "t2_assistant": "Here is the URL shortener code with base62.",
    "t2_user": "Add a Flask REST API endpoint.",
    "t3_assistant": "Flask API added with POST /shorten.",
    "t3_user": "Add rate limiting with sliding window.",
}

# --- ON 数据集：Rust CLI todo app（完全不同的话题） ---
ON = {
    "system": "Rust expert. Reply with code only, no yapping.",
    "t1": "Write a Rust CLI todo app with serde and clap.",
    "t2_assistant": "Here is the Rust todo CLI with clap.",
    "t2_user": "Add a SQLite persistence layer with rusqlite.",
    "t3_assistant": "SQLite persistence added with migrations.",
    "t3_user": "Add colored output with crossterm.",
}

TOOLS_AB = [
    {"name": "alpha_tool", "description": "Alpha", "input_schema": {"type": "object", "properties": {"x": {"type": "string"}}}},
    {"name": "beta_tool", "description": "Beta", "input_schema": {"type": "object", "properties": {"y": {"type": "string"}}}},
]
TOOLS_BA = [
    {"name": "beta_tool", "description": "Beta", "input_schema": {"type": "object", "properties": {"y": {"type": "string"}}}},
    {"name": "alpha_tool", "description": "Alpha", "input_schema": {"type": "object", "properties": {"x": {"type": "string"}}}},
]


def run_round(optimizer, data, label_prefix):
    label = "优化器=ON" if optimizer else "优化器=OFF"
    pfx = label_prefix + "-" + "".join(random.choices(string.ascii_lowercase, k=4))
    print(f"\n{'═' * 60}")
    print(f"  Round: {label} (topic={pfx})")
    print(f"{'═' * 60}")

    proc = start_proxy(optimizer)
    sys_pfx = f"[{pfx}] {data['system']}"

    results = []

    # T1: cold start
    print("\nT1: 冷启动")
    msgs = [{"role": "user", "content": f"[{pfx}] {data['t1']}"}]
    hit = send(msgs, sys_pfx, TOOLS_AB, "T1")
    results.append(("T1-冷启动", hit))

    # T2: append → HIT
    print("\nT2: 前缀追加")
    msgs.append({"role": "assistant", "content": f"[{pfx}] {data['t2_assistant']}"})
    msgs.append({"role": "user", "content": f"[{pfx}] {data['t2_user']}"})
    hit = send(msgs, sys_pfx, TOOLS_AB, "T2")
    results.append(("T2-追加", hit))

    # T3: append → HIT
    print("\nT3: 继续追加")
    msgs.append({"role": "assistant", "content": f"[{pfx}] {data['t3_assistant']}"})
    msgs.append({"role": "user", "content": f"[{pfx}] {data['t3_user']}"})
    hit = send(msgs, sys_pfx, TOOLS_AB, "T3")
    results.append(("T3-继续追加", hit))

    # T4: Tools reorder (same tools, different order) — optimizer: HIT
    print("\nT4: Tools 同名换序 (alpha,beta → beta,alpha)")
    hit = send(msgs, sys_pfx, TOOLS_BA, "T4")
    results.append(("T4-Tools换序", hit))

    # T5: History time change (small edit in FIRST message) — optimizer: HIT
    print("\nT5: 历史 time 变更（修改第一条消息）")
    msgs[0] = {
        "role": "user",
        "content": f"[{pfx}] {data['t1']} Updated at {time.strftime('%H:%M:%S')}.",
    }
    hit = send(msgs, sys_pfx, TOOLS_BA, "T5")
    results.append(("T5-历史time变更", hit))

    stop_proxy(proc)
    return results


def main():
    print("═" * 60)
    print("  Chiral-Recall 优化器对比测试（独立数据集）")
    print("  OFF: Python URL shortener")
    print("  ON:  Rust CLI todo app")
    print("═" * 60)

    r1 = run_round(False, OFF, "OFF")
    time.sleep(2)
    r2 = run_round(True, ON, "ON")

    print(f"\n\n{'═' * 60}")
    print("  优化器对比结果")
    print(f"{'═' * 60}")
    print(f"  {'场景':<20} {'无优化器':<10} {'有优化器':<10} {'改善':<6}")
    print(f"  {'─' * 20} {'─' * 10} {'─' * 10} {'─' * 6}")

    improvements = 0
    regressions = 0
    for (n1, u1), (n2, u2) in zip(r1, r2):
        s1 = "HIT" if u1 else "MISS"
        s2 = "HIT" if u2 else "MISS"
        if not u1 and u2:
            mark = " ← 改善"
            improvements += 1
        elif u1 and not u2:
            mark = " ← 退化!"
            regressions += 1
        else:
            mark = ""
        print(f"  {n1:<20} {s1:<10} {s2:<10} {mark:<6}")

    print(f"\n  改善: {improvements} 个场景 MISS → HIT")
    print(f"  退化: {regressions} 个场景 HIT → MISS")
    print(f"{'═' * 60}")


if __name__ == "__main__":
    main()
