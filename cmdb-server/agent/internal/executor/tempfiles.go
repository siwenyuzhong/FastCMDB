package executor

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 任务临时文件的统一去处：每次执行独占一个临时目录（0700，仅 Agent 运行用户可访问），
// 正常路径下执行结束即删除；Agent 被强杀、机器重启等异常退出留下的残骸，
// 由进程启动时调用的 CleanupStaleTaskDirs 兜底清扫。

const (
	// taskDirPrefix 本版本 Agent 的任务临时目录前缀。
	taskDirPrefix = "cmdb-agent-task-"

	// staleAge 超过该时长仍未被回收的临时目录视为残骸（正常执行远短于此）。
	staleAge = time.Hour
)

// legacyPatterns 历史版本遗留物的命名：
//   - agent_task_*.{py,sh,ps1,bat}：无依赖脚本直接写在 TempDir 且从不删除（含入参明文，风险最高）
//   - agent_bundle_*：带三方依赖的临时目录，异常退出时残留
var legacyPatterns = []string{
	"agent_task_*.py", "agent_task_*.sh", "agent_task_*.ps1", "agent_task_*.bat",
	"agent_bundle_*",
}

// taskTempDir 创建本次执行独占的临时目录。
func taskTempDir() (string, error) {
	return os.MkdirTemp("", taskDirPrefix+"*")
}

// removeDirOnce 生成幂等的目录清理函数：可被 defer 与错误分支重复调用而不会二次删除。
func removeDirOnce(dir string) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			if err := os.RemoveAll(dir); err != nil {
				slog.Warn("remove task dir failed", "dir", dir, "error", err)
			}
		})
	}
}

// CleanupStaleTaskDirs 启动时清扫异常退出遗留的任务临时目录，返回清理条数。
// 只在目录存在且修改时间超过 staleAge 时删除，避免误伤同机另一枚正在运行的 Agent。
func CleanupStaleTaskDirs() int {
	tmp := os.TempDir()
	seen := map[string]bool{}
	removed := 0

	var candidates []string
	if matches, err := filepath.Glob(filepath.Join(tmp, taskDirPrefix+"*")); err == nil {
		candidates = append(candidates, matches...)
	}
	for _, pat := range legacyPatterns {
		matches, err := filepath.Glob(filepath.Join(tmp, pat))
		if err != nil {
			continue
		}
		candidates = append(candidates, matches...)
	}

	cutoff := time.Now().Add(-staleAge)
	for _, p := range candidates {
		clean := filepath.Clean(p)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		// 只删自己的命名空间，且必须真的位于临时目录下
		if filepath.Dir(clean) != filepath.Clean(tmp) {
			continue
		}
		fi, err := os.Stat(clean)
		if err != nil || fi.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(clean); err != nil {
			slog.Warn("cleanup stale task dir failed", "path", clean, "error", err)
			continue
		}
		removed++
	}
	if removed > 0 {
		slog.Info("cleaned stale task temp dirs", "count", removed, "dir", tmp)
	}
	return removed
}
