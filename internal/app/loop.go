package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/imranbru99/autogen-alternative-source-code/internal/agent"
	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

const (
	workers  = 3
	mostStep = 3 // requests for one turn, if the participant looks something up
)

func (s *service) start() {
	s.a.Every(s.bg, time.Minute, s.tick)
	for range workers {
		go s.work()
	}
	go s.read()
}

// work sends requests for as long as there are any.
func (s *service) work() {
	t := time.NewTicker(s.every)
	defer t.Stop()
	for s.bg.Err() == nil {
		if s.one() {
			continue
		}
		select {
		case <-s.bg.Done():
		case <-t.C:
		case <-s.wake:
		}
	}
}

// read continues meetings whose next participants have written lines, when one change could not play them all.
func (s *service) read() {
	t := time.NewTicker(s.every)
	defer t.Stop()
	for s.bg.Err() == nil {
		s.lines()
		select {
		case <-s.bg.Done():
		case <-t.C:
		}
	}
}

func (s *service) lines() {
	ms, _ := s.a.DB.All("SELECT m.id FROM meetings m LEFT JOIN seats s ON s.id=m.floor_seat WHERE m.status='running' AND (s.kind='lines' OR m.floor_seat=0 AND m.floor_why='') AND NOT EXISTS(SELECT 1 FROM votes v WHERE v.meeting_id=m.id AND v.status='open') LIMIT 50")
	for _, m := range ms {
		_ = s.own(m.I("id"), func(*act) error { return nil })
	}
}

// askModel puts a request on the list for the participant who has the floor, once.
func (a *act) askModel(s Row) error {
	if a.m.I("floor_job") > 0 {
		return nil
	}
	if !a.s.model(a.m.I("workspace_id")).Ready() {
		return a.pause("model", s.S("name")+" is played by a language model, and none is connected. A manager can connect one under Settings. Until then, give the seat to a person or to written lines, or skip it.")
	}
	kind := "speak"
	if a.m.B("floor_choose") {
		kind = "choose"
	}
	id, err := a.queue(kind, s.I("id"), 0, 0, 1, "")
	if err != nil {
		return err
	}
	return a.set(Row{"floor_job": id})
}

func (a *act) queue(kind string, seat, side, vote int64, step int, found string) (int64, error) {
	return a.Insert("jobs", Row{"workspace_id": a.m.I("workspace_id"), "meeting_id": a.m.I("id"), "side_id": side, "vote_id": vote, "seat_id": seat, "kind": kind, "step": step, "found": found, "created_at": a.s.now()})
}

const spent = "SELECT COALESCE(SUM(cost),0) FROM jobs WHERE paid=1 AND "

func (s *service) month() int64 {
	t := time.Unix(s.now(), 0).UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).Unix()
}

// afford reserves the largest price a request can have. Money that is out counts as spent, so several meetings at the
// same time cannot pass a ceiling together.
func (a *act) afford(j Row, name string, size int) (int64, string) {
	p, _ := a.One("SELECT per_million FROM prices WHERE workspace_id=? AND model=?", a.m.I("workspace_id"), name)
	purse := a.Int("SELECT month_max FROM purses WHERE workspace_id=?", a.m.I("workspace_id"))
	seat, _ := a.seat(j.I("seat_id"))
	limits := []struct {
		max  int64
		used int64
		say  string
	}{
		{seat.I("max_cost"), a.Int(spent+"seat_id=?", seat.I("id")), "the ceiling of " + seat.S("name")},
		{a.m.I("max_cost"), a.Int(spent+"meeting_id=?", a.m.I("id")), "the ceiling of this meeting"},
		{purse, a.Int(spent+"workspace_id=? AND created_at>=?", a.m.I("workspace_id"), a.s.month()), "the monthly ceiling of the workspace"},
	}
	most := price(int64(size/2+answerTokens), p.I("per_million"))
	for _, l := range limits {
		if l.max <= 0 {
			continue
		}
		if p == nil {
			return 0, "There is a ceiling, but the price of the model “" + name + "” is unknown. A manager can enter it under Costs."
		}
		if l.used+most > l.max {
			return 0, fmt.Sprintf("The next request could cost up to %s and pass %s. %s of %s are used.", dollars(most), l.say, dollars(l.used), dollars(l.max))
		}
	}
	return most, ""
}

// price is in millionths of a dollar, rounded up.
func price(tokens, perMillion int64) int64 {
	if tokens <= 0 || perMillion <= 0 {
		return 0
	}
	return int64(math.Ceil(float64(tokens) * float64(perMillion) / 1e6))
}

func dollars(micro int64) string {
	if micro > 0 && micro < 10000 {
		return fmt.Sprintf("$%.4f", float64(micro)/1e6)
	}
	return fmt.Sprintf("$%.2f", float64(micro)/1e6)
}

// one sends the oldest request. It reports whether there was one.
func (s *service) one() bool {
	j, err := s.a.DB.One("SELECT * FROM jobs WHERE status='waiting' ORDER BY id LIMIT 1")
	if err != nil || j == nil {
		return false
	}
	ws, id := j.I("workspace_id"), j.I("id")
	m := s.model(ws)
	if !m.Ready() {
		return s.refuse(j, "model", "No language model is connected. A manager can connect one under Settings.") == nil
	}
	if err := s.a.Spend(ws, "requests", 1); err != nil {
		if !errors.As(err, new(platform.UserError)) {
			return false
		}
		return s.refuse(j, "plan", err.Error()) == nil
	}
	won, msgs := false, []agent.Message(nil)
	err = s.own(j.I("meeting_id"), func(a *act) error {
		// everything that can forbid the request is checked in the moment in which it is counted
		n, err := a.Changed("UPDATE jobs SET status='running',paid=1,model=?,started_at=? WHERE id=? AND status='waiting'", m.Name, s.now(), id)
		if err != nil || n == 0 {
			return err
		}
		if why := a.wanted(j); why != "" {
			return a.Run("UPDATE jobs SET status='withdrawn',paid=0,say=?,ended_at=? WHERE id=?", why, s.now(), id)
		}
		if msgs, err = a.material(j); err != nil {
			return err
		}
		size := 0
		for _, x := range msgs {
			size += len(x.Content)
		}
		most, why := a.afford(j, m.Name, size)
		if why != "" {
			if err := a.Run("UPDATE jobs SET status='withdrawn',paid=0,say=?,ended_at=? WHERE id=?", why, s.now(), id); err != nil {
				return err
			}
			return a.stuck(j, "money", why)
		}
		won = true
		return a.Run("UPDATE jobs SET cost=? WHERE id=?", most, id)
	})
	if err != nil || !won {
		s.a.Meter(ws, "requests", -1)
		if err != nil {
			slog.Error("request not started", "job", id, "err", err)
		}
		return err == nil
	}
	c, cancel := context.WithTimeout(context.WithoutCancel(s.bg), 4*time.Minute)
	defer cancel()
	msg, tokens, err := m.Chat(c, msgs, nil)
	if s.bg.Err() != nil && err != nil {
		return false // the server is being stopped; the request stays marked as sent
	}
	size := 0
	for _, x := range msgs {
		size += len(x.Content)
	}
	if tokens <= 0 {
		tokens = int64((size + len(msg.Content)) / 3)
	}
	if err := s.finish(j, msg.Content, tokens, err); err != nil {
		slog.Error("answer not stored", "job", id, "err", err)
	}
	return true
}

// wanted says why a request is no longer needed.
func (a *act) wanted(j Row) string {
	switch j.S("kind") {
	case "side":
		if a.Int("SELECT COUNT(*) FROM sides WHERE id=? AND status='open'", j.I("side_id")) == 0 {
			return "The side talk was closed."
		}
		return ""
	case "vote":
		if a.m.S("status") != running || a.Int("SELECT COUNT(*) FROM votes WHERE id=? AND status='open'", j.I("vote_id")) == 0 {
			return "The vote was closed or the meeting paused."
		}
		return ""
	}
	if a.m.S("status") != running || a.m.I("floor_job") != j.I("id") {
		return "The floor had passed on before this request was sent."
	}
	return ""
}

// stuck handles a request that brought no usable answer: the meeting waits for the host. A side talk just goes on.
func (a *act) stuck(j Row, kind, why string) error {
	if j.S("kind") == "side" {
		return nil
	}
	if a.m.I("floor_job") == j.I("id") {
		if err := a.set(Row{"floor_job": 0}); err != nil {
			return err
		}
	} else if j.S("kind") != "vote" {
		return nil
	}
	if a.m.S("status") == running {
		return a.pause(kind, why)
	}
	return nil
}

// refuse takes back a request that was never sent.
func (s *service) refuse(j Row, kind, why string) error {
	return s.own(j.I("meeting_id"), func(a *act) error {
		n, err := a.Changed("UPDATE jobs SET status='withdrawn',say=?,ended_at=? WHERE id=? AND status='waiting'", why, s.now(), j.I("id"))
		if err != nil || n == 0 {
			return err
		}
		return a.stuck(j, kind, why)
	})
}

// finish stores an answer. The answer is only a text of its own participant: who speaks next, what is allowed and what
// is counted never come from it.
func (s *service) finish(j Row, raw string, tokens int64, failed error) error {
	back := false
	err := s.own(j.I("meeting_id"), func(a *act) error {
		cur, err := a.One("SELECT * FROM jobs WHERE id=?", j.I("id"))
		if err != nil || cur.S("status") != "running" {
			return err
		}
		seat, err := a.seat(j.I("seat_id"))
		if err != nil {
			return err
		}
		end := func(status, say string) error {
			return a.Run("UPDATE jobs SET status=?,say=?,ended_at=? WHERE id=?", status, clean(say, 1000), s.now(), j.I("id"))
		}
		if failed != nil {
			var f *agent.Failure
			say := "The model service did not answer. It is not known whether the request was charged, so it stays counted."
			if errors.As(failed, &f) && f.Status > 0 {
				say = fmt.Sprintf("The model service refused the request (status %d). It was not counted.", f.Status)
				back = true
				if err := a.Run("UPDATE jobs SET paid=0,cost=0 WHERE id=?", j.I("id")); err != nil {
					return err
				}
			}
			if err := end("failed", say); err != nil {
				return err
			}
			return a.stuck(j, "failed", say)
		}
		per := a.Int("SELECT per_million FROM prices WHERE workspace_id=? AND model=?", a.m.I("workspace_id"), cur.S("model"))
		if err := a.Run("UPDATE jobs SET tokens=?,cost=? WHERE id=?", tokens, price(tokens, per), j.I("id")); err != nil {
			return err
		}
		body, cut, err := a.itsOwn(seat, raw)
		if err != nil {
			return err
		}
		if err := a.Run("UPDATE jobs SET raw=? WHERE id=?", body, j.I("id")); err != nil {
			return err
		}
		return a.use(cur, seat, body, cut, end)
	})
	if back && err == nil {
		s.a.Meter(j.I("workspace_id"), "requests", -1)
	}
	return err
}

// itsOwn keeps what a participant says in its own name.
func (a *act) itsOwn(seat Row, raw string) (string, string, error) {
	ss, err := a.All("SELECT id,name FROM seats WHERE meeting_id=?", a.m.I("id"))
	if err != nil {
		return "", "", err
	}
	others := []string{}
	for _, s := range ss {
		if s.I("id") != seat.I("id") {
			others = append(others, s.S("name"))
		}
	}
	body, cut := room.Own(clean(raw, longestTurn), seat.S("name"), others)
	return body, cut, nil
}

func (a *act) use(j, seat Row, body, cut string, end func(string, string) error) error {
	done := "Entered."
	if cut != "" {
		done = "It began to speak for " + cut + ". That part was cut off."
	}
	if body == "" {
		say := "The answer of " + seat.S("name") + " was empty."
		if cut != "" {
			say = seat.S("name") + " only spoke for " + cut + ". Nothing of it was entered."
		}
		if err := end("failed", say); err != nil {
			return err
		}
		return a.stuck(j, "failed", say)
	}
	leak, err := a.leaks(seat, body)
	if err != nil {
		return err
	}
	marks := room.Parse(body)
	kind := j.S("kind")
	if kind == "vote" {
		v, err := a.One("SELECT * FROM votes WHERE id=? AND status='open'", j.I("vote_id"))
		if err != nil {
			return err
		}
		if v == nil || seat.S("status") != "active" {
			return end("late", "The vote was closed when the answer came.")
		}
		at, reason := optionOf(v, marks.Vote), clean(marks.Reason, 500)
		if leak != "" {
			reason = ""
		}
		if at == abstain && marks.Vote == "" {
			reason = "The answer named no option."
		}
		if err := a.ballot(v, seat, at, reason); err != nil {
			return err
		}
		return end("done", "Voted.")
	}
	if kind == "side" {
		if leak != "" {
			return end("blocked", "The answer repeated private notes and was not entered.")
		}
		if a.Int("SELECT COUNT(*) FROM sides WHERE id=? AND status='open'", j.I("side_id")) == 0 {
			return end("late", "The side talk was closed when the answer came.")
		}
		found, err := a.lookUp(seat, marks.Calls)
		if err != nil {
			return err
		}
		if _, err := a.add(turn{Seat: seat.I("id"), Side: j.I("side_id"), Job: j.I("id"), Kind: "say", Body: body, Evidence: found}, 0, 0); err != nil {
			return err
		}
		return end("done", done)
	}
	if a.m.I("floor_job") != j.I("id") || a.m.S("status") == ended || seat.S("status") != "active" {
		return end("late", "The floor had passed on when the answer came. It is kept here and was not used.")
	}
	if kind == "choose" {
		ok, err := a.choose(seat, marks.Next, "Called by "+seat.S("name"))
		if err != nil {
			return err
		}
		if !ok {
			say := seat.S("name") + " did not name a participant who can speak."
			if err := end("failed", say); err != nil {
				return err
			}
			return a.stuck(j, "chair", say)
		}
		return end("done", "Chose who speaks.")
	}
	if len(marks.Calls) > 0 && j.I("step") < mostStep && a.m.S("status") == running {
		found, err := a.lookUp(seat, marks.Calls)
		if err != nil {
			return err
		}
		if err := end("done", "Looked something up."); err != nil {
			return err
		}
		id, err := a.queue("speak", seat.I("id"), 0, 0, int(j.I("step"))+1, strings.TrimSpace(j.S("found")+"\n\n"+found))
		if err != nil {
			return err
		}
		return a.set(Row{"floor_job": id})
	}
	if leak != "" {
		if err := end("held", "It repeats something from the private notes: “"+leak+"”."); err != nil {
			return err
		}
		if a.m.S("status") == paused {
			return a.set(Row{"halt_kind": "held", "halt": heldSay(seat)})
		}
		return a.pause("held", heldSay(seat))
	}
	if err := end("done", done); err != nil {
		return err
	}
	return a.say(seat, turn{Body: body, Job: j.I("id"), Evidence: j.S("found")})
}

func heldSay(s Row) string {
	return "An answer of " + s.S("name") + " seems to repeat private notes. The host decides whether it is entered."
}

// leaks compares a text with the private notes of every participant that this one was given, which are only its own.
func (a *act) leaks(seat Row, body string) (string, error) {
	if seat.S("notes") == "" {
		return "", nil
	}
	ts, err := a.All("SELECT body,evidence FROM turns WHERE meeting_id=? AND side_id=0", a.m.I("id"))
	if err != nil {
		return "", err
	}
	open := []string{a.m.S("title"), a.m.S("question"), a.m.S("background"), seat.S("job")}
	for _, t := range ts {
		open = append(open, t.S("body"), t.S("evidence"))
	}
	return room.Leak(body, seat.S("notes"), strings.Join(open, "\n")), nil
}

// recover looks after requests that were out when the server stopped. They may have been charged, so they are never
// sent again by the program.
func (s *service) recover() error {
	js, err := s.a.DB.All("SELECT * FROM jobs WHERE status='running'")
	if err != nil {
		return err
	}
	for _, j := range js {
		if err := s.own(j.I("meeting_id"), func(a *act) error {
			why := "The server stopped while a request was out. It may have been charged. It is not sent again by itself."
			if err := a.Run("UPDATE jobs SET status='unclear',say=?,ended_at=? WHERE id=?", why, s.now(), j.I("id")); err != nil {
				return err
			}
			return a.stuck(j, "unclear", why)
		}); err != nil {
			return err
		}
	}
	return nil
}
