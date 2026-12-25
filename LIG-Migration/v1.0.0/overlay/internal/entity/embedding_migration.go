package entity

import "time"

// EmbeddingMigration records an owned shadow-index build without provider secrets.
// Completed rows retain generation identities so physical stores are never reused.
type EmbeddingMigration struct {
	ID                  string     `gorm:"size:32;primaryKey" json:"id"`
	DatasetID           string     `gorm:"size:32;not null;index" json:"dataset_id"`
	ActiveDatasetID     *string    `gorm:"size:32;uniqueIndex:lig_embedding_active_dataset" json:"-"`
	TenantID            string     `gorm:"size:32;not null" json:"-"`
	OwnerID             string     `gorm:"size:32;not null" json:"-"`
	Phase               string     `gorm:"size:24;not null;index" json:"phase"`
	SourceGeneration    uint64     `gorm:"not null" json:"-"`
	TargetGeneration    uint64     `gorm:"not null" json:"-"`
	SourceEmbeddingID   string     `gorm:"size:128;not null" json:"-"`
	SourceTenantModelID string     `gorm:"size:32;not null" json:"-"`
	TargetEmbeddingID   string     `gorm:"size:128;not null" json:"target_embedding_id"`
	TargetTenantModelID string     `gorm:"size:32;not null" json:"target_tenant_model_id"`
	DrainRuns           JSONMap    `gorm:"type:json;not null" json:"-"`
	ProcessedChunks     int64      `gorm:"not null;default:0" json:"processed_chunks"`
	PlanReady           bool       `gorm:"not null;default:false" json:"-"`
	TotalChunks         int64      `gorm:"not null;default:0" json:"total_chunks"`
	VectorDimension     int        `gorm:"not null;default:0" json:"vector_dimension"`
	WorkerID            string     `gorm:"size:32;not null;default:''" json:"-"`
	LeaseUntil          *time.Time `json:"-"`
	VerifiedAt          *time.Time `json:"-"`
	ValidationDigest    string     `gorm:"size:64;not null;default:''" json:"-"`
	Failure             string     `gorm:"size:512;not null;default:''" json:"message"`
	CreatedAt           time.Time  `gorm:"not null;index" json:"created_at"`
	UpdatedAt           time.Time  `gorm:"not null" json:"updated_at"`
	FinishedAt          *time.Time `json:"finished_at,omitempty"`
}

func (EmbeddingMigration) TableName() string { return "lig_embedding_migration" }
