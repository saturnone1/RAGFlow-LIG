package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"
	"ragflow/internal/permission"
	permissionresponse "ragflow/internal/permission/response"

	"github.com/gin-gonic/gin"
)

// DatasetMutationAdmission fences object/SQL side effects as well as final
// vector writes. Search, settings and cancellation do not take a write lease.
func DatasetMutationAdmission() gin.HandlerFunc {
	return func(c *gin.Context) {
		method, path := c.Request.Method, c.FullPath()
		if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions ||
			strings.HasSuffix(path, "/search") || strings.HasSuffix(path, "/embedding/check") ||
			strings.Contains(path, "/embedding-migration/") || strings.HasSuffix(path, "/documents/stop") ||
			(method == http.MethodPut && strings.HasSuffix(path, "/:dataset_id")) ||
			(method == http.MethodDelete && strings.HasSuffix(path, "/:dataset_id/chunks")) {
			c.Next()
			return
		}
		id := c.Param("dataset_id")
		if id == "" {
			c.Next()
			return
		}
		admitDatasetMutation(c, []string{id})
	}
}

// DocumentMutationAdmission covers the global document routes used by the UI,
// whose IDs are not nested below a dataset path.
func DocumentMutationAdmission() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
			c.Next()
			return
		}
		var ids []string
		if id := c.Param("id"); id != "" {
			ids = []string{id}
		}
		if strings.HasSuffix(c.FullPath(), "/documents/ingest") {
			body, err := io.ReadAll(io.LimitReader(c.Request.Body, common.GetMaxJSONRequestBodyBytes()+1))
			if err != nil || int64(len(body)) > common.GetMaxJSONRequestBodyBytes() {
				common.RespondError(c, common.CodeBadRequest, "invalid document request body")
				c.Abort()
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
			var input struct {
				DocIDs []string        `json:"doc_ids"`
				Run    json.RawMessage `json:"run"`
			}
			if err := json.Unmarshal(body, &input); err != nil {
				common.RespondError(c, common.CodeBadRequest, "invalid document request")
				c.Abort()
				return
			}
			run, err := documentRun(input.Run)
			if err != nil {
				common.RespondError(c, common.CodeBadRequest, err.Error())
				c.Abort()
				return
			}
			if run == string(entity.TaskStatusCancel) {
				c.Next()
				return
			}
			ids = input.DocIDs
		}
		if len(ids) == 0 {
			c.Next()
			return
		}
		var documents []entity.Document
		if err := dao.DB.WithContext(c.Request.Context()).Select("id", "kb_id").Where("id IN ?", ids).Find(&documents).Error; err != nil {
			common.RespondError(c, common.CodeServerError, "cannot resolve document writes")
			c.Abort()
			return
		}
		checker := permission.NewDatabaseChecker(dao.DB)
		var datasets []string
		for _, doc := range documents {
			if err := checker.CheckResource(c.Request.Context(), permission.ResourceRef{Kind: permission.ResourceKindDocument, ID: doc.ID}, permission.OperationUpdate); err != nil {
				code, err := permissionresponse.NormalizeHidden(err)
				common.RespondError(c, code, err.Error())
				c.Abort()
				return
			}
			datasets = append(datasets, doc.KbID)
		}
		if len(datasets) == 0 {
			c.Next()
			return
		}
		admitDatasetMutation(c, datasets)
	}
}

func documentRun(raw json.RawMessage) (string, error) {
	run := string(bytes.TrimSpace(raw))
	if strings.HasPrefix(run, `"`) {
		if err := json.Unmarshal(raw, &run); err != nil {
			return "", errors.New("invalid document run: expected 0, 1 or 2")
		}
	}
	switch run {
	case string(entity.TaskStatusUnstart), string(entity.TaskStatusRunning), string(entity.TaskStatusCancel):
		return run, nil
	default:
		return "", errors.New("invalid document run: expected 0, 1 or 2")
	}
}

func admitDatasetMutation(c *gin.Context, ids []string) {
	checker := permission.NewDatabaseChecker(dao.DB)
	for _, id := range ids {
		if err := checker.CheckResource(c.Request.Context(), permission.ResourceRef{Kind: permission.ResourceKindDataset, ID: id}, permission.OperationUpdate); err != nil {
			code, err := permissionresponse.NormalizeHidden(err)
			common.RespondError(c, code, err.Error())
			c.Abort()
			return
		}
	}
	err := indexstate.New(dao.DB).WithMutation(c.Request.Context(), ids, func(ctx context.Context) error {
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		return nil
	})
	if err != nil {
		if errors.Is(err, indexstate.ErrPaused) {
			common.RespondError(c, common.CodeConflict, err.Error())
		} else {
			common.RespondError(c, common.CodeServerError, "cannot admit dataset mutation")
		}
		c.Abort()
	}
}
