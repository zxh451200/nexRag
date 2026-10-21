package ragmodel

import (
	"context"
	"errors"
	"time"

	"nextrag--git/internal/ragcrypto"
	"nextrag--git/internal/ragllm"
	"nextrag--git/pkg/idgen"
)

// 连通性测试的文案 key（前端按 key 翻译；失败分类不泄漏上游响应体）。
const (
	keyTestSuccess          = "ragmodel.test.success"
	keyTestConfigIncomplete = "ragmodel.test.configIncomplete"
	keyTestUpstream         = "ragmodel.test.upstream"
	keyTestTimeout          = "ragmodel.test.timeout"
	keyTestUnsupported      = "ragmodel.test.unsupported"
)

// testTimeout 是连通性测试的单次超时。
const testTimeout = 15 * time.Second

// TestResult 是模型连通性测试的结果。
type TestResult struct {
	OK        bool   `json:"ok"`
	Kind      string `json:"kind"`
	Model     string `json:"model"`
	LatencyMs int    `json:"latencyMs"`
	Message   string `json:"message"`
}

// Test 对指定模型发一次最小请求验证连通性。
// 只有取不到模型时才返回 error；配置缺失 / 上游不可用 / 类型不支持都以 ok=false 表达。
func (s *Service) Test(ctx context.Context, id idgen.ID) (*TestResult, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	res := &TestResult{Kind: m.Kind, Model: m.Model}

	switch m.Kind {
	case KindLLM, KindEmbedding, KindRerank:
	default:
		// asr / tts / ocr / engine 暂不支持连通性测试。
		res.Message = keyTestUnsupported
		return res, nil
	}

	cfg := modelTestConfig(m)
	if !cfg.Enabled() {
		res.Message = keyTestConfigIncomplete
		return res, nil
	}

	cctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	start := time.Now()
	callErr := probe(cctx, ragllm.New(cfg), m.Kind)
	res.LatencyMs = int(time.Since(start) / time.Millisecond)
	if callErr != nil {
		res.Message = classifyTest(callErr)
		return res, nil
	}
	res.OK = true
	res.Message = keyTestSuccess
	return res, nil
}

// modelTestConfig 用模型行（含解密后的 apiKey）组装调用配置。
func modelTestConfig(m *Model) ragllm.Config {
	key, _ := ragcrypto.Decrypt(m.APIKey)
	return ragllm.Config{BaseURL: m.BaseURL, APIKey: key, Model: m.Model, Provider: m.Provider}.Normalize()
}

// probe 按 kind 发一条最小请求；只关心成功与否，不校验返回内容。
func probe(ctx context.Context, c *ragllm.Client, kind string) error {
	switch kind {
	case KindLLM:
		_, err := c.Chat(ctx, []ragllm.Message{{Role: "user", Content: "ping"}}, ragllm.ChatOptions{MaxTokens: 16})
		return err
	case KindEmbedding:
		_, err := c.Embed(ctx, []string{"ping"})
		return err
	case KindRerank:
		_, err := c.Rerank(ctx, "ping", []string{"ping"}, 1)
		return err
	default:
		return nil
	}
}

// classifyTest 把上游错误归入有限的几类，只给分类，不带上游响应体。
func classifyTest(err error) string {
	switch {
	case errors.Is(err, ragllm.ErrTimeout):
		return keyTestTimeout
	case errors.Is(err, ragllm.ErrBadInput), errors.Is(err, ragllm.ErrDisabled):
		return keyTestConfigIncomplete
	default:
		return keyTestUpstream
	}
}
