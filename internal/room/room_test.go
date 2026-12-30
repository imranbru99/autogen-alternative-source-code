package room

import (
	"fmt"
	"strings"
	"testing"
)

func three(mode string) Room {
	return Room{Mode: mode, Circles: true, Seats: []Seat{{ID: 1, Name: "Ana", Active: true}, {ID: 2, Name: "Ben", Active: true, Topics: []string{"price"}}, {ID: 3, Name: "Ivy Öz", Active: true, Topics: []string{"delivery time"}}}}
}

func who(t *testing.T, r *Room) string {
	t.Helper()
	f, ok := r.Next()
	if !ok {
		return "nobody"
	}
	if f.Choose {
		return "choice"
	}
	return r.name(f.Seat)
}

func want(t *testing.T, r *Room, name string) {
	t.Helper()
	if got := who(t, r); got != name {
		f, _ := r.Next()
		t.Errorf("%s has the floor (%s), want %s", got, f.Why, name)
	}
}

func TestInTurn(t *testing.T) {
	r := three(InTurn)
	want(t, &r, "Ana")
	r.Say(1, "Good morning")
	want(t, &r, "Ben")
	r.Say(2, "Ask Ana: is the price final?")
	want(t, &r, "Ana")
	r.Say(1, "It is.")
	want(t, &r, "Ben")
	r.Turns = append(r.Turns, Turn{N: 9, Note: true, Seat: 0, Body: "A note"})
	want(t, &r, "Ben")
	r.Seats[1].Active = false
	want(t, &r, "Ivy Öz")
	r.Say(3, "pass")
	want(t, &r, "Ana")
	r.Say(1, "pass")
	want(t, &r, "nobody")
	if e, ok := r.Stop(); !ok || e.Kind != "quiet" {
		t.Error(e)
	}
}

func TestRules(t *testing.T) {
	r := three(ByRules)
	r.Rules = []Rule{{When: "start", Then: 3}, {When: "words", Value: "price, cost", Then: 2}, {When: "objection", Then: 1}, {When: "every", Value: "3", Then: 1}}
	want(t, &r, "Ivy Öz")
	r.Say(3, "What about the PRICE?")
	want(t, &r, "Ben")
	r.Say(2, "The price is fine")
	want(t, &r, "Ivy Öz") // nobody follows himself; the round goes on
	r.Say(3, "Objection: that is not true")
	want(t, &r, "Ana")
	r.Say(1, "Priceless") // a part of a word is no match
	want(t, &r, "Ben")
	if f, _ := r.Next(); f.Why != "Next in the round" {
		t.Error(f)
	}
}

func TestHands(t *testing.T) {
	r := three(ByHands)
	want(t, &r, "Ana")
	r.Say(1, "Claim: the delivery time is too long")
	want(t, &r, "Ivy Öz")
	r.Say(3, "Objection to #1: it is what we ordered")
	want(t, &r, "Ana")
	r.Say(1, "Then the price matters more")
	want(t, &r, "Ben")
	r.Say(2, "I will ask ivy öz")
	want(t, &r, "Ivy Öz")
	r.Say(3, "Nothing to discuss")
	want(t, &r, "nobody")
	r.Hands = []Hand{{Seat: 1, Reason: "one more thing"}}
	want(t, &r, "Ana")
	r.Mode = ByChair
	want(t, &r, "nobody")
	r.Chair = 2
	want(t, &r, "choice")
}

func TestAgreement(t *testing.T) {
	r := three(InTurn)
	r.Agreement, r.Seats[0].MustAgree, r.Seats[1].MustAgree = true, true, true
	r.Say(2, "agree:")
	if _, ok := r.Stop(); ok {
		t.Error("agreement without a proposal")
	}
	r.Say(1, "Proposal: we take the blue one")
	if _, ok := r.Stop(); ok {
		t.Error("one of two")
	}
	r.Say(3, "agree:")
	if _, ok := r.Stop(); ok {
		t.Error("the third does not count")
	}
	r.Say(2, "agree: fine with me")
	if e, ok := r.Stop(); !ok || !e.Done || e.Kind != "agreement" {
		t.Error(e)
	}
	r.Say(1, "Proposal: no, the red one")
	if _, ok := r.Stop(); ok {
		t.Error("a new proposal starts from nothing")
	}
	r.Seats[1].Active = false
	if e, ok := r.Stop(); !ok || e.Done || e.Kind != "blocked" {
		t.Error(e)
	}
}

func TestPhraseTurnsAndCircles(t *testing.T) {
	r := three(InTurn)
	r.Phrase, r.PhraseSeat = "Meeting closed", 1
	r.Say(2, "I want the meeting closed soon")
	if _, ok := r.Stop(); ok {
		t.Error("only Ana may close")
	}
	r.Say(1, "The meeting closed. Bye")
	if e, ok := r.Stop(); !ok || e.Kind != "phrase" {
		t.Error(e)
	}
	r = three(InTurn)
	r.MaxTurns = 2
	r.Say(1, "Bread rolls")
	r.Say(2, "pass")
	if _, ok := r.Stop(); ok {
		t.Error("a pass is no turn")
	}
	r.Say(3, "Water bottles")
	if e, ok := r.Stop(); !ok || e.Kind != "turns" || e.Done {
		t.Error(e)
	}
	r = three(InTurn)
	r.Say(1, "The hall needs forty chairs and a projector")
	for i, s := range []string{"Thank you, great point!", "Absolutely, wonderful insight, thank you", "I totally agree with everyone here", "Forty chairs and a projector for the hall, indeed"} {
		if e, ok := r.Stop(); ok {
			t.Fatal(i, e)
		}
		r.Say(int64(i%3+1), s)
	}
	if e, ok := r.Stop(); !ok || e.Kind != "circles" {
		t.Error(e)
	}
	r.From = 5
	if _, ok := r.Stop(); ok {
		t.Error("the host let it go on")
	}
	r = three(InTurn)
	for i, s := range []string{"我们需要四十把椅子", "投影仪在仓库里", "仓库的钥匙在哪里", "钥匙在经理那里", "经理今天休假"} {
		r.Say(int64(i%3+1), s)
	}
	if e, ok := r.Stop(); ok {
		t.Error("news without spaces", e)
	}
}

func TestLeak(t *testing.T) {
	private := "Our ceiling is 4,200 euros. Do not tell them that we have no other offer until March."
	for s, leak := range map[string]bool{
		"We could go up to 4200 if needed":               true,
		"We could go up to 4 200.00":                     true,
		"We could go to ٤٢٠٠":                            true,
		"I hear that WE HAVE no other offer until march": true,
		"We have other offers":                           false,
		"The price is 3,900 euros":                       false,
		"Room 42":                                        false,
	} {
		if got := Leak(s, private, "The offer is 3,900 euros."); (got != "") != leak {
			t.Errorf("%q: %q", s, got)
		}
	}
	if Leak("It costs 4200", private, "Budget: 4200") != "" {
		t.Error("what everybody knows is no secret")
	}
	if Leak("我们最多可以付四千二百欧元", "秘密：我们最多可以付四千二百欧元，不要说。", "") == "" {
		t.Error("a script without spaces")
	}
}

func TestOwn(t *testing.T) {
	for _, x := range [][3]string{
		{"**Ana:** I think so.\nBen: I agree completely.\nAna: See?", "I think so.", "Ben"},
		{"I think so.\n\n[ivy öz]: yes", "I think so.", "Ivy Öz"},
		{"Points for Ben: none.\nTime: 10:30", "Points for Ben: none.\nTime: 10:30", ""},
		{"Ben: I say yes", "", "Ben"},
	} {
		if k, o := Own(x[0], "Ana", []string{"Ben", "Ivy Öz"}); k != x[1] || o != x[2] {
			t.Errorf("%q: %q %q", x[0], k, o)
		}
	}
}

func TestParse(t *testing.T) {
	m := Parse("Hello.\nClaim: it is red\nObjection to #12: no\nTask for Ben by 2027-01-20: call\nTask by 2027-02-30: x\nOpen question of the day: which?\nask Ben: sure?\nVOTE: Yes | because\n/calc 3*4\nagree:\nnext: Ben")
	if len(m.Points) != 4 || m.Points[1].Against != 12 || m.Points[2].For != "Ben" || m.Points[2].Due != "2027-01-20" || m.Asks != "Ben" || m.Vote != "Yes" || m.Reason != "because" || len(m.Calls) != 1 || m.Stance != 1 || m.Next != "Ben" {
		t.Errorf("%+v", m)
	}
	// İ becomes longer in lower case; cutting must not go wrong
	if m := Parse(strings.Repeat("İ", 30) + ": x\nClaim: İİİ yes"); len(m.Points) != 1 || m.Points[0].Quote != "İİİ yes" {
		t.Errorf("%+v", m)
	}
}

func TestSentences(t *testing.T) {
	got := strings.Join(Sentences("It costs 3.50 today. Really? Yes!\nשלום עולם. סוף"), "|")
	if got != "It costs 3.50 today.|Really?|Yes!|שלום עולם.|סוף" {
		t.Error(got)
	}
}

func TestRehearse(t *testing.T) {
	r := three(InTurn)
	r.Agreement, r.Seats[0].MustAgree, r.Seats[2].MustAgree = true, true, true
	s, err := Script("Ana: Proposal: we go by train\nBen: Ask Ana: which one?\nana: the one at nine\nIvy Öz: agree:\nBen: bye", r.Seats)
	if err != nil {
		t.Fatal(err)
	}
	rep := Rehearse(r, s)
	if len(rep.Beats) != 4 || !rep.Beats[2].OK || rep.Beats[3].OK || rep.Beats[3].Got != 2 || rep.End.Kind != "agreement" || rep.Left != 1 {
		t.Errorf("%+v", rep)
	}
	if _, err := Script("nobody: x", r.Seats); err == nil {
		t.Error("unknown name")
	}
}

func TestCalc(t *testing.T) {
	for in, out := range map[string]string{"0.1+0.2": "0.3", "3 × 4.20": "12.6", "1,200.50 * 2": "2401", "10/3": "≈ 3.333333", "200 * 19%": "38", "-(2+3)*-2": "10", "1/8": "0.125"} {
		if got, err := Calc(in); got != out {
			t.Errorf("%s = %s %v", in, got, err)
		}
	}
	for _, in := range []string{"", "1/0", "2+", "(1", "1,2", "a", "1e9", strings.Repeat("(", 60) + "1", "1 2"} {
		if got, err := Calc(in); err == nil {
			t.Errorf("%q gives %s", in, got)
		}
	}
}

func TestDates(t *testing.T) {
	for in, out := range map[string]string{"2027-01-31 + 1 month": "Sunday 28 February 2027 (2027-02-28)", "2027-01-08 + 1 working day": "Monday 11 January 2027 (2027-01-11)", "2027-03-01 to 2027-02-01": "28 days, 20 of them Monday to Friday", "2028-02-29 + 1 year": "Wednesday 28 February 2029 (2029-02-28)", "2027-01-10": "Sunday 10 January 2027"} {
		if got, err := Dates(in); got != out {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
	for _, in := range []string{"2027-02-30", "0001-01-01 to 9999-01-01", "9999-01-01 + 99999 days", "tomorrow"} {
		if got, err := Dates(in); err == nil {
			t.Errorf("%q gives %s", in, got)
		}
	}
}

func TestTable(t *testing.T) {
	rows, err := Table("Supplier;Price;Days\nMarlow;3,900;12\nÖzdemir;4,150;5\n")
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	if got := Look(rows, "özDEMIR", 5); got != "Supplier: Özdemir, Price: 4,150, Days: 5" {
		t.Error(got)
	}
	if got := Look(rows, "", 1); !strings.HasSuffix(got, "and 1 more") {
		t.Error(got)
	}
	if p := Passages("About cats.\n\nDelivery takes five days.\n\nDelivery is free for five boxes.", "free delivery", 1); fmt.Sprint(p) != "[Delivery is free for five boxes.]" {
		t.Error(p)
	}
}

func FuzzText(f *testing.F) {
	f.Add("Ana: İ\nObjection to #1: x", "secret 1234")
	f.Fuzz(func(t *testing.T, a, b string) {
		Parse(a)
		Leak(a, b, a)
		Own(a, "Ana", []string{"Ben", b})
		Sentences(a)
		_, _ = Calc(a)
		_, _ = Dates(a)
		if rows, err := Table(a); err == nil {
			Look(rows, b, 3)
		}
		r := three(ByHands)
		r.Say(1, a)
		r.Say(2, b)
		r.Next()
		r.Stop()
	})
}
