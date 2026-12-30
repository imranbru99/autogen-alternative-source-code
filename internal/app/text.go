package app

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// clean removes control characters, invisible characters and characters that turn the direction of the text around
// them, and limits the length. Right-to-left letters stay as they are.
func clean(s string, n int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return '\n'
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F, r == 0x061C, r == 0xFEFF, r == 0x200B, r == 0x2060:
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return strings.TrimSpace(s)
}

// line is clean for a text that has to stay on one line.
func line(s string, n int) string { return strings.Join(strings.Fields(clean(s, n)), " ") }

// lines splits a text into its lines without bullets and empty lines.
func lines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		for _, b := range []string{"- ", "* ", "• "} {
			l = strings.TrimSpace(strings.TrimPrefix(l, b))
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func plural(n int64, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

func zone(name string) *time.Location {
	if l, err := time.LoadLocation(name); err == nil && name != "" && name != "Local" {
		return l
	}
	return time.UTC
}

func clamp(n, lo, hi int64) int64 { return max(lo, min(hi, n)) }

func text(v any, n int) string {
	switch x := v.(type) {
	case string:
		return clean(x, n)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		out := []string{}
		for _, y := range x {
			if t := text(y, n); t != "" {
				out = append(out, t)
			}
		}
		return clean(strings.Join(out, "\n"), n)
	}
	return ""
}

func whole(v any, or int64) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		if n, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(x), "#"), 10, 64); err == nil {
			return n
		}
	}
	return or
}

func many(v any) []any { x, _ := v.([]any); return x }

// object finds the first complete JSON object in a text. Models like to put words or a code fence around it.
func object(s string) map[string]any {
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		var m map[string]any
		if json.NewDecoder(strings.NewReader(s[i:])).Decode(&m) == nil {
			return m
		}
		if i > 20000 {
			break
		}
	}
	return nil
}

// noFormula keeps spreadsheet programs from running a text, also behind blanks and in the wide forms of the signs.
func noFormula(rec []string) []string {
	for i := range rec {
		if t := strings.TrimLeft(rec[i], " \t\r\n\u00a0\u3000"); t != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(t)[0]) {
			if _, err := strconv.ParseFloat(rec[i], 64); err != nil {
				rec[i] = "'" + rec[i]
			}
		}
	}
	return rec
}
