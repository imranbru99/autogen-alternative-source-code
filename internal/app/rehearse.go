package app

import (
	"fmt"
	"slices"

	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

var endings = map[string]string{"": "I do not mind", "agreement": "it ends by agreement", "phrase": "it ends with the closing words", "circles": "it is held because it goes in circles", "turns": "it is held at the number of turns", "quiet": "it is held because nobody has anything to add", "open": "it has not ended"}

// play runs a rehearsal against the present rules. It stores nothing and asks nobody.
func (s *service) play(m, r Row) (Row, error) {
	x, err := roomOf(s.a.DB, m)
	if err != nil {
		return nil, err
	}
	for i := range x.Seats { // everybody is there at a rehearsal, except those who left for good
		x.Seats[i].Person = false
	}
	out := Row{"id": r.I("id"), "name": r.S("name"), "script": r.S("script"), "ends": r.S("ends"), "ends_say": endings[r.S("ends")]}
	if len(x.Seats) == 0 {
		out["bad"] = "The table is empty."
		return out, nil
	}
	ls, err := room.Script(r.S("script"), x.Seats)
	if err != nil {
		out["bad"] = "The script cannot be read: " + err.Error() + "."
		return out, nil
	}
	rep := room.Rehearse(*x, ls)
	names := map[int64]string{}
	for _, t := range x.Seats {
		names[t.ID] = t.Name
	}
	wrong, beats := 0, []Row{}
	for i, b := range rep.Beats {
		if !b.OK {
			wrong++
		}
		beats = append(beats, Row{"n": i + 1, "name": names[b.Seat], "body": b.Body, "ok": b.OK, "got": orText(names[b.Got], "nobody"), "why": b.Why, "choice": b.Choice})
	}
	out["beats"], out["wrong"], out["left"] = beats, wrong, rep.Left
	kind := "open"
	if rep.Ended {
		kind = rep.End.Kind
		out["end"] = rep.End.Why
	}
	out["end_ok"] = r.S("ends") == "" || r.S("ends") == kind
	out["ok"] = wrong == 0 && out["end_ok"] == true && rep.Left == 0
	return out, nil
}

func (s *service) rehearsalRoutes() {
	a := s.a
	page := func(c *ctx, in Row, problem string) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		d, _, err := s.head(c, m, "rehearse")
		if err != nil {
			return err
		}
		rs, err := a.DB.All("SELECT * FROM rehearsals WHERE meeting_id=? ORDER BY id LIMIT 50", m.I("id"))
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			p, err := s.play(m, r)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		if in.S("script") != "" && problem == "" {
			if d["Try"], err = s.play(m, in); err != nil {
				return err
			}
		}
		d["Rows"], d["In"], d["Problem"], d["Endings"] = out, in, problem, endings
		return c.Render("rehearse", d)
	}
	a.Member("GET /app/meetings/{id}/rehearse", "viewer", func(c *ctx) error { return page(c, Row{}, "") })
	a.Member("POST /app/meetings/{id}/rehearse", "editor", func(c *ctx) error {
		in := Row{"name": line(c.F("name"), 120), "script": clean(c.F("script"), 30000), "ends": c.F("ends")}
		if _, ok := endings[in.S("ends")]; !ok || in.S("script") == "" {
			return page(c, in, "Write the lines of the rehearsal.")
		}
		if c.F("keep") != "1" {
			return page(c, in, "")
		}
		if in.S("name") == "" {
			return page(c, in, "Give the rehearsal a name to keep it.")
		}
		err := s.host(c, c.ID("id"), func(x *act) error {
			x.still = true
			if x.Int("SELECT COUNT(*) FROM rehearsals WHERE meeting_id=?", x.m.I("id")) >= 50 {
				return userErr("A meeting keeps at most 50 rehearsals.")
			}
			_, err := x.Insert("rehearsals", Row{"meeting_id": x.m.I("id"), "user_id": c.UID(), "name": in["name"], "script": in["script"], "ends": in["ends"], "created_at": s.now()})
			return err
		})
		if u, ok := err.(platform.UserError); ok {
			return page(c, in, u.Error())
		}
		return s.back2(c, "/rehearse", "Kept. It is played again whenever this page is opened.", err)
	})
	a.Member("POST /app/meetings/{id}/rehearse/{rehearsal}/delete", "editor", func(c *ctx) error {
		return s.back2(c, "/rehearse", "Deleted.", s.host(c, c.ID("id"), func(x *act) error {
			x.still = true
			return x.Run("DELETE FROM rehearsals WHERE id=? AND meeting_id=?", c.ID("rehearsal"), x.m.I("id"))
		}))
	})
}

func (s *service) formatRoutes() {
	a := s.a
	a.Member("GET /app/formats", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT f.*,u.name AS by_name FROM formats f LEFT JOIN users u ON u.id=f.user_id WHERE f.workspace_id=? ORDER BY f.name,f.id", c.WSID())
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["f"] = formatOf(r)
		}
		return c.Render("formats", Row{"Title": "Formats", "Own": rs, "Built": builtin, "Modes": modeSay})
	})
	a.Member("POST /app/meetings/{id}/format", "editor", func(c *ctx) error {
		name := line(c.F("name"), 120)
		if name == "" {
			return userErr("Give the format a name.")
		}
		err := s.host(c, c.ID("id"), func(x *act) error {
			x.still = true
			if x.Int("SELECT COUNT(*) FROM formats WHERE workspace_id=?", c.WSID()) >= 200 {
				return userErr("A workspace keeps at most 200 formats.")
			}
			f, err := x.format()
			if err != nil {
				return err
			}
			_, err = x.Insert("formats", Row{"workspace_id": c.WSID(), "user_id": c.UID(), "name": name, "about": line(c.F("about"), 300), "body": f, "created_at": s.now()})
			return err
		})
		if err != nil {
			return s.back(c, "", err)
		}
		return c.Go("/app/formats", "Kept as a format. Private notes, people and written lines are not in it.")
	})
	a.Member("POST /app/formats/{id}/delete", "editor", func(c *ctx) error {
		r, err := a.Record("formats", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if r.I("user_id") != c.UID() && !c.Can("manager") {
			return platform.ErrForbidden
		}
		if _, err := a.DB.Run("DELETE FROM formats WHERE id=? AND workspace_id=?", r.I("id"), c.WSID()); err != nil {
			return err
		}
		return c.Go("/app/formats", "Deleted. Meetings that were made from it stay.")
	})
}

func (s *service) costRoutes() {
	a := s.a
	a.Member("GET /app/costs", "manager", func(c *ctx) error {
		from := s.month()
		group := func(cols, join string) ([]Row, error) {
			rs, err := a.DB.All("SELECT "+cols+",COUNT(*) AS n,SUM(j.tokens) AS tokens,SUM(j.cost) AS cost FROM jobs j "+join+" WHERE j.workspace_id=? AND j.paid=1 AND j.created_at>=? GROUP BY 1,2 ORDER BY cost DESC,tokens DESC LIMIT 40", c.WSID(), from)
			for _, r := range rs {
				r["money"] = dollars(r.I("cost"))
			}
			return rs, err
		}
		// a closed meeting is counted without its name for those who may not see it
		ms, err := group("j.meeting_id AS id,m.title AS name", "JOIN meetings m ON m.id=j.meeting_id")
		if err != nil {
			return err
		}
		for _, m := range ms {
			if _, err := meetingOf(a.DB, c, m.I("id")); err != nil {
				m["name"], m["id"] = "A closed meeting", 0
			}
		}
		byModel, err := group("j.model AS name,0 AS id", "")
		if err != nil {
			return err
		}
		prices, err := a.DB.All("SELECT * FROM prices WHERE workspace_id=? ORDER BY model", c.WSID())
		if err != nil {
			return err
		}
		for _, p := range prices {
			p["money"] = money(p.I("per_million"))
		}
		now := s.model(c.WSID()).Name
		if now != "" && !slices.ContainsFunc(prices, func(p Row) bool { return p.S("model") == now }) {
			prices = append(prices, Row{"model": now, "money": "", "missing": true})
		}
		used := a.DB.Int(spent+"workspace_id=? AND created_at>=?", c.WSID(), from)
		top := a.DB.Int("SELECT month_max FROM purses WHERE workspace_id=?", c.WSID())
		return c.Render("costs", Row{"Title": "Costs", "Meetings": ms, "Models": byModel, "Prices": prices, "Used": dollars(used), "UsedN": used, "Top": money(top), "TopN": top, "TopSay": dollars(top), "Ready": s.model(c.WSID()).Ready(), "Out": a.DB.Int("SELECT COUNT(*) FROM jobs WHERE workspace_id=? AND status='running'", c.WSID())})
	})
	a.Member("POST /app/costs", "manager", func(c *ctx) error {
		top, err := readMoney(c.F("month_max"), "The monthly ceiling")
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("INSERT INTO purses(workspace_id,month_max) VALUES(?,?) ON CONFLICT(workspace_id) DO UPDATE SET month_max=excluded.month_max", c.WSID(), top); err != nil {
			return err
		}
		c.Audit("costs.ceiling", dollars(top))
		return c.Go("/app/costs", "Saved.")
	})
	a.Member("POST /app/costs/price", "manager", func(c *ctx) error {
		name := line(c.F("model"), 200)
		v, err := readMoney(c.F("price"), "The price")
		if err != nil {
			return err
		}
		if name == "" {
			return userErr("Name the model.")
		}
		if c.F("price") == "" {
			_, err = a.DB.Run("DELETE FROM prices WHERE workspace_id=? AND model=?", c.WSID(), name)
		} else {
			_, err = a.DB.Run("INSERT INTO prices(workspace_id,model,per_million) VALUES(?,?,?) ON CONFLICT(workspace_id,model) DO UPDATE SET per_million=excluded.per_million", c.WSID(), name, v)
		}
		if err != nil {
			return err
		}
		c.Audit("costs.price", fmt.Sprintf("%s %s", name, dollars(v)))
		return c.Go("/app/costs", "Saved. The price applies to requests from now on.")
	})
}
