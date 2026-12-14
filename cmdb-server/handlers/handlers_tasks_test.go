package handlers

import (
	"strings"
	"testing"
)

func TestHoistFutureImports(t *testing.T) {
	tests := []struct {
		name       string
		code       string
		wantPrefix string
		wantBody   string
	}{
		{
			name:       "future at top",
			code:       "from __future__ import annotations\nimport logging\nresult = 1\n",
			wantPrefix: "from __future__ import annotations\n",
			wantBody:   "import logging\nresult = 1\n",
		},
		{
			name:       "future after comment",
			code:       "#!/usr/bin/env python3\nfrom __future__ import annotations\nresult = 1\n",
			wantPrefix: "#!/usr/bin/env python3\nfrom __future__ import annotations\n",
			wantBody:   "result = 1\n",
		},
		{
			name:       "future after docstring",
			code:       "\"\"\"doc\"\"\"\nfrom __future__ import annotations\nresult = 1\n",
			wantPrefix: "\"\"\"doc\"\"\"\nfrom __future__ import annotations\n",
			wantBody:   "result = 1\n",
		},
		{
			name:       "no future",
			code:       "import logging\nresult = 1\n",
			wantPrefix: "",
			wantBody:   "import logging\nresult = 1\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prefix, body := hoistFutureImports(tc.code)
			if prefix != tc.wantPrefix {
				t.Errorf("prefix = %q, want %q", prefix, tc.wantPrefix)
			}
			if body != tc.wantBody {
				t.Errorf("body = %q, want %q", body, tc.wantBody)
			}
		})
	}
}

func TestHoistFutureImports_WrapperOrder(t *testing.T) {
	code := "from __future__ import annotations\nimport logging\nresult = 1\n"
	prefix, body := hoistFutureImports(code)
	wrapper := prefix + "import json\n" + body
	lines := strings.Split(wrapper, "\n")
	if !strings.HasPrefix(lines[0], "from __future__ import ") {
		t.Fatalf("first line = %q, want __future__ import", lines[0])
	}
}
