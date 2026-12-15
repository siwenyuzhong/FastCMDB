package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// cmdbClient 复用 CMDB 的登录与 RBAC：启动时用服务账号换取 Bearer Token，
// 401 时自动重新登录并重试一次。Token 只在内存中，不落盘。
type cmdbClient struct {
	cfg    Config
	http   *http.Client
	mu     sync.Mutex
	token  string
	expiry time.Time
	logf   *os.File
}

func newCMDBClient(cfg Config) (*cmdbClient, error) {
	c := &cmdbClient{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
	if cfg.LogFile != "" {
		f, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return nil, fmt.Errorf("打开审计日志失败: %w", err)
		}
		c.logf = f
	}
	return c, nil
}

func (c *cmdbClient) audit(tool, detail string) {
	line := fmt.Sprintf("%s tool=%s %s\n", time.Now().Format(time.RFC3339), tool, detail)
	log.Print(strings.TrimSpace(line))
	if c.logf != nil {
		_, _ = c.logf.WriteString(line)
	}
}

// login 调用 /api/auth/login 换取 token。返回 token 与过期时间。
func (c *cmdbClient) login(ctx context.Context) (string, time.Time, error) {
	body, _ := json.Marshal(map[string]string{
		"username": c.cfg.User,
		"password": c.cfg.Password,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.apiURL("/auth/login"), bytes.NewReader(body))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("登录请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", time.Time{}, fmt.Errorf("登录失败 HTTP %d: %s", resp.StatusCode, truncate(string(raw), 500))
	}
	var result struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", time.Time{}, fmt.Errorf("解析登录响应失败: %w", err)
	}
	if result.Token == "" {
		return "", time.Time{}, fmt.Errorf("登录响应缺少 token")
	}
	expiry := time.Now().Add(5 * time.Minute) // 保守留余量，到点强制重登
	if t, err := time.Parse(time.RFC3339, result.ExpiresAt); err == nil && t.After(time.Now()) {
		expiry = t.Add(-5 * time.Minute)
	}
	return result.Token, expiry, nil
}

// currentToken 返回可用 token，过期或缺失则重新登录。
func (c *cmdbClient) currentToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expiry) {
		return c.token, nil
	}
	tok, exp, err := c.login(ctx)
	if err != nil {
		return "", err
	}
	c.token, c.expiry = tok, exp
	return tok, nil
}

// apiResult 是单次 API 调用的结果，body 为原始响应字节。
type apiResult struct {
	StatusCode int
	Body       []byte
}

// do 执行一次带认证的 API 调用；401 时刷新 token 重试一次。
func (c *cmdbClient) do(ctx context.Context, method, path string, query url.Values, body any) (apiResult, error) {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return apiResult{}, fmt.Errorf("编码请求体失败: %w", err)
		}
	}

	call := func(tok string) (apiResult, error) {
		u := c.cfg.apiURL(path)
		if len(query) > 0 {
			u += "?" + query.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(payload))
		if err != nil {
			return apiResult{}, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("x-auth-token", tok)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return apiResult{}, fmt.Errorf("请求 CMDB 失败: %w", err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return apiResult{}, fmt.Errorf("读取响应失败: %w", err)
		}
		return apiResult{StatusCode: resp.StatusCode, Body: raw}, nil
	}

	tok, err := c.currentToken(ctx)
	if err != nil {
		return apiResult{}, err
	}
	res, err := call(tok)
	if err != nil {
		return apiResult{}, err
	}
	if res.StatusCode == http.StatusUnauthorized {
		// token 失效：强制重登并重试一次
		c.mu.Lock()
		c.token, c.expiry = "", time.Time{}
		c.mu.Unlock()
		tok, err = c.currentToken(ctx)
		if err != nil {
			return apiResult{}, err
		}
		res, err = call(tok)
		if err != nil {
			return apiResult{}, err
		}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return res, fmt.Errorf("CMDB 返回 HTTP %d: %s", res.StatusCode, truncate(string(res.Body), 1000))
	}
	return res, nil
}

func truncate(s string, n int) string {
	if n > 0 && len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// normalizeResult 把 CMDB 响应规整为紧凑字符串：成功时透传 body，
// 并按配置截断，避免大对象撑爆模型上下文。
func (c *cmdbClient) normalizeResult(res apiResult) string {
	out := strings.TrimSpace(string(res.Body))
	if out == "" {
		return "{}"
	}
	if c.cfg.MaxResultKB > 0 && len(out) > c.cfg.MaxResultKB*1024 {
		out = out[:c.cfg.MaxResultKB*1024] + fmt.Sprintf("\n…[结果已截断，上限 %dKB]", c.cfg.MaxResultKB)
	}
	return out
}
