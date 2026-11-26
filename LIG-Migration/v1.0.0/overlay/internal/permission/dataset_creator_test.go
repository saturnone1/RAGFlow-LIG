//go:build !enterprise

package permission

import (
	"errors"
	"testing"

	"ragflow/internal/entity"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestDatasetCreatorOwnsPrivateAndSharedResources(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.Knowledgebase{}, &entity.UserTenant{}, &entity.Document{}); err != nil {
		t.Fatal(err)
	}
	valid := string(entity.StatusValid)
	for _, row := range []entity.UserTenant{
		{ID: "owner", UserID: "team-owner", TenantID: "team", Role: string(RoleOwner), Status: &valid},
		{ID: "creator", UserID: "creator", TenantID: "team", Role: string(RoleNormal), Status: &valid},
		{ID: "reader", UserID: "reader", TenantID: "team", Role: string(RoleNormal), Status: &valid},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, visibility := range []string{"me", "team"} {
		kb := entity.Knowledgebase{ID: visibility, TenantID: "team", CreatedBy: "creator", Permission: visibility, Status: &valid}
		if err := db.Create(&kb).Error; err != nil {
			t.Fatal(err)
		}
		doc := entity.Document{ID: "doc-" + visibility, KbID: visibility, CreatedBy: "creator", ParserConfig: entity.JSONMap{}, Status: &valid}
		if err := db.Create(&doc).Error; err != nil {
			t.Fatal(err)
		}
	}
	checker := newCommunityDatabaseChecker(db)
	for _, actor := range []string{"creator", "team-owner", "reader", "outsider"} {
		ctx := WithIdentity(t.Context(), actor, "team")
		for _, visibility := range []string{"me", "team"} {
			wantRead := actor == "creator" || visibility == "team" && actor != "outsider"
			for _, ref := range []ResourceRef{{Kind: ResourceKindDataset, ID: visibility}, {Kind: ResourceKindDocument, ID: "doc-" + visibility}} {
				for _, op := range []Operation{OperationRead, OperationUpdate, OperationDelete} {
					want := actor == "creator" || op == OperationRead && wantRead
					err := checker.CheckResource(ctx, ref, op)
					if want && err != nil || !want && !errors.Is(err, ErrPermissionDenied) {
						t.Errorf("%s %s %s: %v", actor, ref, op, err)
					}
				}
			}
		}
		query, err := checker.QueryScope(ctx, ScopeQuery{Kind: ResourceKindDataset, Operation: OperationRead})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		if err := query.Apply(db.Model(&entity.Knowledgebase{})).Order("id").Pluck("id", &ids).Error; err != nil {
			t.Fatal(err)
		}
		want := 1
		if actor == "creator" {
			want = 2
		} else if actor == "outsider" {
			want = 0
		}
		if len(ids) != want || actor != "creator" && len(ids) > 0 && ids[0] != "team" {
			t.Errorf("%s listing: %v", actor, ids)
		}
	}
}
