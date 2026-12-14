package executor

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// listTaskTempArtifacts 返回临时目录里属于 Agent 任务痕迹的条目（本版本 + 历史版本命名）。
func listTaskTempArtifacts(t *testing.T) []string {
	t.Helper()
	tmp := os.TempDir()
	pats := append([]string{taskDirPrefix + "*"}, legacyPatterns...)
	var out []string
	for _, p := range pats {
		matches, err := filepath.Glob(filepath.Join(tmp, p))
		if err != nil {
			t.Fatalf("glob %s: %v", p, err)
		}
		out = append(out, matches...)
	}
	return out
}

// TestPlainExecRemovesScript 无依赖执行结束后不得在临时目录留下脚本文件。
// 旧实现写 /tmp/agent_task_*.py 后从不删除：脚本正文与内联入参明文长期残留，是本次修复的主问题。
func TestPlainExecRemovesScript(t *testing.T) {
	e := newTestExecutor()
	before := len(listTaskTempArtifacts(t))

	resp, err := e.Execute(context.Background(), &ExecRequest{
		TaskID:     "cleanup-1",
		ScriptType: "shell",
		Content:    "echo hello",
		Timeout:    30,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if resp.Status != "completed" || !strings.Contains(resp.Stdout, "hello") {
		t.Fatalf("执行结果异常: %+v", resp)
	}

	after := listTaskTempArtifacts(t)
	if len(after) > before {
		t.Fatalf("执行后临时目录出现残留: %v", after)
	}
}

// TestFailedExecRemovesScript 脚本报错退出同样要清理。
func TestFailedExecRemovesScript(t *testing.T) {
	e := newTestExecutor()
	before := len(listTaskTempArtifacts(t))

	if _, err := e.Execute(context.Background(), &ExecRequest{
		TaskID:     "cleanup-2",
		ScriptType: "shell",
		Content:    "echo boom >&2; exit 3",
		Timeout:    30,
	}); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if after := listTaskTempArtifacts(t); len(after) > before {
		t.Fatalf("失败执行后仍有残留: %v", after)
	}
}

// TestParamsViaEnvAndNotInlined 入参通过环境变量可见（K 与 PARAM_K 两种写法），
// 且不再被拼进脚本正文——避免带引号/特殊字符的值破坏脚本语法，也避免明文落盘。
func TestParamsViaEnvAndNotInlined(t *testing.T) {
	e := newTestExecutor()
	secret := `p@ss'word "with" $vars`

	resp, err := e.Execute(context.Background(), &ExecRequest{
		TaskID:     "env-1",
		ScriptType: "shell",
		// $0 即脚本自身路径：用它确认文件里没有 export 前导行
		Content: `printf 'A=%s\nB=%s\nPRE=%s\n' "$TOKEN" "$PARAM_TOKEN" "$(grep -c '^export' "$0" || true)"`,
		Params:  map[string]string{"TOKEN": secret},
		Timeout: 30,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	want := "A=" + secret + "\nB=" + secret + "\nPRE=0\n"
	got := strings.ReplaceAll(resp.Stdout, "\r\n", "\n")
	if got != want {
		t.Fatalf("输出不符预期:\n got=%q\nwant=%q", got, want)
	}
}

// TestBundleExecRemovesDir 带三方依赖的执行：依赖与脚本同目录可见，执行完目录整体删除。
func TestBundleExecRemovesDir(t *testing.T) {
	e := newTestExecutor()
	before := len(listTaskTempArtifacts(t))

	dep := base64.StdEncoding.EncodeToString([]byte("dep-content"))
	resp, err := e.Execute(context.Background(), &ExecRequest{
		TaskID:     "bundle-1",
		ScriptType: "shell",
		Content:    `cat pkg/data.txt`,
		Files:      []ExecFile{{Name: "pkg/data.txt", DataBase: dep}},
		Timeout:    30,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if resp.Status != "completed" || strings.TrimSpace(resp.Stdout) != "dep-content" {
		t.Fatalf("依赖不可读或结果异常: %+v", resp)
	}
	if after := listTaskTempArtifacts(t); len(after) > before {
		t.Fatalf("依赖执行后仍有残留: %v", after)
	}
}

// TestCleanupStaleTaskDirs 只回收超时残骸，不动刚创建的目录，也不碰无关文件。
func TestCleanupStaleTaskDirs(t *testing.T) {
	tmp := os.TempDir()

	stale := filepath.Join(tmp, taskDirPrefix+"stale-case")
	fresh := filepath.Join(tmp, taskDirPrefix+"fresh-case")
	legacy := filepath.Join(tmp, "agent_task_123.py")
	unrelated := filepath.Join(tmp, "agent_task_keepme.txt")
	for _, d := range []string{stale, fresh} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		defer os.RemoveAll(d)
	}
	for _, f := range []string{legacy, unrelated} {
		if err := os.WriteFile(f, []byte("x"), 0600); err != nil {
			t.Fatalf("write: %v", err)
		}
		defer os.Remove(f)
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, p := range []string{stale, legacy} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatalf("chtimes %s: %v", p, err)
		}
	}

	if n := CleanupStaleTaskDirs(); n < 2 {
		t.Fatalf("应至少清理 2 项残骸, got %d", n)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("超时目录应被清理")
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("历史遗留脚本应被清理")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("新创建的目录不应被误删")
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal("不匹配任何模式的文件不应被动")
	}
}

// TestRemoveDirOnceIsIdempotent 清理函数可被 defer 与错误分支重复调用。
func TestRemoveDirOnceIsIdempotent(t *testing.T) {
	dir, err := taskTempDir()
	if err != nil {
		t.Fatalf("taskTempDir: %v", err)
	}
	if filepath.Base(filepath.Dir(dir)) != filepath.Base(filepath.Clean(os.TempDir())) {
		t.Fatalf("任务目录应位于系统临时目录下: %s", dir)
	}
	cleanup := removeDirOnce(dir)
	cleanup()
	cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("目录应已被删除")
	}
}
