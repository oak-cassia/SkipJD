package model

import "time"

const (
	// NotificationStatusSent marks postings actually included in a digest email.
	NotificationStatusSent = "sent"
	// NotificationStatusSkipped marks postings evaluated below threshold or
	// manually marked seen so they are not re-evaluated on subsequent runs.
	NotificationStatusSkipped = "skipped"
)

// UserNotificationLog records that a job posting has been processed for a
// user (either sent in a digest or skipped after evaluation). The composite
// primary key (UserID, JobPostingID) enforces process-once semantics via
// OnConflict DoNothing.
type UserNotificationLog struct {
	UserID       uint       `gorm:"primaryKey;autoIncrement:false"`
	JobPostingID uint       `gorm:"primaryKey;autoIncrement:false"`
	Status       string     `gorm:"size:16;not null;default:'sent'"`
	SentAt       time.Time  `gorm:"not null"`
	User         User       `gorm:"constraint:OnDelete:CASCADE;foreignKey:UserID;references:ID"`
	JobPosting   JobPosting `gorm:"constraint:OnDelete:CASCADE;foreignKey:JobPostingID;references:ID"`
}
