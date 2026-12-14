package handlers

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// 新写入必须是 bcrypt，且能原样校验通过。
func TestHashPasswordProducesBcrypt(t *testing.T) {
	h := hashPassword("s3cret-Pass")
	if h == "" {
		t.Fatal("hashPassword 返回空串，bcrypt 生成失败")
	}
	if !strings.HasPrefix(h, "$2") {
		t.Fatalf("新哈希不是 bcrypt 格式: %q", h)
	}
	if h == "s3cret-Pass" {
		t.Fatal("哈希与明文相同")
	}
	ok, needsUpgrade := checkPassword(h, "s3cret-Pass")
	if !ok {
		t.Fatal("bcrypt 哈希校验失败")
	}
	if needsUpgrade {
		t.Fatal("bcrypt 哈希不应再标记为需要升级")
	}
}

// bcrypt 每次盐不同，同一密码两次哈希必须不同，但都可校验。
func TestHashPasswordUsesRandomSalt(t *testing.T) {
	a := hashPassword("same-password")
	b := hashPassword("same-password")
	if a == b {
		t.Fatal("两次哈希相同，说明没有加盐")
	}
	for _, h := range []string{a, b} {
		if ok, _ := checkPassword(h, "same-password"); !ok {
			t.Fatalf("哈希 %q 校验失败", h)
		}
	}
}

// 历史格式一：无盐 SHA-256，校验通过且标记为需要升级。
func TestCheckPasswordLegacyUnsaltedSHA256(t *testing.T) {
	stored := legacySHA256("oldpass123")
	ok, needsUpgrade := checkPassword(stored, "oldpass123")
	if !ok {
		t.Fatal("无盐 SHA-256 旧哈希校验失败，存量用户会登录不上")
	}
	if !needsUpgrade {
		t.Fatal("无盐 SHA-256 旧哈希应标记为需要升级")
	}
	if ok, _ := checkPassword(stored, "wrongpass"); ok {
		t.Fatal("错误密码通过了无盐 SHA-256 校验")
	}
}

// 历史格式二：salt:sha256(salt+password)。
func TestCheckPasswordLegacySaltedSHA256(t *testing.T) {
	salt := "abc123"
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(salt+"oldpass123")))
	stored := salt + ":" + hash

	ok, needsUpgrade := checkPassword(stored, "oldpass123")
	if !ok {
		t.Fatal("salt:sha256 旧哈希校验失败")
	}
	if !needsUpgrade {
		t.Fatal("salt:sha256 旧哈希应标记为需要升级")
	}
	if ok, _ := checkPassword(stored, "wrongpass"); ok {
		t.Fatal("错误密码通过了 salt:sha256 校验")
	}
}

// 空哈希、非法哈希都不应认证通过，也不应触发升级。
func TestCheckPasswordRejectsEmptyAndGarbage(t *testing.T) {
	cases := []string{"", "not-a-hash", "$2invalidsalt", "salt:", ":"}
	for _, stored := range cases {
		ok, needsUpgrade := checkPassword(stored, "whatever")
		if ok {
			t.Fatalf("非法哈希 %q 通过了校验", stored)
		}
		if needsUpgrade {
			t.Fatalf("非法哈希 %q 触发了升级", stored)
		}
	}
}

// 内置管理员默认密码判定必须走哈希校验，不能做字符串比较。
func TestIsDefaultAdminPassword(t *testing.T) {
	if !isDefaultAdminPassword(hashPassword(DefaultAdminPassword)) {
		t.Fatal("默认密码哈希应被识别为默认密码")
	}
	if isDefaultAdminPassword(hashPassword("changed-password")) {
		t.Fatal("已修改的密码被误判为默认密码")
	}
	// 存量旧格式的默认密码也应被识别（否则首次登录提示不会出现）。
	if !isDefaultAdminPassword(legacySHA256(DefaultAdminPassword)) {
		t.Fatal("旧格式的默认密码未被识别")
	}
}

// 端到端：旧格式校验通过后，升级写入的必须是 bcrypt 且能再次登录。
func TestLegacyUpgradePath(t *testing.T) {
	legacy := legacySHA256("upgrade-me")

	ok, needsUpgrade := checkPassword(legacy, "upgrade-me")
	if !ok || !needsUpgrade {
		t.Fatalf("旧格式准备阶段不符合预期: ok=%v needsUpgrade=%v", ok, needsUpgrade)
	}

	upgraded := hashPassword("upgrade-me")
	if upgraded == "" {
		t.Fatal("升级后的哈希为空")
	}
	if upgraded == legacy {
		t.Fatal("升级后仍是旧格式")
	}
	if ok, needsUpgrade := checkPassword(upgraded, "upgrade-me"); !ok || needsUpgrade {
		t.Fatalf("升级后再校验不符合预期: ok=%v needsUpgrade=%v", ok, needsUpgrade)
	}
}

// bcrypt 对超过 72 字节的密码会报错，hashPassword 必须以空串表示失败，
// 不能悄悄回退到弱哈希。
func TestHashPasswordTooLongReturnsEmpty(t *testing.T) {
	long := strings.Repeat("a", 73)
	if h := hashPassword(long); h != "" {
		t.Fatalf("超长密码应返回空哈希，实际: %q", h)
	}
}

// bcrypt 的成本必须与常量一致，避免有人偷偷调低强度。
func TestBcryptCostIsApplied(t *testing.T) {
	h := hashPassword("cost-check")
	cost, err := bcrypt.Cost([]byte(h))
	if err != nil {
		t.Fatalf("读取 bcrypt cost 失败: %v", err)
	}
	if cost != bcryptCost {
		t.Fatalf("bcrypt cost = %d，期望 %d", cost, bcryptCost)
	}
}

// CheckDefaultPassword 曾经用 hashPassword(默认密码) 做字符串比较：
// bcrypt 每次随机加盐，结果必然不等，接口永远返回 false，前端「仍在用默认密码」的
// 提醒永不出现。这里锁住「默认密码哈希能被识别」这一行为。
func TestCheckDefaultPasswordDetectsDefaultHash(t *testing.T) {
	if !isDefaultAdminPassword(hashPassword(DefaultAdminPassword)) {
		t.Fatal("CheckDefaultPassword 的判定路径未能识别默认密码哈希")
	}
	if isDefaultAdminPassword(hashPassword("admin123456 ")) {
		t.Fatal("末尾多空格的密码被误判为默认密码")
	}
}

// 首次启动的初始口令必须随机生成，且长度/字符集可用。
func TestGenerateInitialAdminPasswordIsRandom(t *testing.T) {
	a := GenerateInitialAdminPassword()
	b := GenerateInitialAdminPassword()
	if a == b {
		t.Fatal("两次生成的初始口令相同，说明没有随机性")
	}
	if len(a) < 12 {
		t.Fatalf("初始口令过短: %d", len(a))
	}
	if a == DefaultAdminPassword {
		t.Fatal("初始口令不能退回硬编码默认值")
	}
	for _, c := range a {
		if !strings.ContainsRune(initialPasswordAlphabet, c) {
			t.Fatalf("初始口令含字符集外字符: %q", c)
		}
	}
}
