package text

import "testing"

func TestClean(t *testing.T) {
	if got := Clean("\x1b[31mrouge\x1b[0m\t et\r\n  \x07bleu "); got != "rouge et bleu" {
		t.Errorf("Clean = %q", got)
	}
}

func TestWidth(t *testing.T) {
	for s, want := range map[string]int{"": 0, "abc": 3, "été": 3, "e\u0301": 1, "日本": 4, "🚀": 2} {
		if got := Width(s); got != want {
			t.Errorf("Width(%q) = %d, attendu %d", s, got, want)
		}
	}
}

func TestCut(t *testing.T) {
	tests := []struct {
		s     string
		limit int
		want  string
	}{
		{"bonjour", 7, "bonjour"},
		{"bonjour", 4, "bon…"},
		{"bonjour", 1, "…"},
		{"bonjour", 0, ""},
		{"bonjour", -3, ""},
		{"日本語", 4, "日…"},
	}
	for _, tt := range tests {
		if got := Cut(tt.s, tt.limit); got != tt.want {
			t.Errorf("Cut(%q, %d) = %q, attendu %q", tt.s, tt.limit, got, tt.want)
		}
	}
}
