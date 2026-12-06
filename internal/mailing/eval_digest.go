package mailing

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// BuildEvalDigestText renders the plain-text body for evaluated job-posting
// sections. Used both as the text/plain MIME fallback and for --dry-run stdout.
func BuildEvalDigestText(sections []EvalSection) string {
	var b strings.Builder
	first := true
	for i := range sections {
		sec := &sections[i]
		if len(sec.Items) == 0 {
			continue
		}
		if !first {
			b.WriteString("\n")
		}
		first = false
		if sec.Title != "" {
			fmt.Fprintf(&b, "── %s (%d건) ──\n\n", sec.Title, len(sec.Items))
		}
		renderEvalItemsText(&b, sec.Items)
	}
	return b.String()
}

func renderEvalItemsText(b *strings.Builder, items []EvalItem) {
	for i := range items {
		item := &items[i]
		fmt.Fprintf(b, "[%d] 적합도 %d점 | %s\n", i+1, item.FitScore, item.Posting.Company)
		fmt.Fprintf(b, "제목: %s\n", item.Posting.Title)
		if item.Posting.ClosingDate != "" {
			fmt.Fprintf(b, "마감: %s\n", item.Posting.ClosingDate)
		}
		fmt.Fprintf(b, "링크: %s\n", item.Posting.URL)
		if item.OneLineSummary != "" {
			fmt.Fprintf(b, "요약: %s\n", item.OneLineSummary)
		}
		if len(item.MatchReasons) > 0 {
			b.WriteString("잘 맞는 점:\n")
			for _, r := range item.MatchReasons {
				fmt.Fprintf(b, "  + %s\n", r)
			}
		}
		if len(item.Gaps) > 0 {
			b.WriteString("확인/보완 포인트:\n")
			for _, g := range item.Gaps {
				fmt.Fprintf(b, "  - %s\n", g)
			}
		}
		if i < len(items)-1 {
			b.WriteString("\n")
		}
	}
}

type htmlDigestData struct {
	DateLabel string
	Total     int
	Sections  []htmlSectionView
}

type htmlSectionView struct {
	Title string
	Count int
	Items []htmlItemView
}

type htmlItemView struct {
	Company        string
	Title          string
	URL            string
	ClosingDate    string
	FitScore       int
	BadgeBg        string
	BadgeFg        string
	OneLineSummary string
	MatchReasons   []string
	Gaps           []string
}

var evalHTMLTmpl = template.Must(template.New("eval_digest").Parse(`<!DOCTYPE html>
<html lang="ko">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>skipJD 추천 공고</title>
</head>
<body style="margin:0;padding:0;background-color:#f8fafc;font-family:-apple-system,BlinkMacSystemFont,'Apple SD Gothic Neo','Malgun Gothic','Segoe UI',sans-serif;color:#0f172a;line-height:1.55;">
  <div style="max-width:640px;margin:0 auto;padding:24px 16px;">
    <div style="background:#0f172a;color:#ffffff;border-radius:12px;padding:20px 24px;margin-bottom:20px;">
      <div style="font-size:12px;letter-spacing:0.06em;text-transform:uppercase;color:#94a3b8;">skipJD Daily Digest</div>
      <h1 style="margin:6px 0 0;font-size:20px;font-weight:700;">{{.DateLabel}} 추천 공고 {{.Total}}건</h1>
    </div>
    {{- range .Sections}}
    <div style="margin-bottom:24px;">
      <h2 style="margin:0 0 12px;font-size:15px;font-weight:700;color:#334155;border-bottom:2px solid #e2e8f0;padding-bottom:6px;">{{.Title}} ({{.Count}}건)</h2>
      {{- range .Items}}
      <div style="background:#ffffff;border:1px solid #e2e8f0;border-radius:10px;padding:16px 18px;margin-bottom:12px;">
        <div style="margin-bottom:6px;">
          <span style="display:inline-block;background:{{.BadgeBg}};color:{{.BadgeFg}};font-size:12px;font-weight:700;padding:2px 8px;border-radius:999px;margin-right:8px;">적합도 {{.FitScore}}점</span>
          <span style="font-size:13px;font-weight:600;color:#475569;">{{.Company}}</span>
          {{- if .ClosingDate}}
          <span style="font-size:12px;color:#64748b;margin-left:8px;">· {{.ClosingDate}}</span>
          {{- end}}
        </div>
        <div style="margin:6px 0 8px;">
          <a href="{{.URL}}" style="font-size:16px;font-weight:700;color:#1d4ed8;text-decoration:none;">{{.Title}}</a>
        </div>
        {{- if .OneLineSummary}}
        <p style="margin:0 0 10px;font-size:13.5px;color:#334155;">{{.OneLineSummary}}</p>
        {{- end}}
        {{- if .MatchReasons}}
        <div style="margin-top:8px;">
          <div style="font-size:12px;font-weight:700;color:#059669;margin-bottom:4px;">잘 맞는 점</div>
          <ul style="margin:0;padding-left:18px;font-size:13px;color:#1e293b;">
            {{- range .MatchReasons}}
            <li style="margin-bottom:2px;">{{.}}</li>
            {{- end}}
          </ul>
        </div>
        {{- end}}
        {{- if .Gaps}}
        <div style="margin-top:8px;">
          <div style="font-size:12px;font-weight:700;color:#d97706;margin-bottom:4px;">확인 / 보완 포인트</div>
          <ul style="margin:0;padding-left:18px;font-size:13px;color:#475569;">
            {{- range .Gaps}}
            <li style="margin-bottom:2px;">{{.}}</li>
            {{- end}}
          </ul>
        </div>
        {{- end}}
      </div>
      {{- end}}
    </div>
    {{- end}}
    <div style="text-align:center;font-size:11.5px;color:#94a3b8;padding-top:8px;">
      Sent by skipJD · 이미 전달된 공고는 다시 발송되지 않습니다.
    </div>
  </div>
</body>
</html>
`))

// BuildEvalDigestHTML renders a responsive inline-CSS HTML email for the given
// evaluated sections. Empty sections are omitted.
func BuildEvalDigestHTML(runAt time.Time, sections []EvalSection) (string, error) {
	views := make([]htmlSectionView, 0, len(sections))
	total := 0
	for i := range sections {
		sec := &sections[i]
		if len(sec.Items) == 0 {
			continue
		}
		items := make([]htmlItemView, 0, len(sec.Items))
		for j := range sec.Items {
			it := &sec.Items[j]
			bg, fg := scoreBadgeColors(it.FitScore)
			items = append(items, htmlItemView{
				Company:        it.Posting.Company,
				Title:          it.Posting.Title,
				URL:            it.Posting.URL,
				ClosingDate:    it.Posting.ClosingDate,
				FitScore:       it.FitScore,
				BadgeBg:        bg,
				BadgeFg:        fg,
				OneLineSummary: it.OneLineSummary,
				MatchReasons:   it.MatchReasons,
				Gaps:           it.Gaps,
			})
		}
		total += len(items)
		views = append(views, htmlSectionView{
			Title: sec.Title,
			Count: len(items),
			Items: items,
		})
	}

	var buf bytes.Buffer
	data := htmlDigestData{
		DateLabel: runAt.Format("2006-01-02"),
		Total:     total,
		Sections:  views,
	}
	if err := evalHTMLTmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute html digest template: %w", err)
	}
	return buf.String(), nil
}

func scoreBadgeColors(score int) (bg, fg string) {
	switch {
	case score >= 80:
		return "#ecfdf5", "#047857"
	case score >= 60:
		return "#eff6ff", "#1d4ed8"
	default:
		return "#f1f5f9", "#475569"
	}
}
