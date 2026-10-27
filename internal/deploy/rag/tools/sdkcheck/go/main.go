// Go SDK 真实后端 E2E 检查（由 contract-sdk-pygo.mjs 调用）。
// 环境变量：NEXRAG_BASE（http://host:18080/api/v1）、NEXRAG_API_KEY。
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	nexrag "nexrag-go"
)

func check(name string, cond bool) {
	if cond {
		fmt.Println("PASS " + name)
		return
	}
	fmt.Println("FAIL " + name)
	os.Exit(1)
}

func main() {
	base := strings.TrimRight(os.Getenv("NEXRAG_BASE"), "/")
	base = strings.TrimSuffix(base, "/api/v1") + "/api/v1"
	client := nexrag.New(base, os.Getenv("NEXRAG_API_KEY"))
	ctx := context.Background()

	models, err := client.Models(ctx)
	check("go models", err == nil && strings.Contains(string(models), "\"id\""))

	resp, err := client.Chat(ctx, nexrag.ChatRequest{Messages: []nexrag.Message{{Role: "user", Content: "保修期多久？"}}})
	check("go chat", err == nil && len(resp.Choices) > 0 && resp.Choices[0].Message.Content != "")

	full, err := client.ChatStream(ctx, nexrag.ChatRequest{Messages: []nexrag.Message{{Role: "user", Content: "保修期多久？"}}}, nil)
	check("go stream", err == nil && len(full) > 0)

	emb, err := client.Embeddings(ctx, []string{"hello", "world"}, "")
	check("go embeddings", err == nil && len(emb.Data) == 2 && len(emb.Data[0].Embedding) > 0)

	rr, err := client.Rerank(ctx, "报销", []string{"报销流程", "年假制度"}, "", 0)
	check("go rerank", err == nil && len(rr.Results) == 2)

	answer, err := client.Ask(ctx, "保修期多久？", nil)
	check("go ask", err == nil && answer != "")

	fmt.Println("GO_CHECK_OK")
}
