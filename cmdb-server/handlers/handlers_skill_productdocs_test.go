package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

// ServeDocUpload 只接受简单文件名，杜绝 ../../etc/passwd 这类穿越读取 uploads 之外的文件。
func TestServeDocUploadRejectsTraversal(t *testing.T) {
	cases := []string{
		"..%2F..%2Fetc%2Fpasswd",
		"../main.go",
		"..",
		"a/../../b",
	}
	for _, name := range cases {
		req := httptest.NewRequest(http.MethodGet, "/product-docs/uploads/x", nil)
		req = mux.SetURLVars(req, map[string]string{"filename": name})
		rec := httptest.NewRecorder()
		ServeDocUpload(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("filename %q: 期望 404，实际 %d", name, rec.Code)
		}
	}
}
