"""Python SDK 真实后端 E2E 检查（由 contract-sdk-pygo.mjs 调用）。

环境变量：
  NEXRAG_BASE      形如 http://127.0.0.1:18080/api/v1
  NEXRAG_API_KEY   开放平台创建的 API Key
  NEXRAG_SDK_PY    nexrag.py 所在目录（加入 sys.path）
断言 models/chat/stream/embeddings/rerank/ask 全通；失败非零退出。
"""
import os
import sys

sys.path.insert(0, os.environ["NEXRAG_SDK_PY"])
from nexrag import NexRAG  # noqa: E402

base = os.environ["NEXRAG_BASE"].rstrip("/")
if base.endswith("/api/v1"):
    origin = base[: -len("/api/v1")]
else:
    origin = base
client = NexRAG(base_url=origin + "/api/v1", api_key=os.environ["NEXRAG_API_KEY"])


def check(name, cond):
    print(("PASS " if cond else "FAIL ") + name)
    if not cond:
        sys.exit(1)


models = client.models()
check("py models", any(m.get("id") for m in models.get("data", [])))

chat = client.chat([{"role": "user", "content": "保修期多久？"}])
check("py chat", bool((chat.get("choices") or [{}])[0].get("message", {}).get("content")))

streamed = "".join(client.stream_chat([{"role": "user", "content": "保修期多久？"}]))
check("py stream_chat", len(streamed) > 0)

emb = client.embeddings(["hello", "world"])
data = emb.get("data") or []
check("py embeddings", len(data) == 2 and len(data[0].get("embedding", [])) > 0)

rr = client.rerank("报销", ["报销流程", "年假制度"])
check("py rerank", len(rr.get("results") or []) == 2)

check("py ask", len(client.ask("保修期多久？")) > 0)

print("PY_CHECK_OK")
