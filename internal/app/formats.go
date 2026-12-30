package app

import (
	"encoding/json"
	"fmt"

	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

// Format is a meeting without its content: the seats, the rules, and how it ends.
type Format struct {
	Key, Name, About     string
	Question, Background string
	Mode                 string
	Chair                int // number of the seat, counted from 1
	MaxTurns             int64
	Phrase               string
	PhraseSeat           int
	Agreement, Circles   bool
	Seats                []FormatSeat
	Rules                []FormatRule
}

// FormatSeat is a place at the table.
type FormatSeat struct {
	Name, Title, Job, Kind, Topics string
	MustAgree                      bool
}

// FormatRule names seats by their number.
type FormatRule struct {
	When, Value string
	Seat, Then  int
}

func formatOf(r Row) Format { f := Format{}; _ = json.Unmarshal([]byte(r.S("body")), &f); return f }

func (a *act) format() (string, error) {
	f := Format{Question: a.m.S("question"), Background: a.m.S("background"), Mode: a.m.S("mode"), MaxTurns: a.m.I("max_turns"), Phrase: a.m.S("phrase"), Agreement: a.m.B("agreement"), Circles: a.m.B("circles")}
	ss, err := a.All("SELECT * FROM seats WHERE meeting_id=? AND status='active' ORDER BY pos,id", a.m.I("id"))
	if err != nil {
		return "", err
	}
	at := map[int64]int{}
	for i, s := range ss {
		at[s.I("id")] = i + 1
		name := s.S("name")
		if s.S("kind") == person { // a format is about roles, not about colleagues
			name = orText(s.S("title"), fmt.Sprintf("Person %d", i+1))
		}
		f.Seats = append(f.Seats, FormatSeat{name, s.S("title"), s.S("job"), s.S("kind"), s.S("topics"), s.B("must_agree")})
	}
	f.Chair, f.PhraseSeat = at[a.m.I("chair_seat")], at[a.m.I("phrase_seat")]
	us, err := a.All("SELECT * FROM rules WHERE meeting_id=? ORDER BY pos,id", a.m.I("id"))
	if err != nil {
		return "", err
	}
	for _, u := range us {
		if at[u.I("then_seat")] > 0 {
			f.Rules = append(f.Rules, FormatRule{u.S("when_kind"), u.S("value"), at[u.I("seat_id")], at[u.I("then_seat")]})
		}
	}
	b, err := json.Marshal(f)
	return string(b), err
}

// create prepares a meeting from a format.
func (s *service) create(c *ctx, in Row) (int64, error) {
	if in.S("title") == "" || in.S("question") == "" {
		return 0, userErr("A meeting needs a name and a question.")
	}
	f, ok := Format{}, false
	for _, b := range builtin {
		if b.Key == in.S("format") {
			f, ok = b, true
		}
	}
	if id := int64(0); !ok {
		_, _ = fmt.Sscanf(in.S("format"), "own-%d", &id)
		r, err := s.a.Record("formats", c.WSID(), id)
		if err != nil {
			return 0, userErr("Choose a format from the list.")
		}
		f = formatOf(r)
	}
	if err := s.a.Spend(c.WSID(), "meetings", 1); err != nil {
		return 0, err
	}
	id, err := s.build(c.WSID(), c.UID(), c.User.S("name"), in, f)
	if err != nil {
		s.a.Meter(c.WSID(), "meetings", -1)
	}
	return id, err
}

func (s *service) build(ws, uid int64, host string, in Row, f Format) (int64, error) {
	t, err := s.a.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = t.Rollback() }()
	x := &act{store: store{t}, s: s, uid: uid}
	yes := map[bool]int{true: 1}
	id, err := x.Insert("meetings", Row{"workspace_id": ws, "user_id": uid, "title": in.S("title"), "question": in.S("question"), "background": orText(in.S("background"), f.Background), "private": in.I("private"), "mode": f.Mode, "max_turns": max(2, f.MaxTurns), "phrase": f.Phrase, "agreement": yes[f.Agreement], "circles": yes[f.Circles], "created_at": s.now()})
	if err != nil {
		return 0, err
	}
	ids, sat := []int64{0}, false
	for i, p := range f.Seats {
		who, name := int64(0), p.Name
		if p.Kind == person && !sat { // the host takes the first seat for a person
			who, sat = uid, true
			if n := line(host, 60); n != "" {
				name = n
				for _, o := range f.Seats {
					if room.Same(o.Name, n) {
						name = p.Name
					}
				}
			}
		}
		n, err := x.Insert("seats", Row{"meeting_id": id, "pos": i, "name": name, "title": p.Title, "job": p.Job, "kind": p.Kind, "user_id": who, "topics": p.Topics, "must_agree": yes[p.MustAgree], "color": i % 8})
		if err != nil {
			return 0, err
		}
		ids = append(ids, n)
	}
	seat := func(n int) int64 {
		if n > 0 && n < len(ids) {
			return ids[n]
		}
		return 0
	}
	for i, r := range f.Rules {
		if _, err := x.Insert("rules", Row{"meeting_id": id, "pos": i, "when_kind": r.When, "value": r.Value, "seat_id": seat(r.Seat), "then_seat": seat(r.Then)}); err != nil {
			return 0, err
		}
	}
	if err := x.Run("UPDATE meetings SET root_id=id,chair_seat=?,phrase_seat=? WHERE id=?", seat(f.Chair), seat(f.PhraseSeat), id); err != nil {
		return 0, err
	}
	return id, t.Commit()
}

var builtin = []Format{
	{Key: "decide", Name: "Decide between offers", About: "Compare two or more offers and end with one that everybody who has to agree can live with.", Question: "Which offer do we take?", Mode: room.ByHands, MaxTurns: 40, Agreement: true, Circles: true, Seats: []FormatSeat{
		{"Decider", "Decision", "Knows what we need and has to live with the result.", person, "", true},
		{"Buyer", "Purchasing", "Compare the full price over the whole time of use, with every extra. Show the calculation.", model, "price, cost, costs, euros, dollars, discount, payment", true},
		{"User", "Daily use", "Speak for those who work with it every day. Ask what happens when something breaks.", model, "use, service, repair, training, delivery", false},
		{"Doubter", "Counter-arguments", "Look for what speaks against the offer that is ahead, and name one fact that would change the decision.", model, "agree, proposal, best, clear", false}}},
	{Key: "review", Name: "Review a text from several sides", About: "Each reader looks for one kind of problem, by rule and in a fixed order. The author answers objections.", Question: "Is this text ready to go out?", Mode: room.ByRules, MaxTurns: 30, Phrase: "ready to go out", PhraseSeat: 1, Circles: true, Seats: []FormatSeat{
		{"Author", "Author", "Explains, corrects and has the last word.", person, "", false},
		{"Facts", "Checks facts", "Mark every statement that needs a source, and say which one is missing.", model, "", false},
		{"Newcomer", "Reads it for the first time", "Say where you had to read twice, and what you expected to find and did not.", model, "", false},
		{"Editor", "Language", "Suggest shorter sentences. Change words, never the meaning.", model, "", false}},
		Rules: []FormatRule{{"start", "", 0, 1}, {"objection", "", 0, 1}, {"question", "", 0, 1}, {"speaker", "", 1, 2}, {"speaker", "", 2, 3}, {"speaker", "", 3, 4}, {"speaker", "", 4, 1}}},
	{Key: "plan", Name: "Plan an event", About: "Everybody speaks in turn about a part of the plan and collects tasks with names and dates.", Question: "What has to be done by whom so that the day works?", Mode: room.InTurn, MaxTurns: 36, Circles: true, Seats: []FormatSeat{
		{"Organiser", "Organisation", "Holds the plan together and gives out the tasks.", person, "", false},
		{"Place", "Room and technology", "Think of the room, chairs, power, sound and the way there, also with a wheelchair.", model, "", false},
		{"Guests", "Guests", "Speak for a guest who does not know anybody. What does this person need to know, eat and find?", model, "", false},
		{"Purse", "Money", "Keep a list of all costs and calculate the sum with every change.", model, "", false}}},
	{Key: "incident", Name: "Find the cause of an incident", About: "The chair calls on whoever can test the present explanation. Claims need evidence.", Question: "What was the cause, and what keeps it from happening again?", Mode: room.ByChair, Chair: 1, MaxTurns: 50, Phrase: "cause is found", PhraseSeat: 1, Circles: true, Seats: []FormatSeat{
		{"Chair", "Chair", "Keeps apart what is known and what is assumed. Decides who speaks.", person, "", false},
		{"Witness", "Timeline", "Put what happened in order of time. Name the gaps.", model, "", false},
		{"Tester", "Other explanations", "For each explanation, name one observation that would prove it wrong.", model, "", false},
		{"Builder", "Prevention", "Propose the smallest change that would have stopped it. Nobody is to blame.", model, "", false}}},
}
