package room

import (
	"fmt"
	"strings"
	"unicode"
)

// fold makes a text comparable. It works rune by rune, so its result is never used to cut the original.
func fold(s string) string {
	return strings.Map(func(r rune) rune { return unicode.ToLower(unicode.ToUpper(r)) }, s)
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

// wide reports scripts that are written without spaces between words.
func wide(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

func words(s string) []string {
	return strings.FieldsFunc(fold(s), func(r rune) bool { return !isWord(r) })
}

// hasWords finds a word or phrase as whole words, in any letter case. Scripts without spaces are searched as they are.
func hasWords(text, phrase string) bool {
	p := words(phrase)
	if len(p) == 0 {
		return false
	}
	if strings.ContainsFunc(phrase, wide) {
		return strings.Contains(fold(text), fold(strings.TrimSpace(phrase)))
	}
	return strings.Contains(" "+strings.Join(words(text), " ")+" ", " "+strings.Join(p, " ")+" ")
}

// HasWords is hasWords for the other packages.
func HasWords(text, phrase string) bool { return hasWords(text, phrase) }

// Same compares two names in any letter case.
func Same(a, b string) bool { return fold(strings.TrimSpace(a)) == fold(strings.TrimSpace(b)) }

// Words of courtesy and glue say nothing about the matter.
var glue = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("thank thanks you very much great good excellent wonderful nice point points agree agreed agreement absolutely totally completely indeed really welcome pleasure appreciate appreciated appreciation everyone everybody colleagues team please also with that this these those from have here there what which were would could should will been being them they their your ours mine about into over more most just like well sure course happy glad help anything else further look forward again echo perspective insight insights insightful thoughtful valuable contribution input summary said saying both helpful idea ideas kind words fully exactly right true certainly danke vielen dank gerne genau gracias muchas merci beaucoup") {
		m[w] = true
	}
	return m
}()

// content lists what a text talks about.
func content(s string) []string {
	out := []string{}
	for _, w := range words(s) {
		rs := []rune(w)
		if strings.ContainsFunc(w, wide) {
			for i := 0; i+1 < len(rs); i++ {
				out = append(out, string(rs[i:i+2]))
			}
			continue
		}
		if (len(rs) > 3 || unicode.IsDigit(rs[0])) && !glue[w] {
			out = append(out, w)
		}
	}
	return out
}

const inCircles = 4 // turns in a row without news

// circling notices that the last turns repeat what was said or only exchange courtesies.
func (r *Room) circling() string {
	seen, dry := map[string]bool{}, 0
	for _, t := range r.Turns {
		if t.Pass {
			continue
		}
		fresh, all := 0, map[string]bool{}
		for _, w := range content(t.Body) {
			if !all[w] && !seen[w] {
				fresh++
			}
			all[w] = true
		}
		for w := range all {
			seen[w] = true
		}
		if t.Note || t.N <= r.From {
			dry = 0
			continue
		}
		if t.Points == 0 && t.Stance == 0 && (fresh < 2 || fresh*100 < 15*len(all)) {
			dry++
		} else {
			dry = 0
		}
	}
	if dry >= inCircles {
		return fmt.Sprintf("The last %d turns brought nothing new.", dry)
	}
	return ""
}

// Leak finds private material in a text that everybody would read: six words in a row, or a number of three or more
// digits, that stand in the private notes and in no public text. It cannot recognise a paraphrase.
func Leak(text, private, public string) string {
	if strings.TrimSpace(private) == "" {
		return ""
	}
	const run = 6
	runs := func(s string) (map[string]bool, []string) {
		m, w := map[string]bool{}, []string{}
		for _, x := range words(s) {
			if !strings.ContainsFunc(x, wide) {
				w = append(w, x)
				continue
			}
			for _, r := range x {
				w = append(w, string(r))
			}
		}
		for i := 0; i+run <= len(w); i++ {
			m[strings.Join(w[i:i+run], " ")] = true
		}
		return m, w
	}
	secret, _ := runs(private)
	known, _ := runs(public)
	_, w := runs(text)
	for i := 0; i+run <= len(w); i++ {
		if k := strings.Join(w[i:i+run], " "); secret[k] && !known[k] {
			return k
		}
	}
	mine, open := numbers(private), numbers(public)
	for n := range numbers(text) {
		if mine[n] && !open[n] {
			return n
		}
	}
	return ""
}

// numbers collects numbers without their separators, so that 4,200 and 4 200 are the same.
func numbers(s string) map[string]bool {
	m, cur, gap := map[string]bool{}, []rune{}, 0
	end := func() {
		if len(cur) >= 3 {
			m[string(cur)] = true
		}
		cur, gap = cur[:0], 0
	}
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			if gap > 1 {
				end()
			}
			cur, gap = append(cur, '0'+digit(r)), 0
		case len(cur) > 0 && strings.ContainsRune(",.'’ \u00a0\u202f", r):
			gap++
		default:
			end()
		}
	}
	end()
	for n := range m { // 4200.00 is 4200 as well
		if strings.HasSuffix(n, "00") && len(n) >= 5 {
			m[n[:len(n)-2]] = true
		}
	}
	return m
}

// digit is the value of a decimal digit in any script.
func digit(r rune) rune {
	if r <= '9' {
		return r - '0'
	}
	z := r
	for unicode.IsDigit(z-1) && r-z < 9 {
		z--
	}
	return r - z
}

// Own keeps the part of a text in which a participant speaks for itself. A line that starts with somebody else's name
// and a colon begins a speech in their name; it is cut off, together with everything after it.
func Own(text, self string, others []string) (kept, other string) {
	ls := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, l := range ls {
		head, rest, ok := strings.Cut(l, ":")
		if !ok {
			head, rest, ok = strings.Cut(l, "：")
		}
		if !ok {
			continue
		}
		h := strings.Trim(head, " \t*_#>[]()\"“”-")
		if Same(h, self) {
			ls[i] = strings.TrimLeft(rest, " *_")
			continue
		}
		for _, o := range others {
			if Same(h, o) {
				return strings.TrimSpace(strings.Join(ls[:i], "\n")), o
			}
		}
	}
	return strings.TrimSpace(strings.Join(ls, "\n")), ""
}

// Sentences splits a text for the board.
func Sentences(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		from := 0
		rs := []rune(l)
		for i, r := range rs {
			end := strings.ContainsRune("。！？", r) || strings.ContainsRune(".!?؟", r) && (i+1 == len(rs) || unicode.IsSpace(rs[i+1])) && i-from > 3
			if end || i+1 == len(rs) {
				if t := strings.TrimSpace(string(rs[from : i+1])); t != "" {
					out = append(out, t)
				}
				from = i + 1
			}
		}
	}
	return out
}
