// +build ignore

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

func main() {
	baseURL := "http://127.0.0.1:9080"
	token := os.Getenv("CMDB_TOKEN")

	if token == "" {
		// 从 localStorage 读取 token
		fmt.Println("⚠️ 请设置 CMDB_TOKEN 环境变量，或先登录获取 token")
		fmt.Println("   从浏览器 localStorage 获取: promptflow_auth_token")
		token = promptToken()
	}

	client := &http.Client{}

	// 1. 先获取所有模型定义
	fmt.Println("========== 获取模型列表 ==========")
	modelsResp := doGet(client, baseURL+"/api/model-instances/meta/model-definitions?per_page=100", token)
	var modelsResult map[string]any
	json.Unmarshal(modelsResp, &modelsResult)

	items, _ := modelsResult["items"].([]any)
	if len(items) == 0 {
		fmt.Println("❌ 无可用模型")
		os.Exit(1)
	}

	model0 := items[0].(map[string]any)
	modelDefID := fmt.Sprint(model0["id"])
	modelName := fmt.Sprint(model0["name"])
	fmt.Printf("📋 使用模型: %s (id=%s)\n", modelName, modelDefID)

	// 2. 查询该模型下所有实例（取第一条）
	fmt.Println("\n========== 查询所有实例（limit 1） ==========")
	allResp := doGet(client, fmt.Sprintf("%s/api/model-instances?model_definition_id=%s&per_page=1", baseURL, modelDefID), token)
	var allResult map[string]any
	json.Unmarshal(allResp, &allResult)
	allItems, _ := allResult["items"].([]any)
	totalAll := allResult["total"]
	fmt.Printf("📋 总记录数: %d\n", int(totalAll.(float64)))

	if len(allItems) == 0 {
		fmt.Println("❌ 无实例数据")
		os.Exit(1)
	}

	firstItem := allItems[0].(map[string]any)
	instanceID := fmt.Sprint(firstItem["id"])
	fmt.Printf("📋 第一条实例 id=%s\n", instanceID)

	// 3. 测试按 id 过滤
	fmt.Println("\n========== 测试: 按 id 精确查询 ==========")
	filterResp := doGet(client,
		fmt.Sprintf("%s/api/model-instances?model_definition_id=%s&id=%s", baseURL, modelDefID, instanceID), token)
	var filterResult map[string]any
	json.Unmarshal(filterResp, &filterResult)
	filterItems, _ := filterResult["items"].([]any)
	fmt.Printf("  过滤 id=%s → 匹配 %d 条\n", instanceID, len(filterItems))

	// 4. 测试按 InstanceId 过滤（大小写）
	fmt.Println("\n========== 测试: 按 InstanceId 过滤 ==========")
	filterResp2 := doGet(client,
		fmt.Sprintf("%s/api/model-instances?model_definition_id=%s&InstanceId=%s", baseURL, modelDefID, instanceID), token)
	var filterResult2 map[string]any
	json.Unmarshal(filterResp2, &filterResult2)
	filterItems2, _ := filterResult2["items"].([]any)
	fmt.Printf("  过滤 InstanceId=%s → 匹配 %d 条\n", instanceID, len(filterItems2))

	if len(filterItems2) == 0 {
		fmt.Println("\n❌❌❌ InstanceId 过滤未生效！")
		fmt.Println("   可能原因：请求未到达后端，或路由不匹配")
		fmt.Println("   检查：")
		fmt.Println("   1. 后端是否已重启（含重新编译）")
		fmt.Println("   2. 路由注册是否包含 GET /model-instances")
		fmt.Println("   3. URL 编码问题")
	} else {
		fmt.Println("\n✅✅✅ InstanceId 过滤正常生效")
	}

	// 5. 测试 filters JSON参数
	fmt.Println("\n========== 测试: 按 filters JSON参数 过滤 ==========")
	filtersJSON := url.QueryEscape(fmt.Sprintf(`[{"InstanceId":"%s"}]`, instanceID))
	filterResp4 := doGet(client,
		fmt.Sprintf("%s/api/model-instances?model_definition_id=%s&filters=%s", baseURL, modelDefID, filtersJSON), token)
	var filterResult4 map[string]any
	json.Unmarshal(filterResp4, &filterResult4)
	filterItems4, _ := filterResult4["items"].([]any)
	fmt.Printf("  过滤 filters=[{InstanceId:%s}] → 匹配 %d 条\n", instanceID, len(filterItems4))

	if len(filterItems4) == 0 {
		fmt.Println("\n❌❌❌ filters JSON参数过滤未生效！")
	} else {
		fmt.Println("\n✅✅✅ filters JSON参数过滤正常生效")
	}

	// 5. 测试按 name__like 模糊查询
	fmt.Println("\n========== 测试: 按 name__like 模糊查询 ==========")
	filterResp3 := doGet(client,
		fmt.Sprintf("%s/api/model-instances?model_definition_id=%s&name__like=test&per_page=5", baseURL, modelDefID), token)
	var filterResult3 map[string]any
	json.Unmarshal(filterResp3, &filterResult3)
	filterItems3, _ := filterResult3["items"].([]any)
	fmt.Printf("  过滤 name__like=test → 匹配 %d 条\n", len(filterItems3))
}

func doGet(client *http.Client, urlStr, token string) []byte {
	req, err := http.NewRequest("GET", urlStr, nil)
	if err != nil {
		fmt.Printf("❌ 创建请求失败: %v\n", err)
		os.Exit(1)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		fmt.Printf("❌ 请求失败: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Printf("❌ 读取响应失败: %v\n", err)
		os.Exit(1)
	}

	if resp.StatusCode != 200 {
		fmt.Printf("❌ HTTP %d: %s\n", resp.StatusCode, string(body))
		os.Exit(1)
	}

	// 打印请求和响应摘要
	u, _ := url.Parse(urlStr)
	q := u.Query()
	summary := urlStr
	if len(q) > 4 {
		// 缩写显示
		params := []string{}
		for k, v := range q {
			val := v[0]
			if len(val) > 20 {
				val = val[:20] + "..."
			}
			params = append(params, k+"="+val)
		}
		summary = u.Path + "?" + strings.Join(params, "&")
	}
	var pretty map[string]any
	json.Unmarshal(body, &pretty)
	items, _ := pretty["items"].([]any)
	fmt.Printf("  GET %s → 200 OK (items=%d, total=%v)\n", summary, len(items), pretty["total"])

	return body
}

func promptToken() string {
	fmt.Print("请输入 token: ")
	var t string
	fmt.Scanln(&t)
	return strings.TrimSpace(t)
}
