// Package scriptdeps 管理工具库脚本的「三方依赖」包：
// 依赖包原始内容以 bytea 存储在 Postgres (script_dep_files 表)，随库迁移；
// scripts.deps 列以 JSON 数组记录元信息(id/name/size)。执行工具（本地/远程SSH/Agent）时，
// 通过本包将「脚本 + 依赖」打包为同一目录下的文件集合下发到目标机器，
// 保证脚本可以直接 import/引用依赖内容。
package scriptdeps

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// DB 是依赖内容存储所在的数据库（与 handlers.DB 相同）。
var DB *sql.DB

// PutDepContent 将依赖包原始内容写入 Postgres（bytea）。
func PutDepContent(depID, scriptID, name string, content []byte) error {
	if DB == nil {
		return fmt.Errorf("database not initialized")
	}
	_, err := DB.Exec(
		`INSERT INTO script_dep_files (id, script_id, name, content, size) VALUES ($1,$2,$3,$4,$5)
		 ON CONFLICT (id) DO UPDATE SET content=$4, size=$5, name=$3`,
		depID, scriptID, name, content, int64(len(content)))
	return err
}

// GetDepContent 从 Postgres 读取依赖包原始内容。
func GetDepContent(depID string) ([]byte, error) {
	if DB == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	var content []byte
	err := DB.QueryRow(`SELECT content FROM script_dep_files WHERE id=$1`, depID).Scan(&content)
	if err != nil {
		return nil, err
	}
	return content, nil
}

// DeleteDepContent 删除依赖包内容。
func DeleteDepContent(depID string) error {
	if DB == nil {
		return nil
	}
	_, err := DB.Exec(`DELETE FROM script_dep_files WHERE id=$1`, depID)
	return err
}

// legacyStorageRoot 是旧版本地磁盘存储根目录，仅用于一次性回填。
const legacyStorageRoot = "uploads/script_deps"

// BackfillFromDisk 将旧版本存在本地磁盘(uploads/script_deps)的依赖内容迁移入库。
// 仅处理 deps 中仍带 file 字段且 DB 尚无对应内容的记录，幂等可重复执行。
func BackfillFromDisk() error {
	if DB == nil {
		return nil
	}
	rows, err := DB.Query(`SELECT id, COALESCE(deps,'[]') FROM scripts WHERE COALESCE(deps,'[]') LIKE '%"file"%'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	migrated := 0
	for rows.Next() {
		var scriptID, raw string
		if rows.Scan(&scriptID, &raw) != nil {
			continue
		}
		deps := ParseDepsJSON(raw)
		changed := false
		for i := range deps {
			d := &deps[i]
			if d.File == "" || d.ID == "" {
				continue
			}
			var exists bool
			_ = DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM script_dep_files WHERE id=$1)`, d.ID).Scan(&exists)
			if !exists {
				data, rerr := os.ReadFile(filepath.Join(legacyStorageRoot, scriptID, d.File))
				if rerr == nil {
					if perr := PutDepContent(d.ID, scriptID, d.Name, data); perr == nil {
						exists = true
					}
				}
			}
			if exists {
				d.File = ""
				changed = true
				migrated++
			}
		}
		if changed {
			_, _ = DB.Exec(`UPDATE scripts SET deps=$1 WHERE id=$2`, EncodeDepsJSON(deps), scriptID)
		}
	}
	if migrated > 0 {
		log.Printf("[scriptdeps] 已将 %d 个磁盘依赖包回填入库", migrated)
	}
	return nil
}

// DepMeta 是 scripts.deps JSON 数组中的一个元素（依赖包元信息，内容存于 script_dep_files 表）。
type DepMeta struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
	// File 仅用于兼容早期存储在本地磁盘的依赖（回填入库后不再写入）。
	File string `json:"file,omitempty"`
}

// DepFile 是依赖包展开后的单个文件（Name 为 bundle 内相对路径）。
type DepFile struct {
	Name string
	Data []byte
}

const (
	// MaxUploadSize 单个依赖包上传大小上限。
	MaxUploadSize = 200 << 20
	// MaxExpandedSize 依赖包展开（解压归档）后总大小上限，防 zip bomb。
	MaxExpandedSize = 500 << 20
)

// ParseDepsJSON 解析 scripts.deps 列。
func ParseDepsJSON(raw string) []DepMeta {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var deps []DepMeta
	if err := json.Unmarshal([]byte(raw), &deps); err != nil {
		return nil
	}
	return deps
}

// EncodeDepsJSON 序列化依赖列表。
func EncodeDepsJSON(deps []DepMeta) string {
	if len(deps) == 0 {
		return "[]"
	}
	b, err := json.Marshal(deps)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// SanitizeName 清洗上传文件名，只保留安全字符。
func SanitizeName(name string) string {
	name = strings.ReplaceAll(filepath.Base(name), "\\", "/")
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '_' || r == '-' || r == '+':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := b.String()
	out = strings.Trim(out, "._-")
	if out == "" {
		out = "dep"
	}
	if len(out) > 128 {
		out = out[:128]
	}
	return out
}

// safeRelPath 将归档内路径规范为 bundle 相对路径；非法路径返回 error。
func safeRelPath(p string) (string, error) {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return "", fmt.Errorf("invalid path: %s", p)
	}
	clean := path.Clean(p)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("path traversal: %s", p)
	}
	if clean == "." {
		return "", fmt.Errorf("empty path")
	}
	return clean, nil
}

// LoadDepFiles 读取脚本全部依赖（内容存储于 Postgres bytea）并展开归档（zip/whl/tar.gz），
// 返回 bundle 文件列表。
func LoadDepFiles(deps []DepMeta) ([]DepFile, error) {
	var files []DepFile
	var total int64
	for _, d := range deps {
		data, err := GetDepContent(d.ID)
		if err != nil {
			continue
		}
		lower := strings.ToLower(d.Name)
		expanded, err := ExpandArchive(lower, data)
		if err != nil {
			// 非归档文件或无法解压：按原始文件放入 bundle
			expanded = nil
		} else if len(expanded) > 0 {
			for _, f := range expanded {
				total += int64(len(f.Data))
				if total > MaxExpandedSize {
					return nil, fmt.Errorf("依赖 %s 展开后超过大小限制", d.Name)
				}
			}
			files = append(files, expanded...)
			continue
		}
		name := d.Name
		if name == "" {
			name = "dependency"
		}
		safe, err := safeRelPath(name)
		if err != nil {
			safe = SanitizeName(name)
		}
		total += int64(len(data))
		if total > MaxExpandedSize {
			return nil, fmt.Errorf("依赖包总大小超过限制")
		}
		files = append(files, DepFile{Name: safe, Data: data})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, nil
}

// ExpandArchive 按扩展名将归档内容展开为文件列表。
func ExpandArchive(name string, data []byte) ([]DepFile, error) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".zip"), strings.HasSuffix(lower, ".whl"):
		return expandZip(data)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"), strings.HasSuffix(lower, ".tar"):
		return expandTar(data)
	}
	return nil, fmt.Errorf("not an archive")
}

func expandZip(data []byte) ([]DepFile, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var files []DepFile
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name, err := safeRelPath(f.Name)
		if err != nil {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		buf, err := io.ReadAll(io.LimitReader(rc, MaxExpandedSize))
		rc.Close()
		if err != nil {
			return nil, err
		}
		total += int64(len(buf))
		if total > MaxExpandedSize {
			return nil, fmt.Errorf("zip expanded size limit exceeded")
		}
		files = append(files, DepFile{Name: name, Data: buf})
	}
	return files, nil
}

func expandTar(data []byte) ([]DepFile, error) {
	var reader io.Reader = bytes.NewReader(data)
	if gr, err := gzip.NewReader(bytes.NewReader(data)); err == nil {
		defer gr.Close()
		reader = gr
	}
	tr := tar.NewReader(reader)
	var files []DepFile
	var total int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name, err := safeRelPath(hdr.Name)
		if err != nil {
			continue
		}
		buf, err := io.ReadAll(io.LimitReader(tr, MaxExpandedSize))
		if err != nil {
			return nil, err
		}
		total += int64(len(buf))
		if total > MaxExpandedSize {
			return nil, fmt.Errorf("tar expanded size limit exceeded")
		}
		files = append(files, DepFile{Name: name, Data: buf})
	}
	return files, nil
}

// MainScriptNameFor 按脚本类型返回 bundle 内主脚本文件名。
func MainScriptNameFor(scriptType string) string {
	switch scriptType {
	case "shell", "sh", "bash":
		return "main.sh"
	case "python", "py":
		return "main.py"
	case "powershell", "ps1":
		return "main.ps1"
	case "bat", "cmd":
		return "main.bat"
	}
	return "main.py"
}

// BuildTarGz 将「主脚本 + 依赖文件」打包成 tar.gz，返回 gzip 数据与 base64 字符串。
func BuildTarGz(mainName, mainContent string, deps []DepFile) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	seen := map[string]bool{}
	writeFile := func(name string, data []byte, mode int64) error {
		if seen[name] {
			return nil
		}
		seen[name] = true
		hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(data)), Typeflag: tar.TypeReg, Format: tar.FormatGNU}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	mode := int64(0644)
	switch mainName {
	case "main.sh":
		mode = 0755
	}
	if err := writeFile(mainName, []byte(mainContent), mode); err != nil {
		return nil, err
	}
	for _, f := range deps {
		if f.Name == mainName {
			continue
		}
		if err := writeFile(f.Name, f.Data, 0644); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(buf.Bytes()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return gz.Bytes(), nil
}

// AgentFilePayload 将依赖列表转换为 Agent HTTP 协议中的 files 字段（base64）。
func AgentFilePayload(deps []DepFile) []map[string]string {
	if len(deps) == 0 {
		return nil
	}
	out := make([]map[string]string, 0, len(deps))
	for _, f := range deps {
		out = append(out, map[string]string{
			"name":      f.Name,
			"data_base": base64.StdEncoding.EncodeToString(f.Data),
		})
	}
	return out
}

// WriteBundleToDir 将「主脚本 + 依赖」写入本地目录（本地执行 / 调试使用）。
func WriteBundleToDir(dir, mainName, mainContent string, deps []DepFile) (string, error) {
	scriptPath := filepath.Join(dir, mainName)
	if err := os.WriteFile(scriptPath, []byte(mainContent), 0755); err != nil {
		return "", err
	}
	for _, f := range deps {
		if f.Name == mainName {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(full, filepath.Clean(dir)+string(os.PathSeparator)) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return "", err
		}
		if err := os.WriteFile(full, f.Data, 0644); err != nil {
			return "", err
		}
	}
	return scriptPath, nil
}

// WithPythonPath 将 dir 前置到 PYTHONPATH，确保脚本可引用同目录依赖。
func WithPythonPath(env []string, dir string) []string {
	for i, kv := range env {
		if strings.HasPrefix(kv, "PYTHONPATH=") {
			cur := strings.TrimPrefix(kv, "PYTHONPATH=")
			if cur == "" {
				env[i] = "PYTHONPATH=" + dir
			} else {
				env[i] = "PYTHONPATH=" + dir + string(os.PathListSeparator) + cur
			}
			return env
		}
	}
	return append(env, "PYTHONPATH="+dir)
}
