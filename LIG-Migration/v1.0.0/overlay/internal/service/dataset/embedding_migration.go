package dataset

import (
	"context"
	"errors"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"
	"ragflow/internal/permission"
	permissionresponse "ragflow/internal/permission/response"

	"gorm.io/gorm"
)

func (d *DatasetService) GetEmbeddingMigration(ctx context.Context, datasetID string) (*entity.EmbeddingMigration, common.ErrorCode, error) {
	if err := permission.NewDatabaseChecker(dao.DB).CheckResource(ctx,
		permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: datasetID}, permission.OperationRead); err != nil {
		code, err := permissionresponse.NormalizeHidden(err)
		return nil, code, err
	}
	job, err := indexstate.New(dao.DB).Latest(ctx, datasetID)
	if err != nil {
		return nil, common.CodeServerError, errors.New("cannot read embedding migration")
	}
	return job, common.CodeSuccess, nil
}

func (d *DatasetService) CancelEmbeddingMigration(ctx context.Context, datasetID, migrationID string) (common.ErrorCode, error) {
	code := common.CodeSuccess
	err := dao.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, accessCode, err := d.lockAccessibleDatasetForUpdate(ctx, tx, datasetID)
		if err != nil {
			code = accessCode
			return err
		}
		if err := indexstate.New(dao.DB).CancelLocked(ctx, tx, datasetID, migrationID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				code = common.CodeNotFound
				return errors.New("embedding migration not found")
			}
			code = common.CodeServerError
			return errors.New("cannot cancel embedding migration")
		}
		return nil
	})
	return code, err
}
