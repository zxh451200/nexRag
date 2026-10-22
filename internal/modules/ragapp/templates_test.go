package ragapp

import (
	"context"
	"testing"
)

// TestScenarioTemplatesCatalog 固化内置场景模板目录：数量、唯一键、必备字段与取值范围。
func TestScenarioTemplatesCatalog(t *testing.T) {
	if len(scenarioTemplates) < 6 {
		t.Fatalf("expected >= 6 scenario templates, got %d", len(scenarioTemplates))
	}
	seen := map[string]bool{}
	for _, tpl := range scenarioTemplates {
		if tpl.Key == "" || tpl.Name == "" || tpl.SystemPrompt == "" || tpl.SuggestKB == "" || tpl.SuggestApp == "" {
			t.Errorf("template %q has empty required field: %+v", tpl.Key, tpl)
		}
		if tpl.TopK <= 0 || tpl.TopK > 50 {
			t.Errorf("template %q topk %d out of range (0,50]", tpl.Key, tpl.TopK)
		}
		if seen[tpl.Key] {
			t.Errorf("duplicate template key %q", tpl.Key)
		}
		seen[tpl.Key] = true
	}
	for _, k := range []string{"customer-service", "hr", "it-helpdesk", "contract", "aftersales", "training"} {
		if _, ok := findTemplate(k); !ok {
			t.Errorf("missing expected template %q", k)
		}
	}
	if _, ok := findTemplate("no-such-template"); ok {
		t.Error("unknown key must not resolve to a template")
	}
}

// TestApplyTemplateRejectsUnknownKey 断言未知模板 key 在触达 DB 之前就被拒（nil DB 安全）。
func TestApplyTemplateRejectsUnknownKey(t *testing.T) {
	s := &Service{}
	if _, err := s.ApplyTemplate(context.Background(), "no-such-template", TemplateApplyForm{}, ""); err == nil {
		t.Fatal("expected error for unknown template key")
	}
}
