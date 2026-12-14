package handlers

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGetAgentDirEnvOverride(t *testing.T) {
	t.Setenv("CMDB_AGENT_DIR", "/opt/agent-dist")
	if got := getAgentDir(); got != "/opt/agent-dist" {
		t.Fatalf("expected env override, got %q", got)
	}
}

func TestHasAgentAssets(t *testing.T) {
	dir := t.TempDir()
	if hasAgentAssets(dir) {
		t.Fatal("empty dir should not be treated as agent dir")
	}
	if err := os.WriteFile(filepath.Join(dir, "VERSION"), []byte("1.0.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !hasAgentAssets(dir) {
		t.Fatal("dir with VERSION should be treated as agent dir")
	}
}

func TestBuildAgentEnv(t *testing.T) {
	dir := t.TempDir()
	env := buildAgentEnv(dir)
	joined := strings.Join(env, "\n")
	if _, ok := os.LookupEnv("GOCACHE"); !ok && !strings.Contains(joined, "GOCACHE=") {
		t.Fatal("expected GOCACHE fallback when unset")
	}
}

func TestBuildAgentBinaryOnlineCompile(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go toolchain")
	}
	if DB == nil {
		t.Skip("no database configured; buildAgentBinary 需要 DB 存储编译产物")
	}
	src := filepath.Join(getRepoModuleAgentDir(t))
	agentDir := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum", "embed.go"} {
		copyTestFile(t, filepath.Join(src, name), filepath.Join(agentDir, name))
	}
	for _, d := range []string{"cmd", "internal", "vendor", "scripts", "configs"} {
		copyTestTree(t, filepath.Join(src, d), filepath.Join(agentDir, d))
	}
	t.Setenv("CMDB_AGENT_DIR", agentDir)

	targetOS, targetArch := runtime.GOOS, runtime.GOARCH
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/agents/download", nil)
	buildAgentBinary(w, r, targetOS, targetArch, "9.9.9-test")
	if w.Result().StatusCode != 200 {
		t.Fatalf("build failed: %s", w.Body.String())
	}
	// 编译产物应已写入 DB（多节点共享），而非依赖本地文件
	info, exists, err := agentBinaryMeta(t.Context(), targetOS, targetArch)
	if err != nil || !exists {
		t.Fatalf("binary not stored in db: exists=%v err=%v", exists, err)
	}
	if info.Version != "9.9.9-test" {
		t.Fatalf("bad version stamp: %q", info.Version)
	}
}

func getRepoModuleAgentDir(t *testing.T) string {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(wd, "..", "agent")
	if _, err := os.Stat(filepath.Join(dir, "cmd", "agent")); err != nil {
		t.Skip("agent 源码目录不存在（非迁移后布局）")
	}
	return dir
}

func copyTestFile(t *testing.T, src, dst string) {
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func copyTestTree(t *testing.T, src, dst string) {
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dst, 0755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			copyTestTree(t, s, d)
			continue
		}
		copyTestFile(t, s, d)
	}
}
