package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"skipjd/internal/model"
)

// CountJobPostingsBySource returns the total number of stored postings for source.
func (r *CrawlerRepository) CountJobPostingsBySource(ctx context.Context, source string) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).
		Model(&model.JobPosting{}).
		Where("source = ?", source).
		Count(&count).
		Error; err != nil {
		return 0, fmt.Errorf("count job postings: %w", err)
	}
	return count, nil
}

// CountByStatus returns how many postings have been recorded as sent vs skipped for userID.
func (r *UserNotificationLogRepository) CountByStatus(ctx context.Context, userID uint) (sent, skipped int64, err error) {
	rows := make([]struct {
		Status string
		Count  int64
	}, 0, 2)

	if err = r.db.WithContext(ctx).
		Model(&model.UserNotificationLog{}).
		Select("status, COUNT(*) AS count").
		Where("user_id = ?", userID).
		Group("status").
		Scan(&rows).
		Error; err != nil {
		return 0, 0, fmt.Errorf("count notification logs: %w", err)
	}

	for _, row := range rows {
		if row.Status == model.NotificationStatusSkipped {
			skipped += row.Count
		} else {
			sent += row.Count
		}
	}
	return sent, skipped, nil
}

// GetStatus returns the recorded status ("sent" or "skipped") for (userID, postingID),
// or "" if the posting has not been processed yet.
func (r *UserNotificationLogRepository) GetStatus(ctx context.Context, userID, postingID uint) (string, error) {
	var row model.UserNotificationLog
	err := r.db.WithContext(ctx).
		Select("status").
		Where("user_id = ? AND job_posting_id = ?", userID, postingID).
		Take(&row).
		Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get notification status: %w", err)
	}
	return row.Status, nil
}
