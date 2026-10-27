"""Python SDK 自包含测试：起一个标准库假上游（http.server），断言 models/chat/stream/embeddings/rerank/ask 与错误映射。

运行： python -m unittest test_nexrag.py  （或 python test_nexrag.py）
"""
import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from nexrag import NexRAG, NexRAGError


class _FakeHandler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def _auth_ok(self):
        return self.headers.get("Authorization") == "Bearer test-key"

    def do_GET(self):
        if self.path == "/api/v1/v1/models":
            if not self._auth_ok():
                self._json(401, {"error": {"message": "invalid api key", "code": "invalid_api_key"}})
                return
            self._json(200, {"object": "list", "data": [{"id": "mock-chat", "object": "model"}]})
            return
        self._json(404, {"error": {"message": "not found"}})

    def do_POST(self):
        length = int(self.headers.get("Content-Length", 0))
        body = json.loads(self.rfile.read(length) or b"{}")
        if self.path == "/api/v1/v1/chat/completions":
            if not body.get("messages"):
                self._json(400, {"error": {"message": "no user message"}})
                return
            if body.get("stream"):
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.end_headers()
                for piece in ["保修", "三年"]:
                    chunk = {"choices": [{"delta": {"content": piece}}]}
                    self.wfile.write(("data: " + json.dumps(chunk, ensure_ascii=False) + "\n\n").encode("utf-8"))
                self.wfile.write(b"data: [DONE]\n\n")
                return
            self._json(200, {"choices": [{"message": {"role": "assistant", "content": "保修期为三年。"}}]})
            return
        if self.path == "/api/v1/v1/embeddings":
            self._json(200, {"object": "list", "data": [{"object": "embedding", "index": 0, "embedding": [0.1, 0.2, 0.3]}]})
            return
        if self.path == "/api/v1/v1/rerank":
            self._json(200, {"results": [{"index": 1, "relevance_score": 0.9}, {"index": 0, "relevance_score": 0.2}]})
            return
        self._json(404, {"error": {"message": "not found"}})

    def _json(self, status, obj):
        data = json.dumps(obj).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


class TestPythonSDK(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), _FakeHandler)
        cls.port = cls.server.server_address[1]
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()
        cls.base = "http://127.0.0.1:%d/api/v1" % cls.port

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()

    def test_all_endpoints(self):
        c = NexRAG(base_url=self.base, api_key="test-key")
        self.assertIn("mock-chat", json.dumps(c.models()))
        chat = c.chat([{"role": "user", "content": "保修期多久？"}])
        self.assertTrue(chat["choices"][0]["message"]["content"])
        streamed = "".join(c.stream_chat([{"role": "user", "content": "保修期多久？"}]))
        self.assertEqual("保修三年", streamed)
        emb = c.embeddings(["hello"])
        self.assertEqual(3, len(emb["data"][0]["embedding"]))
        rr = c.rerank("报销", ["报销流程", "年假制度"])
        self.assertEqual(2, len(rr["results"]))
        self.assertEqual("保修期为三年。", c.ask("保修期多久？"))

    def test_error_mapping(self):
        c = NexRAG(base_url=self.base, api_key="wrong-key")
        with self.assertRaises(NexRAGError) as ctx:
            c.models()
        self.assertEqual(401, ctx.exception.status)
        self.assertEqual("invalid_api_key", ctx.exception.code)

    def test_requires_config(self):
        with self.assertRaises(ValueError):
            NexRAG(base_url="", api_key="x")
        with self.assertRaises(ValueError):
            NexRAG(base_url="http://x", api_key="")


if __name__ == "__main__":
    unittest.main()
