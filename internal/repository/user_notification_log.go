package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"skipjd/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UserNotificationLogRepository persists per-user sent/skipped posting logs
// to enforce process-once semantics across runs.
type UserNotificationLogRepository struct {
	db *gorm.DB
}

// NewUserNotificationLogRepository creates a UserNotificationLogRepository backed by db.
func NewUserNotificationLogRepository(db *gorm.DB) *UserNotificationLogRepository {
	return &UserNotificationLogRepository{db: db}
}

// EnsureUser inserts a user row if it does not already exist so foreign key
// constraints on user_notification_logs are satisfied in local SQLite mode.
func (r *UserNotificationLogRepository) EnsureUser(ctx context.Context, userID uint, email string) error {
	if userID == 0 {
		return errors.New("ensure user: userID must be > 0")
	}
	if email == "" {
		email = fmt.Sprintf("user-%d@local.skipjd", userID)
	}
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&model.User{
			ID:       userID,
			Email:    email,
			Name:     "Local User",
			IsActive: true,
		}).Error
}

// GetSentPostingIDs returns the set of JobPosting IDs already recorded (sent or
// skipped) for the given user.
func (r *UserNotificationLogRepository) GetSentPostingIDs(ctx context.Context, userID uint) (map[uint]struct{}, error) {
	rows := make([]struct{ JobPostingID uint }, 0)
	if err := r.db.WithContext(ctx).
		Model(&model.UserNotificationLog{}).
		Select("job_posting_id").
		Where("user_id = ?", userID).
		Find(&rows).
		Error; err != nil {
		return nil, fmt.Errorf("get sent posting ids: %w", err)
	}
	out := make(map[uint]struct{}, len(rows))
	for _, row := range rows {
		out[row.JobPostingID] = struct{}{}
	}
	return out, nil
}

// FilterUnsentPostings returns the subset of candidates with no notification
// log row for the user — i.e. postings never processed for them. Order is
// preserved.
func (r *UserNotificationLogRepository) FilterUnsentPostings(ctx context.Context, userID uint, candidates []model.JobPosting) ([]model.JobPosting, error) {
	sent, err := r.GetSentPostingIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	fresh := make([]model.JobPosting, 0, len(candidates))
	for i := range candidates {
		if _, was := sent[candidates[i].ID]; was {
			continue
		}
		fresh = append(fresh, candidates[i])
	}
	return fresh, nil
}

// Record inserts notification log rows with status="sent" for all postingIDs at sentAt.
// Uses OnConflict DoNothing so re-running against the same posting set is safe.
func (r *UserNotificationLogRepository) Record(ctx context.Context, userID uint, postingIDs []uint, sentAt time.Time) error {
	return r.RecordWithStatus(ctx, userID, postingIDs, model.NotificationStatusSent, sentAt)
}

// RecordWithStatus inserts notification log rows with the given status ("sent" or "skipped").
// Uses OnConflict DoNothing so existing rows are never overwritten.
func (r *UserNotificationLogRepository) RecordWithStatus(
	ctx context.Context,
	userID uint,
	postingIDs []uint,
	status string,
	sentAt time.Time,
) error {
	if userID == 0 {
		return errors.New("record notifications: userID must be > 0")
	}
	if len(postingIDs) == 0 {
		return nil
	}
	if status == "" {
		status = model.NotificationStatusSent
	}
	rows := make([]model.UserNotificationLog, 0, len(postingIDs))
	for _, id := range postingIDs {
		rows = append(rows, model.UserNotificationLog{
			UserID:       userID,
			JobPostingID: id,
			Status:       status,
			SentAt:       sentAt,
		})
	}
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&rows).
		Error
}
