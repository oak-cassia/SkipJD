// Command skipjd is the unified CLI for collecting gamejob postings, filtering
// unread candidates for 1-Pass multimodal evaluation, and sending HTML digest emails.
package main

import (
	"fmt"
	"os"
)

const defaultLocalUserID uint = 1

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "skipjd: %v\n", err)
		os.Exit(1)
	}
}

func dispatch(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}

	switch args[0] {
	case "init":
		return runInit(args[1:])
	case "crawl":
		return runCrawl(args[1:])
	case "pending":
		return runPending(args[1:])
	case "notify":
		return runNotify(args[1:])
	case "mark-seen":
		return runMarkSeen(args[1:])
	case "status":
		return runStatus(args[1:])
	case "show":
		return runShow(args[1:])
	case "prune":
		return runPrune(args[1:])
	case "schedule":
		return runSchedule(args[1:])
	case "-h", "--help", "help":
		printUsage()
		return nil
	default:
		printUsage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func printUsage() {
	fmt.Fprint(os.Stderr, `skipjd — 게임잡 채용공고 수집 · 1차 필터 · 1-Pass 멀티모달 평가 연동 CLI

Usage:
  skipjd <command> [flags]

Commands:
  init       ~/.skipjd/profile.yaml 템플릿과 로컬 SQLite DB 초기화
  crawl      게임잡 공고 증분 수집 (HTML 본문 + 이미지 URL 저장)
  pending    1차 무료 필터를 통과한 미열람 후보 공고 출력 (JSON / 텍스트)
  notify     1-Pass 평가 결과(eval.json) 기반 HTML 이메일 발송 및 이력 기록
  mark-seen  지정한 공고 ID들을 메일 발송 없이 열람 완료 처리
  status     DB 수집 현황 · 마지막 크롤링 시각 · 현재 미열람 후보 건수 요약
  show       특정 공고 ID의 메타데이터 · 본문 · 이미지 경로 출력
  prune      처리 완료되었거나 오래된 로컬 이미지 캐시 정리
  schedule   매일 자동 크롤링용 macOS launchd plist 생성

Run 'skipjd <command> -h' for command-specific flags.
`)
}
