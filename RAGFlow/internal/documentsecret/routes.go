package documentsecret

import (
	"errors"
	"net/http"
	"strings"

	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RegisterRoutes exposes write-only passwords using the document's existing permissions.
func RegisterRoutes(engine *gin.Engine, authenticate gin.HandlerFunc, db *gorm.DB) error {
	if err := db.AutoMigrate(&passwordRecord{}); err != nil {
		return err
	}
	checker := permission.NewDatabaseChecker(db)
	routes := engine.Group("/v1/document_password", authenticate)
	routes.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if permission.UserIDFromContext(c.Request.Context()) == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "Sign in is required"})
			return
		}
		c.Next()
	})
	authorize := func(c *gin.Context, operation permission.Operation) (string, bool) {
		id := strings.TrimSpace(c.Param("document_id"))
		if id == "" || len(id) > 32 {
			c.JSON(400, gin.H{"code": 400, "message": "Invalid document ID"})
			return "", false
		}
		if err := checker.CheckResource(c.Request.Context(), permission.ResourceRef{Kind: permission.ResourceKindDocument, ID: id}, operation); err != nil {
			c.JSON(403, gin.H{"code": 403, "message": "Document is unavailable or access is denied"})
			return "", false
		}
		return id, true
	}
	routes.GET("/:document_id", func(c *gin.Context) {
		id, ok := authorize(c, permission.OperationRead)
		if !ok {
			return
		}
		var row passwordRecord
		err := db.WithContext(c.Request.Context()).Where("document_id = ?", id).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			var doc entity.Document
			err = db.WithContext(c.Request.Context()).Select("parser_config").Where("id = ?", id).Take(&doc).Error
			row.Ciphertext = storedPassword(doc.ParserConfig)
		}
		if err != nil {
			c.JSON(503, gin.H{"code": 503, "message": "Document password storage is unavailable"})
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"configured": row.Ciphertext != ""}})
	})
	routes.PUT("/:document_id", func(c *gin.Context) {
		id, ok := authorize(c, permission.OperationUpdate)
		if !ok {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
		var request struct {
			Password string `json:"password"`
			Clear    bool   `json:"clear"`
		}
		if c.ShouldBindJSON(&request) != nil || (request.Clear && request.Password != "") {
			c.JSON(400, gin.H{"code": 400, "message": "Provide a password or clear, not both"})
			return
		}
		if err := save(c.Request.Context(), db, id, request.Password, request.Clear); err != nil {
			status, message := 503, "Document password could not be saved; check the shared server secret"
			if errors.Is(err, ErrInvalidPassword) {
				status, message = 400, ErrInvalidPassword.Error()
			}
			c.JSON(status, gin.H{"code": status, "message": message})
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"configured": !request.Clear}})
	})
	return nil
}
