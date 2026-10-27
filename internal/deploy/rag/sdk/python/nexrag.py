"""nexRag 官方 Python SDK —— 零第三方依赖（仅标准库 urllib）。

对接 OpenAI 兼容对外接口（/v1/models、/v1/chat/completions、/v1/embeddings、/v1/rerank）。

    from nexrag import NexRAG
    client = NexRAG(base_url="http://127.0.0.1:18080/api/v1", api_key="nr-xxxx")
    print(client.ask("年假有多少天？"))
    for delta in client.stream_chat([{"role": "user", "content": "报销流程？"}]):
        print(delta, end="")

Python 3.8+。
"""
import json
import urllib.error
import urllib.request

__all__ = ["NexRAG", "NexRAGError"]


class NexRAGError(Exception):
    def __init__(self, message, status=0, code="", type=""):
        super().__init__(message)
        self.name = "NexRAGError"
        self.status = status
        self.code = code
        self.type = type


class NexRAG:
    def __init__(self, base_url, api_key, timeout=120):
        if not base_url:
            raise ValueError("NexRAG: base_url is required (e.g. http://host:18080/api/v1)")
        if not api_key:
            raise ValueError("NexRAG: api_key is required")
        self.base_url = base_url.rstrip("/")
        self.api_key = api_key
        self.timeout = timeout

    def _headers(self, extra=None):
        h = {"Authorization": "Bearer " + self.api_key}
        if extra:
            h.update(extra)
        return h

    def _request(self, method, path, body=None, stream=False):
        data = None
        headers = self._headers()
        if body is not None:
            data = json.dumps(body).encode("utf-8")
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(self.base_url + path, data=data, headers=headers, method=method)
        try:
            resp = urllib.request.urlopen(req, timeout=self.timeout)
        except urllib.error.HTTPError as e:
            payload = e.read().decode("utf-8", "ignore")
            code = type_ = ""
            message = "nexRAG HTTP %s" % e.code
            try:
                err = json.loads(payload).get("error", {})
                message = err.get("message") or message
                code = err.get("code", "")
                type_ = err.get("type", "")
            except Exception:
                if payload.strip():
                    message = payload.strip()
            raise NexRAGError(message, status=e.code, code=code, type=type_)
        if stream:
            return resp
        with resp:
            return json.loads(resp.read().decode("utf-8"))

    def models(self):
        return self._request("GET", "/v1/models")

    def chat(self, messages, model=None, temperature=None, max_tokens=None, user=None, graph_rag=False):
        body = {"messages": messages, "stream": False}
        if model:
            body["model"] = model
        if temperature is not None:
            body["temperature"] = temperature
        if max_tokens is not None:
            body["max_tokens"] = max_tokens
        if user:
            body["user"] = user
        if graph_rag:
            body["graph_rag"] = True
        return self._request("POST", "/v1/chat/completions", body)

    def stream_chat(self, messages, model=None, temperature=None, max_tokens=None, user=None, graph_rag=False):
        """逐段产出增量文本（生成器）。"""
        body = {"messages": messages, "stream": True}
        if model:
            body["model"] = model
        if temperature is not None:
            body["temperature"] = temperature
        if max_tokens is not None:
            body["max_tokens"] = max_tokens
        if user:
            body["user"] = user
        if graph_rag:
            body["graph_rag"] = True
        resp = self._request("POST", "/v1/chat/completions", body, stream=True)
        with resp:
            data_lines = []
            for raw in resp:
                line = raw.decode("utf-8", "ignore").rstrip("\r\n")
                if line == "":
                    for chunk_text in self._consume(data_lines):
                        yield chunk_text
                    data_lines = []
                    continue
                if line.startswith("data:"):
                    data_lines.append(line[5:].strip())
            for chunk_text in self._consume(data_lines):
                yield chunk_text

    @staticmethod
    def _consume(data_lines):
        if not data_lines:
            return
        joined = " ".join(data_lines).strip()
        if not joined or joined == "[DONE]":
            return
        try:
            obj = json.loads(joined)
        except Exception:
            return
        choices = obj.get("choices") or []
        if not choices:
            return
        delta = (choices[0].get("delta") or {}).get("content")
        if delta:
            yield delta

    def embeddings(self, input, model=None, user=None, encoding_format=None):
        body = {"input": input}
        if model:
            body["model"] = model
        if user:
            body["user"] = user
        if encoding_format:
            body["encoding_format"] = encoding_format
        return self._request("POST", "/v1/embeddings", body)

    def rerank(self, query, documents, model=None, top_n=None):
        body = {"query": query, "documents": documents}
        if model:
            body["model"] = model
        if top_n is not None:
            body["top_n"] = top_n
        return self._request("POST", "/v1/rerank", body)

    def ask(self, question, system=None, model=None, graph_rag=False):
        messages = []
        if system:
            messages.append({"role": "system", "content": system})
        messages.append({"role": "user", "content": question})
        res = self.chat(messages, model=model, graph_rag=graph_rag)
        choices = res.get("choices") or []
        if not choices:
            return ""
        return (choices[0].get("message") or {}).get("content") or ""
