package handlers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"cmdb-server/internal/cmdb"
	"cmdb-server/internal/sshx"

	"github.com/gorilla/websocket"
)

const (
	wsPongWait   = 75 * time.Second
	wsPingPeriod = 30 * time.Second
	wsWriteWait  = 15 * time.Second
)

var sshUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	// 内部工具，允许跨源握手（浏览器 WebSocket 不受 CORS 限制，
	// 但 gorilla 默认会校验 Origin，这里放开以兼容独立部署的前端域名）。
	CheckOrigin: func(r *http.Request) bool { return true },
}

// WebSSHHandler 处理 WebSSH 交互式终端的 WebSocket 连接。
// 前端通过 ?token= 完成鉴权（由 authMiddleware 处理），随后以
// {event, data} 帧进行通信。
func WebSSHHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := sshUpgrader.Upgrade(w, r, nil)
	if err != nil {
		// Upgrade 已写入错误响应，无需额外处理。
		return
	}
	t := &sshTerm{conn: conn, cols: 80, rows: 24, done: make(chan struct{})}
	t.run()
}

type sshTerm struct {
	conn *websocket.Conn

	writeMu sync.Mutex

	shell       *sshx.Shell
	shellActive bool

	cols int
	rows int

	lineBuf   []rune
	esc       int
	pending   bool
	blacklist []string

	done   chan struct{}
	closed bool
	mu     sync.Mutex
}

// send 串行化所有对前端的 WebSocket 文本写入。
func (t *sshTerm) send(v interface{}) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	_ = t.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
	return t.conn.WriteJSON(v)
}

func (t *sshTerm) sendEvent(event string, data interface{}) {
	_ = t.send(map[string]interface{}{"event": event, "data": data})
}

func (t *sshTerm) sendOutput(b []byte) {
	if len(b) == 0 {
		return
	}
	t.sendEvent("ssh_output", map[string]string{"b64": base64.StdEncoding.EncodeToString(b)})
}

func (t *sshTerm) sendError(msg string) {
	t.sendEvent("ssh_error", map[string]string{"message": msg})
}

func (t *sshTerm) run() {
	defer t.cleanup()

	conn := t.conn
	conn.SetReadLimit(1 << 20)
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	safeGo("webssh-ping", t.pingLoop)

	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))

		var frame struct {
			Event string          `json:"event"`
			Data  json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &frame); err != nil {
			continue
		}
		t.handle(frame.Event, frame.Data)
	}
}

func (t *sshTerm) pingLoop() {
	ticker := time.NewTicker(wsPingPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-ticker.C:
			if err := t.conn.WriteControl(websocket.PingMessage, []byte("ping"), time.Now().Add(wsWriteWait)); err != nil {
				return
			}
		}
	}
}

func (t *sshTerm) cleanup() {
	t.mu.Lock()
	if !t.closed {
		t.closed = true
		close(t.done)
	}
	shell := t.shell
	t.mu.Unlock()
	if shell != nil {
		shell.Close()
	}
	_ = t.conn.Close()
}

func (t *sshTerm) handle(event string, data json.RawMessage) {
	switch event {
	case "ssh_connect":
		t.onConnect(data)
	case "ssh_data":
		t.onData(data)
	case "ssh_resize":
		t.onResize(data)
	case "ssh_confirm_command":
		if t.pending {
			t.pending = false
			t.lineBuf = t.lineBuf[:0]
			t.writeStdin([]byte("\r"))
		}
	case "ssh_cancel_command":
		if t.pending {
			t.pending = false
			t.lineBuf = t.lineBuf[:0]
			t.writeStdin([]byte{0x15}) // Ctrl-U 清空当前行
		}
	}
}

func (t *sshTerm) onConnect(data json.RawMessage) {
	if t.shellActive {
		return
	}
	var req struct {
		HostID       string `json:"host_id"`
		PlatformUser string `json:"platform_user"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		t.sendError("参数错误")
		return
	}
	if req.HostID == "" {
		t.sendError("缺少 host_id")
		return
	}

	creds, err := cmdb.GetHostCredentials(req.HostID)
	if err != nil {
		t.sendError("获取主机凭据失败: " + err.Error())
		return
	}
	ip, _ := creds["ip_address"].(string)
	port := 22
	if p, ok := creds["port"].(float64); ok && int(p) > 0 {
		port = int(p)
	}
	username, _ := creds["username"].(string)
	password, _ := creds["password"].(string)
	privateKey, _ := creds["private_key"].(string)

	if ip == "" {
		t.sendError("主机 IP 为空")
		return
	}
	if username == "" {
		username = "root"
	}

	t.blacklist = loadSSHBlacklist()

	cfg := &sshx.Config{
		Host:       ip,
		Port:       port,
		Username:   username,
		Password:   password,
		PrivateKey: privateKey,
		Timeout:    30 * time.Second,
	}
	shell, err := sshx.DialShell(cfg, "xterm-256color", t.cols, t.rows)
	if err != nil {
		t.sendError("SSH 连接失败: " + err.Error())
		return
	}
	t.shell = shell
	t.shellActive = true

	t.sendEvent("ssh_connected", map[string]string{
		"message": "已连接 " + username + "@" + ip + ":" + strconv.Itoa(port),
	})
	safeGo("webssh-readshell", t.readShell)
}

func (t *sshTerm) onData(data json.RawMessage) {
	var d struct {
		B64  string `json:"b64"`
		Data string `json:"data"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return
	}
	var b []byte
	if d.B64 != "" {
		if decoded, err := base64.StdEncoding.DecodeString(d.B64); err == nil {
			b = decoded
		}
	} else if d.Data != "" {
		b = []byte(d.Data)
	}
	t.handleInput(b)
}

func (t *sshTerm) onResize(data json.RawMessage) {
	var d struct {
		Cols int `json:"cols"`
		Rows int `json:"rows"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return
	}
	if d.Cols > 0 {
		t.cols = d.Cols
	}
	if d.Rows > 0 {
		t.rows = d.Rows
	}
	if t.shell != nil {
		_ = t.shell.Resize(t.cols, t.rows)
	}
}

// handleInput 将前端按键转发给远端，并在回车处对危险命令进行拦截确认。
func (t *sshTerm) handleInput(b []byte) {
	if t.shell == nil || len(b) == 0 {
		return
	}
	if t.pending {
		return // 等待用户确认/取消时，忽略后续按键
	}

	i := 0
	for i < len(b) {
		j := bytes.IndexByte(b[i:], '\r')
		if j < 0 {
			t.writeStdin(b[i:])
			return
		}
		// 回车之前的内容照常发送（远端会回显），回车暂存以做检查
		if j > 0 {
			t.writeStdin(b[i : i+j])
		}
		line := strings.TrimSpace(string(t.lineBuf))
		if cmd, info, danger := t.matchBlacklist(line); danger {
			t.pending = true
			t.sendEvent("ssh_blacklist_warning", map[string]interface{}{
				"command":      cmd,
				"full_command": line,
				"info":         info,
			})
			return // 不发送回车，保留 lineBuf 以便确认后执行
		}
		t.writeStdin([]byte{'\r'})
		i += j + 1
	}
}

// writeStdin 写入远端并同步维护本地命令行缓冲（用于危险命令匹配）。
func (t *sshTerm) writeStdin(b []byte) {
	if len(b) == 0 {
		return
	}
	if _, err := t.shell.Stdin.Write(b); err != nil {
		log.Printf("[webssh] write stdin: %v", err)
	}
	t.updateLineBuf(b)
}

func (t *sshTerm) updateLineBuf(b []byte) {
	for _, r := range string(b) {
		if t.esc > 0 {
			t.esc--
			continue
		}
		switch {
		case r == 0x1b: // ESC，跳过其后的 [X 序列
			t.esc = 2
		case r == '\r' || r == '\n':
			t.lineBuf = t.lineBuf[:0]
		case r == 0x7f: // Backspace
			if len(t.lineBuf) > 0 {
				t.lineBuf = t.lineBuf[:len(t.lineBuf)-1]
			}
		case r == 0x03 || r == 0x04 || r == 0x15: // ^C / ^D / ^U
			t.lineBuf = t.lineBuf[:0]
		case r >= 0x20 && r < 0x7f:
			t.lineBuf = append(t.lineBuf, r)
		}
	}
	if len(t.lineBuf) > 4096 {
		t.lineBuf = t.lineBuf[:4096]
	}
}

func (t *sshTerm) matchBlacklist(line string) (string, string, bool) {
	if line == "" || len(t.blacklist) == 0 {
		return "", "", false
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", "", false
	}
	norm := strings.ToLower(strings.Join(fields, " "))
	for _, e := range t.blacklist {
		ee := strings.ToLower(strings.Join(strings.Fields(e), " "))
		if ee == "" {
			continue
		}
		if norm == ee || strings.HasPrefix(norm, ee+" ") {
			return fields[0], dangerInfo(fields[0]), true
		}
	}
	return "", "", false
}

// readShell 把远端输出持续转发到前端，远端结束时关闭连接。
func (t *sshTerm) readShell() {
	buf := make([]byte, 4096)
	for {
		n, err := t.shell.Stdout.Read(buf)
		if n > 0 {
			t.sendOutput(buf[:n])
		}
		if err != nil {
			if err != io.EOF {
				t.sendError("会话已断开: " + err.Error())
			}
			_ = t.conn.Close()
			return
		}
	}
}

func loadSSHBlacklist() []string {
	if DB == nil {
		return nil
	}
	var raw string
	if err := DB.QueryRow(`SELECT value FROM platform_configs WHERE config_key='command_blacklist'`).Scan(&raw); err != nil {
		return nil
	}
	v := parseConfigValue(raw)
	switch val := v.(type) {
	case []interface{}:
		var out []string
		for _, item := range val {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if s := strings.TrimSpace(val); s != "" {
			return []string{s}
		}
	}
	return nil
}

var dangerInfoMap = map[string]string{
	"rm":       "删除文件/目录，此操作不可恢复",
	"dd":       "直接写入磁盘，可导致数据完全丢失",
	"mkfs":     "格式化磁盘，将清除所有数据",
	"fdisk":    "分区工具，误操作会导致数据丢失",
	"shutdown": "关闭系统",
	"reboot":   "重启系统",
	"init":     "改变系统运行级别",
	"kill":     "终止进程，可能导致系统不稳定",
	"killall":  "终止所有指定进程",
	"chmod":    "改变文件权限",
	"chown":    "改变文件所有者",
	"mv":       "移动/重命名文件",
	"cp":       "复制文件",
}

func dangerInfo(cmd string) string {
	return dangerInfoMap[strings.ToLower(strings.TrimSpace(cmd))]
}

func itoa(n int) string {
	return strings.TrimSpace(strings.Join([]string{funcJSONInt(n)}, " "))
}

// funcJSONInt 是 itoa 的辅助（避免引入 strconv 仅为一处使用）。
func funcJSONInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
