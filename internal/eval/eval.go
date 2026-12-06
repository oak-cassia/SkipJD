// Package eval defines the JSON exchange contract between `skipjd pending`,
// external evaluators (agent Skills or LLM API workers), and `skipjd notify`.
package eval

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// PendingOutput is the top-level JSON document emitted by `skipjd pending`.
type PendingOutput struct {
	GeneratedAt time.Time        `json:"generated_at"`
	Profile     PendingProfile   `json:"profile"`
	Total       int              `json:"total"`
	Postings    []PendingPosting `json:"postings"`
}

// PendingProfile summarizes user preferences relevant to an evaluator.
type PendingProfile struct {
	Email              string   `json:"email"`
	DutyCodes          []int    `json:"duty_codes"`
	ExperienceYears    *int     `json:"experience_years,omitempty"`
	PreferredCompanies []string `json:"preferred_companies,omitempty"`
	ResumeFiles        []string `json:"resume_files,omitempty"`
	MinFitScore        int      `json:"min_fit_score"`
}

// PendingPosting bundles a filtered posting's metadata, HTML body, and
// image URLs / locally cached image paths for 1-Pass multimodal evaluation.
type PendingPosting struct {
	ID                 uint     `json:"posting_id"`
	Title              string   `json:"title"`
	Company            string   `json:"company"`
	URL                string   `json:"url"`
	ClosingDate        string   `json:"closing_date"`
	MinExperienceYears *int     `json:"min_experience_years,omitempty"`
	CareerType         string   `json:"career_type,omitempty"`
	Location           string   `json:"location,omitempty"`
	EmploymentType     string   `json:"employment_type,omitempty"`
	DutyCodes          []int    `json:"duty_codes,omitempty"`
	IsPreferredCompany bool     `json:"is_preferred_company"`
	NeedsImageReview   bool     `json:"needs_image_review"`
	BodyText           string   `json:"body_text,omitempty"`
	ImageURLs          []string `json:"image_urls,omitempty"`
	ImagePaths         []string `json:"image_paths,omitempty"`
}

// ResultFile is the JSON document consumed by `skipjd notify --eval-file`.
type ResultFile struct {
	Items []Evaluation `json:"items"`
}

// Evaluation holds the 1-Pass semantic fit assessment for one job posting.
type Evaluation struct {
	PostingID      uint     `json:"posting_id"`
	FitScore       int      `json:"fit_score"`
	OneLineSummary string   `json:"one_line_summary"`
	MatchReasons   []string `json:"match_reasons"`
	Gaps           []string `json:"gaps"`
}

// LoadResultFile reads and validates an evaluation JSON file (or stdin when path is "-").
func LoadResultFile(path string) (*ResultFile, error) {
	var raw []byte
	var err error

	if path == "-" {
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, fmt.Errorf("read eval file %s: %w", path, err)
	}

	return ParseResultJSON(raw)
}

// ParseResultJSON parses, normalizes, deduplicates, and validates raw eval JSON.
func ParseResultJSON(raw []byte) (*ResultFile, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("eval json is empty")
	}

	var parsed ResultFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse eval json: %w", err)
	}

	order := make([]uint, 0, len(parsed.Items))
	byID := make(map[uint]Evaluation, len(parsed.Items))

	for i := range parsed.Items {
		item := parsed.Items[i]
		if item.PostingID == 0 {
			return nil, fmt.Errorf("item[%d]: posting_id must be > 0", i)
		}
		if item.FitScore < 0 || item.FitScore > 100 {
			return nil, fmt.Errorf("item[%d] (posting_id=%d): fit_score %d out of range [0, 100]", i, item.PostingID, item.FitScore)
		}
		item.OneLineSummary = strings.TrimSpace(item.OneLineSummary)
		item.MatchReasons = trimNonEmpty(item.MatchReasons)
		item.Gaps = trimNonEmpty(item.Gaps)

		if _, exists := byID[item.PostingID]; !exists {
			order = append(order, item.PostingID)
		}
		byID[item.PostingID] = item
	}

	deduped := make([]Evaluation, 0, len(order))
	for _, id := range order {
		deduped = append(deduped, byID[id])
	}
	return &ResultFile{Items: deduped}, nil
}

func trimNonEmpty(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, s := range items {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
