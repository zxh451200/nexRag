# nexRag Python SDK

零第三方依赖（仅标准库 `urllib`），Python 3.8+。对接 OpenAI 兼容对外接口。

## 用法

```python
from nexrag import NexRAG

client = NexRAG(base_url="http://127.0.0.1:18080/api/v1", api_key="nr-xxxx")  # 后台「开放平台」创建

print(client.ask("年假有多少天？"))                       # 非流式，直接返回文本

for delta in client.stream_chat([{"role": "user", "content": "报销流程？"}]):
    print(delta, end="")                                 # 流式，逐段产出

emb = client.embeddings(["hello", "world"])              # 向量
rr = client.rerank("报销", ["报销流程", "年假制度"])       # 重排
models = client.models()                                 # 模型清单
```

`chat / stream_chat / embeddings / rerank / ask` 均支持 `model=...`；`chat / stream_chat / ask` 支持 `graph_rag=True`（图谱增强检索）。
错误统一抛 `NexRAGError`（含 `status / code / type`）。

## 自测

```bash
python -m unittest test_nexrag.py     # 标准库假上游，无需后端
```

真实后端联调见仓库 `internal/deploy/rag/tools/contract-sdk-pygo.mjs`。
