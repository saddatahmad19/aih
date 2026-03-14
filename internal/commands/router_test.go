package commands

import (
	"testing"

	"github.com/aih-project/aih/pkg/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── tokenise ────────────────────────────────────────────────────────────────

func TestTokenise_Simple(t *testing.T) {
	assert.Equal(t, []string{"start", "gemini"}, tokenise("start gemini"))
}

func TestTokenise_SingleQuotes(t *testing.T) {
	assert.Equal(t, []string{"add", "right", "my tool"}, tokenise("add right 'my tool'"))
}

func TestTokenise_DoubleQuotes(t *testing.T) {
	assert.Equal(t, []string{"registry", "add", "mytool", "some command"},
		tokenise(`registry add mytool "some command"`))
}

func TestTokenise_Empty(t *testing.T) {
	assert.Empty(t, tokenise(""))
	assert.Empty(t, tokenise("   "))
}

func TestTokenise_ExtraSpaces(t *testing.T) {
	assert.Equal(t, []string{"start", "gemini"}, tokenise("  start   gemini  "))
}

func TestTokenise_MixedQuotes(t *testing.T) {
	tokens := tokenise(`foo 'bar baz' "qux quux" plain`)
	assert.Equal(t, []string{"foo", "bar baz", "qux quux", "plain"}, tokens)
}

func TestTokenise_SingleToken(t *testing.T) {
	assert.Equal(t, []string{"help"}, tokenise("help"))
}

// ─── parseSplitDir ───────────────────────────────────────────────────────────

func TestParseSplitDir_ValidCases(t *testing.T) {
	cases := []struct {
		in   string
		want model.SplitDir
	}{
		{"left", model.SplitLeft},
		{"right", model.SplitRight},
		{"up", model.SplitUp},
		{"down", model.SplitDown},
		{"LEFT", model.SplitLeft},
		{"RIGHT", model.SplitRight},
		{"UP", model.SplitUp},
		{"DOWN", model.SplitDown},
	}
	for _, tc := range cases {
		dir, err := parseSplitDir(tc.in)
		require.NoError(t, err, "input: %q", tc.in)
		assert.Equal(t, tc.want, dir, "input: %q", tc.in)
	}
}

func TestParseSplitDir_InvalidCases(t *testing.T) {
	for _, bad := range []string{"diagonal", "", "center", "lft"} {
		_, err := parseSplitDir(bad)
		assert.Error(t, err, "expected error for input %q", bad)
	}
}

// ─── truncate ────────────────────────────────────────────────────────────────

func TestTruncate_ShortString(t *testing.T) {
	assert.Equal(t, "hello", truncate("hello", 10))
}

func TestTruncate_ExactLength(t *testing.T) {
	assert.Equal(t, "1234567890", truncate("1234567890", 10))
}

func TestTruncate_LongString(t *testing.T) {
	result := truncate("hello world!", 11)
	assert.Equal(t, "hello worl…", result)
}

func TestTruncate_VeryShortLimit(t *testing.T) {
	result := truncate("abcdef", 2)
	assert.Equal(t, "a…", result)
}
