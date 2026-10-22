package ragmodel

import (
	"context"
	"errors"

	"nextrag--git/internal/ragllm"
)

// OCRConfig 返回 OCR 模型配置：优先取启用的 kind=ocr 记录，缺失时回退 kind=llm
// （图片 OCR 复用多模态 chat 接口，故可回退到默认 LLM）。
// 解析口径与 LLMConfig / RerankConfig 完全一致：enabled=true 中 is_default 优先、id 倒序，
// baseUrl/model 取自记录，apiKey 解密后使用；两者都不可用时返回 ragllm.ErrDisabled。
func (s *Service) OCRConfig(ctx context.Context) (ragllm.Config, error) {
	cfg, err := s.modelConfig(ctx, KindOCR)
	if err == nil {
		return cfg, nil
	}
	if !errors.Is(err, ragllm.ErrDisabled) {
		return ragllm.Config{}, err
	}
	return s.modelConfig(ctx, KindLLM)
}
