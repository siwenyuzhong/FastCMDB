package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"cmdb-server/internal/execfg"
	"cmdb-server/internal/execproc"
)

// displayScriptConfig 描述绑定到某个模型字段的展示脚本。
type displayScriptConfig struct {
	FieldName string
	Lang      string // "python2" | "python3"
	Script    string
}

// buildValueScriptConfigs 从模型字段定义中提取配置了数据处理脚本的字段。
func buildValueScriptConfigs(fields []any) []displayScriptConfig {
	var configs []displayScriptConfig
	for _, raw := range fields {
		f, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(toStr(f["name"]))
		script := strings.TrimSpace(toStr(f["value_script"]))
		if name == "" || script == "" {
			continue
		}
		lang := strings.ToLower(strings.TrimSpace(toStr(f["value_script_lang"])))
		if lang != "python2" && lang != "python3" {
			continue
		}
		configs = append(configs, displayScriptConfig{FieldName: name, Lang: lang, Script: script})
	}
	return configs
}

var (
	displayScriptCacheMu sync.RWMutex
	displayScriptCache   = make(map[string]json.RawMessage)
)

const displayScriptCacheMax = 8192

func displayScriptCacheGet(key string) (json.RawMessage, bool) {
	displayScriptCacheMu.RLock()
	v, ok := displayScriptCache[key]
	displayScriptCacheMu.RUnlock()
	return v, ok
}

func displayScriptCacheSet(key string, v json.RawMessage) {
	displayScriptCacheMu.Lock()
	if len(displayScriptCache) >= displayScriptCacheMax {
		displayScriptCache = make(map[string]json.RawMessage)
	}
	displayScriptCache[key] = v
	displayScriptCacheMu.Unlock()
}

// runDisplayScriptBatch 用一个子进程把脚本应用到一批输入值上。
// 约定：用户脚本需定义 transform(value)，返回展示值；异常时该值保持原样。
func runDisplayScriptBatch(lang, script string, inputs []any) ([]json.RawMessage, error) {
	bin := ConfiguredPythonPath()
	if lang == "python2" {
		if strings.TrimSpace(Python2Path) == "" {
			Python2Path = "python2"
		}
		bin = Python2Path
	}

	harness := `
import sys, json as _json

` + script + `

def __run():
    try:
        inputs = _json.load(sys.stdin)
    except Exception as _e:
        sys.stdout.write(_json.dumps({"ok": False, "error": "input error: %s" % _e}))
        return
    if not callable(globals().get('transform')):
        sys.stdout.write(_json.dumps({"ok": False, "error": "script must define transform(value)"}))
        return
    results = []
    for _v in inputs:
        try:
            results.append(transform(_v))
        except Exception as _e:
            results.append(None)
    sys.stdout.write(_json.dumps({"ok": True, "results": results}))

__run()
`
	tmpFile, err := os.CreateTemp("", "cmdb-display-*.py")
	if err != nil {
		return nil, fmt.Errorf("创建临时脚本失败: %w", err)
	}
	defer os.Remove(tmpFile.Name())
	if _, err := tmpFile.WriteString(harness); err != nil {
		tmpFile.Close()
		return nil, fmt.Errorf("写入临时脚本失败: %w", err)
	}
	tmpFile.Close()

	payload, _ := json.Marshal(inputs)
	// 值转换脚本在数据读写链路上批量执行，超时取 EXEC_TIMEOUT.display_script_sec。
	ctx, cancel := context.WithTimeout(context.Background(), execfg.DisplayScript())
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, tmpFile.Name())
	cmd.Stdin = bytes.NewReader(payload)
	execproc.Setup(cmd, 3*time.Second)
	var stdout, stderr execproc.SyncBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("脚本执行超时(%s, %ds)", bin, int(execfg.DisplayScript().Seconds()))
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("脚本执行失败: %s", truncateRunes(msg, 300))
	}

	var resp struct {
		OK      bool              `json:"ok"`
		Error   string            `json:"error"`
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal([]byte(stdout.String()), &resp); err != nil {
		out := strings.TrimSpace(stdout.String())
		return nil, fmt.Errorf("脚本输出无法解析: %s", truncateRunes(out, 300))
	}
	if !resp.OK {
		return nil, fmt.Errorf("%s", resp.Error)
	}
	if len(resp.Results) != len(inputs) {
		return nil, fmt.Errorf("脚本结果数量不匹配")
	}
	return resp.Results, nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

// applyValueScripts 在数据写入前用脚本转换字段值（就地修改 dataMap）。
// 转换结果即为存储值：接口返回、页面展示、引用解析均使用处理后的值；
// 脚本执行失败或返回 None 时保留原始值，不阻断写入。
func applyValueScripts(configs []displayScriptConfig, items []map[string]any) {
	if len(configs) == 0 || len(items) == 0 {
		return
	}
	for _, cfg := range configs {
		type pending struct {
			idx int
			key string
		}
		unique := make(map[string]int) // cache-miss input json -> position in batchInputs
		var batchInputs []any
		var pendings []pending

		for i, item := range items {
			val, exists := item[cfg.FieldName]
			if !exists || val == nil {
				continue
			}
			keyJSON, err := json.Marshal(val)
			if err != nil {
				continue
			}
			key := cfg.Lang + "\x00" + cfg.Script + "\x00" + string(keyJSON)
			if cached, ok := displayScriptCacheGet(key); ok {
				var out any
				if json.Unmarshal(cached, &out) == nil {
					item[cfg.FieldName] = out
				}
				continue
			}
			pos, seen := unique[string(keyJSON)]
			if !seen {
				pos = len(batchInputs)
				unique[string(keyJSON)] = pos
				batchInputs = append(batchInputs, val)
			}
			pendings = append(pendings, pending{idx: i, key: key})
		}
		if len(batchInputs) == 0 {
			continue
		}

		results, err := runDisplayScriptBatch(cfg.Lang, cfg.Script, batchInputs)
		if err != nil {
			continue
		}
		for _, p := range pendings {
			rawKey, _ := json.Marshal(items[p.idx][cfg.FieldName])
			pos, ok := unique[string(rawKey)]
			if !ok || pos >= len(results) {
				continue
			}
			res := results[pos]
			if string(res) == "null" {
				continue
			}
			displayScriptCacheSet(p.key, res)
			var out any
			if json.Unmarshal(res, &out) == nil {
				items[p.idx][cfg.FieldName] = out
			}
		}
	}
}

// TestDisplayScript 预览测试：POST /model-instances/display-script/test
// Body: {"lang": "python3", "script": "...", "value": "12U"}
// @Summary      测试展示脚本
// @Description  预览测试数据处理脚本对单个值的转换效果
// @Tags         模型数据
// @Accept       json
// @Produce      json
// @Param        body  body      object  true  "测试参数: {lang, script, value}"
// @Success      200   {object}  map[string]any
// @Failure      400   {object}  map[string]string
// @Failure      500   {object}  map[string]string
// @Security     BearerAuth
// @Security     TokenAuth
// @Security     QueryToken
// @Router       /model-instances/display-script/test [post]
func TestDisplayScript(w http.ResponseWriter, r *http.Request) {
	// 测试与生产走同一条执行路径、同一个超时（EXEC_TIMEOUT.display_script_sec），
	// 避免「测试能过、线上超时」。
	var req struct {
		Lang   string `json:"lang"`
		Script string `json:"script"`
		Value  any    `json:"value"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		JsonError(w, "无效的请求体", 400)
		return
	}
	req.Lang = strings.ToLower(strings.TrimSpace(req.Lang))
	if req.Lang != "python2" && req.Lang != "python3" {
		JsonError(w, "lang 必须是 python2 或 python3", 400)
		return
	}
	if strings.TrimSpace(req.Script) == "" {
		JsonError(w, "脚本不能为空", 400)
		return
	}
	results, err := runDisplayScriptBatch(req.Lang, req.Script, []any{req.Value})
	if err != nil {
		JsonError(w, err.Error(), 400)
		return
	}
	var out any = nil
	if len(results) > 0 {
		json.Unmarshal(results[0], &out)
	}
	if out == nil {
		JsonOK(w, map[string]any{"result": nil, "note": "脚本执行异常或返回 None，展示时将保留原始值"})
		return
	}
	JsonOK(w, map[string]any{"result": out})
}
