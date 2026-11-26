package file

import (
	"context"
	"sort"

	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"
	"ragflow/internal/permission"
)

// withLinkedDatasetMutation admits every linked dataset before any original
// file, storage object or document is changed, including folder descendants.
func (s *FileService) withLinkedDatasetMutation(ctx context.Context, files []*entity.File, apply func(context.Context) error) error {
	fileIDs := make(map[string]bool)
	for _, file := range files {
		fileIDs[file.ID] = true
		if file.Type == FileTypeFolder {
			children, err := s.fileDAO.ListDescendants(ctx, dao.DB, file.ID)
			if err != nil {
				return err
			}
			for _, child := range children {
				fileIDs[child.ID] = true
			}
		}
	}
	ids := make([]string, 0, len(fileIDs))
	for id := range fileIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	datasets := make(map[string]bool)
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		var documents []entity.Document
		if err := dao.DB.WithContext(ctx).Model(&entity.Document{}).
			Select("document.id", "document.kb_id").
			Joins("JOIN file2document ON file2document.document_id = document.id").
			Where("file2document.file_id IN ?", ids[start:end]).Distinct().Find(&documents).Error; err != nil {
			return err
		}
		for _, document := range documents {
			datasets[document.KbID] = true
		}
	}
	if len(datasets) == 0 {
		return apply(ctx)
	}
	datasetIDs := make([]string, 0, len(datasets))
	for id := range datasets {
		datasetIDs = append(datasetIDs, id)
	}
	sort.Strings(datasetIDs)
	checker := permission.NewDatabaseChecker(dao.DB)
	for _, id := range datasetIDs {
		if err := checker.CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: id}, permission.OperationUpdate); err != nil {
			return err
		}
	}
	return indexstate.New(dao.DB).WithMutation(ctx, datasetIDs, apply)
}
