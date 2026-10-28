package ragchannel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nextrag--git/core/cache"
)

// 本文件实现 IM 渠道的「主动出站」：先按 provider 取 access_token（缓存于 cache），
// 再调对应发送接口。各 provider 的 API base 默认取官方地址，可被渠道 config 的 apiBase 覆盖，
// 便于自建网关 / 测试（httptest）。凭据缺失或上游返回非 0 code 时报明确错误。

// outboundHTTPClient 是出站消息专用客户端（短超时）。
var outboundHTTPClient = &http.Client{Timeout: 8 * time.Second}

// providerBase 是各 provider 的默认 API base。
var providerBase = map[string]string{
	ProviderWecom:    "https://qyapi.weixin.qq.com",
	ProviderWechatMP: "https://api.weixin.qq.com",
	ProviderDingtalk: "https://oapi.dingtalk.com",
	ProviderFeishu:   "https://open.feishu.cn",
	ProviderTelegram: "https://api.telegram.org",
	ProviderSlack:    "https://slack.com/api",
}

// channelConfig 解析渠道的 JSON 扩展配置为字符串 map（值形如 apiBase、receiveIdType）。
func channelConfig(raw string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

// apiBase 取渠道自定义 base，缺省用 provider 默认。
func (s *Service) apiBase(ch *Channel) string {
	if b := strings.TrimSpace(channelConfig(ch.Config)["apiBase"]); b != "" {
		return strings.TrimRight(b, "/")
	}
	return providerBase[ch.Provider]
}

// SendOutbound 主动把一个文本消息发给某渠道的外部用户（需渠道已配置 appId / secret）。
func (s *Service) SendOutbound(ctx context.Context, ch *Channel, externalUser, text string) error {
	externalUser = strings.TrimSpace(externalUser)
	text = strings.TrimSpace(text)
	if externalUser == "" {
		return errors.New("外部用户标识不能为空")
	}
	if text == "" {
		return errors.New("消息内容不能为空")
	}
	// 停用的渠道一律不发：外发、重发、管理端手动发送、工单回推都走这里，检查只放这一处。
	if !ch.Enabled {
		return errors.New("渠道已停用")
	}
	secret, err := decryptSecret(ch.Secret)
	if err != nil {
		return fmt.Errorf("解密渠道密钥失败: %w", err)
	}
	// telegram / slack 用 bot token（存 secret）直发，无需 appId；其余 provider 需要 appId + secret 换 token。
	if strings.TrimSpace(secret) == "" || (ch.Provider != ProviderTelegram && ch.Provider != ProviderSlack && strings.TrimSpace(ch.AppID) == "") {
		return errors.New("渠道缺少凭据（appId / secret），无法主动发送")
	}
	base := s.apiBase(ch)
	if base == "" {
		return fmt.Errorf("未知 provider %q", ch.Provider)
	}
	token, err := s.accessToken(ctx, ch, base, secret)
	if err != nil {
		return err
	}
	return s.postMessage(ctx, ch, base, token, externalUser, text)
}

// accessToken 取 access_token：命中缓存直接返回，否则换 token 并按 expires_in 缓存（提前 5 分钟过期）。
func (s *Service) accessToken(ctx context.Context, ch *Channel, base, secret string) (string, error) {
	key := cache.GlobalKey("ragch", "token", ch.Provider, ch.ID.String())
	if s.cache != nil {
		if v, err := s.cache.Get(ctx, key); err == nil && strings.TrimSpace(v) != "" {
			return v, nil
		}
	}
	token, ttl, err := fetchToken(ctx, base, ch, secret)
	if err != nil {
		return "", err
	}
	if s.cache != nil {
		_ = s.cache.Set(ctx, key, token, ttl)
	}
	return token, nil
}

func fetchToken(ctx context.Context, base string, ch *Channel, secret string) (string, time.Duration, error) {
	switch ch.Provider {
	case ProviderWecom:
		u := base + "/cgi-bin/gettoken?corpid=" + url.QueryEscape(ch.AppID) + "&corpsecret=" + url.QueryEscape(secret)
		body, err := httpGetJSON(ctx, u)
		if err != nil {
			return "", 0, err
		}
		return tokenFrom(body, "access_token", "expires_in")
	case ProviderWechatMP:
		u := base + "/cgi-bin/token?grant_type=client_credential&appid=" + url.QueryEscape(ch.AppID) + "&secret=" + url.QueryEscape(secret)
		body, err := httpGetJSON(ctx, u)
		if err != nil {
			return "", 0, err
		}
		return tokenFrom(body, "access_token", "expires_in")
	case ProviderDingtalk:
		u := base + "/gettoken?appkey=" + url.QueryEscape(ch.AppID) + "&appsecret=" + url.QueryEscape(secret)
		body, err := httpGetJSON(ctx, u)
		if err != nil {
			return "", 0, err
		}
		return tokenFrom(body, "access_token", "expires_in")
	case ProviderFeishu:
		u := base + "/open-apis/auth/v3/tenant_access_token/internal"
		body, err := postJSONRaw(ctx, u, map[string]string{"app_id": ch.AppID, "app_secret": secret}, nil)
		if err != nil {
			return "", 0, err
		}
		return tokenFrom(body, "tenant_access_token", "expire")
	case ProviderTelegram, ProviderSlack:
		// bot token 即凭据本身，无需换 token（secret 里存的就是 bot token）。
		return secret, 24 * time.Hour, nil
	default:
		return "", 0, fmt.Errorf("未知 provider %q", ch.Provider)
	}
}

// tokenFrom 从 token 响应里取 access_token 与有效期，并识别上游错误码。
func tokenFrom(body []byte, tokKey, ttlKey string) (string, time.Duration, error) {
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return "", 0, fmt.Errorf("解析 token 响应失败: %w", err)
	}
	if e := providerErr(m); e != nil {
		return "", 0, e
	}
	token := obStr(m[tokKey])
	if token == "" {
		return "", 0, fmt.Errorf("token 响应缺少 %s", tokKey)
	}
	ttl := time.Duration(obInt(m[ttlKey])) * time.Second
	if ttl <= 0 {
		ttl = 2 * time.Hour
	} else if ttl -= 5 * time.Minute; ttl < time.Minute {
		ttl = time.Minute
	}
	return token, ttl, nil
}

// postMessage 按 provider 组装并发送一条文本消息。
func (s *Service) postMessage(ctx context.Context, ch *Channel, base, token, to, text string) error {
	var (
		endpoint string
		payload  map[string]any
		headers  map[string]string
	)
	switch ch.Provider {
	case ProviderWecom:
		endpoint = base + "/cgi-bin/message/send?access_token=" + url.QueryEscape(token)
		payload = map[string]any{"touser": to, "msgtype": "text", "agentid": obAgentID(ch.AgentID), "text": map[string]any{"content": text}}
	case ProviderWechatMP:
		endpoint = base + "/cgi-bin/message/custom/send?access_token=" + url.QueryEscape(token)
		payload = map[string]any{"touser": to, "msgtype": "text", "text": map[string]any{"content": text}}
	case ProviderDingtalk:
		endpoint = base + "/topapi/message/corpconversation/asyncsend_v2?access_token=" + url.QueryEscape(token)
		payload = map[string]any{"agent_id": obAgentID(ch.AgentID), "userid_list": to, "msg": map[string]any{"msgtype": "text", "text": map[string]any{"content": text}}}
	case ProviderFeishu:
		ridType := strings.TrimSpace(channelConfig(ch.Config)["receiveIdType"])
		if ridType == "" {
			ridType = "open_id"
		}
		endpoint = base + "/open-apis/im/v1/messages?receive_id_type=" + url.QueryEscape(ridType)
		content, _ := json.Marshal(map[string]string{"text": text})
		payload = map[string]any{"receive_id": to, "msg_type": "text", "content": string(content)}
		headers = map[string]string{"Authorization": "Bearer " + token}
	case ProviderTelegram:
		// token 即 bot token，走 /bot<token>/sendMessage；chat_id 用事件里的会话 id。
		endpoint = base + "/bot" + url.PathEscape(token) + "/sendMessage"
		payload = map[string]any{"chat_id": to, "text": text, "disable_web_page_preview": true}
	case ProviderSlack:
		endpoint = base + "/chat.postMessage"
		payload = map[string]any{"channel": to, "text": text}
		headers = map[string]string{"Authorization": "Bearer " + token}
	default:
		return fmt.Errorf("未知 provider %q", ch.Provider)
	}
	body, err := postJSONRaw(ctx, endpoint, payload, headers)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return fmt.Errorf("解析发送响应失败: %w", err)
	}
	if ch.Provider == ProviderTelegram || ch.Provider == ProviderSlack {
		// telegram / slack 用 ok:false + 描述字段表失败。
		if okv, present := m["ok"]; present {
			if b, isBool := okv.(bool); isBool && !b {
				msg := obStr(m["description"])
				if msg == "" {
					msg = obStr(m["error"])
				}
				return fmt.Errorf("上游返回 ok=false %s", msg)
			}
		}
		return nil
	}
	return providerErr(m)
}

func httpGetJSON(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := outboundHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return body, fmt.Errorf("上游 HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func postJSONRaw(ctx context.Context, rawURL string, payload any, headers map[string]string) ([]byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := outboundHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return body, fmt.Errorf("上游 HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// providerErr 把上游非 0 的 errcode / code 转成错误。
func providerErr(m map[string]any) error {
	for _, k := range []string{"errcode", "code"} {
		if v, ok := m[k]; ok {
			if code := obInt(v); code != 0 {
				msg := obStr(m["errmsg"])
				if msg == "" {
					msg = obStr(m["msg"])
				}
				return fmt.Errorf("上游返回 code=%d %s", code, msg)
			}
		}
	}
	return nil
}

func obStr(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	case json.Number:
		return t.String()
	default:
		return fmt.Sprint(t)
	}
}

func obInt(v any) int64 {
	switch t := v.(type) {
	case nil:
		return 0
	case float64:
		return int64(t)
	case int64:
		return t
	case int:
		return int64(t)
	case json.Number:
		n, _ := t.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	default:
		return 0
	}
}

// obAgentID 把 AgentID 文本转成整数（企微 agentid / 钉钉 agent_id 都是整型）。
func obAgentID(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

// ReplyOutbound 用「回复消息」接口把文本回给触发事件的那条消息（仅飞书：飞书事件回调不支持被动回复，
// 必须调用 im/v1/messages/:message_id/reply 主动回）。上游返回非 0 code 时报明确错误。
func (s *Service) ReplyOutbound(ctx context.Context, ch *Channel, messageID, text string) error {
	messageID = strings.TrimSpace(messageID)
	text = strings.TrimSpace(text)
	if messageID == "" {
		return errors.New("message_id 不能为空")
	}
	if text == "" {
		return errors.New("消息内容不能为空")
	}
	if ch.Provider != ProviderFeishu {
		return fmt.Errorf("provider %q 不支持回复消息（仅飞书）", ch.Provider)
	}
	secret, err := decryptSecret(ch.Secret)
	if err != nil {
		return fmt.Errorf("解密渠道密钥失败: %w", err)
	}
	if strings.TrimSpace(ch.AppID) == "" || strings.TrimSpace(secret) == "" {
		return errors.New("渠道缺少 appId / secret，无法主动回复")
	}
	base := s.apiBase(ch)
	if base == "" {
		return fmt.Errorf("未知 provider %q", ch.Provider)
	}
	token, err := s.accessToken(ctx, ch, base, secret)
	if err != nil {
		return err
	}
	content, _ := json.Marshal(map[string]string{"text": text})
	endpoint := base + "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reply"
	body, err := postJSONRaw(ctx, endpoint, map[string]any{"msg_type": "text", "content": string(content)},
		map[string]string{"Authorization": "Bearer " + token})
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return fmt.Errorf("解析回复响应失败: %w", err)
	}
	return providerErr(m)
}

// deliverFeishuReply 在后台把回答主动回给飞书用户（best-effort，不阻塞回调响应）：
// 用独立于请求的 ctx（带超时，失败只吞掉）；答案 / message_id 为空则跳过。
// 凭据缺失时 ReplyOutbound 立即报错、不发起网络请求，故本机与单测无副作用。
func (s *Service) deliverFeishuReply(ch *Channel, messageID, answer string) {
	if ch == nil || strings.TrimSpace(answer) == "" || strings.TrimSpace(messageID) == "" {
		return
	}
	chCopy := *ch
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.ReplyOutbound(ctx, &chCopy, messageID, answer)
	}()
}

// deliverSend 在后台把回答主动发给触发消息的会话（Telegram 用 chat_id、Slack 用 channel）：
// 二者事件回调都不支持被动回复，必须调 Web API 主动发。best-effort，失败只吞掉、不影响回调响应。
func (s *Service) deliverSend(ch *Channel, chatID, answer string) {
	if ch == nil || strings.TrimSpace(answer) == "" || strings.TrimSpace(chatID) == "" {
		return
	}
	chCopy := *ch
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.SendOutbound(ctx, &chCopy, chatID, answer)
	}()
}
