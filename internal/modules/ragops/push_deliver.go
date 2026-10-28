package ragops

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"nextrag--git/core/config"
	"nextrag--git/pkg/idgen"
	"nextrag--git/pkg/sms"
)

// pushHTTPClient 是推送出站 HTTP 客户端（短超时，避免拖垮请求）。
var pushHTTPClient = &http.Client{Timeout: 6 * time.Second}

// deliverPush 按订阅渠道把 text 投递出去；任何渠道都返回一个结果，绝不 panic、也不返回传输错误。
func (s *Service) deliverPush(ctx context.Context, m *PushSubscription, text string) *PushTestResult {
	switch m.Channel {
	case PushChannelIM:
		return s.deliverIM(ctx, m, text)
	case PushChannelEmail:
		return s.deliverEmail(ctx, m, text)
	case PushChannelSMS:
		return s.deliverSMS(ctx, m, text)
	default:
		return s.deliverWebhook(ctx, m, text)
	}
}

// Dispatch 把一条事件文本推送给某应用下所有「启用且匹配事件」的订阅；appID 为 0 表示全部应用。
func (s *Service) Dispatch(ctx context.Context, appID idgen.ID, event, text string) ([]PushTestResult, error) {
	q := s.db.WithContext(ctx).Model(&PushSubscription{}).Where("enabled = ? AND event = ?", true, event)
	if appID != 0 {
		q = q.Where("app_id = ?", int64(appID))
	}
	var subs []PushSubscription
	if err := q.Find(&subs).Error; err != nil {
		return nil, err
	}
	out := make([]PushTestResult, 0, len(subs))
	for i := range subs {
		out = append(out, *s.deliverPush(ctx, &subs[i], text))
	}
	return out, nil
}

// NotifyHandoff 是给其它模块（如 ragchat 转人工建单）用的尽力通知入口：失败一律吞掉，绝不影响主流程。
// 投给当前租户下所有启用的 handoff 订阅；订阅若绑定了具体应用，则只投给该应用（appID 匹配）或全局订阅（AppID=0）。
func NotifyHandoff(ctx context.Context, db *gorm.DB, cfg *config.Config, log *zap.Logger, appID idgen.ID, question string) {
	defer func() { _ = recover() }()
	svc := &Service{db: db, log: log, smsProv: buildSMSProvider(cfg, log)}
	var subs []PushSubscription
	if err := db.WithContext(ctx).Where("enabled = ? AND event = ?", true, PushEventHandoff).Find(&subs).Error; err != nil {
		return
	}
	if len(subs) == 0 {
		return
	}
	text := "【转人工】" + truncateStr(strings.TrimSpace(question), 200)
	for i := range subs {
		if subs[i].AppID != 0 && subs[i].AppID != appID {
			continue
		}
		svc.deliverPush(ctx, &subs[i], text)
	}
}

// buildSMSProvider 复刻框架 sms 配置创建短信通道；未配置或配置有误时返回 nil（=未启用）。
func buildSMSProvider(cfg *config.Config, log *zap.Logger) sms.Provider {
	if cfg == nil {
		return nil
	}
	prov, err := sms.New(sms.Config{
		Provider: cfg.SMS.Provider, Log: log, Proxy: cfg.Auth.Proxy,
		WebhookURL: config.ExpandEnv(cfg.SMS.Webhook.URL), WebhookSecret: config.ExpandEnv(cfg.SMS.Webhook.Secret),
		AliyunKeyID: config.ExpandEnv(cfg.SMS.Aliyun.AccessKeyID), AliyunKeySecret: config.ExpandEnv(cfg.SMS.Aliyun.AccessKeySecret),
		AliyunSignName: cfg.SMS.Aliyun.SignName, AliyunEndpoint: cfg.SMS.Aliyun.Endpoint,
	})
	if err != nil {
		if log != nil {
			log.Warn("ragops: sms provider init failed", zap.Error(err))
		}
		return nil
	}
	return prov
}

func postJSON(ctx context.Context, rawURL string, body []byte, headers map[string]string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := pushHTTPClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, nil
}

func fillResult(out *PushTestResult, status int, err error, okNote string) *PushTestResult {
	if err != nil {
		out.Note = "投递失败：" + err.Error()
		return out
	}
	out.Status = status
	out.Delivered = status >= 200 && status < 300
	if out.Delivered {
		out.Note = okNote
	} else {
		out.Note = fmt.Sprintf("上游返回非 2xx（HTTP %d）", status)
	}
	return out
}

// ---- Webhook ----

// webhookSignatureHeaders 计算 webhook 签名头：对 "{timestamp}.{body}" 做 HMAC-SHA256。
// 接收端用同样的 secret 重算并比对 X-NexRAG-Signature，即可确认来源真实且未被篡改（时间戳防重放）。
func webhookSignatureHeaders(secret string, ts int64, body []byte) map[string]string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(ts, 10)))
	mac.Write([]byte{'.'})
	mac.Write(body)
	return map[string]string{
		"X-NexRAG-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil)),
		"X-NexRAG-Timestamp": strconv.FormatInt(ts, 10),
	}
}

func (s *Service) deliverWebhook(ctx context.Context, m *PushSubscription, text string) *PushTestResult {
	out := &PushTestResult{Channel: m.Channel}
	u, err := url.Parse(strings.TrimSpace(m.Target))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		out.Note = "Webhook 目标必须是合法的 http/https 地址"
		return out
	}
	ts := time.Now().Unix()
	body, _ := json.Marshal(map[string]any{"event": m.Event, "name": m.Name, "text": text, "ts": ts})
	var headers map[string]string
	if secret := strings.TrimSpace(m.Secret); secret != "" {
		headers = webhookSignatureHeaders(secret, ts, body)
	}
	status, err := postJSON(ctx, u.String(), body, headers)
	res := fillResult(out, status, err, "投递成功")
	if res.Delivered && strings.TrimSpace(m.Secret) != "" {
		res.Note = "投递成功（已签名）"
	}
	return res
}

// ---- IM（企业微信 / 钉钉 / 飞书群机器人，均为「POST 机器人 Webhook」）----

func (s *Service) deliverIM(ctx context.Context, m *PushSubscription, text string) *PushTestResult {
	out := &PushTestResult{Channel: m.Channel}
	provider, raw := splitProviderPrefix(m.Target)
	if provider == "" {
		provider = imProviderByHost(raw)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		out.Note = "IM 目标必须是机器人 Webhook 地址（http/https），可用 wecom:/dingtalk:/feishu: 前缀显式指定供应商"
		return out
	}
	body, _ := imPayload(provider, m, text)
	status, err := postJSON(ctx, u.String(), body, nil)
	return fillResult(out, status, err, "IM 消息已投递（"+imProviderLabel(provider)+"）")
}

// splitProviderPrefix 解析 "wecom:https://..." 形式的前缀；无前缀返回 ("", target)。
func splitProviderPrefix(target string) (string, string) {
	t := strings.TrimSpace(target)
	if i := strings.IndexByte(t, ':'); i > 0 {
		p := strings.ToLower(strings.TrimSpace(t[:i]))
		rest := strings.TrimSpace(t[i+1:])
		switch p {
		case "wecom", "dingtalk", "feishu", "lark", "generic":
			if p == "lark" {
				p = "feishu"
			}
			return p, rest
		}
	}
	return "", t
}

// imProviderByHost 按 Webhook 主机名猜测 IM 供应商，猜不出用 generic。
func imProviderByHost(raw string) string {
	h := strings.ToLower(raw)
	switch {
	case strings.Contains(h, "qyapi.weixin.qq.com") || strings.Contains(h, "wecom"):
		return "wecom"
	case strings.Contains(h, "oapi.dingtalk.com") || strings.Contains(h, "dingtalk"):
		return "dingtalk"
	case strings.Contains(h, "open.feishu.cn") || strings.Contains(h, "open.larksuite.com") ||
		strings.Contains(h, "feishu") || strings.Contains(h, "lark"):
		return "feishu"
	default:
		return "generic"
	}
}

func imProviderLabel(p string) string {
	switch p {
	case "wecom":
		return "企业微信"
	case "dingtalk":
		return "钉钉"
	case "feishu":
		return "飞书"
	default:
		return "通用"
	}
}

func imPayload(provider string, m *PushSubscription, text string) ([]byte, error) {
	switch provider {
	case "feishu":
		return json.Marshal(map[string]any{"msg_type": "text", "content": map[string]any{"text": text}})
	case "wecom", "dingtalk":
		return json.Marshal(map[string]any{"msgtype": "text", "text": map[string]any{"content": text}})
	default:
		return json.Marshal(map[string]any{"event": m.Event, "name": m.Name, "text": text, "ts": time.Now().Unix()})
	}
}

// ---- 邮件（SMTP；配置来自 NEXRAG_SMTP_* 环境变量）----

func (s *Service) deliverEmail(ctx context.Context, m *PushSubscription, text string) *PushTestResult {
	out := &PushTestResult{Channel: m.Channel}
	to := strings.TrimSpace(m.Target)
	if !strings.Contains(to, "@") {
		out.Note = "邮件目标必须是合法邮箱地址"
		return out
	}
	cfg := smtpConfigFromEnv()
	if cfg.Host == "" {
		out.Note = "邮件渠道未配置：设置 NEXRAG_SMTP_HOST / PORT / USER / PASS / FROM 环境变量后可用"
		return out
	}
	if err := sendMail(cfg, to, "nexRag 通知", text); err != nil {
		out.Note = "邮件投递失败：" + err.Error()
		return out
	}
	out.Delivered = true
	out.Note = "邮件已提交 SMTP"
	return out
}

type smtpConfig struct {
	Host        string
	Port        int
	User        string
	Pass        string
	From        string
	ImplicitTLS bool
}

func smtpConfigFromEnv() smtpConfig {
	c := smtpConfig{
		Host:        strings.TrimSpace(os.Getenv("NEXRAG_SMTP_HOST")),
		User:        strings.TrimSpace(os.Getenv("NEXRAG_SMTP_USER")),
		Pass:        os.Getenv("NEXRAG_SMTP_PASS"),
		From:        strings.TrimSpace(os.Getenv("NEXRAG_SMTP_FROM")),
		ImplicitTLS: envBool("NEXRAG_SMTP_SSL"),
	}
	c.Port = envInt("NEXRAG_SMTP_PORT", 0)
	if c.From == "" {
		c.From = c.User
	}
	if c.Port == 0 {
		if c.ImplicitTLS {
			c.Port = 465
		} else {
			c.Port = 587
		}
	}
	return c
}

func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on", "y":
		return true
	}
	return false
}

func envInt(key string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key))); err == nil && n > 0 {
		return n
	}
	return def
}

func sendMail(c smtpConfig, to, subject, body string) error {
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	var client *smtp.Client
	if c.ImplicitTLS {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: c.Host})
		if err != nil {
			return err
		}
		client, err = smtp.NewClient(conn, c.Host)
		if err != nil {
			_ = conn.Close()
			return err
		}
	} else {
		cl, err := smtp.Dial(addr)
		if err != nil {
			return err
		}
		if ok, _ := cl.Extension("STARTTLS"); ok {
			if err := cl.StartTLS(&tls.Config{ServerName: c.Host}); err != nil {
				_ = cl.Close()
				return err
			}
		}
		client = cl
	}
	defer func() { _ = client.Close() }()
	if c.User != "" {
		if err := client.Auth(smtp.PlainAuth("", c.User, c.Pass, c.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(c.From); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	wc, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write([]byte(buildMail(c.From, to, subject, body))); err != nil {
		_ = wc.Close()
		return err
	}
	return wc.Close()
}

func buildMail(from, to, subject, body string) string {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + mimeEncode(subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	b.WriteString(base64Lines(body))
	b.WriteString("\r\n")
	return b.String()
}

func mimeEncode(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
		}
	}
	return s
}

func base64Lines(s string) string {
	enc := base64.StdEncoding.EncodeToString([]byte(s))
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76])
		b.WriteString("\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc)
	return b.String()
}

// ---- 短信（复用框架 pkg/sms，配置来自 config/config.yaml 的 sms.*）----

func (s *Service) deliverSMS(ctx context.Context, m *PushSubscription, text string) *PushTestResult {
	out := &PushTestResult{Channel: m.Channel}
	phone := strings.TrimSpace(m.Target)
	if phone == "" {
		out.Note = "短信目标必须是手机号"
		return out
	}
	if s.smsProv == nil {
		out.Note = "短信渠道未配置：在 config/config.yaml 设置 sms.provider（log/webhook/aliyun）后可用"
		return out
	}
	tpl := strings.TrimSpace(os.Getenv("NEXRAG_SMS_TEMPLATE"))
	if tpl == "" {
		tpl = "notice"
	}
	if err := s.smsProv.Send(ctx, phone, tpl, map[string]string{"content": text}); err != nil {
		out.Note = "短信投递失败：" + err.Error()
		return out
	}
	out.Delivered = true
	out.Note = "短信已提交网关"
	return out
}
