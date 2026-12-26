package file

import (
	"errors"
	"testing"

	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"
	"ragflow/internal/storage"
)

func TestLinkedFileMutationWaitsBeforeChangingOriginal(t *testing.T) {
	for _, operation := range []string{"rename", "delete", "delete_folder"} {
		t.Run(operation, func(t *testing.T) {
			db := setupFolderTestDB(t)
			insertFolderTestFile(t, "source", "folder", "old.pdf")
			insertFolderTestDocument(t, "doc-a", "dataset-a", "old.pdf")
			insertFolderTestDocument(t, "doc-b", "dataset-b", "old.pdf")
			insertFolderTestFile2Document(t, "link-a", "source", "doc-a")
			insertFolderTestFile2Document(t, "link-b", "source", "doc-b")
			if err := db.Create(&entity.File{ID: "folder", ParentID: "root", Name: "folder", TenantID: "tenant-1", CreatedBy: "tenant-1", Type: FileTypeFolder}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&entity.File{}).Where("id = ?", "source").Update("location", "original.pdf").Error; err != nil {
				t.Fatal(err)
			}
			store := storage.NewMemoryStorage()
			if err := store.Put(t.Context(), "folder", "original.pdf", []byte("original fixture bytes")); err != nil {
				t.Fatal(err)
			}
			factory := storage.GetStorageFactory()
			previous := factory.GetStorage()
			factory.SetStorage(store)
			t.Cleanup(func() { factory.SetStorage(previous) })
			active := "dataset-b"
			if err := db.Create(&entity.EmbeddingMigration{ID: "migration", DatasetID: active, ActiveDatasetID: &active, TenantID: "tenant-1", OwnerID: "tenant-1", Phase: indexstate.Building, DrainRuns: entity.JSONMap{}}).Error; err != nil {
				t.Fatal(err)
			}
			ctx := fileTestContext(t, "tenant-1", "tenant-1")
			service := testFileService()
			var err error
			switch operation {
			case "rename":
				err = service.MoveFiles(ctx, []string{"source"}, "", "new.pdf")
			case "delete":
				err = service.DeleteFiles(ctx, []string{"source"})
			case "delete_folder":
				err = service.DeleteFiles(ctx, []string{"folder"})
			}
			if !errors.Is(err, indexstate.ErrPaused) {
				t.Fatalf("busy linked dataset did not reject %s: %v", operation, err)
			}
			var file entity.File
			if err := db.Take(&file, "id = ?", "source").Error; err != nil || file.Name != "old.pdf" {
				t.Fatalf("original file changed before admission: %v", err)
			}
			if !store.ObjExist(t.Context(), "folder", "original.pdf") {
				t.Fatal("original object removed before migration check")
			}
			for _, id := range []string{"doc-a", "doc-b"} {
				var doc entity.Document
				if err := db.Take(&doc, "id = ?", id).Error; err != nil || doc.Name == nil || *doc.Name != "old.pdf" {
					t.Fatalf("linked document changed: %s %v", id, err)
				}
			}
			var leases int64
			if err := db.Model(&entity.DatasetMutation{}).Count(&leases).Error; err != nil || leases != 0 {
				t.Fatalf("partial admission leaked: %d %v", leases, err)
			}
		})
	}
}

func TestFileRenameFailureRollsBackFileAndDocumentNames(t *testing.T) {
	db := setupFolderTestDB(t)
	insertFolderTestFile(t, "source", "folder", "old.pdf")
	insertFolderTestDocument(t, "doc", "dataset", "old.pdf")
	insertFolderTestFile2Document(t, "link", "source", "doc")
	if err := db.Exec(`CREATE TRIGGER fail_linked_rename BEFORE UPDATE OF name ON document BEGIN SELECT RAISE(FAIL, 'synthetic rename failure'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	err := testFileService().MoveFiles(fileTestContext(t, "tenant-1", "tenant-1"), []string{"source"}, "", "new.pdf")
	if err == nil {
		t.Fatal("linked document rename failure ignored")
	}
	var file entity.File
	if err := dao.DB.Take(&file, "id = ?", "source").Error; err != nil || file.Name != "old.pdf" {
		t.Fatalf("file rename was not rolled back: %v", err)
	}
}
