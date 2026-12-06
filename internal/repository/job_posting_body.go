package repository

import (
	"context"
	"errors"

	"skipjd/internal/model"

	"gorm.io/gorm"
)

// UpsertJobPostingBody inserts or updates the extracted HTML body text for a posting.
func (r *CrawlerRepository) UpsertJobPostingBody(ctx context.Context, jobPostingID uint, text string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing model.JobPostingBody
		err := tx.Where("job_posting_id = ?", jobPostingID).Take(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tx.Create(&model.JobPostingBody{
				JobPostingID: jobPostingID,
				Text:         text,
			}).Error
		}

		return tx.Model(&existing).Update("text", text).Error
	})
}
