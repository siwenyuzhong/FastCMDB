//go:build crossownerint

package handlers

// 真实库集成测试：默认不参与常规 go test，需要显式开启
//
//	CROSSOWNER_DB_DSN='postgres://user:pwd@127.0.0.1:5432/cmdb_crossowner_test?sslmode=disable' \
//	go test -tags crossownerint ./handlers/ -run TestCanManageOthersResource -v
//
// 覆盖「跨归属编辑/删除他人资源」与「管理员放行」的权限口径（回归自：admin 建的模型，其它授满
// model:* 权限点的管理员账号一律改不动；同时 WithPermission/数据范围/导航都写死 username=="admin"
// 或角色名「管理员」）：
//  1. 只有 model:update 的角色不能跨归属，勾上 model:update-all 才能——放行条件从身份变成权限点；
//  2. 单个资源的显式授权（resource_permissions，按定义 uuid / 业务 model_id / '*'）同样生效；
//  3. 显式 deny 压过跨归属权限点；
//  4. 把 model:update-all 授权在单个资源上，不得放大成全局能力（所以走 HasRolePermission）；
//  5. 权限来源覆盖角色、用户组角色、用户直接授权三条链路；
//  6. 平台管理员能力只认 platform:admin 权限点：内置 admin 的用户 id、角色名「管理员」都不再自动放行，
//     回收权限点后立刻失效；数据范围豁免同理（可用 model-instance:read-all 单独放开查看范围）。

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

const (
	coModelRowID      = "11111111-0000-0000-0000-000000000001"
	coModelBizID      = "CrossOwnerHost"
	coOtherModelRowID = "22222222-0000-0000-0000-000000000002"
)

func coExec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := DB.Exec(query, args...); err != nil {
		t.Fatalf("执行失败: %v\nSQL: %s", err, query)
	}
}

func setupCrossOwnerDB(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("CROSSOWNER_DB_DSN")
	if dsn == "" {
		t.Skip("未设置 CROSSOWNER_DB_DSN，跳过跨归属权限的真实库测试")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("ping 失败: %v", err)
	}
	DB = db
	t.Cleanup(func() { db.Close() })

	// 自包含建表（不留外键，测试里按需要清表即可）
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS permissions (id TEXT PRIMARY KEY, code TEXT NOT NULL UNIQUE, name TEXT DEFAULT '', description TEXT DEFAULT '', resource_type TEXT DEFAULT '', action TEXT DEFAULT '', created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS roles (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT DEFAULT '', is_system BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE IF NOT EXISTS role_permissions (role_id TEXT NOT NULL, permission_id TEXT NOT NULL, PRIMARY KEY (role_id, permission_id))`,
		`CREATE TABLE IF NOT EXISTS user_roles (user_id TEXT NOT NULL, role_id TEXT NOT NULL, PRIMARY KEY (user_id, role_id))`,
		`CREATE TABLE IF NOT EXISTS user_groups (id TEXT PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS user_group_members (group_id TEXT NOT NULL, user_id TEXT NOT NULL, PRIMARY KEY (group_id, user_id))`,
		`CREATE TABLE IF NOT EXISTS user_group_roles (group_id TEXT NOT NULL, role_id TEXT NOT NULL, PRIMARY KEY (group_id, role_id))`,
		`CREATE TABLE IF NOT EXISTS user_direct_permissions (user_id TEXT NOT NULL, permission_id TEXT NOT NULL, PRIMARY KEY (user_id, permission_id))`,
		`CREATE TABLE IF NOT EXISTS resource_permissions (id TEXT PRIMARY KEY, resource_type TEXT NOT NULL, resource_id TEXT NOT NULL, user_id TEXT DEFAULT '', group_id TEXT DEFAULT '', role_id TEXT DEFAULT '', permission_code TEXT NOT NULL, effect TEXT DEFAULT 'allow', created_at TIMESTAMPTZ DEFAULT NOW())`,
		`CREATE TABLE IF NOT EXISTS data_scope_rules (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT DEFAULT '', model_id TEXT NOT NULL DEFAULT '*', target_type TEXT NOT NULL, target_id TEXT NOT NULL, scope_type TEXT NOT NULL, custom_conditions JSONB DEFAULT '[]', created_at TIMESTAMPTZ DEFAULT NOW(), updated_at TIMESTAMPTZ DEFAULT NOW())`,
	} {
		if _, err := db.Exec(ddl); err != nil {
			t.Fatalf("准备表失败: %v", err)
		}
	}

	coExec(t, `TRUNCATE resource_permissions`)
	coExec(t, `TRUNCATE data_scope_rules`)
	coExec(t, `TRUNCATE user_direct_permissions`)
	coExec(t, `TRUNCATE user_group_roles`)
	coExec(t, `TRUNCATE user_group_members`)
	coExec(t, `TRUNCATE user_groups`)
	coExec(t, `TRUNCATE user_roles`)
	coExec(t, `TRUNCATE role_permissions`)
	coExec(t, `TRUNCATE roles`)
	coExec(t, `TRUNCATE permissions`)

	coExec(t, `INSERT INTO permissions (id, code, name, resource_type, action) VALUES
		('p-upd', 'model:update', '更新模型', 'model', 'update'),
		('p-del', 'model:delete', '删除模型', 'model', 'delete'),
		('p-upd-all', $1, '跨归属编辑模型', 'model', 'update-all'),
		('p-admin', $2, '平台管理员', 'platform', 'admin'),
		('p-inst-read', 'model-instance:read', '查看模型数据', 'model-instance', 'read'),
		('p-inst-all', $3, '查看全部模型数据', 'model-instance', 'read-all')`,
		PermModelUpdateAll, PermPlatformAdmin, PermInstanceReadAll)

	// 模型编辑员：只有 model:update；模型管理员：再加 model:update-all
	coExec(t, `INSERT INTO roles (id, name) VALUES
		('r-editor', '模型编辑员'), ('r-admin', '模型管理员'),
		('r-platform', '平台管理员'), ('r-data', '数据全域查看'), ('r-plain', '普通用户')`)
	coExec(t, `INSERT INTO role_permissions (role_id, permission_id) VALUES
		('r-editor', 'p-upd'), ('r-admin', 'p-upd'), ('r-admin', 'p-upd-all'),
		('r-platform', 'p-admin'), ('r-data', 'p-inst-all'), ('r-plain', 'p-inst-read')`)
}

// coCan 按当前用户判定能否编辑别人的模型（同时传定义 uuid 与业务 model_id，模拟模型保存接口）。
func coCan(t *testing.T, userID string) bool {
	t.Helper()
	return CanManageOthersResource(context.Background(), userID, "model", "model:update", PermModelUpdateAll, coModelRowID, coModelBizID)
}

func TestCanManageOthersResource(t *testing.T) {
	setupCrossOwnerDB(t)

	// 1. 权限点决定一切：勾满 update 也不等于能跨归属，勾了 update-all 才行
	coExec(t, `INSERT INTO user_roles (user_id, role_id) VALUES ('u-editor', 'r-editor'), ('u-admin', 'r-admin')`)
	if coCan(t, "u-editor") {
		t.Errorf("只有 model:update 的用户不应获得跨归属编辑能力")
	}
	if !coCan(t, "u-admin") {
		t.Errorf("拥有 %s 权限点的用户应可编辑他人模型", PermModelUpdateAll)
	}
	if coCan(t, "u-unknown") {
		t.Errorf("没有任何角色的用户不应获得跨归属编辑能力")
	}
	if CanManageOthersResource(context.Background(), "", "model", "model:update", PermModelUpdateAll, coModelRowID) {
		t.Errorf("空用户ID不应放行")
	}

	// 2. 单个资源的显式授权：按定义 uuid、按业务 model_id、按 '*' 全类型，三种写法都要认
	coExec(t, `INSERT INTO resource_permissions (id, resource_type, resource_id, user_id, permission_code, effect)
		VALUES ('rp-1', 'model', $1, 'u-editor', 'model:update', 'allow')`, coModelRowID)
	if !coCan(t, "u-editor") {
		t.Fatalf("对该模型有单资源 allow 授权时应可编辑")
	}
	coExec(t, `UPDATE resource_permissions SET resource_id=$1 WHERE id='rp-1'`, coModelBizID)
	if !coCan(t, "u-editor") {
		t.Fatalf("授权写在业务 model_id 上同样要生效（模型有两个标识）")
	}
	coExec(t, `UPDATE resource_permissions SET resource_id='*' WHERE id='rp-1'`)
	if !coCan(t, "u-editor") {
		t.Fatalf("resource_id='*' 表示对该类型全部资源生效")
	}

	// 3. 显式拒绝优先：即便有 update-all 权限点，被单独 deny 的模型也不能改
	coExec(t, `DELETE FROM resource_permissions WHERE id='rp-1'`)
	coExec(t, `INSERT INTO resource_permissions (id, resource_type, resource_id, user_id, permission_code, effect)
		VALUES ('rp-2', 'model', $1, 'u-admin', 'model:update', 'deny')`, coModelRowID)
	if coCan(t, "u-admin") {
		t.Errorf("显式 deny 应压过 %s 权限点", PermModelUpdateAll)
	}
	coExec(t, `UPDATE resource_permissions SET effect='allow' WHERE id='rp-2'`)
	if !coCan(t, "u-admin") {
		t.Errorf("deny 撤销后应恢复放行")
	}
	coExec(t, `DELETE FROM resource_permissions WHERE id='rp-2'`)

	// 4. 跨归属权限点只在角色/用户组/直接授权里认账：把它授权在单个资源上，
	//    不能变成「所有模型都能改」的全局能力
	coExec(t, `INSERT INTO resource_permissions (id, resource_type, resource_id, user_id, permission_code, effect)
		VALUES ('rp-3', 'model', $1, 'u-editor', $2, 'allow')`, coOtherModelRowID, PermModelUpdateAll)
	if coCan(t, "u-editor") {
		t.Errorf("把 %s 授权在单个模型上不应放大成跨全部模型的编辑能力", PermModelUpdateAll)
	}
	coExec(t, `DELETE FROM resource_permissions WHERE id='rp-3'`)

	// 5. 授权主体覆盖用户组与组角色
	coExec(t, `INSERT INTO user_groups (id, name) VALUES ('g-ops', '运维组')`)
	coExec(t, `INSERT INTO user_group_members (group_id, user_id) VALUES ('g-ops', 'u-group')`)
	coExec(t, `INSERT INTO user_group_roles (group_id, role_id) VALUES ('g-ops', 'r-admin')`)
	if !coCan(t, "u-group") {
		t.Errorf("用户组绑定的角色权限应生效")
	}
	coExec(t, `UPDATE user_group_roles SET role_id='r-editor' WHERE group_id='g-ops'`)
	if coCan(t, "u-group") {
		t.Errorf("用户组只有 model:update 时不应放行")
	}
	// 组级别的资源授权（user_id 留空、group_id 命中）
	coExec(t, `INSERT INTO resource_permissions (id, resource_type, resource_id, user_id, group_id, permission_code, effect)
		VALUES ('rp-4', 'model', $1, '', 'g-ops', 'model:update', 'allow')`, coModelRowID)
	if !coCan(t, "u-group") {
		t.Errorf("用户组级别的单资源授权应生效")
	}
	coExec(t, `DELETE FROM resource_permissions WHERE id='rp-4'`)

	// 6. 用户直接授权（user_direct_permissions）也算跨归属权限点
	coExec(t, `INSERT INTO user_direct_permissions (user_id, permission_id) VALUES ('u-direct', 'p-upd-all')`)
	if !coCan(t, "u-direct") {
		t.Errorf("直接授予 %s 权限点应可编辑他人模型", PermModelUpdateAll)
	}

	// 7. user_id 留空的资源授权对所有用户生效
	coExec(t, `INSERT INTO resource_permissions (id, resource_type, resource_id, user_id, permission_code, effect)
		VALUES ('rp-5', 'model', $1, '', 'model:update', 'allow')`, coModelRowID)
	if !coCan(t, "u-editor") {
		t.Errorf("user_id 留空的授权表示对所有用户生效")
	}
	coExec(t, `DELETE FROM resource_permissions WHERE id='rp-5'`)
	if coCan(t, "u-editor") {
		t.Errorf("授权撤销后应回到不可编辑")
	}
}

// TestPlatformAdminIsPermissionDriven 覆盖「管理员放行」从身份判定改为权限点判定
// （回归自：WithPermission / 数据范围 / 导航可见性都写死 username=="admin" 或角色名「管理员」）。
func TestPlatformAdminIsPermissionDriven(t *testing.T) {
	setupCrossOwnerDB(t)
	ctx := context.Background()

	// 1. 内置 admin 的用户 id、以及「角色名 = 管理员」这两种身份都不再自动获得放行：
	//    过去 userID 是 admin 用户名、或角色叫「管理员」就直接绕过全部校验。
	coExec(t, `INSERT INTO user_roles (user_id, role_id) VALUES ($1, 'r-plain'), ('u-named-admin', 'r-editor')`, BuiltinAdminUserID)
	coExec(t, `INSERT INTO roles (id, name) VALUES ('r-legacy', '管理员')`)
	coExec(t, `INSERT INTO user_roles (user_id, role_id) VALUES ('u-legacy-role', 'r-legacy')`)
	if IsPlatformAdmin(ctx, BuiltinAdminUserID) {
		t.Errorf("内置 admin 的用户 id 不该凭身份绕过权限校验")
	}
	if IsPlatformAdmin(ctx, "u-legacy-role") {
		t.Errorf("角色名叫「管理员」但未勾选 %s 权限点时不该放行", PermPlatformAdmin)
	}

	// 2. 勾上 platform:admin 才是平台管理员（用户名、角色名都无关）
	coExec(t, `INSERT INTO user_roles (user_id, role_id) VALUES ('u-platform', 'r-platform')`)
	if !IsPlatformAdmin(ctx, "u-platform") {
		t.Errorf("持有 %s 权限点的用户应为平台管理员", PermPlatformAdmin)
	}
	// 平台管理员不受数据范围策略收敛
	if cond, _, _ := BuildDataScopeCondition(ctx, "u-platform", "u-platform", coModelBizID, 1); cond != "" {
		t.Errorf("平台管理员不应被数据范围条件限制，实际得到：%s", cond)
	}

	// 3. 内部技术账号 system 仍然是固定豁免（不是用户名特权，是系统自身账号）
	if !IsPlatformAdmin(ctx, systemUserID) {
		t.Errorf("内部技术账号 system 应保留豁免")
	}
	if IsPlatformAdmin(ctx, "") {
		t.Errorf("空用户ID不应放行")
	}

	// 4. 「查看全部模型数据」只放开数据范围，不等于平台管理员：两个权限点不互相越权
	coExec(t, `INSERT INTO user_roles (user_id, role_id) VALUES ('u-data', 'r-data')`)
	if IsPlatformAdmin(ctx, "u-data") {
		t.Errorf("只有 %s 的用户不该成为平台管理员", PermInstanceReadAll)
	}
	if cond, _, _ := BuildDataScopeCondition(ctx, "u-data", "u-data", coModelBizID, 1); cond != "" {
		t.Errorf("持有 %s 的用户应不受数据范围限制，实际得到：%s", PermInstanceReadAll, cond)
	}

	// 5. 用户组角色同样是 platform:admin 的来源
	coExec(t, `INSERT INTO user_groups (id, name) VALUES ('g-platform', '平台组')`)
	coExec(t, `INSERT INTO user_group_members (group_id, user_id) VALUES ('g-platform', 'u-via-group')`)
	coExec(t, `INSERT INTO user_group_roles (group_id, role_id) VALUES ('g-platform', 'r-platform')`)
	if !IsPlatformAdmin(ctx, "u-via-group") {
		t.Errorf("用户组绑定的 %s 权限点应生效", PermPlatformAdmin)
	}

	// 6. 普通用户仍被数据范围策略收敛（本次改造只去掉身份硬编码，不放宽限制）
	coExec(t, `INSERT INTO user_roles (user_id, role_id) VALUES ('u-scope', 'r-plain')`)
	coExec(t, `INSERT INTO data_scope_rules (id, name, model_id, target_type, target_id, scope_type)
		VALUES ('ds-1', '仅本人数据', '*', 'user', 'u-scope', 'self')`)
	cond, _, _ := BuildDataScopeCondition(ctx, "u-scope", "u-scope", coModelBizID, 1)
	if cond == "" {
		t.Errorf("只有 model-instance:read 的用户应受数据范围策略限制")
	}
	// 回收权限点后豁免立刻消失（不依赖重启或身份）
	coExec(t, `DELETE FROM role_permissions WHERE role_id='r-platform' AND permission_id='p-admin'`)
	if IsPlatformAdmin(ctx, "u-platform") {
		t.Errorf("回收 %s 权限点后应立刻失去平台管理员能力", PermPlatformAdmin)
	}
}

// TestSeedIncludesPlatformManagementPermissions 保证「平台管理类权限点」真的被播种：
// 权限点在 UI 里勾不到，等于把放行又变回隐性特权；同时验证 SeedDefaultPermissions
// 清理失效权限点的逻辑不会误删新加的权限点。
func TestSeedIncludesPlatformManagementPermissions(t *testing.T) {
	setupCrossOwnerDB(t)
	SeedDefaultPermissions()

	for _, code := range []string{
		PermPlatformAdmin, PermInstanceReadAll,
		PermModelUpdateAll, PermModelDeleteAll,
		PermScriptReadAll, PermScriptUpdateAll, PermScriptDeleteAll,
	} {
		var count int
		if err := DB.QueryRow(`SELECT COUNT(*) FROM permissions WHERE code=$1`, code).Scan(&count); err != nil {
			t.Fatalf("查询权限点 %s 失败: %v", code, err)
		}
		if count == 0 {
			t.Errorf("权限点 %s 未被播种，「权限管理」页面里勾不到", code)
		}
	}
	// 再跑一次必须幂等（每次启动都会执行，不能产生重复或丢失）
	SeedDefaultPermissions()
	var count int
	if err := DB.QueryRow(`
		SELECT COUNT(*) FROM permissions
		WHERE code IN ($1,$2,$3,$4,$5,$6,$7)`,
		PermPlatformAdmin, PermInstanceReadAll, PermModelUpdateAll, PermModelDeleteAll,
		PermScriptReadAll, PermScriptUpdateAll, PermScriptDeleteAll).Scan(&count); err != nil {
		t.Fatalf("统计权限点失败: %v", err)
	}
	if count != 7 {
		t.Errorf("重复播种后应仍然各有 1 条，实际 %d 条", count)
	}
}
