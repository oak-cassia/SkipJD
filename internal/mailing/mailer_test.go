package mailing

import (
	"context"
	"mime"
	"testing"
	"time"

	"skipjd/internal/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSMTPMailerSendEvalDigestRendersMultipartAndEscapesHTML(t *testing.T) {
	mailer := NewSMTPMailer(SMTPConfig{
		Host: "smtp.example.com",
		Port: 587,
		User: "smtp-user",
		Pass: "smtp-pass",
		From: "from@example.com",
		To:   "fallback@example.com",
	})

	var gotTo string
	var gotMsg string
	mailer.sendMail = func(ctx context.Context, cfg SMTPConfig, to string, msg []byte) error {
		_ = ctx
		_ = cfg
		gotTo = to
		gotMsg = string(msg)
		return nil
	}

	sections := []EvalSection{
		{
			Title: "필수 확인 (선호 회사)",
			Items: []EvalItem{
				{
					Posting: model.JobPosting{
						Title:       "Unity <Client> Engineer",
						Company:     "크래프톤",
						ClosingDate: "채용시",
						URL:         "https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=1",
					},
					FitScore:       88,
					OneLineSummary: "모바일 RPG 라이브 클라이언트 개발",
					MatchReasons:   []string{"Unity 3년 이상 요건 충족"},
					Gaps:           []string{"Shader Graph 경험 미기재"},
				},
			},
		},
		{
			Title: "추천 공고 (적합도순)",
			Items: []EvalItem{
				{
					Posting: model.JobPosting{
						Title:       "Go Game Server",
						Company:     "시프트업",
						ClosingDate: "~12/31(목)",
						URL:         "https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=2",
					},
					FitScore:       74,
					OneLineSummary: "대규모 트래픽 백엔드 서버 개발",
					MatchReasons:   []string{"Go 기반 서버 운영 경험"},
				},
			},
		},
	}

	runAt := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	err := mailer.SendEvalDigest(context.Background(), "user@example.com", runAt, sections)
	require.NoError(t, err)

	assert.Equal(t, "user@example.com", gotTo)
	assert.Contains(t, gotMsg, "To: user@example.com")
	assert.Contains(t, gotMsg, "Content-Type: multipart/alternative;")
	assert.Contains(t, gotMsg, "Content-Type: text/plain; charset=UTF-8")
	assert.Contains(t, gotMsg, "Content-Type: text/html; charset=UTF-8")

	expectedSubject := mime.QEncoding.Encode("utf-8", "[skipJD] 오늘의 추천 공고 2026-12-06 (2건)")
	assert.Contains(t, gotMsg, "Subject: "+expectedSubject)

	assert.Contains(t, gotMsg, "── 필수 확인 (선호 회사) (1건) ──")
	assert.Contains(t, gotMsg, "[1] 적합도 88점 | 크래프톤")
	assert.Contains(t, gotMsg, "  + Unity 3년 이상 요건 충족")
	assert.Contains(t, gotMsg, "  - Shader Graph 경험 미기재")

	assert.Contains(t, gotMsg, "Unity &lt;Client&gt; Engineer")
	assert.NotContains(t, gotMsg, ">Unity <Client> Engineer<")
}

func TestSMTPMailerSendEvalDigestSkipsWhenEmpty(t *testing.T) {
	mailer := NewSMTPMailer(SMTPConfig{Host: "h", Port: 587, User: "u", Pass: "p", From: "f@x.com", To: "t@x.com"})
	called := false
	mailer.sendMail = func(ctx context.Context, cfg SMTPConfig, to string, msg []byte) error {
		_ = ctx
		_ = cfg
		_ = to
		_ = msg
		called = true
		return nil
	}

	require.NoError(t, mailer.SendEvalDigest(context.Background(), "user@example.com", time.Now(), nil))
	assert.False(t, called)

	require.NoError(t, mailer.SendEvalDigest(context.Background(), "user@example.com", time.Now(), []EvalSection{
		{Title: "empty", Items: nil},
	}))
	assert.False(t, called)
}

func TestSMTPMailerSendEvalDigestPropagatesContextCancellation(t *testing.T) {
	mailer := NewSMTPMailer(SMTPConfig{
		Host: "smtp.example.com",
		Port: 587,
		User: "smtp-user",
		Pass: "smtp-pass",
		From: "from@example.com",
		To:   "to@example.com",
	})

	started := make(chan struct{})
	mailer.sendMail = func(ctx context.Context, cfg SMTPConfig, to string, msg []byte) error {
		_ = to
		_ = cfg
		_ = msg
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- mailer.SendEvalDigest(ctx, "user@example.com", time.Now(), []EvalSection{
			{
				Title: "추천",
				Items: []EvalItem{
					{
						Posting:  model.JobPosting{Title: "AI Engineer", Company: "Krafton", URL: "https://x/1"},
						FitScore: 80,
					},
				},
			},
		})
	}()

	<-started
	cancel()

	err := <-done
	require.ErrorIs(t, err, context.Canceled)
}
