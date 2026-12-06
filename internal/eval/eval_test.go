package eval

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseResultJSONValidatesAndDeduplicates(t *testing.T) {
	raw := `{
		"items": [
			{
				"posting_id": 10,
				"fit_score": 70,
				"one_line_summary": "초안",
				"match_reasons": [" Unity ", ""],
				"gaps": [" Shader "]
			},
			{
				"posting_id": 10,
				"fit_score": 88,
				"one_line_summary": "  최종 요약  ",
				"match_reasons": ["Unity 3년", "C#"],
				"gaps": []
			}
		]
	}`

	res, err := ParseResultJSON([]byte(raw))
	require.NoError(t, err)
	require.Len(t, res.Items, 1)
	assert.Equal(t, uint(10), res.Items[0].PostingID)
	assert.Equal(t, 88, res.Items[0].FitScore)
	assert.Equal(t, "최종 요약", res.Items[0].OneLineSummary)
	assert.Equal(t, []string{"Unity 3년", "C#"}, res.Items[0].MatchReasons)
	assert.Empty(t, res.Items[0].Gaps)
}

func TestParseResultJSONRejectsInvalidScoreOrID(t *testing.T) {
	_, err := ParseResultJSON([]byte(`{"items":[{"posting_id":0,"fit_score":50}]}`))
	require.Error(t, err)

	_, err = ParseResultJSON([]byte(`{"items":[{"posting_id":1,"fit_score":105}]}`))
	require.Error(t, err)
}

func TestLoadResultFileReadsFromDisk(t *testing.T) {
	p := filepath.Join(t.TempDir(), "eval.json")
	require.NoError(t, os.WriteFile(p, []byte(`{"items":[{"posting_id":42,"fit_score":75,"one_line_summary":"ok"}]}`), 0o600))

	res, err := LoadResultFile(p)
	require.NoError(t, err)
	require.Len(t, res.Items, 1)
	assert.Equal(t, uint(42), res.Items[0].PostingID)
}
