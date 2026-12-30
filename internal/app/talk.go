package app

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

const (
	longestTurn  = 8000
	answerTokens = 1200
)

// errStale means that the conversation moved on while somebody was writing.
var errStale = errors.New("stale")

// settle brings a running meeting to the next point at which it has to wait: for a person, for a model, for a vote, or
// for a decision of the host. It runs at the end of every change, inside the same transaction.
func (a *act) settle() error {
	if err := a.leave(); err != nil {
		return err
	}
	for range 50 {
		if a.m.S("status") != running {
			return nil
		}
		if a.m.I("ends_at") > 0 && a.s.now() >= a.m.I("ends_at") {
			return a.pause("time", "The end time is reached.")
		}
		if a.Int("SELECT COUNT(*) FROM votes WHERE meeting_id=? AND status='open'", a.m.I("id")) > 0 {
			return a.askVotes()
		}
		r, err := roomOf(a.store, a.m)
		if err != nil {
			return err
		}
		if e, ok := r.Stop(); ok {
			if !e.Done {
				return a.pause(e.Kind, e.Why)
			}
			out := e.Why
			if p := r.Proposal(); e.Kind == "agreement" && p != nil {
				out = a.quote(p.N)
			} else if e.Kind == "phrase" && len(r.Turns) > 0 {
				out = a.phraseOutcome(r)
			}
			return a.finishMeeting(e.Kind, e.Why, out)
		}
		if f := a.m.I("floor_seat"); f == 0 || !slices.ContainsFunc(r.Seats, func(s room.Seat) bool { return s.ID == f && s.Active }) {
			f, ok := r.Next()
			if !ok {
				if f.Why == "The chair is empty." {
					return a.pause("chair", "The chair has left the table. Choose another way to decide who speaks.")
				}
				return a.set(Row{"floor_seat": 0, "floor_why": f.Why, "floor_choose": 0, "floor_called": 0, "floor_job": 0})
			}
			seat, choose := f.Seat, 0
			if f.Choose {
				choose = 1
				if r.Mode == room.ByChair {
					seat = r.Chair
				}
			}
			if err := a.set(Row{"floor_seat": seat, "floor_why": f.Why, "floor_choose": choose, "floor_called": 0, "floor_at": a.s.now(), "floor_job": 0}); err != nil {
				return err
			}
			if seat == 0 {
				a.notify(a.m.I("user_id"), "Who speaks next in “"+short(a.m.S("title"))+"”?", a.href())
				return nil
			}
			if err := a.callOn(seat); err != nil {
				return err
			}
		}
		if a.m.I("floor_seat") == 0 {
			return nil
		}
		s, err := a.seat(a.m.I("floor_seat"))
		if err != nil {
			return err
		}
		switch s.S("kind") {
		case person:
			return nil
		case model:
			return a.askModel(s)
		}
		if err := a.readLine(s); err != nil {
			return err
		}
	}
	return nil // the worker continues with the next lines
}

func short(s string) string {
	if r := []rune(s); len(r) > 70 {
		return strings.TrimSpace(string(r[:70])) + "…"
	}
	return s
}

func (a *act) quote(n int64) string {
	p, _ := a.One("SELECT quote FROM points WHERE meeting_id=? AND n=?", a.m.I("id"), n)
	return p.S("quote")
}

// phraseOutcome is the last proposal, or the closing words themselves.
func (a *act) phraseOutcome(r *room.Room) string {
	if p := r.Proposal(); p != nil {
		return a.quote(p.N)
	}
	for i := len(r.Turns) - 1; i >= 0; i-- {
		if !r.Turns[i].Note {
			return clean(r.Turns[i].Body, 2000)
		}
	}
	return ""
}

// callOn tells a person that it is their turn.
func (a *act) callOn(id int64) error {
	s, err := a.seat(id)
	if err == nil && s.S("kind") == person {
		say := "It is your turn in “"
		if a.m.B("floor_choose") {
			say = "You decide who speaks next in “"
		}
		a.notify(s.I("user_id"), say+short(a.m.S("title"))+"”", a.href())
	}
	return err
}

// leave marks the seats of people who are no longer in the workspace or may only read.
func (a *act) leave() error {
	if a.m.S("status") == ended {
		return nil
	}
	gone, err := a.All("SELECT s.* FROM seats s WHERE s.meeting_id=? AND s.kind='person' AND s.status='active' AND s.user_id>0 AND NOT "+here, a.m.I("id"))
	if err != nil {
		return err
	}
	for _, s := range gone {
		if err := a.dismiss(s, s.S("name")+" is no longer in this meeting."); err != nil {
			return err
		}
	}
	return nil
}

// dismiss takes a participant from the table. What was said stays.
func (a *act) dismiss(s Row, say string) error {
	id := s.I("id")
	if err := a.Run("UPDATE seats SET status='left' WHERE id=?", id); err != nil {
		return err
	}
	if err := a.Run("DELETE FROM hands WHERE seat_id=?", id); err != nil {
		return err
	}
	if err := a.Run("UPDATE jobs SET status='withdrawn',say='The participant had left.',ended_at=? WHERE seat_id=? AND status='waiting'", a.s.now(), id); err != nil {
		return err
	}
	if a.m.I("floor_seat") == id {
		if err := a.set(Row{"floor_seat": 0, "floor_job": 0, "floor_choose": 0}); err != nil {
			return err
		}
	}
	// a side talk without a person has nobody who could bring its result back
	if err := a.Run("UPDATE sides SET status='dropped',closed_at=? WHERE meeting_id=? AND status='open' AND NOT EXISTS(SELECT 1 FROM side_seats x JOIN seats s ON s.id=x.seat_id WHERE x.side_id=sides.id AND s.kind='person' AND s.status='active')", a.s.now(), a.m.I("id")); err != nil {
		return err
	}
	if a.m.S("status") == setup {
		return nil
	}
	return a.note(say)
}

// turn is what is added to the conversation.
type turn struct {
	Seat, User, Side, Job int64
	Kind, Body, Why       string
	Evidence              string
	Chosen                int64
}

func (a *act) add(t turn, asks int64, stance int) (int64, error) {
	n := a.m.I("turn_n") + 1
	if t.Side > 0 {
		n = a.Int("SELECT MAX(n) FROM turns WHERE side_id=?", t.Side) + 1
	} else if err := a.set(Row{"turn_n": n}); err != nil {
		return 0, err
	}
	_, err := a.Insert("turns", Row{"meeting_id": a.m.I("id"), "side_id": t.Side, "n": n, "seat_id": t.Seat, "user_id": t.User, "kind": t.Kind, "body": t.Body, "why": t.Why, "asks": asks, "stance": stance, "evidence": t.Evidence, "job_id": t.Job, "chosen": t.Chosen, "created_at": a.s.now()})
	return n, err
}

// note writes something the program or the host wants everybody to know.
func (a *act) note(s string) error {
	_, err := a.add(turn{Kind: "note", Body: clean(s, 3000), User: a.uid}, 0, 0)
	return err
}

// say enters a turn of the participant who has the floor, together with what it puts on the board, and frees the floor.
func (a *act) say(s Row, t turn) error {
	m := room.Parse(t.Body)
	t.Seat, t.Kind, t.Why, t.Chosen = s.I("id"), "say", a.m.S("floor_why"), a.m.I("floor_called")
	if m.Pass && len(m.Points) == 0 {
		t.Kind = "pass"
	}
	ss, err := a.All("SELECT * FROM seats WHERE meeting_id=?", a.m.I("id"))
	if err != nil {
		return err
	}
	asks := int64(0)
	for _, o := range ss {
		if m.Asks != "" && room.Same(o.S("name"), m.Asks) && o.S("status") == "active" {
			asks = o.I("id")
		}
	}
	found, err := a.lookUp(s, m.Calls)
	if err != nil {
		return err
	}
	t.Evidence = strings.TrimSpace(t.Evidence + "\n" + found)
	n, err := a.add(t, asks, m.Stance)
	if err != nil {
		return err
	}
	for _, p := range m.Points {
		if _, err := a.point(n, s.I("id"), t.User, p, ss); err != nil {
			return err
		}
	}
	if err := a.Run("DELETE FROM hands WHERE seat_id=?", s.I("id")); err != nil {
		return err
	}
	return a.freeFloor()
}

func (a *act) freeFloor() error {
	return a.set(Row{"floor_seat": 0, "floor_why": "", "floor_choose": 0, "floor_called": 0, "floor_job": 0})
}

// readLine lets a participant with written lines speak. Paragraphs are its turns.
func (a *act) readLine(s Row) error {
	ls, at := paragraphs(s.S("script")), s.I("script_at")
	choosing := a.m.B("floor_choose")
	if at >= int64(len(ls)) {
		if choosing {
			return a.pause("chair", s.S("name")+" has no more lines and cannot choose a speaker.")
		}
		return a.say(s, turn{Body: "pass"})
	}
	if err := a.Run("UPDATE seats SET script_at=? WHERE id=?", at+1, s.I("id")); err != nil {
		return err
	}
	if choosing {
		ok, err := a.choose(s, room.Parse(ls[at]).Next, "Called by "+s.S("name"))
		if err == nil && !ok {
			return a.pause("chair", "The next line of "+s.S("name")+" does not name a participant who can speak.")
		}
		return err
	}
	return a.say(s, turn{Body: clean(ls[at], longestTurn)})
}

func paragraphs(s string) []string {
	out := []string{}
	for _, p := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// choose gives the floor to the participant with this name. It reports false if there is none.
func (a *act) choose(_ Row, name, why string) (bool, error) {
	ss, err := a.All("SELECT * FROM seats WHERE meeting_id=? AND status='active'", a.m.I("id"))
	if err != nil {
		return false, err
	}
	name = strings.Trim(name, " .!*\"“”")
	for _, s := range ss {
		if name != "" && room.Same(s.S("name"), name) {
			return true, a.give(s, why)
		}
	}
	return false, nil
}

// give hands the floor to a participant.
func (a *act) give(s Row, why string) error {
	if s.S("status") != "active" {
		return userErr("This participant has left the table.")
	}
	if err := a.set(Row{"floor_seat": s.I("id"), "floor_why": why, "floor_choose": 0, "floor_called": 1, "floor_at": a.s.now(), "floor_job": 0}); err != nil {
		return err
	}
	return a.callOn(s.I("id"))
}

// pause holds the meeting. Requests that are not out yet are taken back; an answer that is on its way is still entered.
func (a *act) pause(kind, why string) error {
	id := a.m.I("id")
	if err := a.Run("UPDATE jobs SET status='withdrawn',say='The meeting was paused before this request was sent.',ended_at=? WHERE meeting_id=? AND side_id=0 AND status='waiting'", a.s.now(), id); err != nil {
		return err
	}
	set := Row{"status": paused, "halt_kind": kind, "halt": why}
	if j := a.m.I("floor_job"); j > 0 && a.Int("SELECT COUNT(*) FROM jobs WHERE id=? AND status IN ('running','held')", j) == 0 {
		set["floor_job"] = 0
	}
	if kind != "hand" {
		a.notify(a.m.I("user_id"), "“"+short(a.m.S("title"))+"” is paused: "+why, a.href())
	}
	return a.set(set)
}

// finishMeeting ends the meeting. Whatever is still out will be kept in the log and not used.
func (a *act) finishMeeting(kind, why, outcome string) error {
	id, now := a.m.I("id"), a.s.now()
	if err := a.Run("UPDATE jobs SET status='withdrawn',say='The meeting had ended.',ended_at=? WHERE meeting_id=? AND status IN ('waiting','held')", now, id); err != nil {
		return err
	}
	if err := a.Run("UPDATE votes SET status='cancelled',closed_at=? WHERE meeting_id=? AND status='open'", now, id); err != nil {
		return err
	}
	if err := a.Run("UPDATE sides SET status='dropped',closed_at=? WHERE meeting_id=? AND status='open'", now, id); err != nil {
		return err
	}
	if err := a.note("The meeting has ended. " + why); err != nil {
		return err
	}
	ps, err := a.All("SELECT user_id FROM seats WHERE meeting_id=? AND user_id>0 AND status='active' UNION SELECT ?", id, a.m.I("user_id"))
	if err != nil {
		return err
	}
	for _, p := range ps {
		a.notify(p.I("user_id"), "“"+short(a.m.S("title"))+"” has ended", a.href()+"/minutes")
	}
	return a.set(Row{"status": ended, "halt_kind": kind, "halt": why, "outcome": clean(outcome, 4000), "closed_at": now, "floor_seat": 0, "floor_why": "", "floor_choose": 0, "floor_job": 0})
}

// lookUp works out the calls in a text: sums, dates and searches in the papers and tables a participant may read.
func (a *act) lookUp(s Row, calls []room.Call) (string, error) {
	out := []string{}
	for _, c := range calls {
		res := ""
		switch c.Tool {
		case "calc":
			v, err := room.Calc(c.Input)
			if res = v; err != nil {
				res = "No result: " + err.Error()
			}
		case "date":
			v, err := room.Dates(c.Input)
			if res = v; err != nil {
				res = "No result: " + err.Error()
			}
		case "table":
			ts, err := a.shelf(s, "tables")
			if err != nil {
				return "", err
			}
			name, q, _ := strings.Cut(c.Input, ":")
			res = "There is no such table, or " + s.S("name") + " may not read it."
			for _, t := range ts {
				if room.Same(t.S("name"), name) {
					rows, err := room.Table(t.S("rows"))
					if err != nil {
						res = "The table cannot be read."
					} else {
						res = room.Look(rows, q, 8)
					}
				}
			}
		case "paper":
			ps, err := a.shelf(s, "papers")
			if err != nil {
				return "", err
			}
			hits := []string{}
			for _, p := range ps {
				for _, x := range room.Passages(p.S("body"), c.Input, 2) {
					hits = append(hits, p.S("title")+": "+clean(x, 700))
				}
			}
			if res = strings.Join(hits[:min(len(hits), 4)], "\n"); res == "" {
				res = "No paragraph contains that."
			}
		}
		out = append(out, "/"+c.Tool+" "+c.Input+"\n"+res)
	}
	return clean(strings.Join(out, "\n\n"), 6000), nil
}

// shelf lists what a participant may read. People can read the whole library anyway.
func (a *act) shelf(s Row, kind string) ([]Row, error) {
	if s.S("kind") == person {
		return a.All("SELECT * FROM "+kind+" WHERE workspace_id=? ORDER BY id LIMIT 500", a.m.I("workspace_id"))
	}
	return a.All("SELECT x.* FROM "+kind+" x JOIN seat_reads r ON r.item_id=x.id AND r.kind=? WHERE r.seat_id=? AND x.workspace_id=? ORDER BY x.id", kind, s.I("id"), a.m.I("workspace_id"))
}

func (s *service) talkRoutes() {
	a := s.a
	a.Member("POST /app/meetings/{id}/say", "editor", func(c *ctx) error {
		body := clean(c.F("body"), longestTurn+1)
		err := s.speak(c, c.ID("id"), body, c.F("n"))
		return s.answer(c, err, body, "")
	})
	a.Member("POST /app/meetings/{id}/pass", "editor", func(c *ctx) error {
		return s.answer(c, s.speak(c, c.ID("id"), "pass", c.F("n")), "", "")
	})
	a.Member("POST /app/meetings/{id}/hand", "editor", func(c *ctx) error {
		msg := "Your hand is raised."
		err := s.do(c, c.ID("id"), func(x *act) error {
			seat, err := x.mySeat()
			if err != nil {
				return err
			}
			if x.m.S("status") == ended {
				return userErr("The meeting has ended.")
			}
			if c.F("down") == "1" {
				msg = "Your hand is down."
				return x.Run("DELETE FROM hands WHERE seat_id=?", seat.I("id"))
			}
			return x.Run("INSERT INTO hands(seat_id,meeting_id,reason,created_at) VALUES(?,?,?,?) ON CONFLICT(seat_id) DO UPDATE SET reason=excluded.reason", seat.I("id"), x.m.I("id"), line(c.F("reason"), 200), s.now())
		})
		return s.back(c, msg, err)
	})
	a.Member("POST /app/meetings/{id}/floor", "editor", func(c *ctx) error {
		id, _ := strconv.ParseInt(c.F("seat"), 10, 64)
		return s.answer(c, s.do(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") != running {
				return userErr("The meeting is not running.")
			}
			if c.F("n") != x.m.S("turn_n") {
				return errStale
			}
			by := "the host"
			if !hosts(c, x.m) {
				me, err := x.mySeat()
				if err != nil {
					return err
				}
				if !x.m.B("floor_choose") || x.m.I("floor_seat") != me.I("id") {
					return userErr("Only the host or the chair can do that.")
				}
				by = me.S("name")
			}
			if x.Int("SELECT COUNT(*) FROM votes WHERE meeting_id=? AND status='open'", x.m.I("id")) > 0 {
				return userErr("A vote is open. Close it first.")
			}
			if j := x.m.I("floor_job"); j > 0 && x.Int("SELECT COUNT(*) FROM jobs WHERE id=? AND status='running'", j) > 0 {
				return userErr("A request is already out. Wait for the answer, or pause the meeting.")
			}
			to, err := x.seat(id)
			if err != nil {
				return err
			}
			if err := x.Run("UPDATE jobs SET status='withdrawn',say='The floor was given to somebody else.',ended_at=? WHERE id=? AND status='waiting'", s.now(), x.m.I("floor_job")); err != nil {
				return err
			}
			return x.give(to, "Called by "+by)
		}), "", "")
	})
	a.Member("POST /app/meetings/{id}/start", "editor", func(c *ctx) error {
		return s.back(c, "The meeting has begun.", s.host(c, c.ID("id"), func(x *act) error { return x.begin() }))
	})
	a.Member("POST /app/meetings/{id}/pause", "editor", func(c *ctx) error {
		return s.back(c, "The meeting is paused.", s.lead(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") != running {
				return userErr("The meeting is not running.")
			}
			return x.pause("hand", "Paused by "+c.User.S("name")+".")
		}))
	})
	a.Member("POST /app/meetings/{id}/resume", "editor", func(c *ctx) error {
		return s.back(c, "The meeting goes on.", s.lead(c, c.ID("id"), func(x *act) error { return x.resume(c.F("more"), c.F("until")) }))
	})
	a.Member("POST /app/meetings/{id}/skip", "editor", func(c *ctx) error {
		return s.back(c, "Skipped.", s.lead(c, c.ID("id"), func(x *act) error {
			f := x.m.I("floor_seat")
			if x.m.S("status") == ended || f == 0 || x.m.B("floor_choose") || c.F("n") != x.m.S("turn_n") {
				return userErr("There is nobody to skip.")
			}
			if j := x.m.I("floor_job"); j > 0 {
				if err := x.Run("UPDATE jobs SET status='withdrawn',say='The turn was skipped.',ended_at=? WHERE id=? AND status IN ('waiting','held')", s.now(), j); err != nil {
					return err
				}
			}
			seat, err := x.seat(f)
			if err != nil {
				return err
			}
			if _, err := x.add(turn{Seat: seat.I("id"), User: c.UID(), Kind: "pass", Body: "Skipped by " + c.User.S("name") + ".", Why: x.m.S("floor_why"), Chosen: x.m.I("floor_called")}, 0, 0); err != nil {
				return err
			}
			return x.freeFloor()
		}))
	})
	a.Member("POST /app/meetings/{id}/note", "editor", func(c *ctx) error {
		return s.back(c, "Noted for everybody.", s.host(c, c.ID("id"), func(x *act) error {
			b := clean(c.F("body"), 3000)
			if b == "" {
				return userErr("Write something first.")
			}
			if x.m.S("status") == setup || x.m.S("status") == ended {
				return userErr("A note belongs to a meeting that has begun and has not ended.")
			}
			return x.note("The host: " + b)
		}))
	})
	a.Member("POST /app/meetings/{id}/end", "editor", func(c *ctx) error {
		return s.back(c, "The meeting has ended.", s.lead(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") == ended || x.m.S("status") == setup {
				return userErr("Only a meeting that has begun can end.")
			}
			out := clean(c.F("outcome"), 4000)
			if out == "" {
				return userErr("Write down how it ended, also when nothing was decided.")
			}
			return x.finishMeeting("host", "Ended by "+c.User.S("name")+".", out)
		}))
	})
	a.Member("POST /app/meetings/{id}/reopen", "editor", func(c *ctx) error {
		return s.back(c, "The meeting is open again, and paused.", s.host(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") != ended {
				return userErr("The meeting has not ended.")
			}
			if err := x.note("The meeting was opened again by " + c.User.S("name") + ". The outcome until then: " + x.m.S("outcome")); err != nil {
				return err
			}
			return x.set(Row{"status": paused, "halt_kind": "hand", "halt": "Opened again by " + c.User.S("name") + ".", "outcome": "", "closed_at": 0})
		}))
	})
	a.Member("POST /app/meetings/{id}/seats/{seat}/dismiss", "editor", func(c *ctx) error {
		return s.back(c, "The participant has left the table.", s.do(c, c.ID("id"), func(x *act) error {
			seat, err := x.seat(c.ID("seat"))
			if err != nil {
				return err
			}
			if !hosts(c, x.m) && seat.I("user_id") != c.UID() {
				return platform.ErrForbidden
			}
			if seat.S("status") != "active" || x.m.S("status") == ended {
				return userErr("This participant has already left, or the meeting has ended.")
			}
			return x.dismiss(seat, seat.S("name")+" left the table.")
		}))
	})
	a.Member("POST /app/meetings/{id}/held/{job}", "editor", func(c *ctx) error {
		return s.back(c, "Done.", s.host(c, c.ID("id"), func(x *act) error {
			j, err := x.One("SELECT * FROM jobs WHERE id=? AND meeting_id=? AND status='held'", c.ID("job"), x.m.I("id"))
			if err != nil || j == nil || x.m.I("floor_job") != c.ID("job") {
				return userErr("This answer was already dealt with.")
			}
			if c.F("do") != "enter" {
				if err := x.Run("UPDATE jobs SET status='dropped',say='The host did not let this answer in.',ended_at=? WHERE id=?", s.now(), j.I("id")); err != nil {
					return err
				}
				return x.set(Row{"floor_job": 0})
			}
			seat, err := x.seat(j.I("seat_id"))
			if err != nil {
				return err
			}
			if err := x.Run("UPDATE jobs SET status='done',say='Let in by the host.',ended_at=? WHERE id=?", s.now(), j.I("id")); err != nil {
				return err
			}
			return x.say(seat, turn{Body: j.S("raw"), Job: j.I("id"), Evidence: j.S("found")})
		}))
	})
}

// begin starts a meeting that was set up.
func (a *act) begin() error {
	if a.m.S("status") != setup {
		return userErr("The meeting has already begun.")
	}
	ss, err := a.All("SELECT * FROM seats WHERE meeting_id=? AND status='active' ORDER BY pos,id", a.m.I("id"))
	if err != nil {
		return err
	}
	if len(ss) < 2 {
		return userErr("A meeting needs at least two participants.")
	}
	for _, s := range ss {
		if s.S("kind") == person && s.I("user_id") == 0 {
			return userErr("Nobody sits on the seat “" + s.S("name") + "” yet. Choose a person or take the seat away.")
		}
	}
	if err := a.check(ss); err != nil {
		return err
	}
	for _, s := range ss {
		a.notify(s.I("user_id"), "“"+short(a.m.S("title"))+"” has begun and you have a seat", a.href())
	}
	return a.set(Row{"status": running, "started_at": a.s.now()})
}

// check refuses rules that cannot work with these participants.
func (a *act) check(ss []Row) error {
	has := func(id int64) bool {
		return slices.ContainsFunc(ss, func(s Row) bool { return s.I("id") == id && s.S("status") == "active" })
	}
	if a.m.S("mode") == room.ByChair && !has(a.m.I("chair_seat")) {
		return userErr("Choose who holds the chair.")
	}
	if a.m.B("agreement") && !slices.ContainsFunc(ss, func(s Row) bool { return s.B("must_agree") && s.S("status") == "active" }) {
		return userErr("The meeting ends by agreement, but nobody is marked as somebody who has to agree.")
	}
	if a.m.S("mode") == room.ByRules && a.Int("SELECT COUNT(*) FROM rules WHERE meeting_id=?", a.m.I("id")) == 0 {
		return userErr("Write at least one rule, or let everybody speak in turn.")
	}
	return nil
}

// resume continues a paused meeting. A limit that stopped it has to be moved first, or it would stop again at once.
func (a *act) resume(more, until string) error {
	if a.m.S("status") != paused {
		return userErr("The meeting is not paused.")
	}
	if a.Int("SELECT COUNT(*) FROM jobs WHERE id=? AND status='held'", a.m.I("floor_job")) > 0 {
		return userErr("First decide about the answer that is being held.")
	}
	ss, err := a.All("SELECT * FROM seats WHERE meeting_id=? ORDER BY pos,id", a.m.I("id"))
	if err != nil {
		return err
	}
	if err := a.check(ss); err != nil {
		return err
	}
	set := Row{"status": running, "halt": "", "halt_kind": ""}
	switch a.m.S("halt_kind") {
	case "turns":
		n, _ := strconv.ParseInt(more, 10, 64)
		if n < 1 || n > 200 {
			return userErr("Allow between 1 and 200 more turns.")
		}
		set["max_turns"] = min(a.m.I("max_turns")+n, 1000)
	case "circles":
		set["circles_from"] = a.m.I("turn_n")
	case "time":
		t := minute(until)
		if t != 0 && t <= a.s.now() {
			return userErr("The new end time has to be in the future. Leave it empty for no end time.")
		}
		set["ends_at"] = t
	case "quiet":
		// everybody passed: a note begins a new round
		if err := a.note("The host asks for another round."); err != nil {
			return err
		}
		if err := a.Run("UPDATE turns SET kind='passed' WHERE meeting_id=? AND side_id=0 AND kind='pass'", a.m.I("id")); err != nil {
			return err
		}
	}
	return a.set(set)
}

// speak enters what a person says. n is the last turn this person had seen.
func (s *service) speak(c *ctx, id int64, body, n string) error {
	return s.do(c, id, func(x *act) error {
		seat, err := x.mySeat()
		if err != nil {
			return err
		}
		switch {
		case body == "":
			return userErr("Write something first.")
		case len([]rune(body)) > longestTurn:
			return userErr(fmt.Sprintf("A turn has at most %d characters.", longestTurn))
		case x.m.S("status") != running:
			return userErr("The meeting is not running, so nobody has the floor.")
		case n != x.m.S("turn_n"):
			return errStale
		case x.Int("SELECT COUNT(*) FROM votes WHERE meeting_id=? AND status='open'", id) > 0:
			return userErr("A vote is open. The conversation goes on when it is closed.")
		case x.m.I("floor_seat") != seat.I("id") || x.m.B("floor_choose"):
			return userErr("You do not have the floor. Raise your hand to say something.")
		}
		return x.say(seat, turn{Body: body, User: c.UID()})
	})
}

// answer goes back to the meeting. If the conversation had moved on, the text that was typed is kept in the page.
func (s *service) answer(c *ctx, err error, typed, msg string) error {
	var u platform.UserError
	if !errors.Is(err, errStale) && !(typed != "" && errors.As(err, &u)) {
		return s.back(c, msg, err)
	}
	say := "The conversation has moved on since you opened this page. Nothing was entered. Read what is new and decide again."
	if !errors.Is(err, errStale) {
		say = err.Error()
	}
	return s.roomPage(c, typed, say)
}

// back returns to the page a form was sent from.
func (s *service) back(c *ctx, msg string, err error) error {
	if errors.Is(err, errStale) {
		err = userErr("This page was out of date. Nothing was changed. Load it again and decide once more.")
	}
	if err != nil {
		return err
	}
	to := c.F("back")
	if !strings.HasPrefix(to, "/app/") || strings.ContainsAny(to, "\\\r\n") || strings.Contains(to, "//") {
		to = "/app"
		if p := strings.Split(c.R.URL.Path, "/"); len(p) > 3 {
			to = strings.Join(p[:4], "/")
		}
	}
	return c.Go(to, msg)
}

// shown leaves out the lines that asked for a look-up, because they stand above its result.
func shown(ts ...Row) {
	for _, t := range ts {
		t["show"] = t["body"]
		if t.S("evidence") == "" {
			continue
		}
		keep := []string{}
		for _, l := range strings.Split(t.S("body"), "\n") {
			if len(room.Parse(l).Calls) == 0 {
				keep = append(keep, l)
			}
		}
		t["show"] = strings.TrimSpace(strings.Join(keep, "\n"))
	}
}
