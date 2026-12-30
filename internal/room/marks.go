package room

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kinds of entries on the board.
const (
	Claim     = "claim"
	Objection = "objection"
	OpenPoint = "open"
	Proposal  = "proposal"
	Task      = "task"
)

// Kinds lists the entries of the board in the order in which they are shown.
var Kinds = []string{Proposal, Claim, Objection, OpenPoint, Task}

// Mark is an entry that a line of text puts on the board.
type Mark struct {
	Kind, Quote string
	Against     int64
	For, Due    string // of a task
}

// Call is a line that asks for a tool.
type Call struct{ Tool, Input string }

// Marks is what the program reads out of a text. Everything else stays plain text.
type Marks struct {
	Points []Mark
	Asks   string
	Next   string // the choice of a chair
	Vote   string
	Reason string // of the vote
	Stance int
	Pass   bool
	Calls  []Call
}

var (
	lead   = regexp.MustCompile(`^\s*(?i:(claim|objection|open point|open|proposal|task|ask|next|vote|agree|disagree))\b([^:：]{0,120})[:：]\s*(.*)$`)
	number = regexp.MustCompile(`#(\d{1,6})`)
	dueRe  = regexp.MustCompile(`(?i)\bby\s+(\d{4}-\d{2}-\d{2})\b`)
	forRe  = regexp.MustCompile(`(?i)^\s*for\s+(.+?)(?:\s+by\s+\d{4}-\d{2}-\d{2}.*)?\s*$`)
	callRe = regexp.MustCompile(`^\s*/(calc|date|table|paper)\s+(.+)$`)
)

// Parse reads the lines that begin with one of the known words.
func Parse(body string) Marks {
	m := Marks{}
	for _, l := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if c := callRe.FindStringSubmatch(l); c != nil {
			if len(m.Calls) < 4 {
				m.Calls = append(m.Calls, Call{c[1], strings.TrimSpace(c[2])})
			}
			continue
		}
		if strings.EqualFold(strings.TrimSpace(l), "pass") {
			m.Pass = true
			continue
		}
		x := lead.FindStringSubmatch(l)
		if x == nil {
			continue
		}
		word, mid, rest := strings.ToLower(x[1]), x[2], strings.TrimSpace(x[3])
		if rest == "" && word != "ask" && word != "agree" && word != "disagree" {
			continue
		}
		switch word {
		case "claim", "proposal", "open", "open point":
			if strings.TrimSpace(mid) != "" {
				continue // "Open question of the day:" is ordinary text
			}
			m.Points = append(m.Points, Mark{Kind: map[string]string{"claim": Claim, "proposal": Proposal, "open": OpenPoint, "open point": OpenPoint}[word], Quote: rest})
		case "objection":
			k := Mark{Kind: Objection, Quote: rest}
			if n := number.FindStringSubmatch(mid); n != nil {
				k.Against, _ = strconv.ParseInt(n[1], 10, 64)
			} else if strings.TrimSpace(mid) != "" {
				continue
			}
			m.Points = append(m.Points, k)
		case "task":
			k := Mark{Kind: Task, Quote: rest}
			d := dueRe.FindStringSubmatch(mid)
			if d != nil {
				if _, err := time.Parse("2006-01-02", d[1]); err == nil {
					k.Due = d[1]
				}
			}
			if f := forRe.FindStringSubmatch(mid); f != nil {
				k.For = f[1]
			} else if strings.TrimSpace(mid) != "" && d == nil {
				continue
			}
			m.Points = append(m.Points, k)
		case "ask":
			if n := strings.TrimSpace(mid); n != "" && rest != "" {
				m.Asks = n
			}
		case "next":
			if strings.TrimSpace(mid) == "" {
				m.Next = rest
			}
		case "vote":
			if strings.TrimSpace(mid) == "" {
				m.Vote, m.Reason, _ = strings.Cut(rest, "|")
				m.Vote, m.Reason = strings.TrimSpace(m.Vote), strings.TrimSpace(m.Reason)
			}
		case "agree":
			if strings.TrimSpace(mid) == "" {
				m.Stance = 1
			}
		case "disagree":
			if strings.TrimSpace(mid) == "" {
				m.Stance = -1
			}
		}
	}
	if len(m.Points) > 12 {
		m.Points = m.Points[:12]
	}
	return m
}

// Line is one line of a rehearsal.
type Line struct {
	Seat int64
	Body string
}

// Script reads a rehearsal: "Name: text", where lines without a name belong to the speaker before.
func Script(text string, seats []Seat) ([]Line, error) {
	out := []Line{}
	for i, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		head, rest, ok := strings.Cut(l, ":")
		id := int64(0)
		if ok {
			for _, s := range seats {
				if Same(head, s.Name) {
					id = s.ID
				}
			}
		}
		switch {
		case id != 0:
			out = append(out, Line{id, strings.TrimSpace(rest)})
		case len(out) > 0:
			out[len(out)-1].Body += "\n" + strings.TrimSpace(l)
		default:
			return nil, fmt.Errorf("line %d does not begin with the name of a participant and a colon", i+1)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("write at least one line, for example “%s: Good morning.”", seats[0].Name)
	}
	if len(out) > 300 {
		return nil, fmt.Errorf("a rehearsal has at most 300 lines")
	}
	return out, nil
}

// Beat is one checked line of a rehearsal.
type Beat struct {
	Line
	OK     bool
	Got    int64 // who has the floor by the rules
	Why    string
	Choice bool // the chair or the host decides, so any speaker is right
}

// Report is the result of a rehearsal.
type Report struct {
	Beats  []Beat
	End    End
	Ended  bool
	Left   int // lines after the end
	Nobody bool
}

// Rehearse plays the written lines against the rules of an empty room. Nothing is stored and nobody is asked.
func Rehearse(r Room, script []Line) Report {
	r.Turns, r.Points, r.Hands, r.From = nil, nil, nil, 0
	rep := Report{}
	for i, l := range script {
		f, ok := r.Next()
		b := Beat{Line: l, Got: f.Seat, Why: f.Why, Choice: ok && f.Choose}
		b.OK = ok && (f.Choose || f.Seat == l.Seat)
		rep.Beats = append(rep.Beats, b)
		r.Say(l.Seat, l.Body)
		if e, stop := r.Stop(); stop {
			rep.End, rep.Ended, rep.Left = e, true, len(script)-i-1
			return rep
		}
	}
	if _, ok := r.Next(); !ok {
		rep.Nobody = true
	}
	return rep
}

// Say adds a turn and what it puts on the board.
func (r *Room) Say(seat int64, body string) {
	m := Parse(body)
	t := Turn{N: int64(len(r.Turns) + 1), Seat: seat, Body: body, Stance: m.Stance, Pass: m.Pass && len(m.Points) == 0}
	for _, s := range r.Seats {
		if m.Asks != "" && Same(s.Name, m.Asks) {
			t.Asks = s.ID
		}
	}
	for _, p := range m.Points {
		if p.Kind == Proposal {
			for i := range r.Points {
				if r.Points[i].Kind == Proposal {
					r.Points[i].Open = false
				}
			}
		}
		r.Points = append(r.Points, Point{N: int64(len(r.Points) + 1), Turn: t.N, Seat: seat, Kind: p.Kind, Against: p.Against, Open: true})
		t.Points++
		t.Objects = t.Objects || p.Kind == Objection
	}
	r.Turns = append(r.Turns, t)
}
