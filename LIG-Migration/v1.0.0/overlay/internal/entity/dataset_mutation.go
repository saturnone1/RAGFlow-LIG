package entity

import "time"

// DatasetMutation is an internal, renewable write admission, not a client key.
// An interrupted API request expires instead of blocking an index build forever.
type DatasetMutation struct {
	ID         string    `gorm:"size:32;primaryKey"`
	DatasetID  string    `gorm:"size:32;not null;index"`
	Generation uint64    `gorm:"not null"`
	Deleting   bool      `gorm:"not null;default:false"`
	ExpiresAt  time.Time `gorm:"not null;index"`
}

func (DatasetMutation) TableName() string { return "lig_dataset_mutation" }
