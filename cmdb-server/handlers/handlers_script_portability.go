package handlers

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"cmdb-server/internal/scriptdeps"

	"github.com/google/uuid"
)

const (
	scriptPortabilityVersion   = "1"
	scriptPortabilityMaxTools  = 500
	scriptPortabilityMaxZipZip = 500 << 20 // zip 解压后总字节上限，防 zip bomb
)

// scriptPortabilityManifest 是工具导出 zip 包根目录下的 manifest.json。
// 依赖包以「上传时的原始文件」形式保存在 tools/<序号>/deps/ 下，导入时原样回写，
// 从而完整保留脚本参数、依赖包内容与依赖元信息。
type scriptPortabilityManifest struct {
	Version    string                  `json:"version"`
	ExportedAt string                  `json:"exported_at"`
	ExportedBy string                  `json:"exported_by,omitempty"`
	Tools      []scriptPortabilityTool `json:"tools"`
}

type scriptPortabilityTool struct {
	Name         string                     `json:"name"`
	Type         string                     `json:"type"`
	Description  string                     `json:"description"`
	Category     string                     `json:"category"`
	InputParams  string                     `json:"input_params"`
	OutputParams string                     `json:"output_params"`
	ScriptFile   string                     `json:"script_file"`
	Deps         []scriptPortabilityDepMeta `json:"deps"`
}

type scriptPortabilityDepMeta struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	File string `json:"file"`
}

// loadScriptForRead 按与 GetScript 相同的可见性规则读取单个脚本：
// 有跨归属查看权限的可读全部，其余只能读自己创建的 + 内置的。
func loadScriptForRead(ctx context.Context, id, userID string, canReadAll bool) (Script, error) {
	var s Script
	q := `SELECT s.id, s.user_id, COALESCE(u.username, ''), s.name, s.type, s.content, s.description, s.category, COALESCE(s.input_params,'[]'), COALESCE(s.output_params,'[]'), s.debug_status, s.is_hidden, COALESCE(s.deps,'[]'), s.created_at, s.updated_at FROM scripts s LEFT JOIN users u ON s.user_id = u.id WHERE s.id=$1`
	var err error
	if canReadAll {
		err = DB.QueryRowContext(ctx, q, id).Scan(&s.ID, &s.UserID, &s.Username, &s.Name, &s.Type, &s.Content, &s.Description, &s.Category, &s.InputParams, &s.OutputParams, &s.DebugStatus, &s.IsHidden, &s.Deps, &s.CreatedAt, &s.UpdatedAt)
	} else {
		err = DB.QueryRowContext(ctx, q+` AND (s.user_id=$2 OR s.user_id='system')`, id, userID).Scan(&s.ID, &s.UserID, &s.Username, &s.Name, &s.Type, &s.Content, &s.Description, &s.Category, &s.InputParams, &s.OutputParams, &s.DebugStatus, &s.IsHidden, &s.Deps, &s.CreatedAt, &s.UpdatedAt)
	}
	return s, err
}

// @Summary      批量导出工具
// @Description  将选中的工具打包为 zip：包含脚本源码、输入/输出参数以及全部三方依赖包原始文件
// @Tags         脚本
// @Accept       json
// @Produce      application/zip
// @Param        body  body  object  true  "{\"ids\":[\"script-id\", ...]}"
// @Success      200  {file}  file
// @Failure      400  {object}  map[string]string
// @Router       /scripts/export [post]
func ExportScripts(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		JsonError(w, "invalid body", 400)
		return
	}
	if len(req.IDs) == 0 {
		JsonError(w, "请选择要导出的工具", 400)
		return
	}
	if len(req.IDs) > scriptPortabilityMaxTools {
		JsonError(w, fmt.Sprintf("一次最多导出 %d 个工具", scriptPortabilityMaxTools), 400)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	// 跨归属查看能力整批只判一次（批量导出可能上千个工具，逐个查资源级授权会放大成数千条 SQL）；
	// 只针对单个工具的授权在工具详情/编辑接口里生效。
	canReadAll := CanManageOthersResource(ctx, userID, "script", "script:read", PermScriptReadAll)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	manifest := scriptPortabilityManifest{
		Version:    scriptPortabilityVersion,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		ExportedBy: userID,
		Tools:      make([]scriptPortabilityTool, 0, len(req.IDs)),
	}
	seenTool := map[string]bool{}
	for _, id := range req.IDs {
		if id == "" || seenTool[id] {
			continue
		}
		seenTool[id] = true
		s, err := loadScriptForRead(ctx, id, userID, canReadAll)
		if err != nil {
			// 跳过无权限/不存在的工具，避免整个导出失败；其余工具仍可用。
			continue
		}
		idx := len(manifest.Tools) + 1
		tool := scriptPortabilityTool{
			Name:         s.Name,
			Type:         s.Type,
			Description:  s.Description,
			Category:     s.Category,
			InputParams:  s.InputParams,
			OutputParams: s.OutputParams,
			ScriptFile:   fmt.Sprintf("tools/%04d/%s", idx, scriptFileName(s.Type)),
			Deps:         []scriptPortabilityDepMeta{},
		}
		sw, err := zw.Create(tool.ScriptFile)
		if err != nil {
			JsonError(w, "打包脚本失败: "+err.Error(), 500)
			return
		}
		if _, err := io.WriteString(sw, s.Content); err != nil {
			JsonError(w, "写入脚本失败: "+err.Error(), 500)
			return
		}
		for i, d := range scriptdeps.ParseDepsJSON(s.Deps) {
			data, err := scriptdeps.GetDepContent(d.ID)
			if err != nil {
				continue // 依赖内容缺失（历史脏数据）时跳过该依赖
			}
			name := d.Name
			if name == "" {
				name = fmt.Sprintf("dependency_%d", i+1)
			}
			depFile := fmt.Sprintf("tools/%04d/deps/%02d_%s", idx, i+1, scriptdeps.SanitizeName(name))
			fw, err := zw.Create(depFile)
			if err != nil {
				continue
			}
			if _, err := fw.Write(data); err != nil {
				continue
			}
			tool.Deps = append(tool.Deps, scriptPortabilityDepMeta{Name: name, Size: int64(len(data)), File: depFile})
		}
		manifest.Tools = append(manifest.Tools, tool)
	}
	if len(manifest.Tools) == 0 {
		JsonError(w, "没有可导出的工具", 400)
		return
	}
	mb, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		JsonError(w, "生成清单失败: "+err.Error(), 500)
		return
	}
	mf, err := zw.Create("manifest.json")
	if err != nil {
		JsonError(w, "生成清单失败: "+err.Error(), 500)
		return
	}
	if _, err := mf.Write(mb); err != nil {
		JsonError(w, "写入清单失败: "+err.Error(), 500)
		return
	}
	if err := zw.Close(); err != nil {
		JsonError(w, "完成打包失败: "+err.Error(), 500)
		return
	}

	filename := fmt.Sprintf("scripts-export-%s.zip", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", buf.Len()))
	_, _ = w.Write(buf.Bytes())
}

func scriptFileName(scriptType string) string {
	return scriptdeps.MainScriptNameFor(scriptType)
}

// @Summary      一键导入工具
// @Description  从导出的 zip 包导入工具，恢复脚本参数与三方依赖包
// @Tags         脚本
// @Accept       multipart/form-data
// @Produce      json
// @Param        file  formData  file  true  "工具导出 zip 包"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Router       /scripts/import [post]
func ImportScripts(w http.ResponseWriter, r *http.Request) {
	userID := GetUserID(r)
	// 32MB 进内存，其余落临时文件；避免大 zip 整包常驻内存（全局还有 500MB body 上限）。
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		JsonError(w, "解析上传内容失败: "+err.Error(), 400)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		JsonError(w, "缺少 zip 文件", 400)
		return
	}
	defer file.Close()
	if header.Size > scriptPortabilityMaxZipZip {
		JsonError(w, "zip 文件超过大小限制(500MB)", 400)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, scriptPortabilityMaxZipZip+1))
	if err != nil {
		JsonError(w, "读取 zip 失败: "+err.Error(), 400)
		return
	}
	if int64(len(data)) > scriptPortabilityMaxZipZip {
		JsonError(w, "zip 文件超过大小限制(500MB)", 400)
		return
	}

	result, err := importScriptsZip(r.Context(), userID, data)
	if err != nil {
		JsonError(w, err.Error(), 400)
		return
	}
	JsonOK(w, result)
}

type scriptPortabilityBundle struct {
	Manifest scriptPortabilityManifest
	read     func(name string) ([]byte, error)
}

// parseScriptPortabilityZip 校验 zip 结构并读出 manifest，返回按名字读取成员内容的函数。
// 只做纯解析与边界校验，不访问数据库，便于单测覆盖格式兼容性。
func parseScriptPortabilityZip(data []byte) (*scriptPortabilityBundle, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("无效的 zip 文件: %s", err.Error())
	}
	entries := map[string]*zip.File{}
	var total int64
	for _, f := range zr.File {
		name := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if name == "." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") {
			continue
		}
		total += int64(f.UncompressedSize64)
		entries[name] = f
	}
	if total > scriptPortabilityMaxZipZip {
		return nil, fmt.Errorf("zip 内容解压后超过大小限制(500MB)")
	}
	mf, ok := entries["manifest.json"]
	if !ok {
		return nil, fmt.Errorf("zip 中缺少 manifest.json")
	}
	rc, err := mf.Open()
	if err != nil {
		return nil, fmt.Errorf("读取清单失败: %s", err.Error())
	}
	mb, err := io.ReadAll(io.LimitReader(rc, 8<<20))
	rc.Close()
	if err != nil {
		return nil, fmt.Errorf("读取清单失败: %s", err.Error())
	}
	var manifest scriptPortabilityManifest
	if err := json.Unmarshal(mb, &manifest); err != nil {
		return nil, fmt.Errorf("清单格式错误: %s", err.Error())
	}
	if manifest.Version != scriptPortabilityVersion {
		return nil, fmt.Errorf("不支持的导出包版本: %s", manifest.Version)
	}
	if len(manifest.Tools) == 0 {
		return nil, fmt.Errorf("导出包中没有工具")
	}
	if len(manifest.Tools) > scriptPortabilityMaxTools {
		return nil, fmt.Errorf("一次最多导入 %d 个工具", scriptPortabilityMaxTools)
	}
	read := func(name string) ([]byte, error) {
		f, ok := entries[path.Clean(strings.ReplaceAll(name, "\\", "/"))]
		if !ok {
			return nil, fmt.Errorf("zip 中缺少文件: %s", name)
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(io.LimitReader(r, scriptPortabilityMaxZipZip+1))
	}
	return &scriptPortabilityBundle{Manifest: manifest, read: read}, nil
}

func importScriptsZip(ctx context.Context, userID string, data []byte) (map[string]any, error) {
	bundle, err := parseScriptPortabilityZip(data)
	if err != nil {
		return nil, err
	}
	manifest := bundle.Manifest
	readEntry := bundle.read

	created := make([]map[string]any, 0, len(manifest.Tools))
	errors := make([]map[string]string, 0)
	for i, tool := range manifest.Tools {
		name := strings.TrimSpace(tool.Name)
		if name == "" {
			errors = append(errors, map[string]string{"index": fmt.Sprint(i), "name": "", "error": "工具名称为空"})
			continue
		}
		scriptType := tool.Type
		if scriptType == "" {
			scriptType = "python"
		}
		content, err := readEntry(tool.ScriptFile)
		if err != nil {
			errors = append(errors, map[string]string{"index": fmt.Sprint(i), "name": name, "error": err.Error()})
			continue
		}
		inputParams, outputParams := tool.InputParams, tool.OutputParams
		if inputParams == "" {
			inputParams = "[]"
		}
		if outputParams == "" {
			outputParams = "[]"
		}
		id := uuid.New().String()
		now := time.Now().UTC().Format(time.RFC3339)
		_, err = DB.ExecContext(ctx, `INSERT INTO scripts (id, user_id, name, type, content, description, category, input_params, output_params, debug_status, is_hidden, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'未通过',$10,$11,$12)`,
			id, userID, name, scriptType, string(content), tool.Description, tool.Category, inputParams, outputParams, false, now, now)
		if err != nil {
			errors = append(errors, map[string]string{"index": fmt.Sprint(i), "name": name, "error": err.Error()})
			continue
		}

		depCount := 0
		for _, d := range tool.Deps {
			depData, derr := readEntry(d.File)
			if derr != nil {
				continue
			}
			if int64(len(depData)) > scriptdeps.MaxUploadSize {
				continue
			}
			if _, derr = appendScriptDep(ctx, id, d.Name, depData, int64(len(depData))); derr != nil {
				continue
			}
			depCount++
		}
		created = append(created, map[string]any{"id": id, "name": name, "deps": depCount})
	}
	if len(created) == 0 {
		return map[string]any{"success": false, "created": created, "errors": errors, "message": "没有成功导入的工具"}, nil
	}
	return map[string]any{"success": true, "created": created, "errors": errors, "imported": len(created)}, nil
}
