package handlers

// Agent 安装包（预编译二进制）多实例共享存储层。
//
// 背景：cmdb-server 多节点 + nginx 负载均衡时，若把上传的安装包落在各节点本地盘，
// 则“上传 / 查看 / 下载”可能命中不同节点导致取不到文件。这里统一把二进制与版本
// 存到 Postgres（bytea + agent_meta），任意节点读写同一份数据，天然一致。

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	agentLatestVersionKey = "latest_version"
	agentMaxBinaryBytes   = 512 << 20 // 单个二进制上限 512MB，防御异常大文件入库
)

// agentBinaryInfo 描述某个平台已入库的二进制元信息（不含内容）。
type agentBinaryInfo struct {
	OS         string
	Arch       string
	Version    string
	Size       int64
	UploadedBy string
	UploadedAt time.Time
}

// agentLatestVersion 读取全局最新版本号（agent_meta.latest_version）。
// 若 DB 中缺失则回退读取本地 VERSION 文件并回填，最终兜底 1.0.0。
func agentLatestVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var v string
	err := DB.QueryRowContext(ctx,
		`SELECT value FROM agent_meta WHERE key = $1`, agentLatestVersionKey).Scan(&v)
	if err == nil {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	// 回退：旧部署的本地 VERSION 文件，读到后回填 DB，保证一次性平滑迁移
	if fv := readLegacyVersionFile(); fv != "" {
		_ = agentSetLatestVersion(fv)
		return fv
	}
	return "1.0.0"
}

// readLegacyVersionFile 读取 CMDB_AGENT_DIR/VERSION（仅用于向后兼容迁移）。
func readLegacyVersionFile() string {
	dir := strings.TrimSpace(os.Getenv("CMDB_AGENT_DIR"))
	if dir == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, "VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// agentSetLatestVersion 以事务级 advisory lock 串行化更新，避免多节点并发覆盖。
func agentSetLatestVersion(version string) error {
	version = strings.TrimSpace(version)
	if version == "" {
		return fmt.Errorf("version is empty")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var locked bool
	if err := tx.QueryRowContext(ctx,
		`SELECT pg_try_advisory_xact_lock(hashtext('agent_meta_latest_version')::bigint)`).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return fmt.Errorf("其他节点正在更新版本，请稍后重试")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_meta(key, value, updated_at) VALUES($1, $2, NOW())
		ON CONFLICT(key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`,
		agentLatestVersionKey, version); err != nil {
		return err
	}
	return tx.Commit()
}

// agentBinaryPut 写入/覆盖某平台二进制。
func agentBinaryPut(ctx context.Context, targetOS, targetArch, version string, content []byte, uploadedBy string) error {
	if len(content) == 0 {
		return fmt.Errorf("empty binary content")
	}
	if len(content) > agentMaxBinaryBytes {
		return fmt.Errorf("二进制过大（%d bytes），超过上限", len(content))
	}
	_, err := DB.ExecContext(ctx, `
		INSERT INTO agent_binaries(os, arch, version, content, size, uploaded_by, uploaded_at)
		VALUES($1,$2,$3,$4,$5,$6,NOW())
		ON CONFLICT(os, arch) DO UPDATE SET
			version = EXCLUDED.version,
			content = EXCLUDED.content,
			size = EXCLUDED.size,
			uploaded_by = EXCLUDED.uploaded_by,
			uploaded_at = EXCLUDED.uploaded_at`,
		targetOS, targetArch, version, content, int64(len(content)), uploadedBy)
	return err
}

// agentBinaryMeta 查询某平台二进制的版本与大小（不加载内容），用于下载前的新鲜度判断。
func agentBinaryMeta(ctx context.Context, targetOS, targetArch string) (info agentBinaryInfo, exists bool, err error) {
	err = DB.QueryRowContext(ctx, `
		SELECT version, size, uploaded_by, uploaded_at
		FROM agent_binaries WHERE os = $1 AND arch = $2`,
		targetOS, targetArch).Scan(&info.Version, &info.Size, &info.UploadedBy, &info.UploadedAt)
	if err == sql.ErrNoRows {
		return info, false, nil
	}
	if err != nil {
		return info, false, err
	}
	info.OS, info.Arch = targetOS, targetArch
	return info, true, nil
}

// agentBinaryLoad 读取某平台二进制的完整内容。
func agentBinaryLoad(ctx context.Context, targetOS, targetArch string) (content []byte, version string, err error) {
	err = DB.QueryRowContext(ctx, `
		SELECT content, version FROM agent_binaries WHERE os = $1 AND arch = $2`,
		targetOS, targetArch).Scan(&content, &version)
	if err == sql.ErrNoRows {
		return nil, "", sql.ErrNoRows
	}
	return content, version, err
}

// agentBinaryList 列出所有已入库二进制（不含内容），用于分发状态查看。
func agentBinaryList(ctx context.Context) ([]agentBinaryInfo, error) {
	rows, err := DB.QueryContext(ctx, `
		SELECT os, arch, version, size, uploaded_by, uploaded_at
		FROM agent_binaries ORDER BY os, arch`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []agentBinaryInfo
	for rows.Next() {
		var b agentBinaryInfo
		if err := rows.Scan(&b.OS, &b.Arch, &b.Version, &b.Size, &b.UploadedBy, &b.UploadedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// agentBinaryDelete 删除某平台已入库的二进制产物。返回被删除记录数（0 表示不存在）。
func agentBinaryDelete(ctx context.Context, targetOS, targetArch string) (int64, error) {
	res, err := DB.ExecContext(ctx, `DELETE FROM agent_binaries WHERE os = $1 AND arch = $2`, targetOS, targetArch)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SeedAgentBinaries 一次性把旧部署残留在本地 CMDB_AGENT_DIR 下的二进制导入 DB，
// 仅在 agent_binaries 为空且本地存在 cmdb-agent-* 文件时执行，避免多节点首次切换丢数据。
func SeedAgentBinaries() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var cnt int
	if err := DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_binaries`).Scan(&cnt); err != nil {
		return
	}
	if cnt > 0 {
		return // 已经在使用 DB 存储
	}
	dir := strings.TrimSpace(os.Getenv("CMDB_AGENT_DIR"))
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	latest := agentLatestVersion()
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "cmdb-agent-") || strings.HasSuffix(e.Name(), ".version") {
			continue
		}
		name := strings.TrimPrefix(e.Name(), "cmdb-agent-")
		name = strings.TrimSuffix(name, ".exe")
		parts := strings.SplitN(name, "-", 2)
		if len(parts) != 2 {
			continue
		}
		targetOS, targetArch := parts[0], parts[1]
		if _, _, ok := normalizeAgentPlatform(targetOS, targetArch); !ok {
			continue
		}
		content, rerr := os.ReadFile(filepath.Join(dir, e.Name()))
		if rerr != nil || len(content) == 0 {
			continue
		}
		ver := latest
		if vd, verr := os.ReadFile(filepath.Join(dir, e.Name()+".version")); verr == nil {
			if s := strings.TrimSpace(string(vd)); s != "" {
				ver = s
			}
		}
		if perr := agentBinaryPut(ctx, targetOS, targetArch, ver, content, "migration"); perr == nil {
			fmt.Printf("[agent-binstore] seeded local binary into DB: %s/%s (%d bytes)\n", targetOS, targetArch, len(content))
		}
	}
}
