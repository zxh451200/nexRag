package ragorch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxHTTPBody 是 http-request 节点读取响应体的上限（1 MiB）。
const maxHTTPBody = 1 << 20

// guardedClient 是 http-request 节点专用客户端：拨号前解析并拦截内网/回环/链路本地/云元数据地址，
// 跟随重定向的每一跳都会重新经过拨号检查（因此不会重定向进内网）。
var guardedClient = newGuardedClient()

func newGuardedClient() *http.Client {
	transport := &http.Transport{
		Proxy: nil, // 不吃环境代理，避免被代理转发到内网
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := resolvePublicIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			dialer := net.Dialer{Timeout: 10 * time.Second}
			var lastErr error
			for _, ip := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr == nil {
				lastErr = errors.New("无可用的外网地址")
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("http-request: 重定向次数过多")
			}
			return nil
		},
	}
}

// resolvePublicIPs 解析主机名得到可连接的公网 IP；命中内网/回环/链路本地/元数据地址则报错。
func resolvePublicIPs(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return nil, fmt.Errorf("http-request: 目标地址 %s 属于内网/环回/链路本地，已拦截", host)
		}
		return []net.IP{ip}, nil
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return nil, fmt.Errorf("http-request: 不允许访问 %s", host)
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("http-request: 域名解析失败: %w", err)
	}
	var out []net.IP
	for _, ip := range ips {
		if !isBlockedIP(ip) {
			out = append(out, ip)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("http-request: %s 解析到的地址均属于内网/环回/链路本地，已拦截", host)
	}
	return out, nil
}

// isBlockedIP 判断 IP 是否属于禁止访问的地址段（含 169.254.169.254 云元数据）。
func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 {
			return true
		}
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 { // 100.64.0.0/10 CGNAT
			return true
		}
	}
	return false
}

// handleHTTP 发起 HTTP 请求：字段 url/method/headers/body/timeoutMs，返回 {status,body,text,output}。
func handleHTTP(ctx context.Context, _ *executor, n *GraphNode, _ []any, vars map[string]any) (any, error) {
	rawURL := strings.TrimSpace(renderTemplate(str(n.Data["url"]), vars))
	if rawURL == "" {
		return nil, errors.New("http-request: url 不能为空")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("http-request: url 非法: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("http-request: 只支持 http/https")
	}
	method := strings.ToUpper(strings.TrimSpace(str(n.Data["method"])))
	if method == "" {
		method = http.MethodGet
	}
	body := renderTemplate(str(n.Data["body"]), vars)
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	timeout := 15 * time.Second
	if v := asInt(n.Data["timeoutMs"]); v > 0 {
		timeout = time.Duration(v) * time.Millisecond
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	if headers, ok := n.Data["headers"].(map[string]any); ok {
		for k, v := range headers {
			req.Header.Set(k, renderTemplate(str(v), vars))
		}
	}
	if reader != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := guardedClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBody))
	if err != nil {
		return nil, err
	}
	bodyStr := string(raw)
	var parsed any
	if json.Unmarshal(raw, &parsed) == nil {
		return map[string]any{"status": resp.StatusCode, "body": parsed, "text": bodyStr, "output": parsed}, nil
	}
	return map[string]any{"status": resp.StatusCode, "body": bodyStr, "text": bodyStr, "output": bodyStr}, nil
}
