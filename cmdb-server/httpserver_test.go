package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadTimeoutForLongPath(t *testing.T) {
	cfg := DefaultServerTimeouts
	if got := readTimeoutFor("/api/model-instances?x=1", cfg); got != cfg.LongReadTimeout {
		t.Fatalf("大请求体接口应使用长读超时，得到 %v", got)
	}
	if got := readTimeoutFor("/api/hosts", cfg); got != cfg.ReadTimeout {
		t.Fatalf("普通接口应使用默认读超时，得到 %v", got)
	}
}

func TestNewHTTPServerTimeouts(t *testing.T) {
	var gotPath string
	srv := newHTTPServer("127.0.0.1:0", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	if srv.ReadHeaderTimeout <= 0 {
		t.Fatal("ReadHeaderTimeout 必须为正")
	}
	if srv.IdleTimeout <= 0 {
		t.Fatal("IdleTimeout 必须为正")
	}
	if srv.ReadTimeout <= 0 || srv.ReadTimeout >= srv.IdleTimeout {
		t.Fatalf("ReadTimeout 必须为正且小于 IdleTimeout，得到 %v", srv.ReadTimeout)
	}
	// 长接口的读超时必须比默认值宽松，否则批量导入会被掐断
	if DefaultServerTimeouts.LongReadTimeout <= srv.ReadTimeout {
		t.Fatalf("LongReadTimeout %v 应大于 ReadTimeout %v", DefaultServerTimeouts.LongReadTimeout, srv.ReadTimeout)
	}

	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()
	resp, err := ts.Client().Get(ts.URL + "/api/hosts")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	resp.Body.Close()
	if gotPath != "/api/hosts" {
		t.Fatalf("处理器未被调用，path=%q", gotPath)
	}
}
