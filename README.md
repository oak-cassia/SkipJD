# skipJD

게임잡(gamejob) 채용공고를 로컬에서 증분 수집하고, 무료 규칙 필터를 통과한 공고만 **1-Pass 멀티모달(텍스트 + 이미지)**로 평가해 HTML 추천 메일로 받아보는 개인 채용 비서입니다.

> 이전 5주 스터디 아키텍처(MySQL + 8개 분산 CLI + `gemini-cli` 2중 OCR/추출 + 공백 토큰 매칭)를
> 실사용 중심으로 전면 단순화했습니다.

## 아키텍처 (Filter-First + 1-Pass Multimodal)

```
[skipjd crawl]
  │  게임잡 AJAX 목록 + 이중 iframe(Comt / GI_Comment) 본문 + 이미지 URL 수집
  │  → 로컬 SQLite (~/.skipjd/skipjd.db)
  ▼
[skipjd pending --download-images]
  │  1차 무료 규칙 필터 (직무 · 기발송 · 제외회사 · 경력상한 · 마감/만료)
  │  → 통과한 소수 후보만 JSON 출력 + 이미지 로컬 캐시
  ▼
[1-Pass 멀티모달 평가 (Agent Skill)]
  │  이력서 + 공고 본문 + 이미지를 별도 OCR 없이 1회 종합 평가
  │  → eval.json (fit_score, one_line_summary, match_reasons, gaps)
  ▼
[skipjd notify --eval-file eval.json]
  │  [필수 확인 (선호 회사)] + [추천 공고 (적합도순)]
  │  → HTML + Plain-text 멀티파트 이메일 발송 + 발송/스킵 이력 기록
```

## 핵심 특징

- **제로 인프라 (로컬 SQLite 기본)**: MySQL 설치·구동 없이 `~/.skipjd/skipjd.db` 단일 파일로 즉시 동작합니다 (`DB_DRIVER=mysql`로 기존 MySQL도 호환).
- **선언적 프로필 (`~/.skipjd/profile.yaml`)**: 직무 코드, 경력 연차, 선호/제외 회사, 이력서 파일 경로, 최소 적합도 점수를 YAML 한 파일에서 관리합니다.
- **Filter-First**: 경력 미달·제외 회사·마감/만료·기발송 공고를 무료 Go 코드로 먼저 걸러내어 평가 대상과 노이즈를 대폭 줄입니다.
- **OCR 워커 제거 → 1-Pass 멀티모달**: 별도 OCR 파이프라인 대신 후보 공고 이미지만 로컬 캐시해 평가 단계에서 본문과 함께 직접 읽습니다.
- **깔끔한 HTML 이메일**: `multipart/alternative`(HTML + Plain-text) 메일로 적합도 배지, 1줄 요약, 매칭 사유, 보완 포인트를 한눈에 확인할 수 있습니다.
- **중복 평가 방지**: 이메일로 발송된 공고(`sent`)뿐 아니라 임계치 미달 공고(`skipped`)도 `user_notification_logs`에 기록해 매일 같은 공고를 다시 평가하지 않습니다.

## 빠른 시작

### 사전 준비

- **Go 1.26+**
- 메일 발송 시 프로젝트 루트 `.env` 또는 `~/.skipjd/.env`에 SMTP 설정 (어느 디렉토리에서 실행해도 `~/.skipjd/.env`를 폴백으로 읽습니다):

  ```env
  SMTP_HOST=smtp.gmail.com
  SMTP_PORT=587
  SMTP_USER=you@example.com
  SMTP_PASS=app-password
  MAIL_FROM=you@example.com
  # MAIL_TO는 생략 시 ~/.skipjd/profile.yaml의 email을 사용합니다.
  ```

### 1. 초기화 & 프로필 작성

```sh
# 바이너리 설치 (또는 매번 `go run ./cmd/skipjd` 사용)
go install ./cmd/skipjd

# ~/.skipjd/profile.yaml 템플릿과 SQLite DB 생성
skipjd init
```

생성된 `~/.skipjd/profile.yaml`을 열어 이메일, 직무 코드(`1=클라, 2=모바일, 16=서버, 3=AI`), 경력 연차, 선호/제외 회사, 제외 키워드, 이력서 경로(`resume_files`)를 수정합니다.

### 2. 수집 → 후보 확인 → 메일 발송

```sh
# 1) 게임잡 증분 수집 (신규/갱신 건수 출력 + 본문 누락 최근 공고 자동 백필)
skipjd crawl

# (선택) DB 수집 현황 및 현재 미열람 후보 건수 요약
skipjd status

# 2) 1차 필터 통과 후보 확인 (기본: 이미지 리뷰가 필요한 공고만 다운로드, --all-images로 전체 가능)
skipjd pending --download-images --format json --limit 30

# (선택) 특정 공고 본문·이미지 경로 바로 보기
skipjd show 42

# 3) 평가 결과 JSON으로 메일 미리보기 (발송·로그 기록 안 함)
skipjd notify --eval-file eval.json --dry-run --html-out /tmp/preview.html

# 4) 실제 HTML 이메일 발송 + sent/skipped 이력 기록
skipjd notify --eval-file eval.json

# (선택) 메일 없이 특정 공고 ID만 열람 완료 처리 / 처리 완료·만료 이미지 캐시 정리
skipjd mark-seen 101 102
skipjd prune

# (선택) 매일 아침 08:30 자동 크롤링용 macOS launchd plist 생성
skipjd schedule --hour 8 --minute 30 --out ~/Library/LaunchAgents/com.skipjd.crawl.plist
```

### 3. Agent Skill로 자동화하기

[.agents/skills/skipjd/SKILL.md](.agents/skills/skipjd/SKILL.md)에 에이전트용 전체 1-Pass 멀티모달 워크플로우가 포함되어 있어 워크스페이스에서 자동 인식됩니다.

- 채팅창에서 *"오늘 게임잡 새 공고 평가해서 메일 보내줘"* 한마디로 수집 → 이미지 포함 1-Pass 평가 → HTML 메일 발송까지 실행할 수 있습니다.
- 매일 정해진 시간에 자동 실행하려면 `/schedule` 명령으로 정기 실행을 등록하거나, 전역 사용이 필요하면 `~/.gemini/config/skills/skipjd/`에 복사해 두세요.

## 디렉토리 구조

```
cmd/
  skipjd/          단일 통합 CLI (init, crawl, pending, notify, mark-seen, status, show, prune, schedule)
.agents/skills/
  skipjd/          1-Pass 멀티모달 에이전트 스킬 (SKILL.md)
internal/
  batch/           errgroup 기반 제한 동시성 워커 풀
  cmdutil/         .env 로드, 컨텍스트 타임아웃, DB 초기화 공통 유틸
  config/          환경변수 설정 (SQLite 기본 / MySQL 선택 / SMTP)
  crawler/         게임잡 증분 수집 오케스트레이션
  database/        GORM DB 연결 및 AutoMigrate
  eval/            pending 출력 및 eval.json 스키마·검증
  filter/          1차 무료 규칙 필터 (제외회사 · 경력 · 마감/만료 · 선호회사 우선)
  gamejob/         게임잡 AJAX 목록 및 이중 iframe 파서, 회사명 정규화
  mailing/         SMTP STARTTLS 발송 및 HTML+텍스트 멀티파트 다이제스트 렌더러
  media/           안전한 이미지 다운로드 및 로컬 캐시
  model/           GORM 도메인 모델
  profile/         ~/.skipjd/profile.yaml 로더 및 템플릿 생성기
  repository/      GORM 리포지토리 (공고, 본문, 이미지, 발송/스킵 로그)
  retry/           HTTP 지수 백오프 재시도 헬퍼
```
