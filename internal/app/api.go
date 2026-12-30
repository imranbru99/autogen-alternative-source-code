package app

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

func apiMeeting(m Row) Row {
	return Row{"id": m.I("id"), "title": m.S("title"), "question": m.S("question"), "status": m.S("status"), "why_paused": pausedSay(m), "outcome": m.S("outcome"), "next_speaker": m.S("mode"), "turn": m.I("turn_n"), "branch_of": m.I("parent_id"), "created_at": m.I("created_at"), "started_at": m.I("started_at"), "ended_at": m.I("closed_at")}
}

func pausedSay(m Row) string {
	if m.S("status") == paused {
		return m.S("halt")
	}
	return ""
}

func (s *service) apiRoutes() {
	a := s.a
	a.API("GET /api/v1/meetings", "viewer", func(c *ctx) error {
		ms, err := a.DB.All("SELECT m.* FROM meetings m WHERE m.workspace_id=? AND "+seen+" ORDER BY m.id DESC LIMIT 200", append([]any{c.WSID()}, seenArgs(c)...)...)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, m := range ms {
			out = append(out, apiMeeting(m))
		}
		return c.JSON(200, Row{"data": out})
	})
	a.API("GET /api/v1/meetings/{id}", "viewer", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		after, _ := strconv.ParseInt(c.F("after"), 10, 64)
		ss, err := a.DB.All("SELECT id,name,title,kind,status FROM seats WHERE meeting_id=? ORDER BY pos,id", m.I("id"))
		if err != nil {
			return err
		}
		names, people := map[int64]string{}, []Row{}
		for _, x := range ss {
			names[x.I("id")] = x.S("name")
			people = append(people, Row{"name": x.S("name"), "title": x.S("title"), "spoken_by": x.S("kind"), "status": x.S("status")})
		}
		ts, err := a.DB.All("SELECT * FROM turns WHERE meeting_id=? AND side_id=0 AND n>? ORDER BY n LIMIT 500", m.I("id"), after)
		if err != nil {
			return err
		}
		turns := []Row{}
		for _, t := range ts {
			turns = append(turns, Row{"n": t.I("n"), "participant": names[t.I("seat_id")], "kind": strings.Replace(t.S("kind"), "passed", "pass", 1), "text": t.S("body"), "looked_up": t.S("evidence"), "why": t.S("why"), "at": t.I("created_at")})
		}
		ps, err := a.DB.All("SELECT * FROM points WHERE meeting_id=? ORDER BY n", m.I("id"))
		if err != nil {
			return err
		}
		board := []Row{}
		for _, p := range ps {
			board = append(board, Row{"number": p.I("n"), "kind": p.S("kind"), "text": p.S("quote"), "participant": names[p.I("seat_id")], "turn": p.I("turn_n"), "answers": p.I("against"), "for": orText(names[p.I("for_seat")], p.S("for_name")), "due": p.S("due"), "status": p.S("status")})
		}
		o := apiMeeting(m)
		o["floor"], o["floor_why"] = names[m.I("floor_seat")], m.S("floor_why")
		o["participants"], o["turns"], o["board"] = people, turns, board
		return c.JSON(200, o)
	})
	a.API("GET /api/v1/meetings/{id}/minutes", "viewer", func(c *ctx) error {
		m, err := meetingOf(a.DB, c, c.ID("id"))
		if err != nil {
			return err
		}
		x, err := s.minutes(m)
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"id": m.I("id"), "status": m.S("status"), "markdown": x.Text()})
	})
	a.API("POST /api/v1/meetings", "editor", func(c *ctx) error {
		in := map[string]any{}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return userErr("Send a JSON object.")
		}
		r := Row{"title": line(text(in["title"], 160), 160), "question": text(in["question"], 1000), "background": text(in["background"], 8000), "format": orText(text(in["format"], 60), "decide")}
		if in["private"] == true {
			r["private"] = 1
		}
		id, err := s.create(c, r)
		if err != nil {
			return err
		}
		return c.JSON(201, Row{"id": id, "status": setup})
	})
	a.API("POST /api/v1/meetings/{id}/turns", "editor", func(c *ctx) error {
		in := map[string]any{}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return userErr("Send a JSON object.")
		}
		err := s.speak(c, c.ID("id"), text(in["text"], longestTurn+1), strconv.FormatInt(whole(in["after"], -1), 10))
		m, e := meetingOf(a.DB, c, c.ID("id"))
		if errors.Is(err, errStale) && e == nil {
			return c.JSON(409, Row{"error": "The conversation has moved on. Read the new turns and decide again.", "turn": m.I("turn_n")})
		}
		if err != nil {
			return err
		}
		if e != nil {
			return e
		}
		return c.JSON(201, Row{"status": m.S("status"), "turn": m.I("turn_n")})
	})
}
