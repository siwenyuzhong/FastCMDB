package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseAboutChangelog(t *testing.T) {
	md := "# 后端更新日志\n\n引导说明，应被忽略。\n\n## 1.1.0 (2026-12-18)\n- 功能A\n- 功能B\n\n## v1.0.0 (2026-11-01)\n* 首发\n普通行也应保留\n"
	entries := parseAboutChangelog(md)
	if len(entries) != 2 {
		t.Fatalf("expect 2 entries, got %d", len(entries))
	}
	top := entries[0]
	if top.Version != "1.1.0" || top.Date != "2026-12-18" || len(top.Notes) != 2 {
		t.Fatalf("unexpected top entry: %+v", top)
	}
	if top.Notes[0] != "功能A" {
		t.Fatalf("unexpected note: %q", top.Notes[0])
	}
	second := entries[1]
	if second.Version != "1.0.0" || second.Date != "2026-11-01" {
		t.Fatalf("unexpected second entry: %+v", second)
	}
	if len(second.Notes) != 2 || second.Notes[1] != "普通行也应保留" {
		t.Fatalf("unexpected second notes: %+v", second.Notes)
	}
}

func TestGetSystemAbout(t *testing.T) {
	// 处理器按「相对进程工作目录」定位 VERSION/CHANGELOG.md（与配置文件同一约定），
	// 测试进程默认在 handlers/ 包目录下，这里切到 cmdb-server 根目录读取真实文件。
	t.Chdir("..")

	rec := httptest.NewRecorder()
	GetSystemAbout(rec, httptest.NewRequest(http.MethodGet, "/api/system/about", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	var resp struct {
		Version string              `json:"version"`
		Changes []AboutVersionEntry `json:"changes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Version == "" || resp.Version == "未知" {
		t.Fatalf("version should be read from VERSION file, got %q", resp.Version)
	}
	if len(resp.Changes) == 0 {
		t.Fatal("changes should be parsed from CHANGELOG.md")
	}
	if resp.Changes[0].Version != resp.Version {
		t.Fatalf("changelog head %q should match VERSION %q", resp.Changes[0].Version, resp.Version)
	}
}
