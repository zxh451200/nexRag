package raghandoff

import (
	"context"
	"errors"
	"testing"

	"nextrag--git/pkg/idgen"
)

// 单侧模块被停用时，另一侧调用必须降级为 ErrUnavailable 而不是 panic。
func TestUnavailableByDefault(t *testing.T) {
	if TicketsAvailable() {
		t.Fatal("未注入建单实现时 TicketsAvailable 应为 false")
	}
	if _, err := CreateTicket(context.Background(), TicketReq{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("CreateTicket 未注入时应返回 ErrUnavailable, got %v", err)
	}
	if err := Send(context.Background(), idgen.ID(1), "to", "text"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Send 未注入时应返回 ErrUnavailable, got %v", err)
	}
}

func TestSettersRoundTrip(t *testing.T) {
	t.Cleanup(func() {
		mu.Lock()
		creator, sender, closer = nil, nil, nil
		mu.Unlock()
	})
	SetTicketCreator(func(ctx context.Context, req TicketReq) (string, error) {
		if req.Question == "" {
			return "", errors.New("empty")
		}
		return "42", nil
	})
	SetChannelSender(func(ctx context.Context, channelID idgen.ID, to, text string) error {
		if to == "" || text == "" {
			return errors.New("missing arg")
		}
		return nil
	})
	if !TicketsAvailable() {
		t.Fatal("注入后 TicketsAvailable 应为 true")
	}
	id, err := CreateTicket(context.Background(), TicketReq{Question: "转人工"})
	if err != nil || id != "42" {
		t.Fatalf("CreateTicket = %q/%v", id, err)
	}
	if err := Send(context.Background(), idgen.ID(7), "chat-1", "hi"); err != nil {
		t.Fatalf("Send = %v", err)
	}
	if err := Send(context.Background(), idgen.ID(7), "", "hi"); err == nil {
		t.Fatal("Send 参数缺失应把实现方的错误透出")
	}
}

// 关闭语：没有注入实现时必须静默（关闭工单本身不应因为渠道不可用而失败）。
func TestCloseTicketSilentWithoutCloser(t *testing.T) {
	t.Cleanup(func() {
		mu.Lock()
		closer = nil
		mu.Unlock()
	})
	SetTicketCloser(nil)
	if err := CloseTicket(context.Background(), idgen.ID(1), "chat-1"); err != nil {
		t.Fatalf("CloseTicket 未注入时应静默, got %v", err)
	}
	var got string
	SetTicketCloser(func(ctx context.Context, channelID idgen.ID, to string) error {
		got = to
		return nil
	})
	if err := CloseTicket(context.Background(), idgen.ID(1), "chat-9"); err != nil || got != "chat-9" {
		t.Fatalf("CloseTicket 注入后应转调实现: got=%q err=%v", got, err)
	}
}
