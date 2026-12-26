package service

import (
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
)

func TestAddMemberJoinsRegisteredAccountWithoutEmail(t *testing.T) {
	db := setupTenantPermissionTestDB(t)
	if err := db.AutoMigrate(&entity.User{}); err != nil {
		t.Fatal(err)
	}
	seedTenantMembership(t, db, "owner-membership", "owner-user", "tenant-xyz", "owner")
	valid := string(entity.StatusValid)
	if err := db.Create(&entity.User{ID: "new-member", Email: "member@example.com", Nickname: "Member", IsActive: "1", Status: &valid}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := permission.WithIdentity(t.Context(), "owner-user", "tenant-xyz")
	_, code, err := NewTenantService().AddMember(ctx, "tenant-xyz", &AddMemberRequest{Email: "member@example.com"})
	if err != nil || code != common.CodeSuccess {
		t.Fatalf("add member: %v", err)
	}
	var member entity.UserTenant
	if err := db.Where("user_id = ? AND tenant_id = ?", "new-member", "tenant-xyz").Take(&member).Error; err != nil {
		t.Fatal(err)
	}
	if member.Status == nil || *member.Status != entity.TenantMembershipStatusJoined || member.Role != TenantRoleNormal {
		t.Fatalf("member did not join immediately: %+v", member)
	}
	if _, _, err := NewTenantService().AddMember(ctx, "tenant-xyz", &AddMemberRequest{Email: "member@example.com"}); err == nil {
		t.Fatal("duplicate membership accepted")
	}
}
