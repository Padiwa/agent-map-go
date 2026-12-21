package sessions

import "github.com/Padiwa/agent-map-go/internal/text"

func clean(s string) string { return text.Clean(s) }

func cut(s string, limit int) string { return text.Cut(s, limit) }
