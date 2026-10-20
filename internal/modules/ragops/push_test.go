package ragops

import "testing"

func TestPushFormApplyValidation(t *testing.T) {
	cases := []struct {
		name    string
		form    PushSubscriptionForm
		wantErr bool
	}{
		{"合法 webhook", PushSubscriptionForm{Channel: "webhook", Name: "n", Target: "https://x/y", Event: "answer", Enabled: true}, false},
		{"事件缺省为 answer", PushSubscriptionForm{Channel: "webhook", Name: "n", Target: "https://x/y"}, false},
		{"渠道大小写不敏感", PushSubscriptionForm{Channel: " WebHook ", Name: "n", Target: "t", Event: "digest"}, false},
		{"非法渠道", PushSubscriptionForm{Channel: "telegram", Name: "n", Target: "t"}, true},
		{"非法事件", PushSubscriptionForm{Channel: "webhook", Name: "n", Target: "t", Event: "bogus"}, true},
		{"空目标", PushSubscriptionForm{Channel: "im", Name: "n", Target: "   "}, true},
		{"非法 appId", PushSubscriptionForm{Channel: "im", Name: "n", Target: "t", AppID: "abc"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var m PushSubscription
			err := tc.form.apply(&m)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("期望校验失败，实际通过")
				}
				return
			}
			if err != nil {
				t.Fatalf("期望校验通过，实际报错: %v", err)
			}
		})
	}
}

func TestPushFormApplyNormalizes(t *testing.T) {
	var m PushSubscription
	f := PushSubscriptionForm{AppID: "123", Channel: " EMAIL ", Name: "  运维群  ", Target: " ops@corp ", Enabled: true}
	if err := f.apply(&m); err != nil {
		t.Fatalf("apply 报错: %v", err)
	}
	if m.Channel != PushChannelEmail {
		t.Fatalf("渠道应规范成小写 email，实际 %q", m.Channel)
	}
	if m.Event != PushEventAnswer {
		t.Fatalf("事件应缺省为 answer，实际 %q", m.Event)
	}
	if m.Name != "运维群" || m.Target != "ops@corp" {
		t.Fatalf("名称/目标应去空白，实际 %q / %q", m.Name, m.Target)
	}
	if int64(m.AppID) != 123 {
		t.Fatalf("appId 应解析为 123，实际 %d", int64(m.AppID))
	}
	if !m.Enabled {
		t.Fatalf("enabled 应保留")
	}
}

func TestPushTestResultShape(t *testing.T) {
	var m PushSubscription
	_ = PushSubscriptionForm{Channel: PushChannelSMS, Name: "n", Target: "13800000000"}.apply(&m)
	if m.Channel != PushChannelSMS {
		t.Fatalf("sms 渠道应被接受")
	}
	res := &PushTestResult{Channel: m.Channel, Note: "二期"}
	if res.Delivered || res.Channel != PushChannelSMS {
		t.Fatalf("未投递时 Delivered 应为 false")
	}
}

func TestIMProviderDetect(t *testing.T) {
	p, raw := splitProviderPrefix("wecom:https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=x")
	if p != "wecom" || raw != "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=x" {
		t.Fatalf("前缀解析失败: %q %q", p, raw)
	}
	if p2, _ := splitProviderPrefix("lark:https://open.larksuite.com/x"); p2 != "feishu" {
		t.Fatalf("lark 应归一为 feishu，实际 %q", p2)
	}
	cases := []struct {
		target string
		want   string
	}{
		{"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=a", "wecom"},
		{"https://oapi.dingtalk.com/robot/send?access_token=a", "dingtalk"},
		{"https://open.feishu.cn/open-apis/bot/v2/hook/xxx", "feishu"},
		{"https://my-gateway.internal/notify", "generic"},
	}
	for _, c := range cases {
		if got := imProviderByHost(c.target); got != c.want {
			t.Fatalf("imProviderByHost(%q)=%q，期望 %q", c.target, got, c.want)
		}
	}
}
