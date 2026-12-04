package probe

import (
	"context"
	"testing"
	"time"
)

func TestParseWindowsPingEnglish(t *testing.T) {
	out := "" +
		"Pinging 203.0.113.8 with 32 bytes of data:\r\n" +
		"Reply from 203.0.113.8: bytes=32 time=12ms TTL=54\r\n\r\n" +
		"Ping statistics for 203.0.113.8:\r\n" +
		"    Packets: Sent = 1, Received = 1, Lost = 0 (0% loss),\r\n"
	got := parsePing(context.Background(), Sample{Family: V4}, out, nil)
	if got.Status != OK || got.EchoSent != 1 || got.EchoReceived != 1 || !got.RTTValid || got.RTT != 12*time.Millisecond {
		t.Fatalf("unexpected Windows ping result: %+v", got)
	}
}

func TestParseWindowsPingSimplifiedChinese(t *testing.T) {
	out := "" +
		"正在 Ping 203.0.113.8 具有 32 字节的数据:\r\n" +
		"来自 203.0.113.8 的回复: 字节=32 时间=7ms TTL=54\r\n\r\n" +
		"203.0.113.8 的 Ping 统计信息:\r\n" +
		"    数据包: 已发送 = 1，已接收 = 1，丢失 = 0 (0% 丢失)，\r\n"
	got := parsePing(context.Background(), Sample{Family: V4}, out, nil)
	if got.Status != OK || got.EchoSent != 1 || got.EchoReceived != 1 || !got.RTTValid || got.RTT != 7*time.Millisecond {
		t.Fatalf("unexpected localized Windows ping result: %+v", got)
	}
}

func TestParseWindowsPingLessThanOneMillisecondIsNotExact(t *testing.T) {
	out := "" +
		"Reply from 203.0.113.8: bytes=32 time<1ms TTL=54\r\n" +
		"Packets: Sent = 1, Received = 1, Lost = 0 (0% loss)\r\n"
	got := parsePing(context.Background(), Sample{Family: V4}, out, nil)
	if got.Status != OK || got.RTTValid {
		t.Fatalf("<1 ms must not be represented as an exact RTT: %+v", got)
	}
}

func TestParseWindowsPingTimeout(t *testing.T) {
	out := "" +
		"Request timed out.\r\n" +
		"Packets: Sent = 1, Received = 0, Lost = 1 (100% loss)\r\n"
	got := parsePing(context.Background(), Sample{Family: V4}, out, nil)
	if got.Status != NoReply || got.EchoSent != 1 || got.EchoReceived != 0 {
		t.Fatalf("unexpected Windows timeout result: %+v", got)
	}
}

func TestParseWindowsPingJapaneseLessThanRTT(t *testing.T) {
	out := "" +
		"203.0.113.8 からの応答: バイト数 = 32 時間 < 1ms TTL=54\r\n" +
		"パケット数: 送信 = 1, 受信 = 1, 損失 = 0 (0% の損失)\r\n"
	got := parsePing(context.Background(), Sample{Family: V4}, out, nil)
	if got.Status != OK || got.EchoSent != 1 || got.EchoReceived != 1 || got.RTTValid {
		t.Fatalf("<1 ms must not be represented as an exact RTT: %+v", got)
	}
}
