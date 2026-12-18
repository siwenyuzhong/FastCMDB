package handlers

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestAcquireModelLocksSameModelQueues(t *testing.T) {
	// 用测试专属 ID，避免与其他用例共享进程级 modelLocks 时互相干扰
	releaseA, ok := acquireModelLocks(context.Background(), []string{"test-model-a"})
	if !ok || releaseA == nil {
		t.Fatal("首次领取 test-model-a 应成功")
	}

	// 同一模型：已被持有，短 ctx 内应等待超时并整体放弃
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, ok := acquireModelLocks(ctx, []string{"test-model-a"}); ok {
		t.Fatal("同模型重复领取应阻塞至 ctx 截止")
	}

	// 不同模型：不受影响，立即可领取
	releaseB, ok := acquireModelLocks(context.Background(), []string{"test-model-b"})
	if !ok || releaseB == nil {
		t.Fatal("不同模型领取不应被阻塞")
	}
	releaseB()

	// 释放后同模型可再次领取
	releaseA()
	releaseAgain, ok := acquireModelLocks(context.Background(), []string{"test-model-a"})
	if !ok || releaseAgain == nil {
		t.Fatal("锁释放后应可再次领取")
	}
	releaseAgain()
}

func TestAcquireModelLocksPartialFailureRollback(t *testing.T) {
	// 持有一个模型锁，多键领取应整体失败，且不能让已领取的另一个模型锁泄漏
	releaseHeld, ok := acquireModelLocks(context.Background(), []string{"test-model-held"})
	if !ok {
		t.Fatal("setup: 领取 test-model-held 失败")
	}
	defer releaseHeld()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	// 乱序传入也应按排序后领取：test-model-free < test-model-held，
	// 先拿到 free 再等 held，超时后必须把 free 回滚掉。
	if _, ok := acquireModelLocks(ctx, []string{"test-model-held", "test-model-free"}); ok {
		t.Fatal("部分锁被占用时整体应领取失败")
	}
	releaseFree, ok := acquireModelLocks(context.Background(), []string{"test-model-free"})
	if !ok {
		t.Fatal("失败路径应已回滚 test-model-free，不应泄漏锁")
	}
	releaseFree()
}

func TestJobLockModelIDs(t *testing.T) {
	// 单模型类型直接取 model_id 列（delete_by_model 提交时写入模型定义 ID）
	ids := jobLockModelIDs(context.Background(), &AsyncJob{
		Type:    "delete_by_model",
		ModelID: "def-1",
	})
	if len(ids) != 1 || ids[0] != "def-1" {
		t.Fatalf("delete_by_model 应锁 model_id 列: %v", ids)
	}

	// 混合批量导入：从 payload items 提取去重后的模型定义 ID
	payload, _ := json.Marshal(map[string]any{
		"items": []map[string]any{
			{"model_definition_id": "def-2"},
			{"model_definition_id": " def-1 "},
			{"model_definition_id": "def-2"},
			{"model_definition_id": ""},
		},
	})
	ids = jobLockModelIDs(context.Background(), &AsyncJob{
		Type:    "batch_create_instances",
		Payload: payload,
	})
	if len(ids) != 2 || ids[0] != "def-2" || ids[1] != "def-1" {
		t.Fatalf("batch_create_instances 应提取去重模型集合: %v", ids)
	}

	// 判不出模型（model_id 为空）时不加锁，避免卡死调度
	if got := jobLockModelIDs(context.Background(), &AsyncJob{Type: "delete_by_model"}); got != nil {
		t.Fatalf("空 model_id 应返回无锁: %v", got)
	}
}
