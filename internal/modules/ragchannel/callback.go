package ragchannel

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"nextrag--git/pkg/idgen"
)

// 回调请求体上限，防止匿名接口被超大 body 打爆。
const callbackMaxBody = 1 << 20

// wxMessage 是企业微信 / 公众号回调 XML 的消息体（外层加密时只有 Encrypt）。
// 图片 / 语音走 PicUrl（公众号直链）与 MediaId（企微临时素材），仅记元数据、不下载。
type wxMessage struct {
	XMLName      xml.Name `xml:"xml"`
	ToUserName   string   `xml:"ToUserName"`
	FromUserName string   `xml:"FromUserName"`
	CreateTime   string   `xml:"CreateTime"`
	MsgType      string   `xml:"MsgType"`
	Content      string   `xml:"Content"`
	PicUrl       string   `xml:"PicUrl"`
	MediaId      string   `xml:"MediaId"`
	MsgId        string   `xml:"MsgId"`
	AgentID      string   `xml:"AgentID"`
	Encrypt      string   `xml:"Encrypt"`
}

// dingtalkBody 是钉钉自定义机器人回调的 JSON 体。
type dingtalkBody struct {
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
	Picture struct {
		DownloadCode string   `json:"downloadCode"`
		PicURL       []string `json:"picURL"`
	} `json:"picture"`
	SenderStaffID string `json:"senderStaffId"`
	SenderID      string `json:"senderId"`
	MsgID         string `json:"msgId"`
}

// feishuBody 是飞书事件回调的 JSON 体（url_verification 或 event）。
type feishuBody struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	Encrypt   string `json:"encrypt"`
	Header    struct {
		EventID string `json:"event_id"`
	} `json:"header"`
	Event struct {
		Message struct {
			Content     string `json:"content"`
			MessageType string `json:"message_type"`
			MessageID   string `json:"message_id"`
		} `json:"message"`
		Sender struct {
			SenderID struct {
				OpenID string `json:"open_id"`
				UserID string `json:"user_id"`
			} `json:"sender_id"`
		} `json:"sender"`
	} `json:"event"`
}

// callbackChannel 解析 :id 并加载启用中的渠道（匿名回调共用）。
func (h *Handler) callbackChannel(c *gin.Context) (*Channel, bool) {
	id, err := idgen.Parse(c.Param("id"))
	if err != nil || id == 0 {
		c.String(http.StatusBadRequest, "bad request")
		return nil, false
	}
	ch, err := h.svc.get(c.Request.Context(), id)
	if err != nil || !ch.Enabled {
		c.String(http.StatusNotFound, "channel not found")
		return nil, false
	}
	return ch, true
}

// plainSignature 是明文模式（无 encrypt）下的 sha1(token, timestamp, nonce) 签名。
func plainSignature(token, timestamp, nonce string) string {
	parts := []string{token, timestamp, nonce}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

// ---- 企业微信 ----

// WecomVerify GET /ragchannels/:id/callback/wecom —— 企微 / 公众号 URL 验证。
// 校验 msg_signature 后返回解密后的 echostr（未配置 AESKey 时原样返回）。
func (h *Handler) WecomVerify(c *gin.Context) {
	ch, ok := h.callbackChannel(c)
	if !ok {
		return
	}
	q := c.Request.URL.Query()
	ts, nonce, sig, echostr := q.Get("timestamp"), q.Get("nonce"), q.Get("msg_signature"), q.Get("echostr")
	if ch.Token != "" && !wecomVerifySig(ch.Token, ts, nonce, echostr, sig) {
		c.String(http.StatusForbidden, "invalid signature")
		return
	}
	if strings.TrimSpace(ch.EncodingAESKey) != "" {
		plain, _, err := wecomDecrypt(ch.EncodingAESKey, echostr)
		if err != nil {
			c.String(http.StatusBadRequest, "decrypt failed")
			return
		}
		c.String(http.StatusOK, "%s", plain)
		return
	}
	c.String(http.StatusOK, "%s", echostr)
}

// WecomMessage POST /ragchannels/:id/callback/wecom
func (h *Handler) WecomMessage(c *gin.Context) { h.handleWxMessage(c) }

// WechatMessage POST /ragchannels/:id/callback/wechat_mp
func (h *Handler) WechatMessage(c *gin.Context) { h.handleWxMessage(c) }

// handleWxMessage 处理企业微信 / 公众号的入站消息，返回被动回复 XML。
func (h *Handler) handleWxMessage(c *gin.Context) {
	ch, ok := h.callbackChannel(c)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, callbackMaxBody))
	if err != nil {
		c.String(http.StatusBadRequest, "read body failed")
		return
	}
	msg, encrypted, err := parseWxBody(ch, c, body)
	if err != nil {
		c.String(http.StatusForbidden, "verify failed")
		return
	}
	in := inboundMessage{ExternalUser: msg.FromUserName, ReplyTo: msg.FromUserName, MsgID: msg.MsgId, Raw: string(body)}
	switch msg.MsgType {
	case "text":
		if strings.TrimSpace(msg.Content) == "" {
			c.String(http.StatusOK, "")
			return
		}
		in.Content = msg.Content
	case "image":
		in.MediaKind, in.MediaName, in.MediaURL, in.MediaFileID = MediaImage, "wechat-image", msg.PicUrl, msg.MediaId
	case "voice":
		in.MediaKind, in.MediaName, in.MediaFileID = MediaVoice, "wechat-voice", msg.MediaId
	default:
		c.String(http.StatusOK, "")
		return
	}
	answer, _ := h.svc.answer(c.Request.Context(), ch, in)
	if strings.TrimSpace(answer) == "" {
		c.String(http.StatusOK, "")
		return
	}
	reply := wxReplyXML(msg.FromUserName, msg.ToUserName, answer)
	if encrypted && strings.TrimSpace(ch.EncodingAESKey) != "" {
		if enc, err := wecomEncrypt(ch.EncodingAESKey, ch.AppID, reply); err == nil {
			reply = wxEncryptedReplyXML(ch.Token, enc)
		}
	}
	c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(reply))
}

// parseWxBody 校验签名并解析（必要时解密）企业微信 / 公众号消息体。
func parseWxBody(ch *Channel, c *gin.Context, body []byte) (wxMessage, bool, error) {
	var outer wxMessage
	if err := xml.Unmarshal(body, &outer); err != nil {
		return wxMessage{}, false, err
	}
	q := c.Request.URL.Query()
	ts, nonce, sig := q.Get("timestamp"), q.Get("nonce"), q.Get("msg_signature")
	if strings.TrimSpace(outer.Encrypt) != "" {
		if ch.Token != "" && !wecomVerifySig(ch.Token, ts, nonce, outer.Encrypt, sig) {
			return wxMessage{}, false, errors.New("invalid signature")
		}
		plain, _, err := wecomDecrypt(ch.EncodingAESKey, outer.Encrypt)
		if err != nil {
			return wxMessage{}, false, err
		}
		var inner wxMessage
		if err := xml.Unmarshal([]byte(plain), &inner); err != nil {
			return wxMessage{}, false, err
		}
		return inner, true, nil
	}
	if ch.Token != "" {
		if sig == "" || sig != plainSignature(ch.Token, ts, nonce) {
			return wxMessage{}, false, errors.New("invalid signature")
		}
	}
	return outer, false, nil
}

// wxReplyXML 构造明文被动回复。
func wxReplyXML(toUser, fromUser, content string) string {
	var b strings.Builder
	b.WriteString("<xml>")
	b.WriteString("<ToUserName>" + cdata(toUser) + "</ToUserName>")
	b.WriteString("<FromUserName>" + cdata(fromUser) + "</FromUserName>")
	b.WriteString("<CreateTime>" + strconv.FormatInt(time.Now().Unix(), 10) + "</CreateTime>")
	b.WriteString("<MsgType>" + cdata("text") + "</MsgType>")
	b.WriteString("<Content>" + cdata(content) + "</Content>")
	b.WriteString("</xml>")
	return b.String()
}

// wxEncryptedReplyXML 构造加密被动回复外层。
func wxEncryptedReplyXML(token, encrypted string) string {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := strconv.FormatInt(time.Now().UnixNano()%1000000000, 10)
	sig := wecomSignature(token, ts, nonce, encrypted)
	var b strings.Builder
	b.WriteString("<xml>")
	b.WriteString("<Encrypt>" + cdata(encrypted) + "</Encrypt>")
	b.WriteString("<MsgSignature>" + cdata(sig) + "</MsgSignature>")
	b.WriteString("<TimeStamp>" + ts + "</TimeStamp>")
	b.WriteString("<Nonce>" + cdata(nonce) + "</Nonce>")
	b.WriteString("</xml>")
	return b.String()
}

// ---- 钉钉 ----

// DingtalkMessage POST /ragchannels/:id/callback/dingtalk
func (h *Handler) DingtalkMessage(c *gin.Context) {
	ch, ok := h.callbackChannel(c)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, callbackMaxBody))
	if err != nil {
		c.String(http.StatusBadRequest, "read body failed")
		return
	}
	ts := c.GetHeader("timestamp")
	sign := c.GetHeader("sign")
	secret := chSecret(ch)
	if secret != "" && !dingtalkVerify(ts, secret, sign) {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid signature"})
		return
	}
	var in dingtalkBody
	if err := json.Unmarshal(body, &in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad json"})
		return
	}
	external := firstNonEmpty(in.SenderStaffID, in.SenderID)
	msg := inboundMessage{ExternalUser: external, ReplyTo: external, MsgID: in.MsgID, Raw: string(body)}
	switch in.MsgType {
	case "picture":
		msg.MediaKind = MediaImage
		msg.MediaName = "dingtalk-image"
		if len(in.Picture.PicURL) > 0 {
			msg.MediaURL = in.Picture.PicURL[0]
		}
	default:
		msg.Content = in.Text.Content
	}
	answer, _ := h.svc.answer(c.Request.Context(), ch, msg)
	c.JSON(http.StatusOK, gin.H{"msgtype": "text", "text": gin.H{"content": answer}})
}

// ---- 飞书 ----

// FeishuMessage POST /ragchannels/:id/callback/feishu
func (h *Handler) FeishuMessage(c *gin.Context) {
	ch, ok := h.callbackChannel(c)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, callbackMaxBody))
	if err != nil {
		c.String(http.StatusBadRequest, "read body failed")
		return
	}
	ts := c.GetHeader("X-Lark-Request-Timestamp")
	nonce := c.GetHeader("X-Lark-Request-Nonce")
	sig := c.GetHeader("X-Lark-Signature")
	encryptKey := firstNonEmpty(ch.AESKey, ch.EncodingAESKey)
	if encryptKey != "" && !feishuVerify(ts, nonce, encryptKey, string(body), sig) {
		c.JSON(http.StatusForbidden, gin.H{"code": 1, "msg": "invalid signature"})
		return
	}
	var in feishuBody
	if err := json.Unmarshal(body, &in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "msg": "bad json"})
		return
	}
	if strings.TrimSpace(in.Encrypt) != "" {
		plain, derr := feishuDecrypt(encryptKey, in.Encrypt)
		if derr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "msg": "decrypt failed"})
			return
		}
		var dec feishuBody
		if err := json.Unmarshal([]byte(plain), &dec); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "msg": "bad json"})
			return
		}
		in = dec
	}
	// url_verification 的 challenge 可能在明文体，也可能在解密后的密文体内（飞书配置了 Encrypt Key 时，
	// 挑战值随事件体一起加密下发）。故统一在解密之后再判定，避免加密模式下取不到 challenge、URL 验证失败。
	if in.Type == "url_verification" {
		c.JSON(http.StatusOK, gin.H{"challenge": in.Challenge})
		return
	}
	question := feishuText(in.Event.Message.Content)
	external := firstNonEmpty(in.Event.Sender.SenderID.OpenID, in.Event.Sender.SenderID.UserID)
	msg := inboundMessage{ExternalUser: external, ReplyTo: external, Content: question, MsgID: in.Event.Message.MessageID, Raw: string(body)}
	switch in.Event.Message.MessageType {
	case "image":
		msg.MediaKind, msg.MediaName = MediaImage, "feishu-image"
	case "file":
		msg.MediaKind, msg.MediaName = MediaFile, feishuFileName(in.Event.Message.Content)
	case "audio", "voice":
		msg.MediaKind, msg.MediaName = MediaVoice, "feishu-voice"
	}
	answer, _ := h.svc.answer(c.Request.Context(), ch, msg)
	// 飞书事件回调不支持被动回复：先异步调用「回复消息」接口主动回给用户（best-effort，凭据缺失 / 上游失败
	// 只吞掉、不影响回调响应），再把 answer 带回响应体便于运维与契约观测（飞书本身忽略事件回调响应体）。
	h.svc.deliverFeishuReply(ch, in.Event.Message.MessageID, answer)
	c.JSON(http.StatusOK, gin.H{"code": 0, "answer": answer})
}

// feishuText 从飞书消息 content（JSON 文本，如 {"text":"你好"}）里取纯文本。
func feishuText(content string) string {
	var v struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(content), &v) == nil && strings.TrimSpace(v.Text) != "" {
		return v.Text
	}
	return strings.TrimSpace(content)
}

// feishuFileName 从飞书文件消息的 content（{"file_key":"...","file_name":"x.pdf"}）里取文件名。
func feishuFileName(content string) string {
	var v struct {
		FileName string `json:"file_name"`
		FileKey  string `json:"file_key"`
	}
	if json.Unmarshal([]byte(content), &v) == nil {
		if strings.TrimSpace(v.FileName) != "" {
			return v.FileName
		}
		if strings.TrimSpace(v.FileKey) != "" {
			return v.FileKey
		}
	}
	return "feishu-file"
}

// chSecret 返回渠道明文密钥：优先 secret（加密存储），回退到 token。
func chSecret(ch *Channel) string {
	if s, err := decryptSecret(ch.Secret); err == nil && strings.TrimSpace(s) != "" {
		return s
	}
	return strings.TrimSpace(ch.Token)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ---- Telegram ----

// telegramBody 是 Telegram Bot 的 Update（仅取消息相关字段）。
type telegramBody struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		MessageID int64  `json:"message_id"`
		Text      string `json:"text"`
		Caption   string `json:"caption"`
		Photo     []struct {
			FileID   string `json:"file_id"`
			FileSize int64  `json:"file_size"`
		} `json:"photo"`
		Document *struct {
			FileID   string `json:"file_id"`
			FileName string `json:"file_name"`
			MimeType string `json:"mime_type"`
			FileSize int64  `json:"file_size"`
		} `json:"document"`
		Voice *struct {
			FileID   string `json:"file_id"`
			Duration int    `json:"duration"`
			MimeType string `json:"mime_type"`
		} `json:"voice"`
		Chat struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		From struct {
			ID    int64 `json:"id"`
			IsBot bool  `json:"is_bot"`
		} `json:"from"`
	} `json:"message"`
}

// TelegramMessage POST /ragchannels/:id/callback/telegram
// 安全：配置了 Token（webhook secret）时，校验请求头 X-Telegram-Bot-Api-Secret-Token 是否相等。
func (h *Handler) TelegramMessage(c *gin.Context) {
	ch, ok := h.callbackChannel(c)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, callbackMaxBody))
	if err != nil {
		c.String(http.StatusBadRequest, "read body failed")
		return
	}
	if secret := strings.TrimSpace(ch.Token); secret != "" && c.GetHeader("X-Telegram-Bot-Api-Secret-Token") != secret {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid secret token"})
		return
	}
	var in telegramBody
	if err := json.Unmarshal(body, &in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad json"})
		return
	}
	if in.Message == nil || in.Message.From.IsBot {
		c.JSON(http.StatusOK, gin.H{"ok": true})
		return
	}
	chatID := strconv.FormatInt(in.Message.Chat.ID, 10)
	msgID := strconv.FormatInt(in.Message.MessageID, 10)
	text := strings.TrimSpace(in.Message.Text)
	if text == "" {
		text = strings.TrimSpace(in.Message.Caption)
	}
	msg := inboundMessage{ExternalUser: chatID, ReplyTo: chatID, Content: text, MsgID: msgID, Raw: string(body)}
	if len(in.Message.Photo) > 0 {
		biggest := in.Message.Photo[0]
		for _, ph := range in.Message.Photo {
			if ph.FileSize > biggest.FileSize {
				biggest = ph
			}
		}
		msg.MediaKind, msg.MediaName, msg.MediaFileID = MediaImage, "telegram-photo-"+msgID+".jpg", biggest.FileID
	} else if in.Message.Document != nil {
		msg.MediaKind, msg.MediaName, msg.MediaFileID = MediaFile, in.Message.Document.FileName, in.Message.Document.FileID
	} else if in.Message.Voice != nil {
		msg.MediaKind, msg.MediaName, msg.MediaFileID = MediaVoice, "telegram-voice-"+msgID+".ogg", in.Message.Voice.FileID
	}
	if strings.TrimSpace(msg.Content) == "" && msg.MediaKind == "" {
		c.JSON(http.StatusOK, gin.H{"ok": true})
		return
	}
	answer, _ := h.svc.answer(c.Request.Context(), ch, msg)
	// Telegram 事件回调不支持被动回复：异步调 sendMessage 主动回（best-effort），响应体带 answer 便于契约观测。
	h.svc.deliverSend(ch, chatID, answer)
	c.JSON(http.StatusOK, gin.H{"code": 0, "answer": answer})
}

// ---- Slack ----

// slackBody 覆盖 Slack Events API 的 url_verification 与 event_callback（message 事件）。
type slackBody struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	Token     string `json:"token"`
	Event     struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
		Text    string `json:"text"`
		User    string `json:"user"`
		Channel string `json:"channel"`
		BotID   string `json:"bot_id"`
		Files   []struct {
			URLPrivate string `json:"url_private"`
			Name       string `json:"name"`
			Mimetype   string `json:"mimetype"`
			Size       int64  `json:"size"`
		} `json:"files"`
	} `json:"event"`
}

// SlackEvent POST /ragchannels/:id/callback/slack
// 安全：配置了 Token（Signing Secret）时，校验 X-Slack-Signature（HMAC-SHA256 "v0:{ts}:{body}"）与时间戳偏移（≤5 分钟）。
func (h *Handler) SlackEvent(c *gin.Context) {
	ch, ok := h.callbackChannel(c)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, callbackMaxBody))
	if err != nil {
		c.String(http.StatusBadRequest, "read body failed")
		return
	}
	var in slackBody
	if err := json.Unmarshal(body, &in); err != nil {
		c.String(http.StatusBadRequest, "bad json")
		return
	}
	// url_verification 不带签名（Slack 行为），先回 challenge；仅对 event_callback 强制验签。
	if in.Type == "url_verification" {
		c.String(http.StatusOK, "%s", in.Challenge)
		return
	}
	if signing := strings.TrimSpace(ch.Token); signing != "" {
		ts := c.GetHeader("X-Slack-Request-Timestamp")
		if !slackWithinSkew(ts) || !slackVerify(signing, ts, string(body), c.GetHeader("X-Slack-Signature")) {
			c.String(http.StatusForbidden, "invalid signature")
			return
		}
	}
	if in.Type == "event_callback" && in.Event.Type == "message" &&
		(in.Event.Subtype == "" || in.Event.Subtype == "file_share") &&
		in.Event.BotID == "" && (strings.TrimSpace(in.Event.Text) != "" || len(in.Event.Files) > 0) {
		msg := inboundMessage{ExternalUser: in.Event.User, ReplyTo: in.Event.Channel, Content: in.Event.Text, Raw: string(body)}
		if len(in.Event.Files) > 0 {
			f := in.Event.Files[0]
			msg.MediaKind = MediaFile
			if strings.HasPrefix(strings.ToLower(f.Mimetype), "image/") {
				msg.MediaKind = MediaImage
			}
			msg.MediaName, msg.MediaURL = f.Name, f.URLPrivate
		}
		answer, _ := h.svc.answer(c.Request.Context(), ch, msg)
		h.svc.deliverSend(ch, in.Event.Channel, answer)
	}
	c.String(http.StatusOK, "OK")
}

// slackVerify 计算并比对 Slack 请求签名。
func slackVerify(signingSecret, timestamp, body, signature string) bool {
	if signingSecret == "" {
		return true
	}
	mac := hmac.New(sha256.New, []byte(signingSecret))
	mac.Write([]byte("v0:" + timestamp + ":" + body))
	expected := "v0=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}

// slackWithinSkew 校验时间戳在 ±5 分钟内，防重放。
func slackWithinSkew(timestamp string) bool {
	ts, err := strconv.ParseInt(strings.TrimSpace(timestamp), 10, 64)
	if err != nil {
		return false
	}
	diff := time.Now().Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	return diff <= 300
}
