package heartbeat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// ModelScriptBrief 服务端心跳下发给 agent 的采集脚本（名称 + 内容）。
type ModelScriptBrief struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// ModelScriptState agent 心跳上报的本地脚本落地状态（名称 + 内容 sha256 前 12 位）。
type ModelScriptState struct {
	Name string `json:"name"`
	Hash string `json:"hash"`
}

const modelsManifest = ".cmdb_models.json"

// readManifest 返回 agent 纳管的采集脚本文件名列表（不含路径）。
func readManifest(dir string) []string {
	data, err := os.ReadFile(filepath.Join(dir, modelsManifest))
	if err != nil {
		return nil
	}
	var names []string
	_ = json.Unmarshal(data, &names)
	return names
}

func writeManifest(dir string, names []string) {
	data, _ := json.Marshal(names)
	_ = os.WriteFile(filepath.Join(dir, modelsManifest), data, 0644)
}

func contentHash12(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])[:12]
}

// safeScriptName 防止路径穿越，仅允许扁平的 .py/.sh 等脚本文件名。
func safeScriptName(name string) (string, bool) {
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." || name == ".." {
		return "", false
	}
	if strings.HasPrefix(name, ".") {
		return "", false
	}
	return name, true
}

// localModelState 读取当前纳管脚本的状态（文件名 + 内容 hash），用于心跳上报以驱动同步标记。
func (h *Heartbeat) localModelState() []ModelScriptState {
	dir := h.config.GetModelsDir()
	names := readManifest(dir)
	var state []ModelScriptState
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		state = append(state, ModelScriptState{Name: n, Hash: contentHash12(string(data))})
	}
	return state
}

// applyModelScripts 将服务端下发的采集脚本落地到 models 目录：写入变更、删除已移除的纳管脚本，
// 并维护 manifest。返回落库后的本地状态用于下一次心跳上报。
func (h *Heartbeat) applyModelScripts(scripts []ModelScriptBrief) []ModelScriptState {
	dir := h.config.GetModelsDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		slog.Warn("create models dir failed", "error", err)
		return nil
	}

	desired := make(map[string]string, len(scripts))
	for _, s := range scripts {
		name, ok := safeScriptName(s.Name)
		if !ok {
			slog.Warn("skip invalid model script name", "name", s.Name)
			continue
		}
		desired[name] = s.Content
	}

	// 写入 / 更新
	for name, content := range desired {
		path := filepath.Join(dir, name)
		if old, err := os.ReadFile(path); err == nil && string(old) == content {
			continue // 内容一致，跳过
		}
		mode := os.FileMode(0755)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			slog.Warn("write model script failed", "script", name, "error", err)
			continue
		}
		slog.Info("model collection script applied", "script", name)
	}

	// 删除纳管但已不在期望集合中的脚本
	managed := readManifest(dir)
	nextManaged := make([]string, 0, len(desired))
	for name := range desired {
		nextManaged = append(nextManaged, name)
	}
	for _, n := range managed {
		if _, keep := desired[n]; keep {
			continue
		}
		if err := os.Remove(filepath.Join(dir, n)); err != nil && !os.IsNotExist(err) {
			slog.Warn("remove stale model script failed", "script", n, "error", err)
		} else {
			slog.Info("stale model collection script removed", "script", n)
		}
	}
	writeManifest(dir, nextManaged)

	return h.localModelState()
}
