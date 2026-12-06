// Package profile loads and initializes the declarative user profile YAML
// (~/.skipjd/profile.yaml) that drives filtering, evaluation, and email delivery.
package profile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"skipjd/internal/config"
	"skipjd/internal/gamejob"
)

const (
	defaultProfileFile  = "profile.yaml"
	defaultCareerSlack  = 3
	defaultMinFitScore  = 60
	defaultTopN         = 10
	defaultMaxStaleDays = 30
)

// Profile holds user-specific filtering preferences, resume paths, and digest
// thresholds loaded from profile.yaml.
type Profile struct {
	Email                   string   `yaml:"email"`
	DutyCodes               []int    `yaml:"duty_codes"`
	ExperienceYears         *int     `yaml:"experience_years"`
	CareerSlack             *int     `yaml:"career_slack"`
	ExcludeEntryOnly        bool     `yaml:"exclude_entry_only"`
	AllowedLocations        []string `yaml:"allowed_locations"`
	ExcludedEmploymentTypes []string `yaml:"excluded_employment_types"`
	PreferredCompanies      []string `yaml:"preferred_companies"`
	ExcludedCompanies       []string `yaml:"excluded_companies"`
	ExcludedKeywords        []string `yaml:"excluded_keywords"`
	ResumeFiles             []string `yaml:"resume_files"`
	MinFitScore             *int     `yaml:"min_fit_score"`
	TopN                    int      `yaml:"top_n"`
	MaxStaleDays            int      `yaml:"max_stale_days"`
}

// EffectiveCareerSlack returns the configured career slack or the default (3).
func (p *Profile) EffectiveCareerSlack() int {
	if p.CareerSlack != nil {
		return *p.CareerSlack
	}
	return defaultCareerSlack
}

// EffectiveMinFitScore returns the configured minimum fit score or the default (60).
func (p *Profile) EffectiveMinFitScore() int {
	if p.MinFitScore != nil {
		return *p.MinFitScore
	}
	return defaultMinFitScore
}

// EffectiveTopN returns the configured top-N recommendation cap or the default (10).
func (p *Profile) EffectiveTopN() int {
	if p.TopN > 0 {
		return p.TopN
	}
	return defaultTopN
}

// EffectiveMaxStaleDays returns the stale-posting cutoff in days or the default (30).
func (p *Profile) EffectiveMaxStaleDays() int {
	if p.MaxStaleDays > 0 {
		return p.MaxStaleDays
	}
	return defaultMaxStaleDays
}

// DefaultPath returns the default profile.yaml path (~/.skipjd/profile.yaml,
// or SKIPJD_PROFILE when set).
func DefaultPath() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("SKIPJD_PROFILE")); custom != "" {
		return config.ExpandPath(custom)
	}
	home, err := config.DefaultHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, defaultProfileFile), nil
}

// Load reads, parses, and normalizes a profile.yaml file.
func Load(path string) (*Profile, error) {
	resolved, err := config.ExpandPath(path)
	if err != nil {
		return nil, fmt.Errorf("expand profile path: %w", err)
	}

	raw, err := os.ReadFile(resolved)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("profile not found at %s (run `skipjd init` first): %w", resolved, err)
		}
		return nil, fmt.Errorf("read profile %s: %w", resolved, err)
	}

	var prof Profile
	if err = yaml.Unmarshal(raw, &prof); err != nil {
		return nil, fmt.Errorf("parse profile %s: %w", resolved, err)
	}

	prof.Email = strings.TrimSpace(prof.Email)
	prof.DutyCodes = gamejob.NormalizeDutyCodes(prof.DutyCodes)
	prof.AllowedLocations = normalizeKeywordList(prof.AllowedLocations)
	prof.ExcludedEmploymentTypes = normalizeKeywordList(prof.ExcludedEmploymentTypes)
	prof.PreferredCompanies = normalizeCompanyList(prof.PreferredCompanies)
	prof.ExcludedCompanies = normalizeCompanyList(prof.ExcludedCompanies)
	prof.ExcludedKeywords = normalizeKeywordList(prof.ExcludedKeywords)

	baseDir := filepath.Dir(resolved)
	resolvedResumes, err := resolvePaths(baseDir, prof.ResumeFiles)
	if err != nil {
		return nil, fmt.Errorf("resolve resume_files: %w", err)
	}
	prof.ResumeFiles = resolvedResumes

	if err = validate(&prof); err != nil {
		return nil, fmt.Errorf("invalid profile %s: %w", resolved, err)
	}

	return &prof, nil
}

// WriteTemplate creates a starter profile.yaml at path. Returns (true, nil)
// when written, or (false, nil) if the file already exists and force is false.
func WriteTemplate(path string, force bool) (bool, error) {
	resolved, err := config.ExpandPath(path)
	if err != nil {
		return false, fmt.Errorf("expand profile path: %w", err)
	}

	if !force {
		if _, statErr := os.Stat(resolved); statErr == nil {
			return false, nil
		}
	}

	if err = os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return false, fmt.Errorf("create profile dir: %w", err)
	}
	if err = os.WriteFile(resolved, []byte(templateYAML), 0o600); err != nil {
		return false, fmt.Errorf("write profile template: %w", err)
	}
	return true, nil
}

func validate(p *Profile) error {
	if p.ExperienceYears != nil && *p.ExperienceYears < 0 {
		return errors.New("experience_years must be >= 0")
	}
	if p.CareerSlack != nil && *p.CareerSlack < 0 {
		return errors.New("career_slack must be >= 0")
	}
	if p.MinFitScore != nil && (*p.MinFitScore < 0 || *p.MinFitScore > 100) {
		return errors.New("min_fit_score must be between 0 and 100")
	}
	return nil
}

func normalizeCompanyList(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		norm := gamejob.NormalizeCompanyName(raw)
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

func normalizeKeywordList(keywords []string) []string {
	if len(keywords) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(keywords))
	out := make([]string, 0, len(keywords))
	for _, raw := range keywords {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func resolvePaths(baseDir string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		expanded, err := config.ExpandPath(trimmed)
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(expanded) {
			expanded = filepath.Join(baseDir, expanded)
		}
		out = append(out, filepath.Clean(expanded))
	}
	return out, nil
}

const templateYAML = `# skipJD 사용자 프로필 설정 (~/.skipjd/profile.yaml)
# 이 파일을 수정하면 다음 실행부터 즉시 반영됩니다.

# 추천 메일을 받을 주소 (.env의 MAIL_TO가 비어 있으면 이 주소를 사용합니다)
email: "you@example.com"

# 관심 직무 코드 (게임잡 기준: 1=클라, 2=모바일, 16=서버, 3=AI)
duty_codes:
  - 1
  - 2
  - 16

# 본인 경력 연차 (신입은 0, 경력 필터를 끄려면 이 줄을 주석 처리)
experience_years: 3

# 공고 최소 경력 허용 여유치 (예: 경력 3년 + 여유 3년 = 최대 6년 요구 공고까지 포함)
career_slack: 3

# 신입 전용 공고 제외 여부 ("신입·경력" 및 "경력무관"은 유지, "신입" 전용만 제외)
exclude_entry_only: false

# 허용 근무지 (비워 두면 전국 허용; 예: "서울" 지정 시 "서울 > 강남구" 포함)
allowed_locations:
  - "서울"
  - "경기"
  - "재택"

# 제외 고용형태 (파견·헤드헌팅은 정규직과 함께 기재돼도 제외, 계약직·인턴은 단독일 때만 제외)
excluded_employment_types:
  - "파견"
  - "헤드헌팅"
  - "계약직"
  - "인턴"
  - "아르바이트"
  - "교육생"

# 선호 회사 (해당 회사 공고는 점수와 무관하게 [필수 확인] 섹션 상단에 고정)
preferred_companies:
  - "크래프톤"
  - "넥슨"
  - "시프트업"

# 제외 회사 (1차 필터에서 자동 제외)
excluded_companies: []

# 제외 키워드 (공고 제목·회사명에 포함되면 1차 필터에서 자동 제외 — 학원/비개발 직군 노이즈 차단)
excluded_keywords:
  - "학원"
  - "부트캠프"
  - "강사"
  - "교육생"
  - "원화"
  - "모델러"
  - "애니메이터"
  - "리거"
  - "디자이너"
  - "designer"
  - "artist"
  - "보안"
  - "취약점"
  - "헬프데스크"
  - "헤드헌팅"
  - "QA"

# 1-Pass 멀티모달 평가 시 참조할 이력서/포트폴리오 파일 경로 (.md, .txt, .pdf 등)
resume_files:
  - "./resume.md"

# [추천 공고] 섹션에 포함할 최소 적합도 점수 (0~100)
min_fit_score: 60

# [추천 공고] 섹션 최대 표시 건수
top_n: 10

# "채용시/상시" 공고의 최대 유효 일수 (마지막 관측 후 이 기간이 지나면 만료 처리)
max_stale_days: 30
`
