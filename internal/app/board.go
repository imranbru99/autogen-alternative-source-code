package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

// point puts an entry on the board and returns its number.
func (a *act) point(turnN, seat, user int64, p room.Mark, ss []Row) (int64, error) {
	id := a.m.I("id")
	n := a.m.I("point_n") + 1
	if err := a.set(Row{"point_n": n}); err != nil {
		return 0, err
	}
	if p.Against > 0 && a.Int("SELECT COUNT(*) FROM points WHERE meeting_id=? AND n=?", id, p.Against) == 0 {
		p.Against = 0
	}
	who := int64(0)
	for _, s := range ss {
		if p.For != "" && room.Same(s.S("name"), p.For) {
			who = s.I("id")
		}
	}
	if p.Kind == room.Proposal { // a new proposal takes the place of the one on the table
		if err := a.Run("UPDATE points SET status='replaced',closed_n=? WHERE meeting_id=? AND kind='proposal' AND status='open'", turnN, id); err != nil {
			return 0, err
		}
	}
	_, err := a.Insert("points", Row{"meeting_id": id, "n": n, "turn_n": turnN, "seat_id": seat, "user_id": user, "kind": p.Kind, "quote": clean(p.Quote, 1000), "against": p.Against, "for_seat": who, "for_name": line(p.For, 80), "due": p.Due, "created_at": a.s.now()})
	return n, err
}

// may reports whether this person may work on the board: the host and everybody with a seat.
func (a *act) may(c *ctx) error {
	if hosts(c, a.m) {
		return nil
	}
	_, err := a.mySeat()
	return err
}

func (s *service) boardRoutes() {
	a := s.a
	a.Member("POST /app/meetings/{id}/points", "editor", func(c *ctx) error {
		return s.back(c, "Added to the board.", s.do(c, c.ID("id"), func(x *act) error {
			if err := x.may(c); err != nil {
				return err
			}
			if x.m.S("status") == ended {
				return userErr("The meeting has ended. Open it again to change the board.")
			}
			kind, quote := c.F("kind"), clean(c.F("quote"), 1000)
			if !slices.Contains(room.Kinds, kind) {
				return userErr("Choose what the sentence is.")
			}
			if kind == room.Proposal && !hosts(c, x.m) {
				return userErr("A proposal is made by the participant who has the floor. The host can also mark one.")
			}
			n, _ := strconv.ParseInt(c.F("turn"), 10, 64)
			t, err := x.One("SELECT * FROM turns WHERE meeting_id=? AND side_id=0 AND n=? AND kind IN ('say','side')", x.m.I("id"), n)
			if err != nil {
				return err
			}
			if t == nil || quote == "" || !strings.Contains(clean(t.S("body"), longestTurn), quote) {
				return userErr("Choose a sentence of that turn, word for word.")
			}
			if x.Int("SELECT COUNT(*) FROM points WHERE meeting_id=? AND turn_n=? AND kind=? AND quote=?", x.m.I("id"), n, kind, quote) > 0 {
				return userErr("This sentence is already on the board.")
			}
			against, _ := strconv.ParseInt(strings.TrimPrefix(c.F("against"), "#"), 10, 64)
			due := c.F("due")
			if _, err := time.Parse("2006-01-02", due); err != nil {
				due = ""
			}
			ss, err := x.All("SELECT * FROM seats WHERE meeting_id=?", x.m.I("id"))
			if err != nil {
				return err
			}
			_, err = x.point(n, t.I("seat_id"), c.UID(), room.Mark{Kind: kind, Quote: quote, Against: against, For: c.F("who"), Due: due}, ss)
			return err
		}))
	})
	a.Member("POST /app/meetings/{id}/points/{n}/close", "editor", func(c *ctx) error {
		return s.back(c, "Saved.", s.do(c, c.ID("id"), func(x *act) error {
			if err := x.may(c); err != nil {
				return err
			}
			p, err := x.One("SELECT * FROM points WHERE meeting_id=? AND n=?", x.m.I("id"), c.ID("n"))
			if err != nil {
				return err
			}
			if p == nil || x.m.S("status") == ended {
				return userErr("This point cannot be changed any more.")
			}
			if c.F("open") == "1" {
				if p.S("status") == "open" || p.S("kind") == room.Proposal {
					return userErr("This point cannot be opened again.")
				}
				return x.Run("UPDATE points SET status='open',note='',closed_by=0,closed_n=0 WHERE id=?", p.I("id"))
			}
			if p.S("status") != "open" {
				return userErr("Somebody has already closed this point.")
			}
			note := line(c.F("note"), 500)
			if note == "" {
				return userErr("Say in one sentence why the point is closed.")
			}
			if p.S("kind") == room.Proposal && !hosts(c, x.m) {
				return userErr("Only the host can take a proposal off the table.")
			}
			return x.Run("UPDATE points SET status='closed',note=?,closed_by=?,closed_n=? WHERE id=?", note, c.UID(), x.m.I("turn_n"), p.I("id"))
		}))
	})
}

// abstain is the choice of somebody who does not want to decide. Options are counted from 0.
const abstain = -1

func optionOf(v Row, said string) int64 {
	said = strings.Trim(said, " .\"“”*")
	for i, o := range strings.Split(v.S("options"), "\n") {
		if said != "" && room.Same(o, said) {
			return int64(i)
		}
	}
	return abstain
}

// ballot stores one vote. A participant can change it until the vote is closed.
func (a *act) ballot(v, seat Row, choice int64, reason string) error {
	return a.Run("INSERT INTO ballots(vote_id,seat_id,choice,reason,created_at) VALUES(?,?,?,?,?) ON CONFLICT(vote_id,seat_id) DO UPDATE SET choice=excluded.choice,reason=excluded.reason,created_at=excluded.created_at", v.I("id"), seat.I("id"), choice, reason, a.s.now())
}

// askVotes collects the votes that need no person and closes the vote when everybody has voted.
func (a *act) askVotes() error {
	id := a.m.I("id")
	v, err := a.One("SELECT * FROM votes WHERE meeting_id=? AND status='open'", id)
	if err != nil || v == nil {
		return err
	}
	ss, err := a.All("SELECT s.* FROM seats s WHERE s.meeting_id=? AND s.status='active' AND NOT EXISTS(SELECT 1 FROM ballots b WHERE b.vote_id=? AND b.seat_id=s.id) ORDER BY s.pos,s.id", id, v.I("id"))
	if err != nil {
		return err
	}
	open := 0
	for _, s := range ss {
		switch s.S("kind") {
		case written:
			choice, reason := int64(abstain), "No line about this vote."
			for _, l := range strings.Split(s.S("votes"), "\n") {
				if m := room.Parse(l); m.Vote != "" {
					if o := optionOf(v, m.Vote); o != abstain {
						choice, reason = o, m.Reason
						break
					}
				}
			}
			if err := a.ballot(v, s, choice, reason); err != nil {
				return err
			}
		case model:
			open++
			if a.Int("SELECT COUNT(*) FROM jobs WHERE vote_id=? AND seat_id=? AND status IN ('waiting','running')", v.I("id"), s.I("id")) > 0 {
				continue
			}
			if !a.s.model(a.m.I("workspace_id")).Ready() {
				return a.pause("model", s.S("name")+" is played by a language model, and none is connected. Connect one, or close the vote without this participant.")
			}
			if _, err := a.queue("vote", s.I("id"), 0, v.I("id"), 1, ""); err != nil {
				return err
			}
		default:
			open++
		}
	}
	if open > 0 {
		return nil
	}
	if err := a.closeVote(v); err != nil {
		return err
	}
	if a.m.S("status") != running {
		return nil
	}
	return a.settle()
}

var needs = map[string]string{"half": "more than half", "two": "at least two thirds", "all": "everybody"}

// closeVote counts, writes the result into the conversation and, if it was agreed so, ends the meeting.
func (a *act) closeVote(v Row) error {
	bs, err := a.All("SELECT * FROM ballots WHERE vote_id=?", v.I("id"))
	if err != nil {
		return err
	}
	os := strings.Split(v.S("options"), "\n")
	win, res := Count(len(os), v.S("need"), bs)
	parts := []string{}
	for i, o := range os {
		parts = append(parts, fmt.Sprintf("%s: %d", o, res[i]))
	}
	say := "Vote: " + v.S("question") + "\n" + strings.Join(parts, "\n")
	if n := res[len(os)]; n > 0 {
		say += fmt.Sprintf("\nAbstained: %d", n)
	}
	if win >= 0 {
		say += "\nDecided: " + os[win]
	} else {
		say += "\nNot decided. " + strings.ToUpper(needs[v.S("need")][:1]) + needs[v.S("need")][1:] + " would have had to choose the same option."
	}
	if err := a.Run("UPDATE jobs SET status='withdrawn',say='The vote was closed.',ended_at=? WHERE vote_id=? AND status='waiting'", a.s.now(), v.I("id")); err != nil {
		return err
	}
	n, err := a.add(turn{Kind: "note", Body: say, User: a.uid}, 0, 0)
	if err != nil {
		return err
	}
	if err := a.Run("UPDATE votes SET status='closed',winner=?,result=?,turn_n=?,closed_at=? WHERE id=?", win, say, n, a.s.now(), v.I("id")); err != nil {
		return err
	}
	if win >= 0 && v.B("ends") {
		return a.finishMeeting("vote", "Decided by a vote.", v.S("question")+" "+os[win])
	}
	return nil
}

// Count returns the winning option or -1, and the votes per option with the abstentions at the end. Who abstains is
// not counted when more than half or two thirds are needed, but stands in the way when everybody has to agree.
func Count(options int, need string, bs []Row) (int, []int) {
	res, cast := make([]int, options+1), 0
	for _, b := range bs {
		if c := b.I("choice"); c >= 0 && c < int64(options) {
			res[c]++
			cast++
		} else {
			res[options]++
		}
	}
	for i := range options {
		n := res[i]
		if n > 0 && (need == "half" && 2*n > cast || need == "two" && 3*n >= 2*cast || need == "all" && n == cast && res[options] == 0) {
			return i, res
		}
	}
	return -1, res
}

func (s *service) voteRoutes() {
	a := s.a
	a.Member("POST /app/meetings/{id}/votes", "editor", func(c *ctx) error {
		return s.back(c, "The vote is open.", s.host(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") != running {
				return userErr("The meeting has to be running for a vote.")
			}
			q, os := line(c.F("question"), 300), []string{}
			for _, o := range lines(clean(c.F("options"), 2000)) {
				if o = line(o, 120); slices.ContainsFunc(os, func(p string) bool { return room.Same(p, o) }) {
					return userErr("The option “" + o + "” is there twice.")
				}
				if strings.Contains(o, "|") || room.Same(o, "abstain") {
					return userErr("An option cannot contain | and cannot be called “abstain”. Abstaining is always possible.")
				}
				os = append(os, o)
			}
			if q == "" || len(os) < 2 || len(os) > 8 {
				return userErr("A vote needs a question and two to eight options, one on each line.")
			}
			if needs[c.F("need")] == "" {
				return userErr("Choose what is needed for a decision.")
			}
			if j := x.m.I("floor_job"); j > 0 && x.Int("SELECT COUNT(*) FROM jobs WHERE id=? AND status='running'", j) > 0 {
				return userErr("A request is out. Open the vote when the answer is there.")
			}
			if x.Int("SELECT COUNT(*) FROM votes WHERE meeting_id=? AND status='open'", x.m.I("id")) > 0 {
				return userErr("Another vote is still open.")
			}
			if err := x.Run("UPDATE jobs SET status='withdrawn',say='A vote was opened.',ended_at=? WHERE meeting_id=? AND side_id=0 AND status='waiting'", s.now(), x.m.I("id")); err != nil {
				return err
			}
			ends := 0
			if c.F("ends") == "1" {
				ends = 1
			}
			if err := x.freeFloor(); err != nil {
				return err
			}
			if _, err := x.Insert("votes", Row{"meeting_id": x.m.I("id"), "user_id": c.UID(), "question": q, "options": strings.Join(os, "\n"), "need": c.F("need"), "ends": ends, "created_at": s.now()}); err != nil {
				return err
			}
			ps, err := x.All("SELECT user_id FROM seats WHERE meeting_id=? AND kind='person' AND status='active'", x.m.I("id"))
			for _, p := range ps {
				x.notify(p.I("user_id"), "Vote in “"+short(x.m.S("title"))+"”: "+short(q), x.href())
			}
			return err
		}))
	})
	a.Member("POST /app/meetings/{id}/votes/{vote}/ballot", "editor", func(c *ctx) error {
		return s.back(c, "Your vote is in.", s.do(c, c.ID("id"), func(x *act) error {
			seat, err := x.mySeat()
			if err != nil {
				return err
			}
			v, err := x.One("SELECT * FROM votes WHERE id=? AND meeting_id=? AND status='open'", c.ID("vote"), x.m.I("id"))
			if err != nil {
				return err
			}
			if v == nil {
				return userErr("This vote is closed.")
			}
			n, err := strconv.ParseInt(c.F("choice"), 10, 64)
			if err != nil || n < abstain || n >= int64(len(strings.Split(v.S("options"), "\n"))) {
				return userErr("Choose an option, or abstain.")
			}
			return x.ballot(v, seat, n, clean(c.F("reason"), 500))
		}))
	})
	a.Member("POST /app/meetings/{id}/votes/{vote}/close", "editor", func(c *ctx) error {
		return s.back(c, "The vote is closed.", s.host(c, c.ID("id"), func(x *act) error {
			v, err := x.One("SELECT * FROM votes WHERE id=? AND meeting_id=? AND status='open'", c.ID("vote"), x.m.I("id"))
			if err != nil {
				return err
			}
			if v == nil {
				return userErr("This vote is closed.")
			}
			if c.F("cancel") == "1" {
				if err := x.Run("UPDATE jobs SET status='withdrawn',say='The vote was called off.',ended_at=? WHERE vote_id=? AND status='waiting'", s.now(), v.I("id")); err != nil {
					return err
				}
				if err := x.Run("UPDATE votes SET status='cancelled',closed_at=? WHERE id=?", s.now(), v.I("id")); err != nil {
					return err
				}
				return x.note("The host called off the vote “" + v.S("question") + "”. Nobody sees how anybody had voted.")
			}
			return x.closeVote(v)
		}))
	})
}
