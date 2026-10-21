package ragchat

// memory.go —— 长期记忆（默认关）：跨会话记住用户背景，问答时按相关性召回注入 system 提示。
//
// 开关：环境变量 NEXRAG_LONGTERM_MEMORY=1/true/yes/on。关闭时：不召回、不落库、管理接口照常可用，
// 既有问答行为与未引入本功能时完全一致（因此不影响任何既有契约）。
import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"nextrag--git/core/response"
	"nextrag--git/internal/ragmemory"
	"nextrag--git/pkg/idgen"
)

// memoryInjectTopK 是单次问答最多注入的记忆条数。
const memoryInjectTopK = 3

// memoryEnabled 报告长期记忆是否启用（默认关）。
func memoryEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("NEXRAG_LONGTERM_MEMORY"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// memoriesFor 返回该用户与当前问题最相关的记忆文本；未启用 / 失败 / 无命中时返回 nil（绝不影响问答）。
func (s *Service) memoriesFor(ctx context.Context, userRef idgen.ID, question string) []string {
	if !memoryEnabled() {
		return nil
	}
	items, err := ragmemory.NewService(s.db).Recall(ctx, userRef.String(), question, memoryInjectTopK)
	if err != nil || len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, m := range items {
		out = append(out, m.Content)
	}
	return out
}

// rememberFromChat 处理「记住…」显式指令：开启时落库（best-effort），返回是否已记住。
func (s *Service) rememberFromChat(ctx context.Context, userRef idgen.ID, question string) bool {
	if !memoryEnabled() {
		return false
	}
	body, ok := ragmemory.IsRememberCommand(question)
	if !ok {
		return false
	}
	if _, err := ragmemory.NewService(s.db).Remember(ctx, userRef.String(), body, "", "chat"); err != nil {
		return false
	}
	return true
}

// MemoryView 是长期记忆的接口表示。
type MemoryView struct {
	ID        idgen.ID   `json:"id"`
	UserRef   string     `json:"userRef"`
	Content   string     `json:"content"`
	Tags      string     `json:"tags"`
	Source    string     `json:"source"`
	HitCount  int        `json:"hitCount"`
	ExpireAt  *time.Time `json:"expireAt"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// MemoryForm 是长期记忆新增请求体。
type MemoryForm struct {
	UserRef string `json:"userRef" binding:"max=128"`
	Content string `json:"content" binding:"required,max=500"`
	Tags    string `json:"tags" binding:"max=255"`
}

func toMemoryView(m *ragmemory.Memory) MemoryView {
	return MemoryView{
		ID: m.ID, UserRef: m.UserRef, Content: m.Content, Tags: m.Tags, Source: m.Source,
		HitCount: m.HitCount, ExpireAt: m.ExpireAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// ListMemories 分页列出记忆（userRef 为空表示当前用户）。
func (s *Service) ListMemories(ctx context.Context, userRef, keyword string, page, pageSize int) ([]MemoryView, int64, error) {
	rows, total, err := ragmemory.NewService(s.db).List(ctx, userRef, keyword, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	out := make([]MemoryView, len(rows))
	for i := range rows {
		out[i] = toMemoryView(&rows[i])
	}
	return out, total, nil
}

// SaveMemory 新增 / 幂等更新一条记忆；userRef 为空时落到当前用户。
func (s *Service) SaveMemory(ctx context.Context, f MemoryForm, currentUser idgen.ID) (*MemoryView, error) {
	ref := strings.TrimSpace(f.UserRef)
	if ref == "" {
		ref = currentUser.String()
	}
	m, err := ragmemory.NewService(s.db).Remember(ctx, ref, f.Content, f.Tags, "manual")
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, badReq("content is empty")
	}
	v := toMemoryView(m)
	return &v, nil
}

// DeleteMemories 删除记忆。
func (s *Service) DeleteMemories(ctx context.Context, ids []idgen.ID) error {
	return ragmemory.NewService(s.db).Forget(ctx, ids)
}

// ListMemories GET /ragchats/memories?userRef=&keyword=&page=&pageSize=
func (h *Handler) ListMemories(c *gin.Context) {
	page, size := response.ParsePage(c)
	list, total, err := h.svc.ListMemories(c.Request.Context(), strings.TrimSpace(c.Query("userRef")), strings.TrimSpace(c.Query("keyword")), page, size)
	if err != nil {
		response.Fail(c, err)
		return
	}
	response.Page(c, list, total, page, size)
}

// CreateMemory POST /ragchats/memories
func (h *Handler) CreateMemory(c *gin.Context) {
	var f MemoryForm
	if !response.BindJSON(c, &f) {
		return
	}
	v, err := h.svc.SaveMemory(c.Request.Context(), f, userIDOf(c))
	respond(c, v, err)
}

// DeleteMemory DELETE /ragchats/memories/:id
func (h *Handler) DeleteMemory(c *gin.Context) {
	if id, ok := paramID(c); ok {
		respond(c, nil, h.svc.DeleteMemories(c.Request.Context(), []idgen.ID{id}))
	}
}
