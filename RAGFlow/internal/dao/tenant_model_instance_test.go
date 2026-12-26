//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package dao

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"ragflow/internal/entity"
)

func TestTenantModelInstanceLongAPIKey(t *testing.T) {
	parsed, err := schema.Parse(&entity.TenantModelInstance{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	field := parsed.LookUpField("api_key")
	if field == nil || field.DataType != "text" || field.Size != 0 {
		t.Fatal("API credentials must use text storage, not a bounded varchar")
	}
	db := setupTenantModelInstanceDAOTestDB(t)
	dao := NewTenantModelInstanceDAO()
	key := "public-test-only." + strings.Repeat("long-jwt-segment", 2048)
	instance := &entity.TenantModelInstance{ID: "long-key", InstanceName: "long-key", ProviderID: "fixture", APIKey: key}
	if err := dao.Create(t.Context(), db, instance); err != nil {
		t.Fatal("long API key creation failed")
	}
	var stored entity.TenantModelInstance
	if err := db.First(&stored, "id = ?", instance.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.APIKey != key {
		t.Fatal("API key was truncated during creation")
	}
	updated := key + ".updated"
	if err := dao.UpdateByID(t.Context(), db, instance.ID, map[string]interface{}{"api_key": updated}); err != nil {
		t.Fatal("long API key update failed")
	}
	if err := db.First(&stored, "id = ?", instance.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.APIKey != updated {
		t.Fatal("API key was truncated during update")
	}
}

func setupTenantModelInstanceDAOTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	if err = db.AutoMigrate(&entity.TenantModelInstance{}, &entity.TenantModel{}, &entity.Knowledgebase{}, &entity.EmbeddingMigration{}); err != nil {
		t.Fatalf("failed to migrate tenant_model_instance: %v", err)
	}
	return db
}

func seedTenantModelInstance(t *testing.T, db *gorm.DB, instance *entity.TenantModelInstance) {
	t.Helper()
	if err := db.Create(instance).Error; err != nil {
		t.Fatalf("failed to seed tenant model instance: %v", err)
	}
}

// The random-token primary keys make the storage order unrelated to creation
// time, so the DAO must sort by create_time explicitly (mirroring Python's
// list_provider_instances).
func TestTenantModelInstanceDAOGetAllInstancesByProviderIDOrdersByCreateTimeDesc(t *testing.T) {
	db := setupTenantModelInstanceDAOTestDB(t)

	mkTime := func(v int64) *int64 { return &v }
	// Inserted so that primary-key order differs from creation order.
	seedTenantModelInstance(t, db, &entity.TenantModelInstance{ID: "c-instance-middle", InstanceName: "middle", ProviderID: "provider-1", APIKey: "k", BaseModel: entity.BaseModel{CreateTime: mkTime(2000)}})
	seedTenantModelInstance(t, db, &entity.TenantModelInstance{ID: "a-instance-oldest", InstanceName: "oldest", ProviderID: "provider-1", APIKey: "k", BaseModel: entity.BaseModel{CreateTime: mkTime(1000)}})
	seedTenantModelInstance(t, db, &entity.TenantModelInstance{ID: "b-instance-newest", InstanceName: "newest", ProviderID: "provider-1", APIKey: "k", BaseModel: entity.BaseModel{CreateTime: mkTime(3000)}})
	seedTenantModelInstance(t, db, &entity.TenantModelInstance{ID: "d-other-provider", InstanceName: "other", ProviderID: "provider-2", APIKey: "k", BaseModel: entity.BaseModel{CreateTime: mkTime(4000)}})

	instances, err := NewTenantModelInstanceDAO().GetAllInstancesByProviderID(t.Context(), db, "provider-1")
	if err != nil {
		t.Fatalf("failed to list instances: %v", err)
	}

	var names []string
	for _, instance := range instances {
		names = append(names, instance.InstanceName)
	}
	// Pin the provider filter explicitly: the provider-2 row must be absent.
	if slices.Contains(names, "other") {
		t.Fatalf("expected only provider-1 instances, got %v", names)
	}
	want := []string{"newest", "middle", "oldest"}
	if len(names) != len(want) {
		t.Fatalf("expected %d instances, got %v", len(want), names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("expected instance order %v, got %v", want, names)
		}
	}
}

func TestTenantModelInstanceDAOCreateUsesCallerTransaction(t *testing.T) {
	db := setupTenantModelInstanceDAOTestDB(t)
	dao := NewTenantModelInstanceDAO()
	instance := &entity.TenantModelInstance{
		ID: "transactional-instance", InstanceName: "transactional", ProviderID: "provider-1",
		APIKey: "key", Status: "active", Extra: "{}",
	}

	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin transaction: %v", tx.Error)
	}
	if err := dao.Create(t.Context(), tx, instance); err != nil {
		t.Fatalf("create instance inside caller transaction: %v", err)
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatalf("rollback caller transaction: %v", err)
	}
	var count int64
	if err := db.Model(&entity.TenantModelInstance{}).Where("id = ?", instance.ID).Count(&count).Error; err != nil {
		t.Fatalf("count created instances: %v", err)
	}
	if count != 0 {
		t.Fatalf("instance count after rollback = %d, want 0", count)
	}

	if err := dao.Create(t.Context(), db, instance); err != nil {
		t.Fatalf("create instance with DAO-managed transaction: %v", err)
	}
	if err := db.Model(&entity.TenantModelInstance{}).Where("id = ?", instance.ID).Count(&count).Error; err != nil {
		t.Fatalf("count committed instances: %v", err)
	}
	if count != 1 {
		t.Fatalf("instance count after DAO transaction = %d, want 1", count)
	}
}
