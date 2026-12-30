package app

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

// Minutes are put together by the program from votes, the board and the outcome. No model writes them, and private
// notes and side talks are not among the sources.
type Minutes struct {
	M         Row
	Began     int64
	Ended     int64
	People    []Row // name, title, status
	Decisions []Row
	Proposals []Row // the last proposal, if the meeting ended by agreement
	Tasks     []Row
	Open      []Row
	Objects   []Row
	Claims    []Row
	Said      int64
}

func (s *service) minutes(m Row) (*Minutes, error) {
	x := &Minutes{M: m, Began: m.I("started_at"), Ended: m.I("closed_at")}
	var err error
	if x.People, err = s.a.DB.All("SELECT id,name,title,kind,status,color,user_id FROM seats WHERE meeting_id=? ORDER BY pos,id", m.I("id")); err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, p := range x.People {
		names[p.I("id")] = p.S("name")
	}
	vs, err := s.votesOf(m.I("id"))
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		if v.S("status") == "closed" {
			x.Decisions = append(x.Decisions, v)
		}
	}
	ps, err := s.a.DB.All("SELECT p.*,s.name FROM points p LEFT JOIN seats s ON s.id=p.seat_id WHERE p.meeting_id=? ORDER BY p.n", m.I("id"))
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if n := p.I("for_seat"); n > 0 {
			p["for_name"] = names[n]
		}
		open := p.S("status") == "open"
		switch p.S("kind") {
		case room.Task:
			x.Tasks = append(x.Tasks, p)
		case room.OpenPoint:
			if open {
				x.Open = append(x.Open, p)
			}
		case room.Objection:
			if open {
				x.Objects = append(x.Objects, p)
			}
		case room.Claim:
			x.Claims = append(x.Claims, p)
		case room.Proposal:
			if open {
				x.Proposals = append(x.Proposals, p)
			}
		}
	}
	x.Said = s.a.DB.Int("SELECT COUNT(*) FROM turns WHERE meeting_id=? AND side_id=0 AND kind='say'", m.I("id"))
	return x, nil
}

// outsiders rewrites the minutes for people who are not in the workspace: persons appear as their role at the table,
// also where somebody else mentioned them.
func (x *Minutes) outsiders() {
	swap := [][2]string{}
	used := map[string]int{}
	for _, p := range x.People {
		as := orText(p.S("title"), "Participant")
		used[as]++
		if p.S("kind") == person {
			if n := used[as]; n > 1 {
				as = fmt.Sprintf("%s %d", as, n)
			}
			swap = append(swap, [2]string{p.S("name"), as})
			p["name"], p["title"] = as, ""
		}
	}
	slices.SortStableFunc(swap, func(a, b [2]string) int { return len([]rune(b[0])) - len([]rune(a[0])) })
	full := len(swap)
	for i := range full { // people are often mentioned by one part of their name
		if ws := strings.Fields(swap[i][0]); len(ws) > 1 {
			for _, w := range ws {
				if len([]rune(w)) > 2 && !slices.ContainsFunc(swap, func(o [2]string) bool { return room.Same(o[0], w) }) {
					swap = append(swap, [2]string{w, swap[i][1]})
				}
			}
		}
	}
	fix := func(r Row, keys ...string) {
		for _, k := range keys {
			t := r.S(k)
			for _, w := range swap {
				t = replaceName(t, w[0], w[1])
			}
			if _, ok := r[k]; ok {
				r[k] = t
			}
		}
	}
	x.M = Row{"title": x.M["title"], "question": x.M["question"], "outcome": x.M["outcome"], "status": x.M["status"]}
	fix(x.M, "title", "question", "outcome")
	for _, l := range [][]Row{x.Tasks, x.Open, x.Objects, x.Claims, x.Proposals} {
		for _, p := range l {
			fix(p, "name", "quote", "for_name", "note")
		}
	}
	for _, v := range x.Decisions {
		fix(v, "question", "won", "result")
		os, _ := v["opts"].([]string)
		for i := range os {
			r := Row{"o": os[i]}
			fix(r, "o")
			os[i] = r.S("o")
		}
		bs, _ := v["ballots"].([]Row) // the dissenting ones are the same rows
		for _, b := range bs {
			fix(b, "name", "said", "reason")
		}
	}
}

// replaceName replaces a name where it stands as a whole word, in any letter case. It goes through the original rune
// by rune, because letters such as İ change their length in lower case.
func replaceName(text, name, as string) string {
	t, n, out := []rune(text), []rune(name), strings.Builder{}
	if len(n) == 0 {
		return text
	}
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }
	for i := 0; i < len(t); {
		if i+len(n) <= len(t) && room.Same(string(t[i:i+len(n)]), name) && t[i] != ' ' && (i == 0 || !word(t[i-1])) && (i+len(n) == len(t) || !word(t[i+len(n)])) {
			out.WriteString(as)
			i += len(n)
			continue
		}
		out.WriteRune(t[i])
		i++
	}
	return out.String()
}

// Text writes the minutes as Markdown.
func (x *Minutes) Text() string {
	b := strings.Builder{}
	day := func(n int64) string { return time.Unix(n, 0).UTC().Format("2 January 2006 15:04") + " UTC" }
	fmt.Fprintf(&b, "# %s\n\n**Question:** %s\n\n", plain(x.M.S("title")), plain(x.M.S("question")))
	if x.Began > 0 {
		fmt.Fprintf(&b, "Began %s", day(x.Began))
		if x.Ended > 0 {
			fmt.Fprintf(&b, ", ended %s", day(x.Ended))
		}
		fmt.Fprintf(&b, ". %s.\n\n", plural(x.Said, "turn"))
	}
	if x.M.S("status") == ended {
		fmt.Fprintf(&b, "## Outcome\n\n%s\n\n", plain(x.M.S("outcome")))
	} else {
		b.WriteString("The meeting has not ended yet.\n\n")
	}
	b.WriteString("## Participants\n\n")
	for _, p := range x.People {
		fmt.Fprintf(&b, "- %s", plain(p.S("name")))
		if t := p.S("title"); t != "" {
			fmt.Fprintf(&b, ", %s", plain(t))
		}
		if p.S("kind") == model {
			b.WriteString(" (language model)")
		} else if p.S("kind") == written {
			b.WriteString(" (written lines)")
		}
		if p.S("status") != "active" {
			b.WriteString(" (left early)")
		}
		b.WriteString("\n")
	}
	if len(x.Decisions) > 0 {
		b.WriteString("\n## Votes\n")
		for _, v := range x.Decisions {
			fmt.Fprintf(&b, "\n**%s**\n\n", plain(v.S("question")))
			os, _ := v["opts"].([]string)
			res, _ := v["res"].([]int)
			for i, o := range os {
				fmt.Fprintf(&b, "- %s: %d\n", plain(o), res[i])
			}
			if n := res[len(os)]; n > 0 {
				fmt.Fprintf(&b, "- Abstained: %d\n", n)
			}
			if v.S("won") != "" {
				fmt.Fprintf(&b, "\nDecided: %s\n", plain(v.S("won")))
			} else {
				b.WriteString("\nNot decided.\n")
			}
			other, _ := v["other"].([]Row)
			for _, o := range other {
				fmt.Fprintf(&b, "\n%s differs (%s): %s\n", plain(o.S("name")), plain(o.S("said")), plain(orText(o.S("reason"), "no reason given")))
			}
		}
	}
	part := func(title string, ps []Row) {
		if len(ps) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n## %s\n\n", title)
		for _, p := range ps {
			fmt.Fprintf(&b, "- #%d ", p.I("n"))
			if p.S("kind") == room.Task && p.S("for_name") != "" {
				fmt.Fprintf(&b, "%s: ", plain(p.S("for_name")))
			}
			b.WriteString(plain(p.S("quote")))
			if d := p.S("due"); d != "" {
				fmt.Fprintf(&b, " (by %s)", d)
			}
			if p.S("status") == "closed" {
				fmt.Fprintf(&b, " (closed: %s)", plain(p.S("note")))
			}
			fmt.Fprintf(&b, " (%s, turn %d)\n", plain(p.S("name")), p.I("turn_n"))
		}
	}
	part("Proposal on the table", x.Proposals)
	part("Tasks", x.Tasks)
	part("Open points", x.Open)
	part("Objections that stand", x.Objects)
	return b.String()
}

// plain keeps a text on one line and takes the meaning from signs of Markdown and HTML.
func plain(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", "&lt;", ">", "&gt;", "`", "\\`", "|", `\|`).Replace(s)
}

func send(c *ctx, name, kind, body string) error {
	c.W.Header().Set("Content-Type", kind)
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	c.W.Header().Set("X-Content-Type-Options", "nosniff")
	_, err := c.W.Write([]byte(body))
	return err
}

func (s *service) minuteRoutes() {
	a := s.a
	a.Member("GET /app/meetings/{id}/minutes", "viewer", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		d, _, err := s.head(c, m, "minutes")
		if err != nil {
			return err
		}
		x, err := s.minutes(m)
		if err != nil {
			return err
		}
		d["X"], d["Outside"] = x, c.F("as") == "outside" && hosts(c, m)
		if d["Outside"] == true {
			x.outsiders()
		}
		if m.S("share") != "" && hosts(c, m) && (m.I("share_until") == 0 || m.I("share_until") > s.now()) {
			d["Link"] = a.Cfg.BaseURL + "/m/" + a.Open(m.S("short"))
		}
		return c.Render("minutes", d)
	})
	a.Member("GET /app/meetings/{id}/minutes.md", "viewer", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		x, err := s.minutes(m)
		if err != nil {
			return err
		}
		return send(c, fmt.Sprintf("minutes-%d.md", m.I("id")), "text/markdown; charset=utf-8", x.Text())
	})
	a.Member("GET /app/meetings/{id}/turns.csv", "viewer", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		ts, err := a.DB.All("SELECT t.*,s.name,s.kind AS sk FROM turns t LEFT JOIN seats s ON s.id=t.seat_id WHERE t.meeting_id=? AND t.side_id=0 ORDER BY t.n", m.I("id"))
		if err != nil {
			return err
		}
		rec := [][]string{{"turn", "time", "participant", "spoken by", "kind", "why this participant", "text", "looked up"}}
		for _, t := range ts {
			rec = append(rec, []string{t.S("n"), time.Unix(t.I("created_at"), 0).UTC().Format(time.RFC3339), t.S("name"), t.S("sk"), t.S("kind"), t.S("why"), t.S("body"), t.S("evidence")})
		}
		return sendCSV(c, fmt.Sprintf("turns-%d.csv", m.I("id")), rec)
	})
	a.Member("GET /app/meetings/{id}/board.csv", "viewer", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		ps, err := a.DB.All("SELECT p.*,s.name,f.name AS who FROM points p LEFT JOIN seats s ON s.id=p.seat_id LEFT JOIN seats f ON f.id=p.for_seat WHERE p.meeting_id=? ORDER BY p.n", m.I("id"))
		if err != nil {
			return err
		}
		rec := [][]string{{"number", "kind", "text", "participant", "turn", "answers", "for", "due", "state", "why closed"}}
		for _, p := range ps {
			against := ""
			if p.I("against") > 0 {
				against = p.S("against")
			}
			rec = append(rec, []string{p.S("n"), p.S("kind"), p.S("quote"), p.S("name"), p.S("turn_n"), against, orText(p.S("who"), p.S("for_name")), p.S("due"), p.S("status"), p.S("note")})
		}
		return sendCSV(c, fmt.Sprintf("board-%d.csv", m.I("id")), rec)
	})
	a.Member("POST /app/meetings/{id}/share", "editor", func(c *ctx) error {
		token, msg := platform.Token(24), "Everybody who has the link can read the minutes."
		return s.back2(c, "/minutes", msg, s.host(c, c.ID("id"), func(x *act) error {
			x.still = true
			if x.m.S("status") != ended {
				return userErr("Minutes can be shared when the meeting has ended.")
			}
			days, _ := strconv.ParseInt(c.F("days"), 10, 64)
			if days < 1 || days > 365 {
				return userErr("Choose how long the link works.")
			}
			return x.set(Row{"share": platform.Hash(token), "short": a.Seal(token), "share_until": s.now() + days*86400})
		}))
	})
	a.Member("POST /app/meetings/{id}/unshare", "editor", func(c *ctx) error {
		return s.back2(c, "/minutes", "The link no longer works.", s.host(c, c.ID("id"), func(x *act) error {
			x.still = true
			return x.set(Row{"share": "", "short": "", "share_until": 0})
		}))
	})
	a.Public("GET /m/{token}", func(c *ctx) error {
		if !a.Allow("minutes:"+c.IP(), 60, time.Minute) {
			c.W.WriteHeader(http.StatusTooManyRequests)
			return userErr("Too many requests. Wait a minute.")
		}
		m, err := a.DB.One("SELECT * FROM meetings WHERE share=? AND share<>'' AND status='ended' AND share_until>?", platform.Hash(c.R.PathValue("token")), s.now())
		if err != nil {
			return err
		}
		if m == nil {
			return platform.ErrNotFound
		}
		x, err := s.minutes(m)
		if err != nil {
			return err
		}
		x.outsiders()
		c.W.Header().Set("X-Robots-Tag", "noindex, nofollow")
		c.W.Header().Set("Referrer-Policy", "no-referrer")
		c.W.Header().Set("Cache-Control", "no-store")
		return c.Render("shared", Row{"Title": x.M.S("title"), "X": x, "Hide": true})
	})
}

func sendCSV(c *ctx, name string, recs [][]string) error {
	b := strings.Builder{}
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	for _, r := range recs {
		if err := w.Write(noFormula(r)); err != nil {
			return err
		}
	}
	w.Flush()
	return send(c, name, "text/csv; charset=utf-8", b.String())
}
