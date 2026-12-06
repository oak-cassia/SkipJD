package profile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteTemplateAndLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profile.yaml")

	created, err := WriteTemplate(path, false)
	require.NoError(t, err)
	assert.True(t, created)

	createdAgain, err := WriteTemplate(path, false)
	require.NoError(t, err)
	assert.False(t, createdAgain, "existing profile must not be overwritten without force")

	prof, err := Load(path)
	require.NoError(t, err)
	assert.Equal(t, "you@example.com", prof.Email)
	assert.Equal(t, []int{1, 2, 16}, prof.DutyCodes)
	require.NotNil(t, prof.ExperienceYears)
	assert.Equal(t, 3, *prof.ExperienceYears)
	assert.Equal(t, 3, prof.EffectiveCareerSlack())
	assert.Equal(t, 60, prof.EffectiveMinFitScore())
	assert.Equal(t, 10, prof.EffectiveTopN())
	assert.Equal(t, 30, prof.EffectiveMaxStaleDays())
	assert.Contains(t, prof.ExcludedKeywords, "부트캠프")
	assert.Contains(t, prof.ExcludedKeywords, "designer")
	assert.Equal(t, []string{"서울", "경기", "재택"}, prof.AllowedLocations)
	assert.Contains(t, prof.ExcludedEmploymentTypes, "헤드헌팅")
	assert.False(t, prof.ExcludeEntryOnly)
	assert.Equal(t, []string{filepath.Join(dir, "resume.md")}, prof.ResumeFiles)
}

func TestLoadNormalizesCompaniesKeywordsAndZeroThresholds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profile.yaml")
	content := `
email: "dev@example.com"
duty_codes: [3, 1, 16, 16]
experience_years: 0
career_slack: 0
preferred_companies:
  - "㈜넵튠"
  - "넵튠"
  - "옴니크래프트랩스㈜(크래프톤 계열회사)"
excluded_companies:
  - "(주)스팸회사"
excluded_keywords:
  - " 부트캠프 "
  - "QA"
  - "qa"
min_fit_score: 0
`
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

	prof, err := Load(path)
	require.NoError(t, err)

	assert.Equal(t, []int{1, 16, 3}, prof.DutyCodes)
	require.NotNil(t, prof.ExperienceYears)
	assert.Equal(t, 0, *prof.ExperienceYears)
	assert.Equal(t, 0, prof.EffectiveCareerSlack())
	assert.Equal(t, 0, prof.EffectiveMinFitScore())
	assert.Equal(t, []string{"넵튠", "옴니크래프트랩스"}, prof.PreferredCompanies)
	assert.Equal(t, []string{"스팸회사"}, prof.ExcludedCompanies)
	assert.Equal(t, []string{"부트캠프", "QA"}, prof.ExcludedKeywords)
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	require.NoError(t, os.WriteFile(path, []byte("min_fit_score: 120\n"), 0o600))

	_, err := Load(path)
	require.Error(t, err)
}
