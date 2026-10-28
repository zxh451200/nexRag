// Package raghandoff 是 ragchannel（外部 IM 渠道）与 ragchat（坐席工单）之间的接缝。
// 两个模块互不 import（否则成环），各自在 Register 里把自己那一半能力注入进来：
//   - ragchat 注入「把渠道里的一条提问转成工单」；
//   - ragchannel 注入「把一段文本发回某渠道的某个会话」。
//
// 任一侧被停用（disabled_modules）时对应能力为 nil，调用方按 ErrUnavailable 降级，不影响主流程。
package raghandoff

import (
	"context"
	"errors"
	"sync"

	"nextrag--git/pkg/idgen"
)

// ErrUnavailable 表示对端模块未启用（未注入回调）。
var ErrUnavailable = errors.New("raghandoff: 对端模块未启用")

// TicketReq 是「渠道提问转人工」的入参。
type TicketReq struct {
	ChannelID    idgen.ID // biz_rag_channel 主键
	Provider     string   // wecom|wechat_mp|dingtalk|feishu|telegram|slack
	ExternalUser string   // 发送者标识（记录/审计用）
	ReplyTarget  string   // 回推目标（多数渠道=发送者；Slack=频道 id）
	Question     string   // 用户原文
	MsgID        string   // 渠道侧消息 id（可空）
}

type (
	ticketCreator func(ctx context.Context, req TicketReq) (string, error)
	channelSender func(ctx context.Context, channelID idgen.ID, to, text string) error
	ticketCloser  func(ctx context.Context, channelID idgen.ID, to string) error
)

var (
	mu      sync.RWMutex
	creator ticketCreator
	sender  channelSender
	closer  ticketCloser
)

// SetTicketCreator 由 ragchat 在注册路由时注入建单实现。
func SetTicketCreator(fn ticketCreator) {
	mu.Lock()
	defer mu.Unlock()
	creator = fn
}

// SetChannelSender 由 ragchannel 在注册路由时注入发信实现。
func SetChannelSender(fn channelSender) {
	mu.Lock()
	defer mu.Unlock()
	sender = fn
}

// SetTicketCloser 由 ragchannel 注入「工单关闭时回一条结束语」的实现（是否真发由渠道配置决定）。
func SetTicketCloser(fn ticketCloser) {
	mu.Lock()
	defer mu.Unlock()
	closer = fn
}

// TicketsAvailable 报告是否有人能建转人工工单（ragchannel 据此决定是否走转人工分支）。
func TicketsAvailable() bool {
	mu.RLock()
	defer mu.RUnlock()
	return creator != nil
}

// CreateTicket 把渠道里的提问落成工单，返回工单 id。
func CreateTicket(ctx context.Context, req TicketReq) (string, error) {
	mu.RLock()
	fn := creator
	mu.RUnlock()
	if fn == nil {
		return "", ErrUnavailable
	}
	return fn(ctx, req)
}

// Send 把一段文本发回指定渠道的某个会话/用户。
func Send(ctx context.Context, channelID idgen.ID, to, text string) error {
	mu.RLock()
	fn := sender
	mu.RUnlock()
	if fn == nil {
		return ErrUnavailable
	}
	return fn(ctx, channelID, to, text)
}

// CloseTicket 工单关闭后通知来源渠道。没有注入实现时静默跳过（工单关闭本身不该失败）。
func CloseTicket(ctx context.Context, channelID idgen.ID, to string) error {
	mu.RLock()
	fn := closer
	mu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, channelID, to)
}
