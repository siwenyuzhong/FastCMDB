package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestWebSSHBlacklistMatch(t *testing.T) {
	cases := []struct {
		name    string
		black   []string
		line    string
		wantHit bool
		wantCmd string
	}{
		{"empty", []string{"rm -rf"}, "", false, ""},
		{"exact match", []string{"shutdown"}, "shutdown", true, "shutdown"},
		{"prefix match args", []string{"rm -rf"}, "rm -rf / --no-preserve-root", true, "rm"},
		{"prefix needs space boundary", []string{"rm"}, "rmdir foo", false, ""},
		{"case-insensitive", []string{"shutdown"}, "SHUTDOWN -h now", true, "SHUTDOWN"},
		{"extra spaces normalized", []string{"rm   -rf"}, "rm  -rf  /", true, "rm"},
		{"no blacklist", nil, "rm -rf /", false, ""},
		{"multi entry - later hit", []string{"ls", "reboot"}, "reboot", true, "reboot"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			term := &sshTerm{blacklist: c.black}
			_, _, hit := term.matchBlacklist(strings.TrimSpace(c.line))
			if hit != c.wantHit {
				t.Fatalf("hit=%v want=%v", hit, c.wantHit)
			}
			if hit {
				cmd, _, _ := term.matchBlacklist(strings.TrimSpace(c.line))
				if cmd != c.wantCmd {
					t.Fatalf("cmd=%q want=%q", cmd, c.wantCmd)
				}
			}
		})
	}
}

func TestWebSSHUpdateLineBuf(t *testing.T) {
	term := &sshTerm{}
	term.updateLineBuf([]byte("ls"))
	term.updateLineBuf([]byte(" -la"))
	if got := string(term.lineBuf); got != "ls -la" {
		t.Fatalf("lineBuf=%q want 'ls -la'", got)
	}
	term.updateLineBuf([]byte{0x7f}) // backspace
	if got := string(term.lineBuf); got != "ls -l" {
		t.Fatalf("after BS lineBuf=%q want 'ls -l'", got)
	}
	term.updateLineBuf([]byte("\x03")) // Ctrl-C clears
	if len(term.lineBuf) != 0 {
		t.Fatalf("after ^C lineBuf=%q want empty", string(term.lineBuf))
	}
	// Enter should also clear (via updateLineBuf path used after writeStdin)
	term.updateLineBuf([]byte("pwd"))
	term.updateLineBuf([]byte{'\r'})
	if len(term.lineBuf) != 0 {
		t.Fatalf("after Enter lineBuf=%q want empty", string(term.lineBuf))
	}
	// ESC sequences (arrow keys) must not pollute the buffer
	term.updateLineBuf([]byte("ab"))
	term.updateLineBuf([]byte{0x1b, '[', 'A'})
	if got := string(term.lineBuf); got != "ab" {
		t.Fatalf("after ESC lineBuf=%q want 'ab'", got)
	}
}

func TestWebSSHTerminalNoDBReturnsErrorFrame(t *testing.T) {
	// 由于 cmdb.DB 未初始化，ssh_connect 应当返回 ssh_error 帧，
	// 这验证了 WebSocket 握手成功、协议编解码正确、路由已注册。
	// 之前 Go 服务上不存在 /ws/ssh，浏览器只会看到 "bad response"。
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/ssh", WebSSHHandler)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/ssh?token=fake"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v (resp=%v)", err, resp)
	}
	defer conn.Close()

	// 未连接前的 resize 应该被静默忽略（不应 panic 或断开）
	if err := conn.WriteJSON(map[string]any{
		"event": "ssh_resize",
		"data":  map[string]int{"cols": 100, "rows": 30},
	}); err != nil {
		t.Fatalf("write resize: %v", err)
	}

	payload, _ := json.Marshal(map[string]any{"host_id": "nonexistent"})
	if err := conn.WriteMessage(websocket.TextMessage,
		[]byte(`{"event":"ssh_connect","data":`+string(payload)+`}`)); err != nil {
		t.Fatalf("write ssh_connect: %v", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var frame struct {
		Event string `json:"event"`
		Data  struct {
			Message string `json:"message"`
		} `json:"data"`
	}
	if err := conn.ReadJSON(&frame); err != nil {
		t.Fatalf("read frame: %v", err)
	}
	if frame.Event != "ssh_error" {
		t.Fatalf("got event=%q want ssh_error (message=%q)", frame.Event, frame.Data.Message)
	}
	if frame.Data.Message == "" {
		t.Fatalf("expected non-empty error message")
	}
}

func TestWebSSHTerminalCloseOnDisconnect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/ssh", WebSSHHandler)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/ssh"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	// 客户端主动关闭，服务端的读循环应随即退出，不产生 panic。
	_ = conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		time.Now().Add(time.Second))
	_ = conn.Close()
	// 给服务端一点时间走完 cleanup()，随后结束测试。
	time.Sleep(100 * time.Millisecond)
}
