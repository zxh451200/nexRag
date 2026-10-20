package ragkb

import (
	"context"
	"testing"
)

// 无登录上下文（定时任务 / 公开接口）必须不裁剪，保证既有行为不回归。
func TestResolveKBAclWithoutClaimsIsUnrestricted(t *testing.T) {
	s := &Service{}
	acl, err := s.resolveKBAcl(context.Background())
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	if acl.limited {
		t.Fatalf("无 claims 时不应裁剪")
	}
	if acl.ids != nil {
		t.Fatalf("不裁剪时 ids 应为 nil")
	}
}

// applyACL 在不裁剪时必须原样返回查询，不追加任何 where。
func TestApplyACLUnrestrictedKeepsQuery(t *testing.T) {
	s := &Service{}
	q, err := s.applyACL(context.Background(), nil)
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	if q != nil {
		t.Fatalf("不裁剪时应原样返回传入的查询（此处为 nil）")
	}
}

func TestMemberTableName(t *testing.T) {
	if got := (Member{}).TableName(); got != "biz_rag_kb_member" {
		t.Fatalf("表名不符: %s", got)
	}
}
