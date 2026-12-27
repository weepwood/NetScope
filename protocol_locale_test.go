package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"netscope/internal/protocol"
)

func TestProtocolSummaryPreservesEvidence(t *testing.T) {
	a := &workspace{}
	for _, tt := range []struct{ name, detail, want string }{
		{"Acquire connection", "example.test:443 · Reused connection", "example.test:443 · 复用连接"},
		{"Client DNS", "Failed · 0 address(es) · DNS name not found", "Failed · 0 个地址 · 未找到该域名"},
		{"Client DNS", "History · 2 address(es) · ", "History · 2 个地址"},
		{"Client DNS", "Settings", "Settings"},
		{"TCP connect", "[2001:db8::1]:443 · Connection refused", "[2001:db8::1]:443 · 连接被拒绝"},
		{"Response body", "Up to 1 MiB · EOF reached", "最多 1 MiB · 已读取至末尾"},
		{"WebSocket observation", "20 messages / 1 MiB · Peer closed normally (1000)", "20 条消息 / 1 MiB · 对端正常关闭（1000）"},
		{"Text message sent", "18 bytes", "18 字节"},
	} {
		sp := protocol.Span{Name: tt.name, Detail: tt.detail}
		a.prefs.Language = 1
		if s := a.spanDetail(sp); s != tt.want {
			t.Errorf("%s %q: got %q, want %q", tt.name, tt.detail, s, tt.want)
		}
		a.prefs.Language = 0
		if s := a.spanDetail(sp); s != strings.TrimSuffix(tt.detail, " · ") {
			t.Errorf("English detail changed unexpectedly: %q", s)
		}
	}
	a.prefs.Language = 1
	for _, unknown := range []string{"Peer closed normally (abc)", "some 14 bytes", "SSE requires HTTP 200; received 404 more", "9.5 bytes"} {
		if a.protocolMessage(unknown) != unknown {
			t.Errorf("changed unknown detail %q", unknown)
		}
	}
	for _, pattern := range protocolNumbers {
		if zh[pattern] == "" {
			t.Errorf("missing message %q", pattern)
		}
	}
}

func TestTranslatedReportKeepsOriginalCopy(t *testing.T) {
	a := workspaceWithResults()
	a.prefs.Language = 1
	a.navigate(8)
	r := &a.advanced.results[3].reports[0]
	r.State, r.Status, r.Error = "Failed", 503, "SSE requires HTTP 200; received 503"
	before := r.Text()
	tt := ui.NewTester(a.view, 1050, 720)
	tt.Frame()
	text := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"实际收到 503", "新连接或未知", "example.test:443 · 新建连接", "example.test · 2 个地址"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if r.Text() != before || !strings.Contains(before, "New connection") {
		t.Fatal("localizing the view altered the copied evidence")
	}
	r.State, r.Status, r.Error, r.Limit = "Limited", 200, "", "SSE byte limit reached"
	tt.Frame()
	if !tt.HasText("已达到 SSE 数据量上限") {
		t.Fatal(tt.Texts())
	}
}
