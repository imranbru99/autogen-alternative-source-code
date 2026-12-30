package app

import (
	"fmt"
	"html"
	"html/template"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

const pageTurns = 60

func (s *service) meetingRoutes() {
	a := s.a
	a.Member("GET /app/meetings", "viewer", s.list)
	a.Member("GET /app/meetings/{id}", "viewer", func(c *ctx) error { return s.roomPage(c, "", "") })
	a.Member("GET /app/meetings/{id}/turns/{n}", "viewer", s.turnPage)
	a.Member("GET /app/meetings/{id}/requests", "viewer", s.requests)
	a.Member("POST /app/meetings/{id}/takeover", "owner", func(c *ctx) error {
		return s.back(c, "You are the host now. The private notes of the participants were deleted.", s.do(c, c.ID("id"), func(x *act) error {
			if x.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role<>'viewer'", c.WSID(), x.m.I("user_id")) > 0 {
				return userErr("The host is still here.")
			}
			// what the former host wrote for one participant alone was never meant for the next host
			if err := x.Run("UPDATE seats SET notes='' WHERE meeting_id=?", x.m.I("id")); err != nil {
				return err
			}
			if err := x.Run("UPDATE jobs SET status='dropped',raw='',say='The host changed.',ended_at=? WHERE meeting_id=? AND status='held'", s.now(), x.m.I("id")); err != nil {
				return err
			}
			if err := x.Run("UPDATE jobs SET raw='',found='',say=CASE WHEN status='held' OR say LIKE 'It repeats%' THEN '' ELSE say END WHERE meeting_id=? AND status IN ('dropped','late','failed','blocked')", x.m.I("id")); err != nil {
				return err
			}
			if x.Int("SELECT COUNT(*) FROM jobs WHERE id=? AND status IN ('waiting','running')", x.m.I("floor_job")) == 0 {
				if err := x.set(Row{"floor_job": 0}); err != nil {
					return err
				}
			}
			if x.m.S("status") != setup {
				if err := x.note(c.User.S("name") + " is the host now."); err != nil {
					return err
				}
			}
			return x.set(Row{"user_id": c.UID()})
		}))
	})
	a.Member("POST /app/meetings/{id}/delete", "editor", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		if !hosts(c, m) {
			return platform.ErrForbidden
		}
		if m.S("status") == running {
			return userErr("Pause or end the meeting before you delete it.")
		}
		if a.DB.Int("SELECT COUNT(*) FROM jobs WHERE meeting_id=? AND status='running'", m.I("id")) > 0 {
			return userErr("A request is still out. Wait a moment.")
		}
		if _, err := a.DB.Run("DELETE FROM meetings WHERE id=? AND status<>'running'", m.I("id")); err != nil {
			return err
		}
		c.Audit("meeting.deleted", fmt.Sprintf("meeting %d", m.I("id")))
		return c.Go("/app/meetings", "The meeting is deleted, with everything that was said in it.")
	})
}

func (s *service) names(ws int64) map[int64]string {
	rs, _ := s.a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=?", ws)
	m := map[int64]string{}
	for _, r := range rs {
		m[r.I("id")] = r.S("name")
	}
	return m
}

const listCols = "SELECT m.*,(SELECT COUNT(*) FROM seats s WHERE s.meeting_id=m.id AND s.status='active') AS seats,(SELECT COUNT(*) FROM turns t WHERE t.meeting_id=m.id AND t.side_id=0 AND t.kind='say') AS said,(SELECT name FROM seats s WHERE s.id=m.floor_seat) AS floor_name,(SELECT user_id FROM seats s WHERE s.id=m.floor_seat) AS floor_user FROM meetings m WHERE m.workspace_id=? AND "

func (s *service) list(c *ctx) error {
	show := c.F("show")
	cond := "m.status<>'ended'"
	if show == "ended" {
		cond = "m.status='ended'"
	} else {
		show = ""
	}
	args := append([]any{c.WSID()}, seenArgs(c)...)
	q := line(c.F("q"), 100)
	if q != "" {
		cond, show = "(instr(lower(m.title),lower(?))>0 OR instr(lower(m.question),lower(?))>0)", "all"
		args = append(args, q, q)
	}
	ms, err := s.a.DB.All(listCols+seen+" AND "+cond+" ORDER BY m.id DESC LIMIT 200", args...)
	if err != nil {
		return err
	}
	if err := s.faces(ms); err != nil {
		return err
	}
	return c.Render("meetings", Row{"Title": "Meetings", "Rows": ms, "Show": show, "Q": q, "Names": s.names(c.WSID())})
}

// faces adds the participants to rows of meetings.
func (s *service) faces(ms []Row) error {
	for _, m := range ms {
		ss, err := s.a.DB.All("SELECT id,name,color,kind,status FROM seats WHERE meeting_id=? ORDER BY pos,id LIMIT 12", m.I("id"))
		if err != nil {
			return err
		}
		m["faces"] = ss
	}
	return nil
}

// desk is the first page after signing in: what waits for this person.
func (s *service) desk(c *ctx) (string, Row, error) {
	args := func(more ...any) []any { return append(append([]any{c.WSID()}, seenArgs(c)...), more...) }
	turn, err := s.a.DB.All(listCols+seen+" AND m.status='running' AND EXISTS(SELECT 1 FROM seats s WHERE s.id=m.floor_seat AND s.user_id=?) ORDER BY m.floor_at LIMIT 50", args(c.UID())...)
	if err != nil {
		return "", nil, err
	}
	votes, err := s.a.DB.All("SELECT v.*,m.title FROM votes v JOIN meetings m ON m.id=v.meeting_id JOIN seats s ON s.meeting_id=m.id AND s.user_id=? AND s.status='active' WHERE m.workspace_id=? AND v.status='open' AND NOT EXISTS(SELECT 1 FROM ballots b WHERE b.vote_id=v.id AND b.seat_id=s.id) ORDER BY v.id LIMIT 50", c.UID(), c.WSID())
	if err != nil {
		return "", nil, err
	}
	held, err := s.a.DB.All(listCols+seen+" AND m.user_id=? AND (m.status='paused' OR m.status='running' AND m.floor_choose=1 AND m.mode='person') ORDER BY m.id DESC LIMIT 50", args(c.UID())...)
	if err != nil {
		return "", nil, err
	}
	live, err := s.a.DB.All(listCols+seen+" AND m.status='running' ORDER BY m.id DESC LIMIT 20", args()...)
	if err != nil {
		return "", nil, err
	}
	done, err := s.a.DB.All(listCols+seen+" AND m.status='ended' ORDER BY m.closed_at DESC LIMIT 6", args()...)
	if err != nil {
		return "", nil, err
	}
	tasks, err := s.a.DB.All("SELECT p.*,m.title,m.id AS mid FROM points p JOIN meetings m ON m.id=p.meeting_id JOIN seats s ON s.id=p.for_seat WHERE m.workspace_id=? AND "+seen+" AND p.kind='task' AND p.status='open' AND s.user_id=? AND m.status='ended' ORDER BY p.due='',p.due,p.id LIMIT 30", args(c.UID())...)
	if err != nil {
		return "", nil, err
	}
	for _, l := range [][]Row{turn, held, live, done} {
		if err := s.faces(l); err != nil {
			return "", nil, err
		}
	}
	return "desk", Row{"Title": "Your table", "Turn": turn, "Votes": votes, "Held": held, "Live": live, "Done": done, "Tasks": tasks, "Ready": s.model(c.WSID()).Ready(), "Any": s.a.DB.Int("SELECT COUNT(*) FROM meetings WHERE workspace_id=?", c.WSID())}, nil
}

// head loads what every page of a meeting shows.
func (s *service) head(c *ctx, m Row, tab string) (Row, []Row, error) {
	ss, err := s.a.DB.All("SELECT s.*,(SELECT COALESCE(SUM(cost),0) FROM jobs j WHERE j.seat_id=s.id AND j.paid=1) AS cost,(SELECT COUNT(*) FROM jobs j WHERE j.seat_id=s.id AND j.paid=1) AS asked,(SELECT COUNT(*) FROM turns t WHERE t.seat_id=s.id AND t.side_id=0 AND t.kind='say') AS said FROM seats s WHERE s.meeting_id=? ORDER BY s.pos,s.id", m.I("id"))
	if err != nil {
		return nil, nil, err
	}
	d := Row{"Title": m.S("title"), "M": m, "Tab": tab, "Seats": ss, "Host": hosts(c, m), "Leads": leads(c, m), "HostName": s.names(c.WSID())[m.I("user_id")], "Ready": s.model(c.WSID()).Ready()}
	d["HostGone"] = s.a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role<>'viewer'", c.WSID(), m.I("user_id")) == 0
	d["Family"] = s.a.DB.Int("SELECT COUNT(*) FROM meetings m WHERE m.root_id=? AND m.workspace_id=? AND "+seen, append([]any{m.I("root_id"), c.WSID()}, seenArgs(c)...)...)
	for _, x := range ss {
		x["cost_say"] = dollars(x.I("cost"))
		if x.I("user_id") == c.UID() && x.S("status") == "active" && x.S("kind") == person && c.Can("editor") {
			d["Me"] = x
		}
		if x.I("id") == m.I("floor_seat") {
			d["Floor"] = x
		}
	}
	if m.I("parent_id") > 0 {
		d["Parent"], _ = meetingOf(s.a.DB, c, m.I("parent_id"))
	}
	return d, ss, nil
}

func (s *service) roomPage(c *ctx, typed, problem string) error {
	id := c.ID("id")
	m, err := meetingOf(s.a.DB, c, id)
	if err != nil {
		return err
	}
	if m.S("status") == setup {
		return c.Go(fmt.Sprintf("/app/meetings/%d/setup", id), "")
	}
	d, ss, err := s.head(c, m, "room")
	if err != nil {
		return err
	}
	r, err := roomOf(s.a.DB, m)
	if err != nil {
		return err
	}
	before, _ := strconv.ParseInt(c.F("before"), 10, 64)
	if before <= 0 {
		before = math.MaxInt32
	}
	ts, err := s.a.DB.All("SELECT t.*,s.name,s.color,s.title,s.kind AS seat_kind FROM turns t LEFT JOIN seats s ON s.id=t.seat_id WHERE t.meeting_id=? AND t.side_id=0 AND t.n<? ORDER BY t.n DESC LIMIT ?", id, before, pageTurns)
	if err != nil {
		return err
	}
	slices.Reverse(ts)
	shown(ts...)
	ps, err := s.a.DB.All("SELECT p.*,s.name,s.color FROM points p LEFT JOIN seats s ON s.id=p.seat_id WHERE p.meeting_id=? ORDER BY p.n", id)
	if err != nil {
		return err
	}
	for _, t := range ts {
		mine := []Row{}
		for _, p := range ps {
			if p.I("turn_n") == t.I("n") {
				mine = append(mine, p)
			}
		}
		t["points"] = mine
	}
	if len(ts) > 0 && ts[0].I("n") > 1 {
		d["Before"] = ts[0].I("n")
	}
	d["Older"] = before < math.MaxInt32
	d["Turns"], d["Board"], d["Typed"], d["Problem"] = ts, boardOf(ps), typed, problem
	hands := map[int64]string{}
	for _, h := range r.Hands {
		hands[h.Seat] = orText(h.Reason, "no reason given")
	}
	d["Hands"] = hands
	d["Table"] = table(ss, r, m, 460, 330)
	d["Stands"] = r.Stands()
	if p := r.Proposal(); p != nil {
		d["Proposal"], _ = s.a.DB.One("SELECT p.*,s.name FROM points p LEFT JOIN seats s ON s.id=p.seat_id WHERE p.meeting_id=? AND p.n=?", id, p.N)
	}
	vs, err := s.votesOf(id)
	if err != nil {
		return err
	}
	for _, v := range vs {
		if v.S("status") == "open" {
			d["Vote"] = v
			d["Voted"] = s.a.DB.Int("SELECT COUNT(*) FROM ballots b JOIN seats s ON s.id=b.seat_id WHERE b.vote_id=? AND s.user_id=?", v.I("id"), c.UID()) > 0
		}
	}
	d["Votes"] = vs
	d["Sides"], err = s.a.DB.All("SELECT d.* FROM sides d WHERE d.meeting_id=? AND "+inSide+" ORDER BY d.id DESC LIMIT 20", id, c.UID())
	if err != nil {
		return err
	}
	if j := m.I("floor_job"); j > 0 {
		job, _ := s.a.DB.One("SELECT * FROM jobs WHERE id=?", j)
		if job.S("status") == "held" && !hosts(c, m) { // the reason and the text quote private notes
			job = Row{"id": j, "status": "held"}
		}
		d["Job"] = job
	}
	d["Cost"] = dollars(s.a.DB.Int(spent+"meeting_id=?", id))
	return c.Render("room", d)
}

// boardOf groups the points by their kind.
func boardOf(ps []Row) []Row {
	out := []Row{}
	say := map[string]string{room.Proposal: "Proposals", room.Claim: "Claims", room.Objection: "Objections", room.OpenPoint: "Open points", room.Task: "Tasks"}
	for _, k := range room.Kinds {
		open, shut := []Row{}, []Row{}
		for _, p := range ps {
			if p.S("kind") != k {
				continue
			}
			if p.S("status") == "open" {
				open = append(open, p)
			} else {
				shut = append(shut, p)
			}
		}
		if len(open)+len(shut) > 0 {
			out = append(out, Row{"kind": k, "title": say[k], "open": open, "shut": shut})
		}
	}
	return out
}

// votesOf lists the votes of a meeting. How somebody voted is only in it once the vote is closed.
func (s *service) votesOf(id int64) ([]Row, error) {
	vs, err := s.a.DB.All("SELECT * FROM votes WHERE meeting_id=? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		os := strings.Split(v.S("options"), "\n")
		v["opts"], v["need_say"] = os, needs[v.S("need")]
		bs, err := s.a.DB.All("SELECT b.*,s.name,s.color,s.title FROM ballots b JOIN seats s ON s.id=b.seat_id WHERE b.vote_id=? ORDER BY s.pos,s.id", v.I("id"))
		if err != nil {
			return nil, err
		}
		if v.S("status") != "closed" {
			in := []string{}
			for _, b := range bs {
				in = append(in, b.S("name"))
			}
			if v.S("status") == "open" {
				v["in"] = in
			}
			continue
		}
		_, res := Count(len(os), v.S("need"), bs)
		share := []int{}
		for _, n := range res {
			share = append(share, 100*n/max(1, len(bs)))
		}
		v["res"], v["share"] = res, share
		if w := v.I("winner"); w >= 0 {
			v["won"] = os[w]
		}
		other := []Row{}
		for _, b := range bs {
			b["said"] = "abstained"
			if n := b.I("choice"); n >= 0 && n < int64(len(os)) {
				b["said"] = os[n]
			}
			b["dissent"] = v.I("winner") >= 0 && b.I("choice") != v.I("winner")
			if b["dissent"] == true {
				other = append(other, b)
			}
		}
		v["ballots"], v["other"] = bs, other
	}
	return vs, nil
}

// table draws the meeting: seats around a table, who has the floor, who raises a hand, who supports the proposal, and
// lines between people who spoke after one another.
func table(ss []Row, r *room.Room, m Row, w, h float64) template.HTML {
	n := len(ss)
	if n == 0 {
		return ""
	}
	b := strings.Builder{}
	cx, cy, rx, ry := w/2, h/2-6, w/2-62, h/2-52
	at := map[int64][2]float64{}
	for i, s := range ss {
		t := 2*math.Pi*float64(i)/float64(n) - math.Pi/2
		at[s.I("id")] = [2]float64{cx + rx*math.Cos(t), cy + ry*math.Sin(t)}
	}
	fmt.Fprintf(&b, `<svg class="table" viewBox="0 0 %.0f %.0f" role="img" aria-label="The table with %d participants"><ellipse class="top" cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f"/>`, w, h, n, cx, cy, rx-24, ry-24)
	links, last, most := map[[2]int64]int{}, int64(0), 0
	if r != nil {
		for _, t := range r.Turns[max(0, len(r.Turns)-60):] {
			if t.Note || t.Pass {
				continue
			}
			if last != 0 && last != t.Seat {
				k := [2]int64{min(last, t.Seat), max(last, t.Seat)}
				links[k]++
				most = max(most, links[k])
			}
			last = t.Seat
		}
	}
	for _, x := range ss {
		for _, y := range ss {
			if c := links[[2]int64{x.I("id"), y.I("id")}]; c > 0 {
				p, q := at[x.I("id")], at[y.I("id")]
				fmt.Fprintf(&b, `<path class="follow" d="M%.1f %.1fQ%.1f %.1f %.1f %.1f" stroke-width="%.1f"/>`, p[0], p[1], cx, cy, q[0], q[1], 1+4*float64(c)/float64(most))
			}
		}
	}
	stands := map[int64]int{}
	hand := map[int64]bool{}
	if r != nil {
		stands = r.Stands()
		for _, x := range r.Hands {
			hand[x.Seat] = true
		}
	}
	size := 25.0
	if n > 9 {
		size = 18
	}
	for _, s := range ss {
		p, cls := at[s.I("id")], "seat c"+strconv.FormatInt(s.I("color")%8, 10)
		if s.S("status") != "active" {
			cls += " left"
		}
		if m.S("status") != ended && s.I("id") == m.I("floor_seat") {
			cls += " floor"
		}
		fmt.Fprintf(&b, `<g class="%s"><title>%s</title>`, cls, html.EscapeString(s.S("name")))
		if strings.HasSuffix(cls, "floor") {
			fmt.Fprintf(&b, `<circle class="ring" cx="%.1f" cy="%.1f" r="%.1f"/>`, p[0], p[1], size+6)
		}
		fmt.Fprintf(&b, `<circle class="face" cx="%.1f" cy="%.1f" r="%.1f"/><text class="ini" x="%.1f" y="%.1f">%s</text>`, p[0], p[1], size, p[0], p[1]+size*.27, html.EscapeString(initials(s.S("name"))))
		y := p[1] + size + 19
		if n <= 14 {
			fmt.Fprintf(&b, `<text class="nm" x="%.1f" y="%.1f">%s</text>`, p[0], y, html.EscapeString(cutName(s.S("name"))))
		}
		if hand[s.I("id")] {
			fmt.Fprintf(&b, `<path class="hand" d="M%.1f %.1fv-15"/><circle class="hand" cx="%.1f" cy="%.1f" r="4"/>`, p[0]+size*.8, p[1]-size*.6, p[0]+size*.8, p[1]-size*.6-17)
		}
		if v := stands[s.I("id")]; v == 1 {
			fmt.Fprintf(&b, `<g transform="translate(%.1f %.1f)"><circle class="yes" r="9"/><path class="mark" d="M-4 0l3 3 5-6"/></g>`, p[0]-size*.78, p[1]-size*.78)
		} else if v == -1 {
			fmt.Fprintf(&b, `<g transform="translate(%.1f %.1f)"><circle class="no" r="9"/><path class="mark" d="M-3-3l6 6m0-6l-6 6"/></g>`, p[0]-size*.78, p[1]-size*.78)
		}
		b.WriteString(`</g>`)
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String()) //nolint:gosec // every text in it is escaped above
}

func initials(s string) string {
	out := []rune{}
	for _, w := range strings.Fields(s) {
		if len(out) < 2 {
			out = append(out, []rune(w)[0])
		}
	}
	return strings.ToUpper(string(out))
}

func (s *service) turnPage(c *ctx) error {
	m, err := meetingOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	d, _, err := s.head(c, m, "room")
	if err != nil {
		return err
	}
	t, err := s.a.DB.One("SELECT t.*,s.name,s.color,s.title,s.kind AS seat_kind FROM turns t LEFT JOIN seats s ON s.id=t.seat_id WHERE t.meeting_id=? AND t.side_id=0 AND t.n=?", m.I("id"), c.ID("n"))
	if err != nil {
		return err
	}
	if t == nil {
		return platform.ErrNotFound
	}
	shown(t)
	d["T"], d["Sentences"] = t, room.Sentences(t.S("body"))
	d["Points"], err = s.a.DB.All("SELECT p.*,u.name AS by_name,k.name AS closer FROM points p LEFT JOIN users u ON u.id=p.user_id LEFT JOIN users k ON k.id=p.closed_by WHERE p.meeting_id=? AND p.turn_n=? ORDER BY p.n", m.I("id"), t.I("n"))
	if err != nil {
		return err
	}
	d["Job"], err = s.a.DB.One("SELECT model,tokens,cost,step,ended_at-started_at AS took FROM jobs WHERE id=?", t.I("job_id"))
	d["Dollars"] = dollars(d["Job"].(Row).I("cost"))
	return errOr(err, func() error { return c.Render("turn", d) })
}

func errOr(err error, fn func() error) error {
	if err != nil {
		return err
	}
	return fn()
}

// requests is the log of what was sent to a language model. Texts of side talks are never in it, and what repeats
// private notes is shown to the host alone.
func (s *service) requests(c *ctx) error {
	m, err := meetingOf(s.a.DB, c, c.ID("id"))
	if err != nil {
		return err
	}
	d, _, err := s.head(c, m, "requests")
	if err != nil {
		return err
	}
	js, err := s.a.DB.All("SELECT j.*,s.name,s.color FROM jobs j LEFT JOIN seats s ON s.id=j.seat_id WHERE j.meeting_id=? ORDER BY j.id DESC LIMIT 200", m.I("id"))
	if err != nil {
		return err
	}
	for _, j := range js {
		j["money"] = dollars(j.I("cost"))
		unused := j.S("status") == "late" || j.S("status") == "dropped" || j.S("status") == "held" || j.S("status") == "failed"
		if !hosts(c, m) || !unused || j.S("kind") != "speak" {
			j["raw"] = ""
		}
		if !hosts(c, m) && (j.S("status") == "held" || strings.HasPrefix(j.S("say"), "It repeats")) {
			j["say"] = "It seems to repeat private notes."
		}
	}
	d["Jobs"] = js
	d["Total"], d["Tokens"] = dollars(s.a.DB.Int(spent+"meeting_id=?", m.I("id"))), s.a.DB.Int("SELECT SUM(tokens) FROM jobs WHERE paid=1 AND meeting_id=?", m.I("id"))
	d["Priced"] = s.a.DB.Int("SELECT COUNT(*) FROM prices WHERE workspace_id=? AND model=?", c.WSID(), s.model(c.WSID()).Name) > 0
	return c.Render("requests", d)
}

const minuteForm = "2006-01-02T15:04"

// minute reads the value of a date and time field, in UTC. It is 0 for an empty or wrong value.
func minute(s string) int64 {
	t, err := time.Parse(minuteForm, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

func cutName(s string) string {
	if r := []rune(s); len(r) > 17 {
		return strings.TrimSpace(string(r[:16])) + "…"
	}
	return s
}
