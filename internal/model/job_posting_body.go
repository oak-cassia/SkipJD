package model

import "time"

// JobPostingBody stores the cleaned HTML body text extracted for a posting.
type JobPostingBody struct {
	ID           uint   `gorm:"primaryKey"`
	JobPostingID uint   `gorm:"not null;uniqueIndex"`
	Text         string `gorm:"type:longtext;not null"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
