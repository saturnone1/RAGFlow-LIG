package handler

import (
	"github.com/gin-gonic/gin"
	"ragflow/internal/common"
)

func (h *DatasetsHandler) GetEmbeddingMigration(c *gin.Context) {
	if _, code, message := GetUser(c); code != common.CodeSuccess {
		common.RespondError(c, code, message)
		return
	}
	job, code, err := h.datasetsService.GetEmbeddingMigration(c.Request.Context(), c.Param("dataset_id"))
	if err != nil {
		common.RespondError(c, code, err.Error())
		return
	}
	c.JSON(200, gin.H{"code": common.CodeSuccess, "message": "success", "data": job})
}

func (h *DatasetsHandler) CancelEmbeddingMigration(c *gin.Context) {
	if _, code, message := GetUser(c); code != common.CodeSuccess {
		common.RespondError(c, code, message)
		return
	}
	code, err := h.datasetsService.CancelEmbeddingMigration(c.Request.Context(), c.Param("dataset_id"), c.Param("migration_id"))
	if err != nil {
		common.RespondError(c, code, err.Error())
		return
	}
	common.RespondSuccess(c, true, "success")
}
