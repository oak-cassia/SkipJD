package filter

import (
	"testing"
	"time"

	"skipjd/internal/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func intPtr(v int) *int { return &v }

func TestApplyFiltersExcludedExperienceExpiredAndPrioritizesPreferred(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, seoulLocation)
	recent := now.AddDate(0, 0, -1)

	postings := []model.JobPosting{
		{ID: 1, Company: "일반게임즈", MinExperienceYears: intPtr(3), ClosingDate: "채용시", LastSeenAt: recent},
		{ID: 2, Company: "㈜제외회사", MinExperienceYears: intPtr(2), ClosingDate: "채용시", LastSeenAt: recent},
		{ID: 3, Company: "시니어전용", MinExperienceYears: intPtr(10), ClosingDate: "채용시", LastSeenAt: recent},
		{ID: 4, Company: "마감회사", MinExperienceYears: intPtr(2), ClosingDate: "~12/01(화)", LastSeenAt: recent},
		{ID: 5, Company: "㈜크래프톤", MinExperienceYears: intPtr(5), ClosingDate: "~12/20(일)", LastSeenAt: recent},
		{ID: 6, Company: "오래된상시", MinExperienceYears: intPtr(0), ClosingDate: "상시", LastSeenAt: now.AddDate(0, 0, -45)},
		{ID: 7, Company: "한국인공지능게임협", Title: "게임 부트캠프 취업생 모집", MinExperienceYears: intPtr(0), ClosingDate: "채용시", LastSeenAt: recent},
		{ID: 8, Company: "컴투스", Title: "3D 캐릭터 모델러 채용", MinExperienceYears: intPtr(3), ClosingDate: "상시", LastSeenAt: recent},
		{ID: 9, Company: "네오플", Title: "클라이언트 프로그래머", Location: "제주 > 제주시", EmploymentType: "정규직", MinExperienceYears: intPtr(2), ClosingDate: "상시", LastSeenAt: recent},
		{ID: 10, Company: "에이전시", Title: "서버 개발자", Location: "서울 > 강남구", EmploymentType: "정규직, 헤드헌팅", MinExperienceYears: intPtr(2), ClosingDate: "상시", LastSeenAt: recent},
		{ID: 11, Company: "계약게임즈", Title: "서버 개발자", Location: "서울 > 강남구", EmploymentType: "계약직", MinExperienceYears: intPtr(2), ClosingDate: "상시", LastSeenAt: recent},
		{ID: 12, Company: "신입전용사", Title: "신입 클라이언트", CareerType: "신입", Location: "서울 > 구로구", EmploymentType: "정규직", MinExperienceYears: intPtr(0), ClosingDate: "상시", LastSeenAt: recent},
		{ID: 13, Company: "혼합고용사", Title: "서버 개발자", CareerType: "신입·경력", Location: "경기 > 성남시", EmploymentType: "정규직, 계약직", MinExperienceYears: intPtr(2), ClosingDate: "상시", LastSeenAt: recent},
	}

	got := Apply(postings, Options{
		PreferredCompanies:      []string{"크래프톤"},
		ExcludedCompanies:       []string{"제외회사"},
		ExcludedKeywords:        []string{"부트캠프", "모델러"},
		AllowedLocations:        []string{"서울", "경기"},
		ExcludedEmploymentTypes: []string{"헤드헌팅", "계약직", "파견"},
		ExcludeEntryOnly:        true,
		ExperienceYears:         intPtr(3),
		CareerSlack:             3,
		MaxStaleDays:            30,
		Now:                     now,
	})

	require.Len(t, got, 3)
	// Preferred company comes first despite appearing later in input.
	assert.Equal(t, uint(5), got[0].Posting.ID)
	assert.True(t, got[0].IsPreferredCompany)
	assert.Equal(t, uint(1), got[1].Posting.ID)
	assert.False(t, got[1].IsPreferredCompany)
	// ID 13 ("정규직, 계약직" + "신입·경력" + "경기") stays eligible.
	assert.Equal(t, uint(13), got[2].Posting.ID)
}

func TestIsExpiredHandlesKoreanFormatsAndRollover(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, seoulLocation)
	today := time.Date(2026, 12, 6, 8, 0, 0, 0, seoulLocation)
	yesterday := time.Date(2026, 12, 5, 18, 0, 0, 0, seoulLocation)

	cases := []struct {
		name        string
		closingDate string
		lastSeenAt  time.Time
		expired     bool
	}{
		{name: "rolling chae-yong-si recent", closingDate: "채용시", lastSeenAt: yesterday, expired: false},
		{name: "rolling chae-yong-si-magam recent", closingDate: "채용 시 마감", lastSeenAt: yesterday, expired: false},
		{name: "rolling stale", closingDate: "상시", lastSeenAt: now.AddDate(0, 0, -31), expired: true},
		{name: "explicit closed", closingDate: "마감", lastSeenAt: today, expired: true},
		{name: "today deadline seen today", closingDate: "오늘마감", lastSeenAt: today, expired: false},
		{name: "today deadline seen yesterday", closingDate: "오늘마감", lastSeenAt: yesterday, expired: true},
		{name: "d-day relative still valid", closingDate: "D-3", lastSeenAt: yesterday, expired: false},
		{name: "d-day relative expired", closingDate: "D-1", lastSeenAt: now.AddDate(0, 0, -3), expired: true},
		{name: "full date future", closingDate: "2026-12-31", lastSeenAt: yesterday, expired: false},
		{name: "full date past", closingDate: "~2026.12.01", lastSeenAt: yesterday, expired: true},
		{name: "month-day future", closingDate: "~12/15(화)", lastSeenAt: yesterday, expired: false},
		{name: "month-day past", closingDate: "12/01(화)", lastSeenAt: yesterday, expired: true},
		{name: "month-day next year rollover", closingDate: "~01/15(금)", lastSeenAt: yesterday, expired: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expired, IsExpired(tc.closingDate, tc.lastSeenAt, now, 30))
		})
	}
}
