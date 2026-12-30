package room

import (
	"encoding/csv"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Calc works out an expression with exact decimals. It knows + - * / and brackets, and runs no code.
func Calc(s string) (string, error) {
	if len(s) > 300 {
		return "", errors.New("the calculation is too long")
	}
	p := &calc{in: []rune(strings.NewReplacer("×", "*", "·", "*", "÷", "/", "−", "-", "–", "-").Replace(s))}
	v, err := p.sum(0)
	if err != nil {
		return "", err
	}
	if p.skip(); p.at < len(p.in) {
		return "", fmt.Errorf("“%c” cannot be calculated", p.in[p.at])
	}
	return Decimal(v), nil
}

// Decimal writes a number exactly if its decimals end, and with six places and a sign otherwise.
func Decimal(v *big.Rat) string {
	if n, exact := v.FloatPrec(); exact && n <= 12 {
		return v.FloatString(n)
	}
	return "≈ " + v.FloatString(6)
}

type calc struct {
	in []rune
	at int
}

func (p *calc) skip() {
	for p.at < len(p.in) && unicode.IsSpace(p.in[p.at]) {
		p.at++
	}
}

func (p *calc) is(set string) rune {
	if p.skip(); p.at < len(p.in) && strings.ContainsRune(set, p.in[p.at]) {
		p.at++
		return p.in[p.at-1]
	}
	return 0
}

func (p *calc) sum(deep int) (*big.Rat, error) {
	a, err := p.product(deep)
	for err == nil {
		op := p.is("+-")
		if op == 0 {
			return a, nil
		}
		var b *big.Rat
		if b, err = p.product(deep); err == nil {
			if op == '+' {
				a = new(big.Rat).Add(a, b)
			} else {
				a = new(big.Rat).Sub(a, b)
			}
		}
	}
	return nil, err
}

func (p *calc) product(deep int) (*big.Rat, error) {
	a, err := p.value(deep)
	for err == nil {
		op := p.is("*/")
		if op == 0 {
			return a, nil
		}
		var b *big.Rat
		if b, err = p.value(deep); err == nil {
			if op == '*' {
				a = new(big.Rat).Mul(a, b)
			} else if b.Sign() == 0 {
				err = errors.New("a division by zero has no result")
			} else {
				a = new(big.Rat).Quo(a, b)
			}
		}
	}
	return nil, err
}

var thousands = regexp.MustCompile(`^\d{1,3}(,\d{3})+(\.\d+)?$`)

func (p *calc) value(deep int) (*big.Rat, error) {
	if deep > 40 {
		return nil, errors.New("too many brackets")
	}
	switch p.is("(-+") {
	case '(':
		v, err := p.sum(deep + 1)
		if err == nil && p.is(")") == 0 {
			err = errors.New("a bracket is not closed")
		}
		return v, err
	case '-':
		v, err := p.value(deep + 1)
		if err != nil {
			return nil, err
		}
		return v.Neg(v), nil
	case '+':
		return p.value(deep + 1)
	}
	from := p.at
	for p.at < len(p.in) && (p.in[p.at] >= '0' && p.in[p.at] <= '9' || p.in[p.at] == '.' || p.in[p.at] == ',') {
		p.at++
	}
	s := string(p.in[from:p.at])
	if thousands.MatchString(s) {
		s = strings.ReplaceAll(s, ",", "")
	}
	v, ok := new(big.Rat).SetString(s)
	if !ok || strings.Contains(s, ",") {
		if s == "" {
			return nil, errors.New("a number is missing")
		}
		return nil, fmt.Errorf("“%s” is not a number; write 1200.50 or 1,200.50", s)
	}
	if p.is("%") != 0 {
		v.Quo(v, big.NewRat(100, 1))
	}
	return v, nil
}

var (
	dateAdd  = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\s*([+-])\s*(\d{1,5})\s*(working day|day|week|month|year)s?$`)
	dateSpan = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\s*(?:to|until|–|-)\s*(\d{4}-\d{2}-\d{2})$`)
)

// Dates adds to a date, counts between two dates or names the day of the week.
func Dates(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	const form, say = "2006-01-02", "Monday 2 January 2006"
	if m := dateAdd.FindStringSubmatch(s); m != nil {
		d, err := time.Parse(form, m[1])
		if err != nil {
			return "", errors.New(m[1] + " is not a date")
		}
		n, _ := strconv.Atoi(m[3])
		if m[2] == "-" {
			n = -n
		}
		switch m[4] {
		case "day":
			d = d.AddDate(0, 0, n)
		case "week":
			d = d.AddDate(0, 0, 7*n)
		case "working day":
			step := 1
			if n < 0 {
				step, n = -1, -n
			}
			for n > 0 {
				if d = d.AddDate(0, 0, step); working(d) {
					n--
				}
			}
		default: // the 31st of January and one month is the last day of February
			if m[4] == "year" {
				n *= 12
			}
			first := time.Date(d.Year(), d.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
			d = first.AddDate(0, 0, min(d.Day(), first.AddDate(0, 1, -1).Day())-1)
		}
		if d.Year() < 1 || d.Year() > 9999 {
			return "", errors.New("the date is out of range")
		}
		return d.Format(say) + " (" + d.Format(form) + ")", nil
	}
	if m := dateSpan.FindStringSubmatch(s); m != nil {
		a, e1 := time.Parse(form, m[1])
		b, e2 := time.Parse(form, m[2])
		if e1 != nil || e2 != nil {
			return "", errors.New("one of the dates does not exist")
		}
		if b.Before(a) {
			a, b = b, a
		}
		days := int(b.Sub(a).Hours() / 24)
		if days > 40000 {
			return "", errors.New("the dates are too far apart")
		}
		w := 0
		for d := a.AddDate(0, 0, 1); !d.After(b); d = d.AddDate(0, 0, 1) {
			if working(d) {
				w++
			}
		}
		return fmt.Sprintf("%d days, %d of them Monday to Friday", days, w), nil
	}
	if d, err := time.Parse(form, s); err == nil {
		return d.Format(say), nil
	}
	return "", errors.New("write 2027-01-10 + 14 days, or 2027-01-10 to 2027-03-01")
}

func working(d time.Time) bool { return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday }

// Table reads a CSV text with a heading line. The separator is found by itself.
func Table(text string) ([][]string, error) {
	head, _, _ := strings.Cut(text, "\n")
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	for _, c := range []rune{';', '\t'} {
		if strings.Count(head, string(c)) > strings.Count(head, ",") {
			r.Comma = c
		}
	}
	r.LazyQuotes, r.TrimLeadingSpace = true, true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, errors.New("the lines of the list do not have the same number of columns")
	}
	if len(rows) < 2 {
		return nil, errors.New("a list needs a line with headings and at least one more line")
	}
	return rows, nil
}

// Look finds the rows that contain every word of the query.
func Look(rows [][]string, query string, most int) string {
	out, n := []string{}, 0
	for _, row := range rows[1:] {
		all := strings.Join(row, " ")
		hit := true
		for _, w := range words(query) {
			hit = hit && strings.Contains(fold(all), w)
		}
		if !hit {
			continue
		}
		if n++; n > most {
			continue
		}
		cells := []string{}
		for i, v := range row {
			if v = strings.TrimSpace(v); v != "" {
				cells = append(cells, strings.TrimSpace(rows[0][i])+": "+v)
			}
		}
		out = append(out, strings.Join(cells, ", "))
	}
	if n == 0 {
		return "No row contains that."
	}
	if n > most {
		out = append(out, fmt.Sprintf("and %d more", n-most))
	}
	return strings.Join(out, "\n")
}

// Passages finds the paragraphs of a text that share the most words with the query.
func Passages(text, query string, most int) []string {
	type hit struct {
		p string
		n int
	}
	hits, q := []hit{}, content(query)
	if len(q) == 0 {
		q = words(query)
	}
	for _, p := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		n := 0
		for _, w := range q {
			if strings.Contains(fold(p), w) {
				n++
			}
		}
		if n > 0 {
			hits = append(hits, hit{strings.TrimSpace(p), n})
		}
	}
	out := []string{}
	for len(out) < most && len(hits) > 0 {
		b := 0
		for i := range hits {
			if hits[i].n > hits[b].n {
				b = i
			}
		}
		out = append(out, hits[b].p)
		hits = append(hits[:b], hits[b+1:]...)
	}
	return out
}
