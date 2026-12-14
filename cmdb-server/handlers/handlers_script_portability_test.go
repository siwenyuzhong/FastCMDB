package handlers

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// TestScriptPortabilityZipRoundTrip 构造一个与导出格式一致的 zip，验证导入侧能解析清单、
// 读取脚本与依赖内容，并校验版本/缺失文件/无工具等边界。
func TestScriptPortabilityZipRoundTrip(t *testing.T) {
	manifest := scriptPortabilityManifest{
		Version:    scriptPortabilityVersion,
		ExportedAt: "2026-12-12T00:00:00Z",
		Tools: []scriptPortabilityTool{{
			Name:         "采集工具",
			Type:         "python",
			Description:  "demo",
			Category:     "工具",
			InputParams:  `[{"name":"host"}]`,
			OutputParams: `[{"name":"ip"}]`,
			ScriptFile:   "tools/0001/main.py",
			Deps: []scriptPortabilityDepMeta{{
				Name: "helper.py", Size: 17, File: "tools/0001/deps/01_helper.py",
			}},
		}},
	}
	mb, _ := json.Marshal(manifest)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("manifest.json")
	w.Write(mb)
	w, _ = zw.Create("tools/0001/main.py")
	w.Write([]byte("print('hello')"))
	w, _ = zw.Create("tools/0001/deps/01_helper.py")
	w.Write([]byte("def helper(): pass\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	bundle, err := parseScriptPortabilityZip(buf.Bytes())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	tool := bundle.Manifest.Tools[0]
	if tool.Name != "采集工具" || tool.InputParams != `[{"name":"host"}]` || tool.OutputParams != `[{"name":"ip"}]` {
		t.Fatalf("参数未保留: %+v", tool)
	}
	script, err := bundle.read(tool.ScriptFile)
	if err != nil || string(script) != "print('hello')" {
		t.Fatalf("读取脚本失败: %q %v", script, err)
	}
	dep, err := bundle.read(tool.Deps[0].File)
	if err != nil || string(dep) != "def helper(): pass\n" {
		t.Fatalf("读取依赖失败: %q %v", dep, err)
	}
}

func TestParseScriptPortabilityZipErrors(t *testing.T) {
	makeZip := func(entries map[string]string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range entries {
			w, _ := zw.Create(name)
			w.Write([]byte(content))
		}
		zw.Close()
		return buf.Bytes()
	}
	manifest := `{"version":"1","tools":[{"name":"x","script_file":"tools/0001/main.py"}]}`

	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"not zip", []byte("not a zip"), "无效的 zip"},
		{"missing manifest", makeZip(map[string]string{"a.txt": "x"}), "缺少 manifest.json"},
		{"bad json", makeZip(map[string]string{"manifest.json": "{bad"}), "清单格式错误"},
		{"bad version", makeZip(map[string]string{"manifest.json": `{"version":"9","tools":[{}]}`}), "不支持的导出包版本"},
		{"no tools", makeZip(map[string]string{"manifest.json": `{"version":"1","tools":[]}`}), "没有工具"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseScriptPortabilityZip(tc.data)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}

	// 清单有效但脚本文件缺失：解析应成功，读取时报错。
	b, err := parseScriptPortabilityZip(makeZip(map[string]string{"manifest.json": manifest}))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := b.read("tools/0001/main.py"); err == nil {
		t.Fatal("expected missing file error")
	}
}
