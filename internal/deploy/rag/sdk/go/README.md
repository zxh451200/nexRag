# nexRag Go SDK

零第三方依赖（仅标准库 `net/http`）。对接 OpenAI 兼容对外接口。

## 用法

```go
package main

import (
    "context"
    "fmt"

    nexrag "nexrag-go"
)

func main() {
    client := nexrag.New("http://127.0.0.1:18080/api/v1", "nr-xxxx") // 后台「开放平台」创建
    ctx := context.Background()

    answer, _ := client.Ask(ctx, "年假有多少天？", nil)
    fmt.Println(answer)

    // 流式：逐段回调
    full, _ := client.ChatStream(ctx, nexrag.ChatRequest{
        Messages: []nexrag.Message{{Role: "user", Content: "报销流程？"}},
        GraphRAG: true,
    }, func(delta string) error { fmt.Print(delta); return nil })
    _ = full

    emb, _ := client.Embeddings(ctx, []string{"hello", "world"}, "")
    rr, _ := client.Rerank(ctx, "报销", []string{"报销流程", "年假制度"}, "", 0)
    models, _ := client.Models(ctx)
    _, _, _ = emb, rr, models
}
```

方法：`Models / Chat / ChatStream / Embeddings / Rerank / Ask`。错误统一返回 `*nexrag.Error`（含 `Status / Code / Type / Message`）。

## 接入自己的项目

本包是独立模块（`module nexrag-go`）。两种方式：

1. 复制 `nexrag.go` 进你的项目包；
2. 在你的 `go.mod` 里 `replace nexrag-go => <本目录绝对路径>` 后 `import nexrag "nexrag-go"`。

## 自测

```bash
go test ./...     # httptest 假上游，无需后端
```

真实后端联调见仓库 `internal/deploy/rag/tools/contract-sdk-pygo.mjs`。
