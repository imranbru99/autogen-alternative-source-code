package app

import (
	"fmt"
	"slices"
	"strconv"
)

// branch copies a meeting up to a turn. The new one is paused, so the host can change the rules or the participants
// before it goes on. The old one stays as it is. Side talks are not copied: they belong to those who took part.
func (s *service) branch(c *ctx, id, n int64) (int64, error) {
	to := int64(0)
	if err := s.a.Spend(c.WSID(), "meetings", 1); err != nil {
		return 0, err
	}
	err := s.host(c, id, func(x *act) error {
		x.still = true
		m := x.m
		if n < 0 || n > m.I("turn_n") || m.S("status") == setup {
			return userErr("Choose a turn of this meeting.")
		}
		fresh := Row{}
		for k, v := range m {
			fresh[k] = v
		}
		for _, k := range []string{"id", "rev"} {
			delete(fresh, k)
		}
		points := x.Int("SELECT MAX(n) FROM points WHERE meeting_id=? AND turn_n<=?", id, n)
		for k, v := range (Row{"status": paused, "halt_kind": "branch", "halt": fmt.Sprintf("This branch begins after turn %d. Change what should be different, then go on.", n), "outcome": "", "short": "", "share": "", "share_until": 0, "floor_seat": 0, "floor_why": "", "floor_choose": 0, "floor_called": 0, "floor_job": 0, "turn_n": n, "point_n": points, "parent_id": id, "fork_n": n, "created_at": s.now(), "closed_at": 0, "title": m.S("title")}) {
			fresh[k] = v
		}
		if m.I("ends_at") > 0 && m.I("ends_at") <= s.now() {
			fresh["ends_at"] = 0
		}
		fresh["circles_from"] = min(m.I("circles_from"), n)
		var err error
		if to, err = x.Insert("meetings", fresh); err != nil {
			return err
		}
		seats := map[int64]int64{}
		ss, err := x.All("SELECT * FROM seats WHERE meeting_id=? ORDER BY pos,id", id)
		if err != nil {
			return err
		}
		for _, o := range ss {
			old := o.I("id")
			delete(o, "id")
			o["meeting_id"] = to
			if o.S("kind") == written { // lines spoken after the turn can be spoken again
				o["script_at"] = x.Int("SELECT COUNT(*) FROM turns WHERE meeting_id=? AND side_id=0 AND seat_id=? AND n<=? AND user_id=0 AND job_id=0 AND NOT (kind IN ('pass','passed') AND body='pass')", id, old, n)
				if m.S("mode") == "chair" && m.I("chair_seat") == old {
					o["script_at"] = o.I("script_at") + x.Int("SELECT COUNT(*) FROM turns WHERE meeting_id=? AND side_id=0 AND chosen=1 AND n<=?", id, n)
				}
				o["script_at"] = min(o.I("script_at"), int64(len(paragraphs(o.S("script")))))
			}
			if seats[old], err = x.Insert("seats", o); err != nil {
				return err
			}
			if err := x.Run("INSERT INTO seat_reads(seat_id,kind,item_id) SELECT ?,kind,item_id FROM seat_reads WHERE seat_id=?", seats[old], old); err != nil {
				return err
			}
		}
		copyRows := func(table, where string, fix func(Row), args ...any) error {
			rs, err := x.All("SELECT * FROM "+table+" WHERE meeting_id=? AND "+where+" ORDER BY id", append([]any{id}, args...)...)
			if err != nil {
				return err
			}
			for _, r := range rs {
				delete(r, "id")
				r["meeting_id"] = to
				fix(r)
				if _, err := x.Insert(table, r); err != nil {
					return err
				}
			}
			return nil
		}
		if err := copyRows("rules", "1=1", func(r Row) { r["seat_id"], r["then_seat"] = seats[r.I("seat_id")], seats[r.I("then_seat")] }); err != nil {
			return err
		}
		if err := copyRows("turns", "side_id=0 AND n<=?", func(r Row) {
			r["seat_id"], r["asks"], r["job_id"] = seats[r.I("seat_id")], seats[r.I("asks")], 0
		}, n); err != nil {
			return err
		}
		if err := copyRows("points", "turn_n<=?", func(r Row) {
			r["seat_id"], r["for_seat"] = seats[r.I("seat_id")], seats[r.I("for_seat")]
			if r.I("closed_n") > n {
				r["status"], r["note"], r["closed_by"], r["closed_n"] = "open", "", 0, 0
			}
		}, n); err != nil {
			return err
		}
		vs, err := x.All("SELECT * FROM votes WHERE meeting_id=? AND status='closed' AND turn_n<=? ORDER BY id", id, n)
		if err != nil {
			return err
		}
		for _, v := range vs {
			old := v.I("id")
			delete(v, "id")
			v["meeting_id"] = to
			vid, err := x.Insert("votes", v)
			if err != nil {
				return err
			}
			bs, err := x.All("SELECT * FROM ballots WHERE vote_id=?", old)
			if err != nil {
				return err
			}
			for _, b := range bs {
				b["vote_id"], b["seat_id"] = vid, seats[b.I("seat_id")]
				if _, err := x.Insert("ballots", b); err != nil {
					return err
				}
			}
		}
		if err := copyRows("rehearsals", "1=1", func(Row) {}); err != nil {
			return err
		}
		return x.Run("UPDATE meetings SET chair_seat=?,phrase_seat=? WHERE id=?", seats[m.I("chair_seat")], seats[m.I("phrase_seat")], to)
	})
	if err != nil {
		s.a.Meter(c.WSID(), "meetings", -1)
	}
	return to, err
}

func (s *service) branchRoutes() {
	a := s.a
	a.Member("POST /app/meetings/{id}/branch", "editor", func(c *ctx) error {
		n, err := strconv.ParseInt(c.F("n"), 10, 64)
		if err != nil {
			return userErr("Choose a turn of this meeting.")
		}
		id, err := s.branch(c, c.ID("id"), n)
		if err != nil {
			return s.back(c, "", err)
		}
		return c.Go(fmt.Sprintf("/app/meetings/%d", id), "This is a second course of the meeting. The first one is unchanged.")
	})
	a.Member("GET /app/meetings/{id}/compare", "viewer", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		d, _, err := s.head(c, m, "compare")
		if err != nil {
			return err
		}
		fam, err := a.DB.All("SELECT m.* FROM meetings m WHERE m.root_id=? AND m.workspace_id=? AND "+seen+" ORDER BY m.id LIMIT 100", append([]any{m.I("root_id"), c.WSID()}, seenArgs(c)...)...)
		if err != nil {
			return err
		}
		with, _ := strconv.ParseInt(c.F("with"), 10, 64)
		if with == 0 {
			with = m.I("parent_id")
		}
		at := slices.IndexFunc(fam, func(r Row) bool { return r.I("id") == with && with != m.I("id") })
		if at < 0 {
			at = slices.IndexFunc(fam, func(r Row) bool { return r.I("id") != m.I("id") })
		}
		d["Others"] = fam
		if at < 0 {
			return c.Render("compare", d)
		}
		sides := []Row{}
		all := [][]Row{}
		for _, x := range []Row{fam[at], m} {
			ts, err := a.DB.All("SELECT t.*,s.name,s.color FROM turns t LEFT JOIN seats s ON s.id=t.seat_id WHERE t.meeting_id=? AND t.side_id=0 ORDER BY t.n", x.I("id"))
			if err != nil {
				return err
			}
			shown(ts...)
			mi, err := s.minutes(x)
			if err != nil {
				return err
			}
			all = append(all, ts)
			sides = append(sides, Row{"M": x, "X": mi, "Cost": dollars(a.DB.Int(spent+"meeting_id=?", x.I("id")))})
		}
		same := 0
		for same < len(all[0]) && same < len(all[1]) && all[0][same].S("body") == all[1][same].S("body") && all[0][same].S("name") == all[1][same].S("name") {
			same++
		}
		for i := range sides {
			rest := all[i][same:]
			sides[i]["More"] = max(0, len(rest)-100)
			sides[i]["Turns"] = rest[:min(len(rest), 100)]
		}
		d["Two"], d["Same"], d["With"] = sides, same, fam[at].I("id")
		return c.Render("compare", d)
	})
}
