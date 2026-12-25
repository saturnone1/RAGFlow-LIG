package clientocr

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"ragflow/internal/permission"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RegisterRoutes authenticates both web sessions and individual API keys.
// There is no PC callback URL, per-device certificate, token or encryption keyring.
func RegisterRoutes(engine *gin.Engine, authenticate gin.HandlerFunc, db *gorm.DB) error {
	return registerRoutes(engine, authenticate, currentBroker(db))
}

func replyError(c *gin.Context, err error) {
	status, message := 503, "Personal OCR service or storage is unavailable"
	switch {
	case errors.Is(err, errStale), errors.Is(err, errInactive):
		status, message = 409, "OCR client, job lease or document run changed; reconnect or claim again"
	case errors.Is(err, ErrPending):
		status, message = 409, "The owner's OCR client is offline or not ready"
	case errors.Is(err, errInvalidResult):
		status, message = 400, "OCR result has invalid content or page coordinates"
	case errors.Is(err, permission.ErrPermissionDenied), errors.Is(err, permission.ErrResourceNotFound), errors.Is(err, permission.ErrMembershipNotFound):
		status, message = 403, "Document access is denied"
	}
	c.JSON(status, gin.H{"code": status, "message": message})
}

func decodeControl(c *gin.Context, target any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(new(any)) != io.EOF {
		c.JSON(400, gin.H{"code": 400, "message": "Invalid OCR protocol request; use the current personal client"})
		return false
	}
	return true
}

func registerRoutes(engine *gin.Engine, authenticate gin.HandlerFunc, b *broker) error {
	if err := b.db.AutoMigrate(&device{}, &job{}, &storedObject{}); err != nil {
		return err
	}
	noCache := func(c *gin.Context) { c.Header("Cache-Control", "private, no-store"); c.Next() }
	engine.GET("/v1/client_ocr/policy", noCache, func(c *gin.Context) {
		private := strings.EqualFold(os.Getenv("LIG_CLIENT_OCR_ONLY"), "true")
		parser := "DeepDOC"
		if private {
			parser = "Client-DeepDOC"
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"client_only": private, "default_parser": parser, "protocol": ProtocolVersion, "transport": "pull"}})
	})
	routes := engine.Group("/v1/client_ocr", noCache, authenticate)
	routes.Use(func(c *gin.Context) {
		if permission.UserIDFromContext(c.Request.Context()) == "" {
			c.AbortWithStatusJSON(401, gin.H{"code": 401, "message": "Authentication is required"})
			return
		}
		c.Next()
	})
	owner := func(c *gin.Context) string { return permission.UserIDFromContext(c.Request.Context()) }
	routes.GET("/devices", func(c *gin.Context) {
		var rows []device
		if err := b.db.WithContext(c.Request.Context()).Where("owner_id = ?", owner(c)).Order("engine").Find(&rows).Error; err != nil {
			replyError(c, err)
			return
		}
		items := make([]gin.H, 0, len(rows))
		for _, row := range rows {
			items = append(items, gin.H{"id": row.ID, "engine": row.Engine, "name": row.Name, "ready": row.Ready, "online": row.LastSeen.After(b.now().Add(-onlineDuration)), "last_seen": row.LastSeen})
		}
		c.JSON(200, gin.H{"code": 0, "data": items})
	})
	routes.POST("/devices", func(c *gin.Context) {
		var body struct {
			Engine     string `json:"engine"`
			InstanceID string `json:"instance_id"`
			Name       string `json:"name"`
			Ready      bool   `json:"ready"`
		}
		if !decodeControl(c, &body) {
			return
		}
		if !validEngine(body.Engine) || !instancePattern.MatchString(body.InstanceID) || utf8.RuneCountInString(body.Name) > 128 || strings.ContainsAny(body.Name, "\r\n\x00") {
			c.JSON(400, gin.H{"code": 400, "message": "Invalid OCR engine or instance"})
			return
		}
		row := device{ID: digest(owner(c) + "/" + body.Engine)[:32], OwnerID: owner(c), Engine: body.Engine, InstanceID: body.InstanceID, Name: body.Name, Ready: body.Ready, LastSeen: b.now()}
		err := b.db.WithContext(c.Request.Context()).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"instance_id", "name", "ready", "last_seen"})}).Create(&row).Error
		if err != nil {
			replyError(c, err)
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"id": row.ID, "engine": row.Engine, "protocol": ProtocolVersion, "transport": "pull"}})
	})
	routes.POST("/devices/:engine/heartbeat", func(c *gin.Context) {
		var body struct {
			InstanceID string `json:"instance_id"`
			Ready      bool   `json:"ready"`
		}
		if !decodeControl(c, &body) {
			return
		}
		row, err := b.registered(c.Request.Context(), owner(c), c.Param("engine"), body.InstanceID)
		if err != nil {
			replyError(c, err)
			return
		}
		updated := b.db.WithContext(c.Request.Context()).Model(&device{}).Where("id = ? AND instance_id = ?", row.ID, body.InstanceID).Updates(map[string]any{"ready": body.Ready, "last_seen": b.now()})
		if updated.Error != nil {
			replyError(c, updated.Error)
			return
		}
		if updated.RowsAffected != 1 {
			if _, err := b.registered(c.Request.Context(), owner(c), c.Param("engine"), body.InstanceID); err != nil {
				replyError(c, err)
				return
			}
		}
		c.JSON(200, gin.H{"code": 0})
	})
	routes.POST("/devices/:engine/disconnect", func(c *gin.Context) {
		var body struct {
			InstanceID string `json:"instance_id"`
		}
		if !decodeControl(c, &body) {
			return
		}
		row, err := b.registered(c.Request.Context(), owner(c), c.Param("engine"), body.InstanceID)
		if err != nil {
			replyError(c, err)
			return
		}
		updated := b.db.WithContext(c.Request.Context()).Model(&device{}).Where("id = ? AND instance_id = ?", row.ID, body.InstanceID).
			Updates(map[string]any{"ready": false, "last_seen": time.Unix(0, 0).UTC()})
		if updated.Error != nil {
			replyError(c, updated.Error)
			return
		}
		if updated.RowsAffected != 1 {
			if _, err := b.registered(c.Request.Context(), owner(c), c.Param("engine"), body.InstanceID); err != nil {
				replyError(c, err)
				return
			}
		}
		c.JSON(200, gin.H{"code": 0})
	})
	routes.POST("/devices/:engine/check", func(c *gin.Context) {
		var row device
		err := b.db.WithContext(c.Request.Context()).Where("owner_id = ? AND engine = ?", owner(c), c.Param("engine")).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			replyError(c, ErrPending)
			return
		}
		if err != nil {
			replyError(c, err)
			return
		}
		if !row.Ready || !row.LastSeen.After(b.now().Add(-onlineDuration)) {
			replyError(c, ErrPending)
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"ready": true, "transport": "pull", "last_seen": row.LastSeen}})
	})
	routes.DELETE("/devices/:engine", func(c *gin.Context) {
		if !validEngine(c.Param("engine")) {
			c.JSON(400, gin.H{"code": 400, "message": "Invalid OCR engine"})
			return
		}
		if err := b.db.WithContext(c.Request.Context()).Where("owner_id = ? AND engine = ?", owner(c), c.Param("engine")).Delete(&device{}).Error; err != nil {
			replyError(c, err)
			return
		}
		c.JSON(200, gin.H{"code": 0})
	})
	routes.POST("/devices/:engine/claim", func(c *gin.Context) {
		var body struct {
			InstanceID string `json:"instance_id"`
			ClaimID    string `json:"claim_id"`
		}
		if !decodeControl(c, &body) {
			return
		}
		if b.store == nil {
			replyError(c, errors.New("storage unavailable"))
			return
		}
		claimed, err := b.claim(c.Request.Context(), owner(c), c.Param("engine"), body.InstanceID, body.ClaimID)
		if err != nil {
			replyError(c, err)
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": claimed})
	})
	bindJob := func(c *gin.Context, finished bool) (job, bool) {
		if b.store == nil {
			replyError(c, errors.New("storage unavailable"))
			return job{}, false
		}
		row, err := b.bound(c.Request.Context(), owner(c), c.GetHeader("X-OCR-Instance"), c.GetHeader("X-OCR-Lease"), c.Param("id"), finished)
		if err != nil {
			replyError(c, err)
			return job{}, false
		}
		return row, true
	}
	routes.GET("/jobs/:id/input", func(c *gin.Context) {
		row, ok := bindJob(c, false)
		if !ok {
			return
		}
		binary, err := b.store.Get(c.Request.Context(), jobBucket, row.InputKey)
		if err != nil {
			replyError(c, err)
			return
		}
		// Recheck after object retrieval, which may have crossed a cancellation.
		if _, ok := bindJob(c, false); !ok {
			return
		}
		c.Header("Content-Disposition", `attachment; filename="ocr-input.pdf"`)
		c.Data(http.StatusOK, "application/pdf", binary)
	})
	routes.POST("/jobs/:id/renew", func(c *gin.Context) {
		row, ok := bindJob(c, false)
		if !ok {
			return
		}
		if err := b.renew(c.Request.Context(), row); err != nil {
			replyError(c, err)
			return
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"lease_seconds": int(leaseDuration.Seconds())}})
	})
	routes.PUT("/jobs/:id/result", func(c *gin.Context) {
		row, ok := bindJob(c, true)
		if !ok {
			return
		}
		var result Result
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&result) != nil || decoder.Decode(new(any)) != io.EOF {
			replyError(c, errInvalidResult)
			return
		}
		if err := b.complete(c.Request.Context(), row, &result); err != nil {
			replyError(c, err)
			return
		}
		c.JSON(200, gin.H{"code": 0})
	})
	routes.POST("/jobs/:id/failure", func(c *gin.Context) {
		row, ok := bindJob(c, true)
		if !ok {
			return
		}
		var body struct {
			Code string `json:"code"`
		}
		if !decodeControl(c, &body) {
			return
		}
		if body.Code != "ENGINE_NOT_READY" && body.Code != "OUT_OF_MEMORY" && body.Code != "PARSE_FAILED" && body.Code != "INPUT_INVALID" {
			c.JSON(400, gin.H{"code": 400, "message": "Invalid OCR failure code"})
			return
		}
		if err := b.fail(c.Request.Context(), row, body.Code); err != nil {
			replyError(c, err)
			return
		}
		c.JSON(200, gin.H{"code": 0})
	})
	return nil
}
