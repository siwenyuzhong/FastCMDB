package handlers

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildFutureWrapper 复刻 RunPythonScript 里 wrapper 的拼接方式，
// 用于端到端验证 hoistFutureImports 在各种脚本开头写法下都能拼出合法且语义正确的 Python。
func buildFutureWrapper(code string) string {
	futurePrefix, body := hoistFutureImports(code)
	return fmt.Sprintf(`%simport json, sys, os
context = json.loads("{}")
%s
try:
	result
except NameError:
	result = None
print("__RESULT__" + json.dumps(result))
`, futurePrefix, body)
}

// pyCheck 用 python3 校验语法。
// 必须走 py_compile：ast.parse 只建 AST，不校验 __future__ import 的位置，会漏判。
func pyCheck(t *testing.T, code string) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "task_py_probe.py")
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		return code, err
	}
	out, err := exec.Command("python3", "-B", "-c",
		"import sys,py_compile; py_compile.compile(sys.argv[1], doraise=True)", path).CombinedOutput()
	if err != nil {
		return code, fmt.Errorf("%s", firstPyError(string(out)))
	}
	return code, nil
}

func firstPyError(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "SyntaxError") || strings.HasPrefix(line, "NameError") {
			return line
		}
	}
	return strings.TrimSpace(s)
}

// requirePython3 这些用例要 shell 出去做真·语法校验，构建机没装 python3 时跳过而非报错。
func requirePython3(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("未找到 python3，跳过 wrapper 语法校验")
	}
}

func TestHoistFutureImports_WrapperValidity(t *testing.T) {
	requirePython3(t)
	cases := []struct {
		name string
		code string
	}{
		{"future 直接开头", "from __future__ import annotations\nimport os\nresult = 1\n"},
		{"shebang + 空行 + future", "#!/usr/bin/env python3\n\nfrom __future__ import annotations\nimport os\nresult = 1\n"},
		{"单行 docstring + 注释 + future", "\"\"\"模块说明\"\"\"\n# comment\nfrom __future__ import annotations\nimport os\nresult = 1\n"},
		{"单引号 docstring", "'''doc'''\nfrom __future__ import annotations\nresult = 1\n"},
		{"空 docstring", "\"\"\"\n\"\"\"\nfrom __future__ import annotations\nresult = 1\n"},
		{"多行 docstring + future", "\"\"\"第一行\n第二行\n\"\"\"\nfrom __future__ import annotations\nimport os\nresult = 1\n"},
		{"多行 docstring 内有 # 和 import", "\"\"\"说明\n# 这行是注释文本\nimport os 也被吞在 docstring 里\n\"\"\"\nfrom __future__ import annotations\nresult = 1\n"},
		{"连续多条 future", "from __future__ import annotations\nfrom __future__ import division\nimport os\nresult = 1\n"},
		{"括号多行 future", "from __future__ import (\n    annotations,\n    division,\n)\nimport os\nresult = 1\n"},
		{"括号 future 闭合与语句同行", "from __future__ import (\n    annotations) ; import os\nresult = 1\n"},
		{"无空格括号 future", "from __future__ import(\n    annotations,\n)\nimport os\nresult = 1\n"},
		{"反斜杠续行 future", "from __future__ import \\\n    annotations\nimport os\nresult = 1\n"},
		{"带 BOM 的 future", "\ufefffrom __future__ import annotations\nimport os\nresult = 1\n"},
		{"BOM + 注释 + future", "\ufeff#!/usr/bin/env python3\nfrom __future__ import annotations\nresult = 1\n"},
		{"BOM 无 future", "\ufeffimport os\nresult = 1\n"},
		{"CRLF 行尾", "from __future__ import annotations\r\nimport os\r\nresult = 1\r\n"},
		{"CRLF 多行 docstring", "\"\"\"第一行\r\n第二行\r\n\"\"\"\r\nfrom __future__ import annotations\r\nresult = 1\r\n"},
		{"无 future 只有 docstring", "\"\"\"doc\"\"\"\nimport os\nresult = 1\n"},
		{"无 future 多行 docstring", "\"\"\"第一行\n第二行\n\"\"\"\nimport os\nresult = 1\n"},
		{"纯注释开头无 future", "# a\n# b\nimport os\nresult = 1\n"},
		{"空脚本", ""},
		{"只有 future 没有后续", "from __future__ import annotations\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wrapper, err := pyCheck(t, buildFutureWrapper(tc.code))
			if err != nil {
				t.Fatalf("wrapper 语法非法: %v\n--- wrapper 前 6 行 ---\n%s", err, headLines(wrapper, 6))
			}
		})
	}
}

// TestHoistFutureImports_ContextReachable 校验 hoist 之后 wrapper 注入的 context 仍真的能执行到。
// 多行 docstring 这类场景能编译通过却把 import/context 吞成 docstring 文本，
// 属于静默失效（表现为读不到任务入参），光看语法检查发现不了，必须跑起来验。
func TestHoistFutureImports_ContextReachable(t *testing.T) {
	requirePython3(t)
	cases := []struct {
		name string
		code string
	}{
		{"future 直接开头", "from __future__ import annotations\nresult = list(context)\n"},
		{"单行 docstring", "\"\"\"doc\"\"\"\nfrom __future__ import annotations\nresult = list(context)\n"},
		{"多行 docstring", "\"\"\"第一行\n第二行\n\"\"\"\nfrom __future__ import annotations\nresult = list(context)\n"},
		{"括号多行 future", "from __future__ import (\n    annotations,\n)\nresult = list(context)\n"},
		{"带 BOM", "\ufefffrom __future__ import annotations\nresult = list(context)\n"},
		{"无 future 多行 docstring", "\"\"\"第一行\n第二行\n\"\"\"\nresult = list(context)\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			futurePrefix, body := hoistFutureImports(tc.code)
			wrapper := futurePrefix + "import json, sys, os\ncontext = json.loads('{\"ip\": \"10.0.0.1\"}')\n" + body +
				"\ntry:\n\tresult\nexcept NameError:\n\tresult = None\nprint('__RESULT__' + json.dumps(result))\n"

			path := filepath.Join(t.TempDir(), "task_py_probe.py")
			if err := os.WriteFile(path, []byte(wrapper), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("python3", "-B", path).CombinedOutput()
			got := strings.TrimSpace(string(out))
			if err != nil || !strings.Contains(got, "__RESULT__[\"ip\"]") {
				t.Errorf("context 未被正确注入: err=%v 输出=%s", err, firstPyError(got))
			}
		})
	}
}

// TestHoistFutureImports_BodyKeepsStatements 确认 hoist 只搬走开头那几行，
// 脚本自己的语句一行都没被吃掉、也没重复。
func TestHoistFutureImports_BodyKeepsStatements(t *testing.T) {
	code := "\"\"\"第一行\n第二行\n\"\"\"\nfrom __future__ import annotations\nimport logging\nresult = 1\n"
	prefix, body := hoistFutureImports(code)

	if !strings.Contains(prefix, "from __future__ import annotations") {
		t.Errorf("prefix 未包含 future import: %q", prefix)
	}
	if strings.Contains(prefix, "import logging") {
		t.Errorf("prefix 多吃了脚本语句: %q", prefix)
	}
	if body != "import logging\nresult = 1\n" {
		t.Errorf("body = %q, want 剩下的脚本语句", body)
	}
	if strings.Contains(body, "import json") {
		t.Errorf("body 不应混入 wrapper 内容: %q", body)
	}
}

func headLines(s string, n int) string {
	var out string
	for i, line := range strings.Split(s, "\n") {
		if i >= n {
			break
		}
		out += fmt.Sprintf("%d: %q\n", i+1, line)
	}
	return out
}
