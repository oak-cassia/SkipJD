package main

import (
	"testing"

	"skipjd/internal/eval"
	"skipjd/internal/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildEvalSectionsPartitionsPreferredRecommendedAndSkipped(t *testing.T) {
	postings := map[uint]model.JobPosting{
		1: {ID: 1, Company: "㈜크래프톤", Title: "Preferred Low Score"},
		2: {ID: 2, Company: "시프트업", Title: "High Score"},
		3: {ID: 3, Company: "네오위즈", Title: "Medium Score"},
		4: {ID: 4, Company: "스마일게이트", Title: "Below Threshold"},
		5: {ID: 5, Company: "이미보낸회사", Title: "Already Sent"},
	}

	evals := []eval.Evaluation{
		{PostingID: 1, FitScore: 45, OneLineSummary: "선호회사지만 점수 낮음"},
		{PostingID: 2, FitScore: 90, OneLineSummary: "최상위"},
		{PostingID: 3, FitScore: 72, OneLineSummary: "추천 2순위"},
		{PostingID: 4, FitScore: 50, OneLineSummary: "임계치 미달"},
		{PostingID: 5, FitScore: 95, OneLineSummary: "이미 발송됨"},
		{PostingID: 999, FitScore: 80, OneLineSummary: "DB에 없음"},
	}

	alreadySent := map[uint]struct{}{5: {}}

	sections, sentIDs, skippedIDs := buildEvalSections(
		evals,
		postings,
		alreadySent,
		[]string{"크래프톤"},
		60,
		1, // cap recommended at top 1 → posting 3 spills into skippedIDs
	)

	require.Len(t, sections, 2)
	// Section 0: preferred companies always included even below minScore.
	require.Len(t, sections[0].Items, 1)
	assert.Equal(t, uint(1), sections[0].Items[0].Posting.ID)

	// Section 1: recommended capped at topN=1, highest score first.
	require.Len(t, sections[1].Items, 1)
	assert.Equal(t, uint(2), sections[1].Items[0].Posting.ID)

	assert.Equal(t, []uint{1, 2}, sentIDs)
	assert.ElementsMatch(t, []uint{3, 4}, skippedIDs)
}
