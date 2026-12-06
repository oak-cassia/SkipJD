// Package filter implements deterministic, zero-cost first-stage filtering
// over crawled job postings (excluded companies, experience ceiling, closing
// date / staleness expiration, and preferred-company tagging) before any LLM
// or agent evaluation occurs.
package filter

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"skipjd/internal/gamejob"
	"skipjd/internal/model"
)

var (
	seoulLocation = time.FixedZone("Asia/Seoul", 9*60*60)

	fullDatePattern  = regexp.MustCompile(`(\d{4})[./-](\d{1,2})[./-](\d{1,2})`)
	monthDayPattern  = regexp.MustCompile(`(\d{1,2})[./](\d{1,2})`)
	dDayCountPattern = regexp.MustCompile(`(?i)\bD\s*-\s*(\d+)\b`)
)

// Options controls first-stage candidate filtering.
type Options struct {
	PreferredCompanies      []string
	ExcludedCompanies       []string
	ExcludedKeywords        []string
	AllowedLocations        []string
	ExcludedEmploymentTypes []string
	ExcludeEntryOnly        bool
	ExperienceYears         *int
	CareerSlack             int
	MaxStaleDays            int
	Now                     time.Time
}

// Candidate pairs a surviving JobPosting with rule-derived metadata.
type Candidate struct {
	Posting            model.JobPosting
	IsPreferredCompany bool
}

// Apply filters postings by excluded companies, experience ceiling, and
// expiration, then orders preferred-company postings ahead of the rest while
// preserving relative order within each group.
func Apply(postings []model.JobPosting, opts Options) []Candidate {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}

	preferredSet := makeCompanySet(opts.PreferredCompanies)
	excludedSet := makeCompanySet(opts.ExcludedCompanies)
	excludedKeywords := normalizeLowerKeywords(opts.ExcludedKeywords)
	allowedLocations := normalizeLowerKeywords(opts.AllowedLocations)
	excludedEmpTypes := normalizeLowerKeywords(opts.ExcludedEmploymentTypes)

	preferred := make([]Candidate, 0)
	regular := make([]Candidate, 0, len(postings))

	for i := range postings {
		p := postings[i]
		normCompany := gamejob.NormalizeCompanyName(p.Company)

		if _, excluded := excludedSet[normCompany]; excluded {
			continue
		}
		if matchesAnyKeyword(p.Title, p.Company, excludedKeywords) {
			continue
		}
		if opts.ExcludeEntryOnly && p.CareerType == gamejob.CareerTypeEntry {
			continue
		}
		if exceedsExperience(p.MinExperienceYears, opts.ExperienceYears, opts.CareerSlack) {
			continue
		}
		if !matchesAllowedLocation(p.Location, allowedLocations) {
			continue
		}
		if isExcludedEmploymentType(p.EmploymentType, excludedEmpTypes) {
			continue
		}
		if IsExpired(p.ClosingDate, p.LastSeenAt, now, opts.MaxStaleDays) {
			continue
		}

		_, isPreferred := preferredSet[normCompany]
		cand := Candidate{
			Posting:            p,
			IsPreferredCompany: isPreferred,
		}
		if isPreferred {
			preferred = append(preferred, cand)
		} else {
			regular = append(regular, cand)
		}
	}

	out := make([]Candidate, 0, len(preferred)+len(regular))
	out = append(out, preferred...)
	out = append(out, regular...)
	return out
}

// IsExpired reports whether a posting should be considered closed as of now.
// Rolling postings ("채용시", "상시", "수시") expire only when lastSeenAt is
// older than maxStaleDays (when maxStaleDays > 0).
func IsExpired(closingDate string, lastSeenAt, now time.Time, maxStaleDays int) bool {
	nowDate := dateOnlyKST(now)
	seenDate := dateOnlyKST(lastSeenAt)
	if lastSeenAt.IsZero() {
		seenDate = nowDate
	}

	s := strings.TrimSpace(closingDate)
	if s == "" || isRollingClosingDate(s) {
		return isStale(seenDate, nowDate, maxStaleDays)
	}

	if expired, ok := checkRelativeClosingDate(s, seenDate, nowDate); ok {
		return expired
	}

	if deadline, ok := parseAbsoluteClosingDate(s, seenDate); ok {
		return nowDate.After(deadline)
	}

	if strings.Contains(s, "마감") {
		return true
	}

	return isStale(seenDate, nowDate, maxStaleDays)
}

func exceedsExperience(postingMin, userYears *int, slack int) bool {
	if postingMin == nil || userYears == nil {
		return false
	}
	return *postingMin > *userYears+slack
}

func makeCompanySet(names []string) map[string]struct{} {
	if len(names) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		if norm := gamejob.NormalizeCompanyName(name); norm != "" {
			set[norm] = struct{}{}
		}
	}
	return set
}

func normalizeLowerKeywords(keywords []string) []string {
	if len(keywords) == 0 {
		return nil
	}
	out := make([]string, 0, len(keywords))
	for _, kw := range keywords {
		if lowered := strings.ToLower(strings.TrimSpace(kw)); lowered != "" {
			out = append(out, lowered)
		}
	}
	return out
}

func matchesAnyKeyword(title, company string, loweredKeywords []string) bool {
	if len(loweredKeywords) == 0 {
		return false
	}
	lowerTitle := strings.ToLower(title)
	lowerCompany := strings.ToLower(company)
	for _, kw := range loweredKeywords {
		if strings.Contains(lowerTitle, kw) || strings.Contains(lowerCompany, kw) {
			return true
		}
	}
	return false
}

// matchesAllowedLocation returns true when allowedLocations is empty, the
// posting has no location recorded (lenient), or location contains any allowed
// region prefix/substring.
func matchesAllowedLocation(location string, allowedLocations []string) bool {
	if len(allowedLocations) == 0 || strings.TrimSpace(location) == "" {
		return true
	}
	lowerLoc := strings.ToLower(location)
	for _, allowed := range allowedLocations {
		if strings.Contains(lowerLoc, allowed) {
			return true
		}
	}
	return false
}

// agencyEmploymentMarkers identify recruitment channels (headhunting / staffing)
// that should exclude the posting even when listed alongside "정규직".
var agencyEmploymentMarkers = []string{"헤드헌팅", "파견"}

// isExcludedEmploymentType drops postings whose employment type is unwanted.
// Agency channels ("헤드헌팅", "파견") exclude the posting whenever matched.
// Other excluded types (e.g. "계약직", "인턴") exclude the posting only when
// every comma-separated employment option is excluded (so "정규직, 계약직" stays
// eligible while standalone "계약직" is dropped).
func isExcludedEmploymentType(empType string, excludedTypes []string) bool {
	if len(excludedTypes) == 0 || strings.TrimSpace(empType) == "" {
		return false
	}

	rawParts := strings.Split(empType, ",")
	parts := make([]string, 0, len(rawParts))
	for _, raw := range rawParts {
		if t := strings.ToLower(strings.TrimSpace(raw)); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) == 0 {
		return false
	}

	if hasExcludedAgency(parts, excludedTypes) {
		return true
	}

	for _, part := range parts {
		if !containsAny(part, excludedTypes) {
			return false
		}
	}
	return true
}

func hasExcludedAgency(parts, excludedTypes []string) bool {
	for _, agency := range agencyEmploymentMarkers {
		if !containsAny(agency, excludedTypes) {
			continue
		}
		for _, part := range parts {
			if strings.Contains(part, agency) {
				return true
			}
		}
	}
	return false
}

func containsAny(text string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func isRollingClosingDate(s string) bool {
	compact := strings.ReplaceAll(s, " ", "")
	return strings.Contains(compact, "채용시") ||
		strings.Contains(compact, "상시") ||
		strings.Contains(compact, "수시")
}

func checkRelativeClosingDate(s string, seenDate, nowDate time.Time) (bool, bool) {
	compact := strings.ReplaceAll(strings.ToLower(s), " ", "")
	if strings.Contains(compact, "오늘마감") || strings.Contains(compact, "금일마감") || strings.Contains(compact, "d-day") {
		return nowDate.After(seenDate), true
	}
	if matches := dDayCountPattern.FindStringSubmatch(s); len(matches) == 2 {
		days, err := strconv.Atoi(matches[1])
		if err == nil {
			return nowDate.After(seenDate.AddDate(0, 0, days)), true
		}
	}
	return false, false
}

func parseAbsoluteClosingDate(s string, seenDate time.Time) (time.Time, bool) {
	if matches := fullDatePattern.FindStringSubmatch(s); len(matches) == 4 {
		year, errY := strconv.Atoi(matches[1])
		month, errM := strconv.Atoi(matches[2])
		day, errD := strconv.Atoi(matches[3])
		if errY == nil && errM == nil && errD == nil && validMonthDay(month, day) {
			return time.Date(year, time.Month(month), day, 0, 0, 0, 0, seoulLocation), true
		}
	}

	if matches := monthDayPattern.FindStringSubmatch(s); len(matches) == 3 {
		month, errM := strconv.Atoi(matches[1])
		day, errD := strconv.Atoi(matches[2])
		if errM == nil && errD == nil && validMonthDay(month, day) {
			candidate := time.Date(seenDate.Year(), time.Month(month), day, 0, 0, 0, 0, seoulLocation)
			// Handle year rollover (e.g. posting seen in Dec with Jan deadline).
			if candidate.Before(seenDate.AddDate(0, 0, -60)) {
				candidate = candidate.AddDate(1, 0, 0)
			}
			return candidate, true
		}
	}
	return time.Time{}, false
}

func validMonthDay(month, day int) bool {
	return month >= 1 && month <= 12 && day >= 1 && day <= 31
}

func isStale(seenDate, nowDate time.Time, maxStaleDays int) bool {
	if maxStaleDays <= 0 {
		return false
	}
	return nowDate.After(seenDate.AddDate(0, 0, maxStaleDays))
}

func dateOnlyKST(t time.Time) time.Time {
	kst := t.In(seoulLocation)
	return time.Date(kst.Year(), kst.Month(), kst.Day(), 0, 0, 0, 0, seoulLocation)
}
