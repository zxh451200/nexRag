package ragchannel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"

	"nextrag--git/pkg/idgen"
)

// 媒体类型与上限。
const (
	MediaImage = "image"
	MediaFile  = "file"
	MediaVoice = "voice"
	// maxChannelMediaBytes 单条入站媒体最多落 10MB；更大的只记元数据、不下载。
	maxChannelMediaBytes = 10 << 20
)

// inboundMessage 是一条渠道路由进来的消息：文本、媒体，或两者都有。
type inboundMessage struct {
	ExternalUser string
	ReplyTo      string
	Content      string // 文本或图片说明（caption）
	MsgID        string
	Raw          string
	MediaKind    string // image|file|voice|""（空=纯文本）
	MediaName    string
	MediaURL     string // 可直接 GET 的直链（Slack url_private / 微信 PicUrl）
	MediaFileID  string // 需要换下载地址的句柄（Telegram file_id / 微信 MediaId）
}

// mediaAck 是「只收到媒体、没有文字」时的回复，避免用户以为消息丢了。
func mediaAck(kind string) string {
	switch kind {
	case MediaImage:
		return "已收到你的图片，请再用一句话说明需求，或回复「转人工」。"
	case MediaVoice:
		return "已收到你的语音，请再用一句话说明需求，或回复「转人工」。"
	default:
		return "已收到你发来的文件，请再用一句话说明需求，或回复「转人工」。"
	}
}

// safeMediaName 清洗媒体文件名：去掉路径与控制字符、限长；空则用兜底名。
func safeMediaName(name, fallback string) string {
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, "\\", "/")))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(name, ".")
	if name == "" {
		name = fallback
	}
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	return name
}

// storeInboundMedia 把媒体落到对象存储，返回要写进流水的元数据。
// 只有 Telegram / Slack 做真实下载（凭据足够、字节可拿到）；其他 provider 只记元数据。
// 任何一步失败都不影响消息本身：media_key 留空，元数据仍然可见。
func (s *Service) storeInboundMedia(ctx context.Context, ch *Channel, m inboundMessage) (kind, name, key string, size int64) {
	kind = strings.TrimSpace(m.MediaKind)
	if kind == "" {
		return "", "", "", 0
	}
	fallback := kind
	if m.MsgID != "" {
		fallback = kind + "-" + m.MsgID
	}
	name = safeMediaName(m.MediaName, fallback)
	if s.store == nil {
		return kind, name, "", 0
	}
	var data []byte
	var err error
	switch ch.Provider {
	case ProviderTelegram:
		if strings.TrimSpace(m.MediaFileID) == "" {
			return kind, name, "", 0
		}
		data, name, err = s.telegramFetch(ctx, ch, m.MediaFileID, name)
	case ProviderSlack:
		if strings.TrimSpace(m.MediaURL) == "" {
			return kind, name, "", 0
		}
		data, err = s.slackFetch(ctx, ch, m.MediaURL)
	default:
		return kind, name, "", 0
	}
	if err != nil || len(data) == 0 {
		return kind, name, "", 0
	}
	// 展示名保留上游给的原名；对象键的扩展名按真实字节对齐，下载时的 Content-Type 才不会骗人。
	keyName := alignMediaExt(name, data)
	key = fmt.Sprintf("channel/%d/%d-%s", int64(ch.ID), time.Now().UnixNano(), keyName)
	if err := s.store.Put(ctx, key, data); err != nil {
		return kind, name, "", 0
	}
	return kind, name, key, int64(len(data))
}

// alignMediaExt 用 http.DetectContentType 嗅探真实类型；与当前扩展名不一致时按嗅探结果换扩展名。
func alignMediaExt(name string, data []byte) string {
	sniff := http.DetectContentType(data)
	ext := strings.ToLower(path.Ext(name))
	if ext != "" && mime.TypeByExtension(ext) == sniff {
		return name
	}
	exts, _ := mime.ExtensionsByType(sniff)
	if len(exts) == 0 {
		return name
	}
	return strings.TrimSuffix(name, ext) + exts[0]
}

// telegramFetch 用 getFile 换下载地址，再从 /file/bot<token>/<path> 取字节。
func (s *Service) telegramFetch(ctx context.Context, ch *Channel, fileID, name string) ([]byte, string, error) {
	token, err := decryptSecret(ch.Secret)
	if err != nil {
		return nil, name, err
	}
	if strings.TrimSpace(token) == "" {
		return nil, name, errors.New("telegram 缺少 bot token")
	}
	base := s.apiBase(ch)
	if base == "" {
		return nil, name, errors.New("telegram 缺少 API base")
	}
	var meta struct {
		OK     bool `json:"ok"`
		Result struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if err := s.getJSON(ctx, base+"/bot"+token+"/getFile?file_id="+url.QueryEscape(fileID), &meta); err != nil {
		return nil, name, err
	}
	if !meta.OK || strings.TrimSpace(meta.Result.FilePath) == "" {
		return nil, name, errors.New("telegram getFile 未返回 file_path")
	}
	data, err := s.getBytes(ctx, base+"/file/bot"+token+"/"+strings.TrimPrefix(meta.Result.FilePath, "/"), "")
	if err != nil {
		return nil, name, err
	}
	if strings.TrimSpace(name) == "" || name == MediaImage || name == MediaFile {
		name = safeMediaName(path.Base(meta.Result.FilePath), name)
	}
	return data, name, nil
}

// slackFetch 用 bot token 拉 url_private（Slack 文件直链需要 Bearer 授权）。
func (s *Service) slackFetch(ctx context.Context, ch *Channel, rawURL string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("slack 文件地址非法")
	}
	token, err := decryptSecret(ch.Secret)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("slack 缺少 bot token")
	}
	return s.getBytes(ctx, u.String(), token)
}

func (s *Service) getJSON(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := outboundHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("上游返回 %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

func (s *Service) getBytes(ctx context.Context, rawURL, bearer string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := outboundHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("上游返回 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxChannelMediaBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxChannelMediaBytes {
		return nil, errors.New("媒体超过 10MB 上限")
	}
	return data, nil
}

// MediaBytes 读一条渠道流水的媒体字节（用于 /messages/:messageId/media 下载）。
func (s *Service) MediaBytes(ctx context.Context, ch *Channel, messageID idgen.ID) (data []byte, name, contentType string, err error) {
	var m Message
	if err := s.db.WithContext(ctx).First(&m, "id = ? AND channel_id = ?", int64(messageID), int64(ch.ID)).Error; err != nil {
		return nil, "", "", err
	}
	if strings.TrimSpace(m.MediaKey) == "" {
		return nil, "", "", errors.New("这条消息没有可下载的媒体")
	}
	if s.store == nil {
		return nil, "", "", errors.New("对象存储未启用（NEXRAG_OBJSTORE_KIND=off），媒体未落盘")
	}
	data, err = s.store.Get(ctx, m.MediaKey)
	if err != nil {
		return nil, "", "", err
	}
	name = safeMediaName(m.MediaName, path.Base(m.MediaKey))
	// Content-Type 取对象键的扩展名（落盘时已按真实字节对齐），文件名则回给上游原名。
	contentType = mime.TypeByExtension(path.Ext(m.MediaKey))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return data, name, contentType, nil
}
