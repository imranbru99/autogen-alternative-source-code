package app

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

const mostSeats = 16

var modes = []string{room.InTurn, room.ByRules, room.ByHands, room.ByChair, room.ByHost}

func (s *service) setupRoutes() {
	a := s.a
	a.Member("GET /app/new-meeting", "editor", func(c *ctx) error { return s.newPage(c, Row{}, "") })
	a.Member("POST /app/new-meeting", "editor", func(c *ctx) error {
		in := Row{"title": line(c.F("title"), 160), "question": clean(c.F("question"), 1000), "format": c.F("format"), "private": bit(c, "private")}
		id, err := s.create(c, in)
		if u, ok := err.(platform.UserError); ok {
			return s.newPage(c, in, u.Error())
		}
		if err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/meetings/%d/setup", id), "The meeting is prepared. Check who takes part, then begin.")
	})
	a.Member("GET /app/meetings/{id}/setup", "viewer", func(c *ctx) error { return s.setupPage(c, nil, "") })
	a.Member("POST /app/meetings/{id}/setup", "editor", func(c *ctx) error {
		typed, err := Row(nil), error(nil)
		err = s.host(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") == running || x.m.S("status") == ended {
				return userErr("The rules can only be changed while the meeting is not running.")
			}
			m, rules, err := s.readRules(c, x)
			typed = m
			if err != nil {
				return err
			}
			if err := x.Run("DELETE FROM rules WHERE meeting_id=?", x.m.I("id")); err != nil {
				return err
			}
			for i, r := range rules {
				r["meeting_id"], r["pos"] = x.m.I("id"), i
				if _, err := x.Insert("rules", r); err != nil {
					return err
				}
			}
			said := x.changes(m)
			if err := x.set(m); err != nil {
				return err
			}
			if x.m.S("status") != setup {
				if m.S("mode") != "" && said != "" {
					if err := x.freeFloor(); err != nil {
						return err
					}
				}
				return x.note("The host changed the rules." + said)
			}
			return nil
		})
		if u, ok := err.(platform.UserError); ok && typed != nil {
			return s.setupPage(c, typed, u.Error())
		}
		return s.back2(c, "/setup", "Saved.", err)
	})
	a.Member("GET /app/meetings/{id}/seats/{seat}", "viewer", func(c *ctx) error { return s.seatPage(c, nil, "") })
	a.Member("POST /app/meetings/{id}/seats/{seat}", "editor", func(c *ctx) error {
		typed, err := Row(nil), error(nil)
		err = s.host(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") == running || x.m.S("status") == ended {
				return userErr("Participants can only be changed while the meeting is not running.")
			}
			r, reads, err := s.readSeat(c, x, c.ID("seat"))
			typed = r
			if err != nil {
				return err
			}
			id := c.ID("seat")
			if id == 0 {
				if x.Int("SELECT COUNT(*) FROM seats WHERE meeting_id=? AND status='active'", x.m.I("id")) >= mostSeats {
					return userErr(fmt.Sprintf("A table has at most %d seats.", mostSeats))
				}
				r["meeting_id"], r["pos"] = x.m.I("id"), x.Int("SELECT MAX(pos) FROM seats WHERE meeting_id=?", x.m.I("id"))+1
				r["color"] = x.Int("SELECT COUNT(*) FROM seats WHERE meeting_id=?", x.m.I("id")) % 8
				if id, err = x.Insert("seats", r); err != nil {
					return err
				}
				if x.m.S("status") != setup {
					if err := x.note(r.S("name") + " joined the table."); err != nil {
						return err
					}
				}
			} else {
				old, err := x.seat(id)
				if err != nil {
					return err
				}
				if old.S("status") != "active" {
					return userErr("This participant has left the table.")
				}
				if old.S("script") != r.S("script") { // the lines that were read stay read if they did not change
					had, now := paragraphs(old.S("script")), paragraphs(r.S("script"))
					n := min(int(old.I("script_at")), len(had))
					if len(now) < n || !slices.Equal(had[:n], now[:n]) {
						r["script_at"] = 0
					}
				}
				sets, args := []string{}, []any{}
				for k, v := range r {
					sets, args = append(sets, k+"=?"), append(args, v)
				}
				if err := x.Run("UPDATE seats SET "+strings.Join(sets, ",")+" WHERE id=?", append(args, id)...); err != nil {
					return err
				}
				if x.m.S("status") != setup && (old.S("name") != r.S("name") || old.S("kind") != r.S("kind") || old.I("user_id") != r.I("user_id")) {
					if err := x.note("The host changed a seat: “" + old.S("name") + "” is now “" + r.S("name") + "” (" + kindSay[r.S("kind")] + ")."); err != nil {
						return err
					}
				}
			}
			if err := x.Run("DELETE FROM seat_reads WHERE seat_id=?", id); err != nil {
				return err
			}
			for _, k := range reads {
				if err := x.Run("INSERT OR IGNORE INTO seat_reads(seat_id,kind,item_id) VALUES(?,?,?)", id, k.kind, k.id); err != nil {
					return err
				}
			}
			return nil
		})
		if u, ok := err.(platform.UserError); ok && typed != nil {
			return s.seatPage(c, typed, u.Error())
		}
		return s.back2(c, "/setup", "Saved.", err)
	})
	a.Member("POST /app/meetings/{id}/seats/{seat}/move", "editor", func(c *ctx) error {
		return s.back2(c, "/setup", "", s.host(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") == running || x.m.S("status") == ended {
				return userErr("The order can only be changed while the meeting is not running.")
			}
			ss, err := x.All("SELECT id FROM seats WHERE meeting_id=? ORDER BY pos,id", x.m.I("id"))
			if err != nil {
				return err
			}
			at := slices.IndexFunc(ss, func(r Row) bool { return r.I("id") == c.ID("seat") })
			if at < 0 {
				return platform.ErrNotFound
			}
			if at > 0 {
				ss[at], ss[at-1] = ss[at-1], ss[at]
			}
			for i, r := range ss {
				if err := x.Run("UPDATE seats SET pos=? WHERE id=?", i, r.I("id")); err != nil {
					return err
				}
			}
			return nil
		}))
	})
	a.Member("POST /app/meetings/{id}/seats/{seat}/remove", "editor", func(c *ctx) error {
		return s.back2(c, "/setup", "The seat is gone.", s.host(c, c.ID("id"), func(x *act) error {
			if x.m.S("status") != setup {
				return userErr("The meeting has begun. The participant can leave the table, and what was said stays.")
			}
			n, err := x.Changed("DELETE FROM seats WHERE id=? AND meeting_id=?", c.ID("seat"), x.m.I("id"))
			if err == nil && n == 0 {
				err = platform.ErrNotFound
			}
			if err != nil {
				return err
			}
			if err := x.Run("DELETE FROM rules WHERE meeting_id=? AND (then_seat=? OR seat_id=?)", x.m.I("id"), c.ID("seat"), c.ID("seat")); err != nil {
				return err
			}
			for _, k := range []string{"chair_seat", "phrase_seat"} {
				if x.m.I(k) == c.ID("seat") {
					if err := x.set(Row{k: 0}); err != nil {
						return err
					}
				}
			}
			return nil
		}))
	})
}

var kindSay = map[string]string{person: "a person", model: "a language model", written: "written lines"}

func bit(c *ctx, k string) int64 {
	if c.F(k) == "1" {
		return 1
	}
	return 0
}

// back2 goes to a page below the meeting.
func (s *service) back2(c *ctx, sub, msg string, err error) error {
	if err != nil {
		return s.back(c, "", err)
	}
	return c.Go(fmt.Sprintf("/app/meetings/%d%s", c.ID("id"), sub), msg)
}

func (s *service) newPage(c *ctx, in Row, problem string) error {
	own, err := s.a.DB.All("SELECT * FROM formats WHERE workspace_id=? ORDER BY name,id", c.WSID())
	if err != nil {
		return err
	}
	if in.S("format") == "" {
		in["format"] = orText(c.F("format"), "decide")
	}
	fs := []Row{}
	for _, f := range builtin {
		fs = append(fs, Row{"key": f.Key, "name": f.Name, "about": f.About, "f": f})
	}
	for _, r := range own {
		fs = append(fs, Row{"key": "own-" + r.S("id"), "name": r.S("name"), "about": r.S("about"), "f": formatOf(r)})
	}
	return c.Render("newmeeting", Row{"Title": "New meeting", "Formats": fs, "In": in, "Problem": problem, "Ready": s.model(c.WSID()).Ready()})
}

func (s *service) setupPage(c *ctx, typed Row, problem string) error {
	m, err := meetingOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	d, ss, err := s.head(c, m, "setup")
	if err != nil {
		return err
	}
	f := Row{}
	for k, v := range m {
		f[k] = v
	}
	for k, v := range typed {
		f[k] = v
	}
	us, err := s.a.DB.All("SELECT * FROM rules WHERE meeting_id=? ORDER BY pos,id", m.I("id"))
	if err != nil {
		return err
	}
	if typed != nil {
		us = typedRules(c)
	}
	for len(us) < 8 {
		us = append(us, Row{})
	}
	if m.I("ends_at") > 0 && typed == nil {
		f["until"] = time.Unix(m.I("ends_at"), 0).UTC().Format(minuteForm)
	}
	if typed == nil {
		f["max_cost_say"] = money(m.I("max_cost"))
	}
	d["F"], d["Rules"], d["Problem"] = f, us, problem
	d["Table"] = table(ss, nil, m, 420, 300)
	d["Locked"] = m.S("status") == running || m.S("status") == ended || !hosts(c, m)
	return c.Render("setup", d)
}

// money writes millionths of a dollar for an input field.
func money(micro int64) string {
	if micro == 0 {
		return ""
	}
	return strings.TrimSuffix(strings.TrimRight(new(big.Rat).SetFrac64(micro, 1000000).FloatString(6), "0"), ".")
}

var moneyForm = regexp.MustCompile(`^\d{1,7}([.,]\d{1,6})?$`)

// readMoney reads dollars into millionths.
func readMoney(s, what string) (int64, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "$")
	if s == "" {
		return 0, nil
	}
	if !moneyForm.MatchString(s) {
		return 0, userErr(what + " must be an amount in dollars, such as 0.50.")
	}
	v, _ := new(big.Rat).SetString(strings.Replace(s, ",", ".", 1))
	f, _ := v.Mul(v, big.NewRat(1000000, 1)).Float64()
	return int64(math.Round(f)), nil
}

func typedRules(c *ctx) []Row {
	out := []Row{}
	get := func(k string, i int) string {
		if v := c.R.Form[k]; i < len(v) {
			return line(v[i], 200)
		}
		return ""
	}
	for i := range min(len(c.R.Form["when"]), 20) {
		seat, _ := strconv.ParseInt(get("after", i), 10, 64)
		then, _ := strconv.ParseInt(get("then", i), 10, 64)
		if get("when", i) != "" {
			out = append(out, Row{"when_kind": get("when", i), "value": get("value", i), "seat_id": seat, "then_seat": then})
		}
	}
	return out
}

// readRules checks the form with the rules of a meeting.
func (s *service) readRules(c *ctx, x *act) (Row, []Row, error) {
	_ = c.F("title")
	m := Row{"title": line(c.F("title"), 160), "question": clean(c.F("question"), 1000), "background": clean(c.F("background"), 8000), "mode": c.F("mode"), "phrase": line(c.F("phrase"), 120), "agreement": bit(c, "agreement"), "circles": bit(c, "circles"), "private": bit(c, "private"), "max_cost_say": c.F("max_cost"), "until": c.F("until"), "chair_seat": int64(0), "phrase_seat": int64(0)}
	seat := func(k string) (int64, error) {
		n, _ := strconv.ParseInt(c.F(k), 10, 64)
		if n == 0 {
			return 0, nil
		}
		r, err := x.seat(n)
		return r.I("id"), err
	}
	var err error
	if m["chair_seat"], err = seat("chair_seat"); err != nil {
		return nil, nil, err
	}
	if m["phrase_seat"], err = seat("phrase_seat"); err != nil {
		return nil, nil, err
	}
	m["max_turns"], _ = strconv.ParseInt(c.F("max_turns"), 10, 64)
	rules := typedRules(c)
	if m.S("title") == "" || m.S("question") == "" {
		return m, nil, userErr("A meeting needs a name and a question.")
	}
	if !slices.Contains(modes, m.S("mode")) {
		return m, nil, userErr("Choose how the next speaker is found.")
	}
	if n := m.I("max_turns"); n < 2 || n > 1000 {
		return m, nil, userErr("The number of turns must be from 2 to 1000.")
	}
	cost, err := readMoney(c.F("max_cost"), "The ceiling")
	if err != nil {
		return m, nil, err
	}
	end := minute(c.F("until"))
	if c.F("until") != "" && (end == 0 || end <= s.now()) {
		return m, nil, userErr("The end time has to be in the future.")
	}
	if len(rules) > 12 {
		return m, nil, userErr("Use at most 12 rules.")
	}
	for i, r := range rules {
		bad := func(say string) (Row, []Row, error) { return m, nil, userErr(fmt.Sprintf("Rule %d: %s", i+1, say)) }
		for _, k := range []string{"seat_id", "then_seat"} {
			if n := r.I(k); n > 0 {
				if _, err := x.seat(n); err != nil {
					return bad("this participant is not at the table.")
				}
			}
		}
		if r.I("then_seat") == 0 {
			return bad("choose who gets the floor.")
		}
		switch r.S("when_kind") {
		case "words":
			if len(room.Words(r.S("value"))) == 0 {
				return bad("write the words, separated by commas.")
			}
		case "speaker":
			if r.I("seat_id") == 0 {
				return bad("choose after whom.")
			}
		case "every":
			if n, _ := strconv.Atoi(r.S("value")); n < 2 || n > 100 {
				return bad("write a number from 2 to 100.")
			}
		case "start", "question", "objection":
			r["value"] = ""
		default:
			return bad("choose when it applies.")
		}
	}
	delete(m, "max_cost_say")
	delete(m, "until")
	m["max_cost"], m["ends_at"] = cost, end
	return m, rules, nil
}

// changes says in words what is different, for everybody at the table.
func (a *act) changes(m Row) string {
	say := ""
	if m.S("mode") != a.m.S("mode") {
		say += " Next speaker: " + modeSay[m.S("mode")] + "."
	}
	if m.S("question") != a.m.S("question") {
		say += " The question is now: " + m.S("question")
	}
	if m.I("max_turns") != a.m.I("max_turns") {
		say += fmt.Sprintf(" At most %d turns.", m.I("max_turns"))
	}
	if m.S("phrase") != a.m.S("phrase") || m.I("agreement") != a.m.I("agreement") || m.I("circles") != a.m.I("circles") {
		say += " Other stop rules apply."
	}
	return say
}

var modeSay = map[string]string{room.InTurn: "everybody in turn", room.ByRules: "by rules", room.ByHands: "by raised hands", room.ByChair: "the chair decides", room.ByHost: "the host decides"}

type readable struct {
	kind string
	id   int64
}

var reserved = []string{"claim", "objection", "open", "open point", "proposal", "task", "ask", "next", "vote", "agree", "disagree", "pass", "note", "abstain", "the host", "host"}

// readSeat checks the form of a participant.
func (s *service) readSeat(c *ctx, x *act, id int64) (Row, []readable, error) {
	_ = c.F("name")
	uid, _ := strconv.ParseInt(c.F("user"), 10, 64)
	r := Row{"name": line(c.F("name"), 60), "title": line(c.F("title"), 80), "job": clean(c.F("job"), 2000), "kind": c.F("kind"), "user_id": uid, "notes": clean(c.F("notes"), 6000), "script": clean(c.F("script"), 60000), "votes": clean(c.F("votes"), 2000), "topics": line(c.F("topics"), 400), "must_agree": bit(c, "must_agree")}
	typedCost := c.F("max_cost")
	r["max_cost_say"] = typedCost
	if kindSay[r.S("kind")] == "" {
		return r, nil, userErr("Choose who speaks for this seat.")
	}
	if r.S("kind") != person {
		r["user_id"] = int64(0)
	} else {
		r["script"], r["votes"], r["notes"] = "", "", ""
		if uid > 0 {
			u, err := x.One("SELECT u.name,m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND u.id=? AND u.status='active'", c.WSID(), uid)
			if err != nil {
				return nil, nil, err
			}
			if u == nil || u.S("role") == "viewer" {
				return r, nil, userErr("This person cannot speak in a meeting. The role in the workspace has to be editor or higher.")
			}
			if x.Int("SELECT COUNT(*) FROM seats WHERE meeting_id=? AND user_id=? AND id<>?", x.m.I("id"), uid, id) > 0 {
				return r, nil, userErr(u.S("name") + " already has a seat at this table.")
			}
			if r.S("name") == "" {
				r["name"] = line(u.S("name"), 60)
			}
		}
	}
	n := r.S("name")
	if n == "" || strings.ContainsAny(n, ":：|#[]") || slices.ContainsFunc(reserved, func(w string) bool { return room.Same(w, n) }) {
		return r, nil, userErr("A participant needs a name of its own, without : | # and brackets, and not a word that the program reads, such as “Vote”.")
	}
	ss, err := x.All("SELECT id,name FROM seats WHERE meeting_id=? AND id<>?", x.m.I("id"), id)
	if err != nil {
		return nil, nil, err
	}
	for _, o := range ss {
		if room.Same(o.S("name"), n) {
			return r, nil, userErr("There is already a participant called “" + n + "”.")
		}
	}
	cost, err := readMoney(typedCost, "The ceiling")
	if err != nil {
		return r, nil, err
	}
	reads := []readable{}
	if r.S("kind") != person {
		for _, k := range []string{"papers", "tables"} {
			for _, v := range c.R.Form[k] {
				n, _ := strconv.ParseInt(v, 10, 64)
				if x.Int("SELECT COUNT(*) FROM "+k+" WHERE id=? AND workspace_id=?", n, c.WSID()) == 0 {
					return r, nil, userErr("A paper or table on the list no longer exists.")
				}
				reads = append(reads, readable{k, n})
			}
		}
	}
	delete(r, "max_cost_say")
	r["max_cost"] = cost
	return r, reads, nil
}

func (s *service) seatPage(c *ctx, typed Row, problem string) error {
	m, err := meetingOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	d, _, err := s.head(c, m, "setup")
	if err != nil {
		return err
	}
	r := Row{"kind": person}
	if id := c.ID("seat"); id > 0 {
		if r, err = s.a.DB.One("SELECT * FROM seats WHERE id=? AND meeting_id=?", id, m.I("id")); err != nil {
			return err
		}
		if r == nil {
			return platform.ErrNotFound
		}
		r["max_cost_say"] = money(r.I("max_cost"))
	}
	for k, v := range typed {
		r[k] = v
	}
	ps, err := s.a.DB.All("SELECT u.id,u.name,m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role<>'viewer' AND u.status='active' ORDER BY u.name", c.WSID())
	if err != nil {
		return err
	}
	for _, k := range []string{"papers", "tables"} {
		col := "title"
		if k == "tables" {
			col = "name"
		}
		xs, err := s.a.DB.All("SELECT x.id,x."+col+" AS name,EXISTS(SELECT 1 FROM seat_reads r WHERE r.kind=? AND r.seat_id=? AND r.item_id=x.id) AS picked FROM "+k+" x WHERE x.workspace_id=? ORDER BY name LIMIT 300", k, r.I("id"), c.WSID())
		if err != nil {
			return err
		}
		if typed != nil {
			for _, x := range xs {
				x["picked"] = 0
				if slices.Contains(c.R.Form[k], x.S("id")) {
					x["picked"] = 1
				}
			}
		}
		d[map[string]string{"papers": "Papers", "tables": "Tables"}[k]] = xs
	}
	host := hosts(c, m)
	if !host { // only the host reads what was written for one participant alone
		r["hidden"] = r.S("notes") != ""
		r["notes"], r["script"], r["votes"] = "", "", ""
	}
	d["Seat"], d["People"], d["Problem"] = r, ps, problem
	d["Locked"] = !host || m.S("status") == running || m.S("status") == ended || r.S("status") == "left"
	return c.Render("seat", d)
}
