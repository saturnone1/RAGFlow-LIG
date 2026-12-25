//go:build !ee

package service

import (
	"context"
	"net/url"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAPITokenRejectsDisabledAndDeletedUsersWithoutRevokingOtherKeys(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+url.QueryEscape(t.Name())+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.User{}, &entity.APIToken{}); err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	previous := dao.DB
	dao.DB = db
	defer func() { dao.DB = previous }()
	userID, status, session := common.GenerateUUID(), string(entity.StatusValid), "INVALID_public-session-after-logout"
	user := entity.User{ID: userID, Email: "active@example.test", Nickname: "active", Status: &status, IsActive: "1", AccessToken: &session}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	key := "public-test-personal-api-key"
	if err := db.Create(&entity.APIToken{TenantID: userID, UserID: &userID, Token: key}).Error; err != nil {
		t.Fatal(err)
	}
	service := NewUserService()
	if identity, code, err := service.ResolveAPIToken(context.Background(), "Bearer "+key); err != nil || code != common.CodeSuccess || identity.User.ID != userID {
		t.Fatalf("logged-out session must not invalidate a personal API key: %v", err)
	}
	for _, change := range []map[string]any{
		{"status": "0", "is_active": "1"},
		{"status": "1", "is_active": "0"},
		{"status": nil, "is_active": "1"},
		{"status": "1", "is_active": ""},
	} {
		if err := db.Model(&entity.User{}).Where("id = ?", userID).Updates(change).Error; err != nil {
			t.Fatal(err)
		}
		if identity, code, err := service.ResolveAPIToken(context.Background(), "Bearer "+key); err == nil || identity != nil || code != common.CodeForbidden {
			t.Fatalf("disabled/deleted user authenticated: code=%v, err=%v", code, err)
		}
	}
	if err := db.Model(&entity.User{}).Where("id = ?", userID).Updates(map[string]any{"status": "1", "is_active": "1"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, code, err := service.ResolveAPIToken(context.Background(), "Bearer "+key); err != nil || code != common.CodeSuccess {
		t.Fatal("active account could not use its unchanged personal key", err)
	}
}
