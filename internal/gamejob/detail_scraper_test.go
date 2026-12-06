package gamejob

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestParseGINoExtractsValueFromQuery(t *testing.T) {
	value, err := parseGINo("https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=278459")
	require.NoError(t, err)
	assert.Equal(t, "278459", value)
}

func TestParseGINoFailsWhenMissing(t *testing.T) {
	_, err := parseGINo("https://www.gamejob.co.kr/Recruit/GI_Read/View?other=1")
	require.Error(t, err)
}

func TestParseGINoFailsWhenNonNumeric(t *testing.T) {
	_, err := parseGINo("https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=abc")
	require.Error(t, err)
}

func TestExtractDetailTextHeavyKeepsTextAndFiltersNoiseImage(t *testing.T) {
	doc := loadFixture(t, "detail_text.html")
	content := ExtractDetail(doc)

	assert.Contains(t, content.TextContent, "스마일게이트 백엔드 엔지니어 채용")
	assert.Contains(t, content.TextContent, "주요 업무")
	assert.Contains(t, content.TextContent, "[링크] https://careers.smilegate.com/apply/12345")

	assert.Equal(t, []string{"https://careers.smilegate.com/img/header_lostark.png"}, content.ImageURLs,
		"YouTube thumbnail should be filtered by blocklist")
}

func TestExtractDetailSeparatesListItemsAndHeadings(t *testing.T) {
	raw := `<html><body><h3>지원 자격</h3><ul><li>Unity 3년 이상</li><li>C# 숙련</li></ul><table><tr><th>경력</th><td>3년+</td></tr></table></body></html>`
	doc, err := html.Parse(strings.NewReader(raw))
	require.NoError(t, err)

	content := ExtractDetail(doc)
	assert.Equal(t, "지원 자격\nUnity 3년 이상\nC# 숙련\n경력 3년+", content.TextContent)
}

func TestExtractDetailAndMergeDeduplicatesImages(t *testing.T) {
	raw := `<html><body><img src="https://imgs.gamejob.co.kr/a.png"><img src="https://imgs.gamejob.co.kr/a.png"><img src="https://imgs.gamejob.co.kr/b.png"></body></html>`
	doc, err := html.Parse(strings.NewReader(raw))
	require.NoError(t, err)

	primary := ExtractDetail(doc)
	assert.Equal(t, []string{
		"https://imgs.gamejob.co.kr/a.png",
		"https://imgs.gamejob.co.kr/b.png",
	}, primary.ImageURLs)

	merged := mergeDetails(primary, DetailContent{
		ImageURLs: []string{"https://imgs.gamejob.co.kr/b.png", "https://imgs.gamejob.co.kr/c.png"},
	})
	assert.Equal(t, []string{
		"https://imgs.gamejob.co.kr/a.png",
		"https://imgs.gamejob.co.kr/b.png",
		"https://imgs.gamejob.co.kr/c.png",
	}, merged.ImageURLs)
}

func TestExtractDetailImageHeavyKeepsShortRequiredText(t *testing.T) {
	doc := loadFixture(t, "detail_image.html")
	content := ExtractDetail(doc)

	assert.Contains(t, content.TextContent, "사전 과제")
	assert.Contains(t, content.TextContent, "[링크] https://files.dreammotion.com/assignments/client_2026.zip",
		"<a href> should be appended even when text contains a tags label")

	require.Len(t, content.ImageURLs, 1)
	assert.Equal(t, "https://imgs.gamejob.co.kr/ext/dreammotion/jobad_2026q2.png", content.ImageURLs[0])
}

func TestExtractDetailEmptyReturnsZeroValues(t *testing.T) {
	doc := loadFixture(t, "detail_empty.html")
	content := ExtractDetail(doc)

	assert.Empty(t, content.TextContent)
	assert.Empty(t, content.ImageURLs)
}

func TestIsBlockedImageMatchesHostSuffix(t *testing.T) {
	node := imageNode(t, `<img src="https://i.ytimg.com/vi/x/0.jpg">`)
	assert.True(t, isBlockedImage(node, "https://i.ytimg.com/vi/x/0.jpg"))

	node = imageNode(t, `<img src="https://scontent-icn1-1.cdninstagram.com/photo.jpg">`)
	assert.True(t, isBlockedImage(node, "https://scontent-icn1-1.cdninstagram.com/photo.jpg"))

	node = imageNode(t, `<img src="https://imgs.gamejob.co.kr/ext/photo.png">`)
	assert.False(t, isBlockedImage(node, "https://imgs.gamejob.co.kr/ext/photo.png"))
}

func TestIsBlockedImageDropsTrackingPixel(t *testing.T) {
	node := imageNode(t, `<img src="https://example.com/p.gif" width="1" height="1">`)
	assert.True(t, isBlockedImage(node, "https://example.com/p.gif"))

	btn := imageNode(t, `<img src="https://i.postimg.cc/T3CrDncs/jiwonhagi.jpg">`)
	assert.True(t, isBlockedImage(btn, "https://i.postimg.cc/T3CrDncs/jiwonhagi.jpg"))
}

func TestExtractDetailStripsPromoLinksAndBoilerplate(t *testing.T) {
	raw := `<html><body>
		<div>채용공고 상세페이지</div>
		<p>Go 백엔드 서버 개발자</p>
		<a href="https://www.youtube.com/channel/abc">유튜브</a>
		<a href="https://www.instagram.com/company">인스타</a>
		<a href="https://careers.company.com/apply/1">지원</a>
		<div>지원하기</div>
		<div>-</div>
	</body></html>`
	doc, err := html.Parse(strings.NewReader(raw))
	require.NoError(t, err)

	content := ExtractDetail(doc)
	assert.NotContains(t, content.TextContent, "채용공고 상세페이지")
	assert.NotContains(t, content.TextContent, "youtube.com")
	assert.NotContains(t, content.TextContent, "instagram.com")
	assert.Contains(t, content.TextContent, "Go 백엔드 서버 개발자")
	assert.Contains(t, content.TextContent, "[링크] https://careers.company.com/apply/1")
}

func TestDetailScraperFetchesBothIframesAndMerges(t *testing.T) {
	var paths []string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			paths = append(paths, r.URL.Path)
			assert.Equal(t, "278459", r.URL.Query().Get("gno"))

			switch r.URL.Path {
			case "/Recruit/GI_Read_Comt_Ifrm":
				body, err := os.ReadFile("testdata/detail_image.html")
				require.NoError(t, err)
				return htmlResponse(r, string(body)), nil
			case "/Recruit/GI_Read_GI_Comment_Ifrm":
				return htmlResponse(r, `<html><body>[지원자격]<br>5년 이상의 서버 개발 경험</body></html>`), nil
			default:
				t.Fatalf("unexpected path: %s", r.URL.Path)
				return nil, nil
			}
		}),
	}

	scraper := NewDetailScraper_Must(client)
	content, err := scraper.Scrape(context.Background(),
		"https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=278459")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"/Recruit/GI_Read_Comt_Ifrm",
		"/Recruit/GI_Read_GI_Comment_Ifrm",
	}, paths)
	assert.Contains(t, content.TextContent, "사전 과제")
	assert.Contains(t, content.TextContent, "[지원자격]")
	assert.Contains(t, content.TextContent, "5년 이상의 서버 개발 경험")
	require.Len(t, content.ImageURLs, 1)
}

func TestDetailScraperRetriesOnTransient5xx(t *testing.T) {
	var primaryAttempts, secondaryAttempts int
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/Recruit/GI_Read_Comt_Ifrm":
				primaryAttempts++
				if primaryAttempts < 3 {
					return statusResponse(r, http.StatusServiceUnavailable), nil
				}
				body, err := os.ReadFile("testdata/detail_image.html")
				require.NoError(t, err)
				return htmlResponse(r, string(body)), nil
			case "/Recruit/GI_Read_GI_Comment_Ifrm":
				secondaryAttempts++
				return htmlResponse(r, `<html><body>5년 이상</body></html>`), nil
			default:
				t.Fatalf("unexpected path: %s", r.URL.Path)
				return nil, nil
			}
		}),
	}

	scraper := NewDetailScraper_Must(client)
	scraper.attemptTimeout = 2 * time.Second

	content, err := scraper.Scrape(context.Background(),
		"https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=278459")
	require.NoError(t, err)
	assert.Equal(t, 3, primaryAttempts, "primary should retry twice and succeed on attempt 3")
	assert.Equal(t, 1, secondaryAttempts)
	assert.Contains(t, content.TextContent, "5년 이상")
}

func TestDetailScraperGracefullyFallsBackWhenSecondaryIframeFails(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/Recruit/GI_Read_Comt_Ifrm":
				body, err := os.ReadFile("testdata/detail_image.html")
				require.NoError(t, err)
				return htmlResponse(r, string(body)), nil
			case "/Recruit/GI_Read_GI_Comment_Ifrm":
				return statusResponse(r, http.StatusInternalServerError), nil
			default:
				t.Fatalf("unexpected path: %s", r.URL.Path)
				return nil, nil
			}
		}),
	}

	scraper := NewDetailScraper_Must(client)
	content, err := scraper.Scrape(context.Background(),
		"https://www.gamejob.co.kr/Recruit/GI_Read/View?GI_No=278459")
	require.NoError(t, err)
	assert.Contains(t, content.TextContent, "사전 과제")
}

func statusResponse(req *http.Request, code int) *http.Response {
	return &http.Response{
		StatusCode: code,
		Status:     http.StatusText(code),
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("")),
		Request:    req,
	}
}

func loadFixture(t *testing.T, name string) *html.Node {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	doc, err := html.Parse(strings.NewReader(string(raw)))
	require.NoError(t, err)
	return doc
}

func imageNode(t *testing.T, snippet string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(snippet))
	require.NoError(t, err)
	found := findFirst(doc, func(n *html.Node) bool {
		return isElement(n, "img")
	})
	require.NotNil(t, found)
	return found
}

func NewDetailScraper_Must(client *http.Client) *DetailScraper {
	s, err := NewDetailScraper(client)
	if err != nil {
		panic(err)
	}
	return s
}
