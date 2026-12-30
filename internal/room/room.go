// Package room holds the rules of a conversation: who speaks next, when it is over, and what a text puts on the board.
// It knows nothing about people's accounts, the database or a language model, so every rule can be tested on its own.
package room

import (
	"fmt"
	"slices"
	"strings"
)

// Seat is one participant.
type Seat struct {
	ID        int64
	Name      string
	Person    bool // a person raises a hand by hand; for everybody else the program does it by rule
	Active    bool
	Topics    []string // words on which this participant asks to speak
	MustAgree bool
}

// Turn is one entry of the conversation.
type Turn struct {
	N       int64
	Seat    int64
	Body    string
	Asks    int64 // the participant to whom a question goes
	Stance  int   // 1 agrees with the proposal on the table, -1 does not
	Pass    bool
	Note    bool // written by the host or the program, not by a participant
	Points  int  // entries it added to the board
	Objects bool
}

// Point is an entry on the board.
type Point struct {
	N, Turn, Seat, Against int64 // Against is the number of the point it answers
	Kind                   string
	Open                   bool
}

// Rule gives the floor to a participant when the last turn matches.
type Rule struct {
	When  string // start, words, speaker, question, objection, every
	Value string // the words, or the number for "every"
	Seat  int64  // the speaker for "speaker"
	Then  int64
}

// Hand is a request to speak.
type Hand struct {
	Seat   int64
	Reason string
}

// Ways to choose the next speaker.
const (
	InTurn  = "turn"
	ByRules = "rules"
	ByHands = "hands"
	ByChair = "chair"
	ByHost  = "person"
)

// Room is a meeting at one moment.
type Room struct {
	Mode       string
	Chair      int64
	Seats      []Seat
	Rules      []Rule
	Turns      []Turn
	Points     []Point
	Hands      []Hand
	MaxTurns   int64
	Phrase     string
	PhraseSeat int64
	Agreement  bool
	Circles    bool
	From       int64 // going in circles is counted after this turn
}

// Floor says who may speak now. With Choose, the chair or the host has to decide first.
type Floor struct {
	Seat   int64
	Why    string
	Choose bool
}

// End says that a stop rule applies. Done means the matter is settled; otherwise the meeting is held until somebody decides.
type End struct {
	Kind, Why string
	Done      bool
}

func (r *Room) seat(id int64) *Seat {
	for i := range r.Seats {
		if r.Seats[i].ID == id {
			return &r.Seats[i]
		}
	}
	return nil
}

// lastSaid is the last turn with words in it.
func (r *Room) lastSaid() *Turn {
	for i := len(r.Turns) - 1; i >= 0; i-- {
		if t := &r.Turns[i]; !t.Note && !t.Pass {
			return t
		}
	}
	return nil
}

// passed lists who had nothing to add since somebody last said something.
func (r *Room) passed() map[int64]bool {
	m := map[int64]bool{}
	for i := len(r.Turns) - 1; i >= 0; i-- {
		t := r.Turns[i]
		if t.Note {
			continue
		}
		if !t.Pass {
			break
		}
		m[t.Seat] = true
	}
	return m
}

func (r *Room) free() []Seat {
	p, out := r.passed(), []Seat{}
	for _, s := range r.Seats {
		if s.Active && !p[s.ID] {
			out = append(out, s)
		}
	}
	return out
}

func (r *Room) said(id int64) (last int64) {
	for _, t := range r.Turns {
		if t.Seat == id && !t.Note && !t.Pass {
			last = t.N
		}
	}
	return last
}

// Next applies the rules. It returns false when nobody can or wants to speak.
func (r *Room) Next() (Floor, bool) {
	free := r.free()
	last := r.lastSaid()
	if len(free) == 0 {
		return Floor{Why: "Nobody has anything to add."}, false
	}
	able := func(id int64) bool {
		return slices.ContainsFunc(free, func(s Seat) bool { return s.ID == id })
	}
	switch r.Mode {
	case ByChair:
		if c := r.seat(r.Chair); c == nil || !c.Active {
			return Floor{Why: "The chair is empty."}, false
		}
		return Floor{Choose: true, Why: "The chair decides who speaks."}, true
	case ByHost:
		return Floor{Choose: true, Why: "The host decides who speaks."}, true
	}
	if last != nil && last.Asks != 0 && last.Asks != last.Seat && able(last.Asks) {
		return Floor{Seat: last.Asks, Why: "Was asked by " + r.name(last.Seat)}, true
	}
	switch r.Mode {
	case ByRules:
		for i, u := range r.Rules {
			if !able(u.Then) || last != nil && u.Then == last.Seat && len(free) > 1 {
				continue
			}
			if why := r.match(u, last); why != "" {
				return Floor{Seat: u.Then, Why: fmt.Sprintf("Rule %d: %s", i+1, why)}, true
			}
		}
	case ByHands:
		if h, ok := r.hand(free, last); ok {
			return h, true
		}
		return Floor{Why: "Nobody raises a hand."}, false
	}
	return r.inTurn(free), true
}

func (r *Room) name(id int64) string {
	if s := r.seat(id); s != nil {
		return s.Name
	}
	return "somebody"
}

func (r *Room) inTurn(free []Seat) Floor {
	at := -1
	for i := len(r.Turns) - 1; i >= 0 && at < 0; i-- {
		if t := r.Turns[i]; !t.Note {
			at = slices.IndexFunc(r.Seats, func(s Seat) bool { return s.ID == t.Seat })
			break
		}
	}
	for k := 1; k <= len(r.Seats); k++ {
		s := r.Seats[(at+k)%len(r.Seats)]
		for _, f := range free {
			if f.ID == s.ID {
				return Floor{Seat: s.ID, Why: "Next in the round"}
			}
		}
	}
	return Floor{Seat: free[0].ID, Why: "Next in the round"}
}

func (r *Room) match(u Rule, last *Turn) string {
	if last == nil {
		if u.When == "start" {
			return "opens the meeting"
		}
		return ""
	}
	switch u.When {
	case "words":
		for _, w := range split(u.Value) {
			if hasWords(last.Body, w) {
				return "“" + w + "” was said"
			}
		}
	case "speaker":
		if u.Seat == last.Seat {
			return "speaks after " + r.name(last.Seat)
		}
	case "question":
		if strings.ContainsAny(last.Body, "?？؟") {
			return "a question was asked"
		}
	case "objection":
		if last.Objects {
			return "there was an objection"
		}
	case "every":
		n, said := int64(0), int64(0)
		_, _ = fmt.Sscan(u.Value, &n)
		for _, t := range r.Turns {
			if !t.Note && !t.Pass {
				said++
			}
		}
		if n > 1 && said%n == 0 {
			return fmt.Sprintf("speaks after every %d turns", n)
		}
	}
	return ""
}

// hand picks the raised hand with the strongest reason. Equal reasons go to whoever has been silent the longest.
func (r *Room) hand(free []Seat, last *Turn) (Floor, bool) {
	best, reason, silent := 0, Floor{}, int64(0)
	for _, s := range free {
		if last != nil && s.ID == last.Seat {
			continue
		}
		rank, why := 0, ""
		for _, h := range r.Hands {
			if h.Seat == s.ID {
				rank, why = 4, "Raised a hand"
				if h.Reason != "" {
					why += ": " + h.Reason
				}
			}
		}
		if last == nil && rank == 0 && !s.Person {
			rank, why = 1, "Opens the meeting"
		}
		if last != nil && rank < 5 {
			for _, p := range r.Points {
				if p.Turn != last.N || p.Kind != Objection {
					continue
				}
				for _, q := range r.Points {
					if q.N == p.Against && q.Seat == s.ID {
						rank, why = 5, fmt.Sprintf("There is an objection to point #%d", q.N)
					}
				}
			}
		}
		if last != nil && rank < 3 && hasWords(last.Body, s.Name) {
			rank, why = 3, "Was named by "+r.name(last.Seat)
		}
		if last != nil && rank < 2 && !s.Person {
			for _, w := range s.Topics {
				if hasWords(last.Body, w) {
					rank, why = 2, "“"+w+"” is a subject of theirs"
					break
				}
			}
		}
		if rank < 1 && last != nil && !s.Person && r.said(s.ID) == 0 {
			rank, why = 1, "Has not spoken yet"
		}
		if rank == 0 {
			continue
		}
		if q := r.said(s.ID); rank > best || rank == best && q < silent {
			best, silent, reason = rank, q, Floor{Seat: s.ID, Why: why}
		}
	}
	if best == 0 && last == nil {
		return r.inTurn(free), true
	}
	return reason, best > 0
}

// Proposal is the last open proposal on the board.
func (r *Room) Proposal() *Point {
	for i := len(r.Points) - 1; i >= 0; i-- {
		if p := &r.Points[i]; p.Kind == Proposal && p.Open {
			return p
		}
	}
	return nil
}

// Stands says who agrees with the proposal on the table: 1 yes, -1 no, 0 has not said. Whoever makes a proposal agrees with it.
func (r *Room) Stands() map[int64]int {
	m, p := map[int64]int{}, r.Proposal()
	if p == nil {
		return m
	}
	m[p.Seat] = 1
	for _, t := range r.Turns {
		if t.N > p.Turn && !t.Note && t.Stance != 0 {
			m[t.Seat] = t.Stance
		}
	}
	return m
}

// Stop applies the stop rules that depend on what was said.
func (r *Room) Stop() (End, bool) {
	last, said := r.lastSaid(), int64(0)
	for _, t := range r.Turns {
		if !t.Note && !t.Pass {
			said++
		}
	}
	if r.Agreement {
		need, open, gone := 0, 0, ""
		st := r.Stands()
		for _, s := range r.Seats {
			if !s.MustAgree {
				continue
			}
			need++
			if !s.Active {
				gone = s.Name
			}
			if st[s.ID] != 1 {
				open++
			}
		}
		if gone != "" {
			return End{"blocked", gone + " has to agree and is no longer here. Name somebody else, or end the meeting yourself.", false}, true
		}
		if need > 0 && open == 0 && r.Proposal() != nil {
			return End{"agreement", fmt.Sprintf("Everybody who has to agree supports point #%d.", r.Proposal().N), true}, true
		}
	}
	if last != nil && r.Phrase != "" && (r.PhraseSeat == 0 || r.PhraseSeat == last.Seat) && hasWords(last.Body, r.Phrase) {
		return End{"phrase", r.name(last.Seat) + " said “" + r.Phrase + "”.", true}, true
	}
	if len(r.active()) == 0 {
		return End{"empty", "Nobody is left at the table.", false}, true
	}
	if len(r.free()) == 0 {
		return End{"quiet", "Nobody has anything to add.", false}, true
	}
	if r.Circles {
		if why := r.circling(); why != "" {
			return End{"circles", why, false}, true
		}
	}
	if r.MaxTurns > 0 && said >= r.MaxTurns {
		return End{"turns", fmt.Sprintf("The limit of %d turns is reached.", r.MaxTurns), false}, true
	}
	return End{}, false
}

func (r *Room) active() []Seat {
	out := []Seat{}
	for _, s := range r.Seats {
		if s.Active {
			out = append(out, s)
		}
	}
	return out
}

func split(s string) []string {
	out := []string{}
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// Words splits a list that people typed with commas.
func Words(s string) []string { return split(s) }
