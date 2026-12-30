package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
)

// inSide is the condition under which a person takes part in a side talk d. Nobody else can read it, not even the
// host of the meeting.
const inSide = "EXISTS(SELECT 1 FROM side_seats x JOIN seats s ON s.id=x.seat_id WHERE x.side_id=d.id AND s.user_id=? AND s.kind='person' AND s.status='active' AND " + here + ")"

func sideOf(db reader, uid, meeting, id int64) (Row, error) {
	d, err := db.One("SELECT d.* FROM sides d WHERE d.id=? AND d.meeting_id=? AND "+inSide, id, meeting, uid)
	if err == nil && d == nil {
		err = platform.ErrNotFound
	}
	return d, err
}

func (s *service) sideRoutes() {
	a := s.a
	// side runs a change of an open side talk on behalf of somebody who takes part in it.
	side := func(c *ctx, fn func(x *act, d, seat Row) error) error {
		return s.do(c, c.ID("id"), func(x *act) error {
			d, err := sideOf(x.store, c.UID(), x.m.I("id"), c.ID("side"))
			if err != nil {
				return err
			}
			if d.S("status") != "open" {
				return userErr("This side talk is closed.")
			}
			seat, err := x.mySeat()
			if err != nil {
				return err
			}
			return fn(x, d, seat)
		})
	}
	here := func(c *ctx) string { return fmt.Sprintf("/app/meetings/%d/sides/%d", c.ID("id"), c.ID("side")) }
	a.Member("POST /app/meetings/{id}/sides", "editor", func(c *ctx) error {
		id := int64(0)
		title := line(c.F("title"), 160)
		err := s.do(c, c.ID("id"), func(x *act) error {
			me, err := x.mySeat()
			if err != nil {
				return err
			}
			if x.m.S("status") == ended || x.m.S("status") == setup {
				return userErr("A side talk needs a meeting that has begun and has not ended.")
			}
			with := []int64{me.I("id")}
			for _, v := range c.R.Form["with"] {
				n, _ := strconv.ParseInt(v, 10, 64)
				o, err := x.seat(n)
				if err != nil {
					return err
				}
				if o.S("status") == "active" && o.S("kind") != written && !slices.Contains(with, n) {
					with = append(with, n)
				}
			}
			if title == "" || len(with) < 2 {
				return userErr("A side talk needs a subject and at least one other participant. Participants with written lines cannot join.")
			}
			if id, err = x.Insert("sides", Row{"meeting_id": x.m.I("id"), "user_id": c.UID(), "title": title, "at_n": x.m.I("turn_n"), "created_at": s.now()}); err != nil {
				return err
			}
			for _, n := range with {
				if err := x.Run("INSERT INTO side_seats(side_id,seat_id) VALUES(?,?)", id, n); err != nil {
					return err
				}
				o, _ := x.seat(n)
				x.notify(o.I("user_id"), me.S("name")+" asks you to a side talk", fmt.Sprintf("/app/meetings/%d/sides/%d", x.m.I("id"), id))
			}
			return nil
		})
		if err != nil {
			return s.back(c, "", err)
		}
		return c.Go(fmt.Sprintf("/app/meetings/%d/sides/%d", c.ID("id"), id), "Only the people in this side talk can read it.")
	})
	a.Member("GET /app/meetings/{id}/sides/{side}", "viewer", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		d, err := sideOf(a.DB, c.UID(), m.I("id"), c.ID("side"))
		if err != nil {
			return err
		}
		ts, err := a.DB.All("SELECT t.*,s.name,s.color,s.kind AS seat_kind FROM turns t LEFT JOIN seats s ON s.id=t.seat_id WHERE t.side_id=? ORDER BY t.n", d.I("id"))
		if err != nil {
			return err
		}
		ss, err := a.DB.All("SELECT s.* FROM side_seats x JOIN seats s ON s.id=x.seat_id WHERE x.side_id=? ORDER BY s.pos,s.id", d.I("id"))
		if err != nil {
			return err
		}
		js, err := a.DB.All("SELECT j.*,s.name FROM jobs j JOIN seats s ON s.id=j.seat_id WHERE j.side_id=? ORDER BY j.id DESC LIMIT 1", d.I("id"))
		if err != nil {
			return err
		}
		shown(ts...)
		return c.Render("side", Row{"Title": d.S("title"), "M": m, "D": d, "Turns": ts, "Seats": ss, "Jobs": js, "Ready": s.model(c.WSID()).Ready()})
	})
	a.Member("POST /app/meetings/{id}/sides/{side}/say", "editor", func(c *ctx) error {
		err := side(c, func(x *act, d, seat Row) error {
			x.still = true
			b := clean(c.F("body"), longestTurn)
			if b == "" {
				return userErr("Write something first.")
			}
			if _, err := x.add(turn{Seat: seat.I("id"), User: c.UID(), Side: d.I("id"), Kind: "say", Body: b}, 0, 0); err != nil {
				return err
			}
			to, _ := strconv.ParseInt(c.F("ask"), 10, 64)
			if to == 0 {
				return nil
			}
			o, err := x.One("SELECT s.* FROM side_seats x JOIN seats s ON s.id=x.seat_id WHERE x.side_id=? AND s.id=? AND s.kind='model' AND s.status='active'", d.I("id"), to)
			if err != nil {
				return err
			}
			if o == nil {
				return userErr("Only participants played by a language model can be asked for an answer.")
			}
			if !s.model(c.WSID()).Ready() {
				return userErr("No language model is connected. A manager can connect one under Settings.")
			}
			if x.Int("SELECT COUNT(*) FROM jobs WHERE side_id=? AND status IN ('waiting','running')", d.I("id")) > 0 {
				return userErr("An answer is already on its way.")
			}
			_, err = x.queue("side", to, d.I("id"), 0, 1, "")
			return err
		})
		if err != nil {
			return err
		}
		return c.Go(here(c), "")
	})
	a.Member("POST /app/meetings/{id}/sides/{side}/bring", "editor", func(c *ctx) error {
		return s.back(c, "The summary is in the conversation, and the side talk is closed.", side(c, func(x *act, d, seat Row) error {
			b := clean(c.F("body"), 3000)
			if b == "" {
				return userErr("Write what the others should know, also if nothing came of it.")
			}
			ns, err := x.All("SELECT s.name FROM side_seats x JOIN seats s ON s.id=x.seat_id WHERE x.side_id=? ORDER BY s.pos,s.id", d.I("id"))
			if err != nil {
				return err
			}
			who := []string{}
			for _, n := range ns {
				who = append(who, n.S("name"))
			}
			if _, err := x.add(turn{Seat: seat.I("id"), User: c.UID(), Kind: "side", Body: b, Why: "From the side talk “" + d.S("title") + "” of " + strings.Join(who, ", ")}, 0, 0); err != nil {
				return err
			}
			return x.Run("UPDATE sides SET status='closed',closed_at=? WHERE id=?", s.now(), d.I("id"))
		}))
	})
}
