---
name: skipjd
description: >
  게임잡 신규 채용공고를 수집하고, 1차 규칙 필터를 통과한 공고의 본문과 이미지를
  사용자 이력서와 1-Pass 멀티모달로 비교·평가한 뒤 HTML 추천 메일을 발송합니다.
  "새 공고 확인해줘", "오늘 추천 공고 메일 보내줘", "skipjd 돌려줘",
  "게임잡 공고 브리핑해줘" 같은 요청이나 정기 스케줄 실행 시 사용하세요.
---

# skipJD 1-Pass 채용공고 평가 & 메일 브리핑 스킬

이 스킬은 로컬 `skipjd` CLI로 게임잡 공고를 수집·필터링하고,
에이전트가 공고 본문과 첨부 이미지를 **별도 OCR 없이 1-Pass 멀티모달로 직접 평가**한 뒤
HTML 추천 메일을 발송하는 워크플로우를 정의합니다.

## 실행 전 확인

1. `skipjd` 바이너리가 `PATH`에 있으면 `skipjd`를 사용하고, 없으면 프로젝트 루트에서 `go run ./cmd/skipjd`를 사용합니다.
2. `~/.skipjd/profile.yaml`이 없다면 먼저 `skipjd init`을 안내하거나 실행해 초기 템플릿을 생성합니다.

## 실행 절차

### 1단계: 신규 공고 증분 수집

```sh
skipjd crawl
```

- 마지막 수집 이후 등록·수정된 게임잡 공고의 목록, HTML 본문, 이미지 URL을 로컬 SQLite(`~/.skipjd/skipjd.db`)에 저장합니다.
- 사용자가 "이미 수집된 공고만 평가해줘"라고 명시한 경우 이 단계를 건너뛸 수 있습니다.

### 2단계: 1차 무료 필터 통과 후보 조회 (+ 이미지 다운로드)

```sh
skipjd pending --download-images --format json --limit 30
```

- 직무 코드(`duty_codes`: `1=클라, 2=모바일, 16=서버, 3=AI`), 기발송 이력(`user_notification_logs`), 제외 회사(`excluded_companies`), 제외 키워드(`excluded_keywords`), 경력 상한(`experience_years + career_slack`), 마감일/만료 여부를 무료 규칙으로 먼저 걸러냅니다.
- `total == 0`이면 사용자에게 "새로 평가할 후보 공고가 없습니다."라고 알리고 종료합니다.

### 3단계: 이력서 확인

- `pending` 출력의 `profile.resume_files`에 나열된 모든 파일(`.md`, `.txt`, `.pdf` 등)을 읽어 사용자의 실제 경력, 기술 스택, 프로젝트 경험, 강점을 파악합니다.
- `resume_files`가 비어 있거나 파일이 없으면 `profile.experience_years`, `duty_codes`, `preferred_companies` 기준으로 평가하고, 이력서 파일 등록을 안내합니다.

### 4단계: 1-Pass 멀티모달 평가

각 `postings[]` 항목에 대해:
1. `body_text`를 읽습니다.
2. 이미지 확인 규칙 (별도 OCR 도구 호출 금지):
   - **`needs_image_review == true`**이거나 `body_text`에 지원자격·담당업무가 부족하면 `image_paths`에 캐시된 이미지 파일을 **반드시 직접 읽어** 본문과 함께 종합 평가합니다.
   - `needs_image_review == false`이면서 `body_text`에 담당업무·자격요건·우대사항이 이미 충분히 기재된 경우, 첨부 이미지는 대부분 기업 로고/헤더 배너이므로 컨텍스트 절약을 위해 생략할 수 있습니다.
3. 아래 채점 기준에 따라 객관적으로 평가합니다:
   - **85 ~ 100**: 핵심 기술 스택·경력 연차·도메인이 강하게 일치 (적극 지원 추천)
   - **70 ~ 84**: 주요 자격요건 충족, 일부 우대사항만 보완 필요 (지원 권장)
   - **60 ~ 69**: 경계선이지만 성장 가능성 또는 인접 스택으로 도전 가능
   - **0 ~ 59**: 직무 성격·스택·경력 방향이 크게 어긋남 (추천 제외, 선호 회사인 경우에만 `[필수 확인]`에 포함)
4. 본문/이미지에 근거 없는 내용을 추측하지 말고, 모든 항목은 간결한 한국어 한 줄 문장으로 작성합니다.

### 5단계: 평가 결과 JSON 작성

아래 스키마로 임시 JSON 파일(예: `/tmp/skipjd-eval.json`)을 작성합니다.
**`pending`에 나왔던 모든 공고 ID를 빠짐없이 포함**해야, 기준 미달 공고도 `skipped`로 기록되어 다음 날 중복 평가되지 않습니다.

```json
{
  "items": [
    {
      "posting_id": 123,
      "fit_score": 84,
      "one_line_summary": "Unity 기반 모바일 RPG 라이브 클라이언트 개발 (경력 3년+)",
      "match_reasons": [
        "Unity/C# 3년 이상 실무 경력 요건 직접 충족",
        "모바일 라이브 서비스 운영 및 최적화 경험 부합"
      ],
      "gaps": [
        "Shader Graph 커스텀 경험은 이력서에 미기재"
      ]
    }
  ]
}
```

### 6단계: HTML 이메일 발송 (또는 Dry-Run)

- 기본(실제 발송):
  ```sh
  skipjd notify --eval-file /tmp/skipjd-eval.json
  ```
- 사용자가 "미리보기만 해줘" / "메일은 보내지 마"라고 했을 때:
  ```sh
  skipjd notify --eval-file /tmp/skipjd-eval.json --dry-run
  ```
- 발송 완료 후 임시 파일(`/tmp/skipjd-eval.json`)을 정리하고, 필요 시 `skipjd prune`으로 처리 완료된 공고의 캐시 이미지를 정리합니다.

### 7단계: 사용자 브리핑

채팅창에 아래 내용을 간결하게 보고합니다:
- 수집/평가 건수 및 메일 발송 결과 (`필수 확인 N건`, `추천 공고 M건`, `기준 미달 K건`)
- 상위 추천 공고 3~5건의 핵심 요약 (회사, 제목, 적합도 점수, 한 줄 평, 링크)
- 관심 가는 공고가 있으면 상세 분석이나 이력서 어필 포인트 정리를 도와줄 수 있음을 안내
