package repository

import (
	"context"
	"fmt"
	"time"

	"skipjd/internal/gamejob"
	"skipjd/internal/model"
)

// GetPostingsByIDs returns JobPosting rows keyed by ID.
func (r *CrawlerRepository) GetPostingsByIDs(ctx context.Context, ids []uint) (map[uint]model.JobPosting, error) {
	if len(ids) == 0 {
		return map[uint]model.JobPosting{}, nil
	}

	rows := make([]model.JobPosting, 0, len(ids))
	if err := r.db.WithContext(ctx).
		Where("id IN ?", ids).
		Find(&rows).
		Error; err != nil {
		return nil, fmt.Errorf("get postings by ids: %w", err)
	}

	out := make(map[uint]model.JobPosting, len(rows))
	for i := range rows {
		out[rows[i].ID] = rows[i]
	}
	return out, nil
}

// GetBodiesByPostingIDs returns JobPostingBody rows keyed by JobPostingID.
func (r *CrawlerRepository) GetBodiesByPostingIDs(ctx context.Context, postingIDs []uint) (map[uint]model.JobPostingBody, error) {
	if len(postingIDs) == 0 {
		return map[uint]model.JobPostingBody{}, nil
	}

	rows := make([]model.JobPostingBody, 0, len(postingIDs))
	if err := r.db.WithContext(ctx).
		Where("job_posting_id IN ?", postingIDs).
		Find(&rows).
		Error; err != nil {
		return nil, fmt.Errorf("get bodies by posting ids: %w", err)
	}

	out := make(map[uint]model.JobPostingBody, len(rows))
	for i := range rows {
		out[rows[i].JobPostingID] = rows[i]
	}
	return out, nil
}

// GetImagesByPostingIDs returns JobPostingImage slices keyed by JobPostingID,
// ordered by OrderIndex ascending within each posting.
func (r *CrawlerRepository) GetImagesByPostingIDs(ctx context.Context, postingIDs []uint) (map[uint][]model.JobPostingImage, error) {
	if len(postingIDs) == 0 {
		return map[uint][]model.JobPostingImage{}, nil
	}

	rows := make([]model.JobPostingImage, 0)
	if err := r.db.WithContext(ctx).
		Where("job_posting_id IN ?", postingIDs).
		Order("job_posting_id ASC, order_index ASC").
		Find(&rows).
		Error; err != nil {
		return nil, fmt.Errorf("get images by posting ids: %w", err)
	}

	out := make(map[uint][]model.JobPostingImage, len(postingIDs))
	for i := range rows {
		pid := rows[i].JobPostingID
		out[pid] = append(out[pid], rows[i])
	}
	return out, nil
}

// GetDutyCodesByPostingIDs returns normalized duty code slices keyed by JobPostingID.
func (r *CrawlerRepository) GetDutyCodesByPostingIDs(ctx context.Context, postingIDs []uint) (map[uint][]int, error) {
	if len(postingIDs) == 0 {
		return map[uint][]int{}, nil
	}

	rows := make([]model.JobPostingDuty, 0)
	if err := r.db.WithContext(ctx).
		Where("job_posting_id IN ?", postingIDs).
		Find(&rows).
		Error; err != nil {
		return nil, fmt.Errorf("get duty codes by posting ids: %w", err)
	}

	grouped := make(map[uint][]int, len(postingIDs))
	for i := range rows {
		pid := rows[i].JobPostingID
		grouped[pid] = append(grouped[pid], rows[i].DutyCode)
	}
	for pid, codes := range grouped {
		grouped[pid] = gamejob.NormalizeDutyCodes(codes)
	}
	return grouped, nil
}

// ListRecentPostingsMissingDetail returns postings seen on or after since that
// have neither a JobPostingBody row nor any JobPostingImage row, ordered by
// LastSeenAt descending. Used to backfill details after transient scrape errors.
func (r *CrawlerRepository) ListRecentPostingsMissingDetail(
	ctx context.Context,
	source string,
	since time.Time,
	limit int,
) ([]model.JobPosting, error) {
	postings := make([]model.JobPosting, 0)
	query := r.db.WithContext(ctx).
		Model(&model.JobPosting{}).
		Joins("LEFT JOIN job_posting_bodies ON job_posting_bodies.job_posting_id = job_postings.id").
		Joins("LEFT JOIN job_posting_images ON job_posting_images.job_posting_id = job_postings.id").
		Where("job_postings.source = ? AND job_postings.last_seen_at >= ?", source, since).
		Where("job_posting_bodies.id IS NULL AND job_posting_images.id IS NULL").
		Order("job_postings.last_seen_at DESC").
		Order("job_postings.id DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if err := query.Find(&postings).Error; err != nil {
		return nil, fmt.Errorf("list postings missing detail: %w", err)
	}
	return postings, nil
}
