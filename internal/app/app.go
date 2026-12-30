// Package app contains the product modules.
package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/autogen-alternative-source-code/internal/agent"
	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
	"github.com/imranbru99/autogen-alternative-source-code/internal/room"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

func userErr(s string) error { return platform.UserError(s) }

const schema = `
CREATE TABLE IF NOT EXISTS meetings(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, title TEXT NOT NULL, question TEXT NOT NULL, background TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'setup', halt_kind TEXT NOT NULL DEFAULT '', halt TEXT NOT NULL DEFAULT '', outcome TEXT NOT NULL DEFAULT '', short TEXT NOT NULL DEFAULT '', private INTEGER NOT NULL DEFAULT 0,
 mode TEXT NOT NULL DEFAULT 'turn', chair_seat INTEGER NOT NULL DEFAULT 0, max_turns INTEGER NOT NULL DEFAULT 40, max_cost INTEGER NOT NULL DEFAULT 0, ends_at INTEGER NOT NULL DEFAULT 0, phrase TEXT NOT NULL DEFAULT '', phrase_seat INTEGER NOT NULL DEFAULT 0, agreement INTEGER NOT NULL DEFAULT 0, circles INTEGER NOT NULL DEFAULT 1, circles_from INTEGER NOT NULL DEFAULT 0,
 floor_seat INTEGER NOT NULL DEFAULT 0, floor_why TEXT NOT NULL DEFAULT '', floor_choose INTEGER NOT NULL DEFAULT 0, floor_called INTEGER NOT NULL DEFAULT 0, floor_at INTEGER NOT NULL DEFAULT 0, floor_job INTEGER NOT NULL DEFAULT 0,
 turn_n INTEGER NOT NULL DEFAULT 0, point_n INTEGER NOT NULL DEFAULT 0, root_id INTEGER NOT NULL DEFAULT 0, parent_id INTEGER NOT NULL DEFAULT 0, fork_n INTEGER NOT NULL DEFAULT 0, share TEXT NOT NULL DEFAULT '', share_until INTEGER NOT NULL DEFAULT 0,
 rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, started_at INTEGER NOT NULL DEFAULT 0, closed_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_meetings ON meetings(workspace_id,status);
CREATE INDEX IF NOT EXISTS ix_meetings_root ON meetings(root_id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_meetings_share ON meetings(share) WHERE share<>'';
CREATE TABLE IF NOT EXISTS seats(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, pos INTEGER NOT NULL, name TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', job TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, user_id INTEGER NOT NULL DEFAULT 0,
 notes TEXT NOT NULL DEFAULT '', script TEXT NOT NULL DEFAULT '', script_at INTEGER NOT NULL DEFAULT 0, votes TEXT NOT NULL DEFAULT '', topics TEXT NOT NULL DEFAULT '', must_agree INTEGER NOT NULL DEFAULT 0, max_cost INTEGER NOT NULL DEFAULT 0, color INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'active');
CREATE INDEX IF NOT EXISTS ix_seats ON seats(meeting_id,pos);
CREATE INDEX IF NOT EXISTS ix_seats_user ON seats(user_id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_seats_user ON seats(meeting_id,user_id) WHERE user_id>0;
CREATE TABLE IF NOT EXISTS seat_reads(seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, kind TEXT NOT NULL, item_id INTEGER NOT NULL, PRIMARY KEY(seat_id,kind,item_id));
CREATE TABLE IF NOT EXISTS rules(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, pos INTEGER NOT NULL, when_kind TEXT NOT NULL, value TEXT NOT NULL DEFAULT '', seat_id INTEGER NOT NULL DEFAULT 0, then_seat INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_rules ON rules(meeting_id,pos);
CREATE TABLE IF NOT EXISTS turns(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, side_id INTEGER NOT NULL DEFAULT 0, n INTEGER NOT NULL, seat_id INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, body TEXT NOT NULL, why TEXT NOT NULL DEFAULT '', asks INTEGER NOT NULL DEFAULT 0, stance INTEGER NOT NULL DEFAULT 0, evidence TEXT NOT NULL DEFAULT '', job_id INTEGER NOT NULL DEFAULT 0, chosen INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(meeting_id,side_id,n));
CREATE TABLE IF NOT EXISTS points(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, n INTEGER NOT NULL, turn_n INTEGER NOT NULL, seat_id INTEGER NOT NULL, user_id INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, quote TEXT NOT NULL, against INTEGER NOT NULL DEFAULT 0, for_seat INTEGER NOT NULL DEFAULT 0, for_name TEXT NOT NULL DEFAULT '', due TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'open', note TEXT NOT NULL DEFAULT '', closed_by INTEGER NOT NULL DEFAULT 0, closed_n INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(meeting_id,n));
CREATE TABLE IF NOT EXISTS hands(seat_id INTEGER PRIMARY KEY REFERENCES seats(id) ON DELETE CASCADE, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, reason TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_hands ON hands(meeting_id);
CREATE TABLE IF NOT EXISTS votes(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, question TEXT NOT NULL, options TEXT NOT NULL, need TEXT NOT NULL DEFAULT 'half', ends INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'open', winner INTEGER NOT NULL DEFAULT 0, result TEXT NOT NULL DEFAULT '', turn_n INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, closed_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ux_votes_open ON votes(meeting_id) WHERE status='open';
CREATE INDEX IF NOT EXISTS ix_votes ON votes(meeting_id);
CREATE TABLE IF NOT EXISTS ballots(vote_id INTEGER NOT NULL REFERENCES votes(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL, choice INTEGER NOT NULL, reason TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, PRIMARY KEY(vote_id,seat_id));
CREATE TABLE IF NOT EXISTS sides(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, title TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'open', at_n INTEGER NOT NULL DEFAULT 0, floor_job INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, closed_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_sides ON sides(meeting_id);
CREATE TABLE IF NOT EXISTS side_seats(side_id INTEGER NOT NULL REFERENCES sides(id) ON DELETE CASCADE, seat_id INTEGER NOT NULL REFERENCES seats(id) ON DELETE CASCADE, PRIMARY KEY(side_id,seat_id));
CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, side_id INTEGER NOT NULL DEFAULT 0, vote_id INTEGER NOT NULL DEFAULT 0, seat_id INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, step INTEGER NOT NULL DEFAULT 1, found TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'waiting', model TEXT NOT NULL DEFAULT '', tokens INTEGER NOT NULL DEFAULT 0, cost INTEGER NOT NULL DEFAULT 0, paid INTEGER NOT NULL DEFAULT 0, say TEXT NOT NULL DEFAULT '', raw TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, started_at INTEGER NOT NULL DEFAULT 0, ended_at INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX IF NOT EXISTS ux_jobs_live ON jobs(meeting_id,side_id,vote_id,seat_id,kind) WHERE status IN ('waiting','running');
CREATE INDEX IF NOT EXISTS ix_jobs ON jobs(status);
CREATE INDEX IF NOT EXISTS ix_jobs_ws ON jobs(workspace_id,created_at);
CREATE INDEX IF NOT EXISTS ix_jobs_meeting ON jobs(meeting_id,id);
CREATE TABLE IF NOT EXISTS prices(workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, model TEXT NOT NULL, per_million INTEGER NOT NULL, PRIMARY KEY(workspace_id,model));
CREATE TABLE IF NOT EXISTS purses(workspace_id INTEGER PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE, month_max INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS rehearsals(id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id INTEGER NOT NULL REFERENCES meetings(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, name TEXT NOT NULL, script TEXT NOT NULL, ends TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_rehearsals ON rehearsals(meeting_id);
CREATE TABLE IF NOT EXISTS formats(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', body TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_formats ON formats(workspace_id);
`

type service struct {
	a    *platform.App
	bg   context.Context
	wake chan struct{}
	now  func() int64
	// every is the pause between two looks at the list of requests.
	every time.Duration
}

func newService(bg context.Context, a *platform.App) *service {
	return &service{a: a, bg: bg, wake: make(chan struct{}, 1), now: platform.Now, every: 2 * time.Second}
}

func (s *service) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// States of a meeting.
const (
	setup   = "setup"
	running = "running"
	paused  = "paused"
	ended   = "ended"
)

// Kinds of participants.
const (
	person  = "person"
	model   = "model"
	written = "lines"
)

// here is the condition under which the person of a seat s still takes part.
const here = "EXISTS(SELECT 1 FROM members mb JOIN users us ON us.id=mb.user_id JOIN meetings mt ON mt.id=s.meeting_id WHERE mb.workspace_id=mt.workspace_id AND mb.user_id=s.user_id AND mb.role<>'viewer' AND us.status='active')"

// seen is the condition under which a person may see a meeting m. It takes the person twice and whether the person
// owns the workspace. A closed meeting whose host has left can be opened by the owner of the workspace.
const seen = "(m.private=0 OR m.user_id=? OR EXISTS(SELECT 1 FROM seats st WHERE st.meeting_id=m.id AND st.user_id=? AND st.status='active') OR (?=1 AND NOT EXISTS(SELECT 1 FROM members mb WHERE mb.workspace_id=m.workspace_id AND mb.user_id=m.user_id AND mb.role<>'viewer')))"

func seenArgs(c *ctx) []any {
	own := 0
	if c.Can("owner") {
		own = 1
	}
	return []any{c.UID(), c.UID(), own}
}

// meetingOf loads a meeting that this person may see.
func meetingOf(db reader, c *ctx, id int64) (Row, error) {
	m, err := db.One("SELECT m.* FROM meetings m WHERE m.id=? AND m.workspace_id=? AND "+seen, append([]any{id, c.WSID()}, seenArgs(c)...)...)
	if err == nil && m == nil {
		err = platform.ErrNotFound
	}
	return m, err
}

// hosts reports whether this person set the meeting up. Only the host reads the private notes of its participants.
func hosts(c *ctx, m Row) bool { return c.Can("editor") && m.I("user_id") == c.UID() }

// leads reports whether this person may pause, continue and end the meeting.
func leads(c *ctx, m Row) bool { return c.Can("manager") || hosts(c, m) }

// act is one change of a meeting: everything in it happens or nothing.
type act struct {
	store
	s     *service
	m     Row
	uid   int64
	after []func()
	// still keeps settle from moving the conversation on.
	still bool
}

func (a *act) later(fn func()) { a.after = append(a.after, fn) }

// change is the only way to alter a meeting. load finds it inside the transaction.
func (s *service) change(uid int64, load func(store) (Row, error), fn func(*act) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	x := &act{store: store{t}, s: s, uid: uid}
	if x.m, err = load(x.store); err != nil {
		return err
	}
	if err := fn(x); err != nil {
		return err
	}
	if !x.still {
		if err := x.settle(); err != nil {
			return err
		}
	}
	if err := x.Run("UPDATE meetings SET rev=rev+1 WHERE id=?", x.m.I("id")); err != nil {
		return err
	}
	if err := t.Commit(); err != nil {
		return err
	}
	for _, f := range x.after {
		f()
	}
	s.tell(x.m.I("id"))
	s.nudge()
	return nil
}

// do changes a meeting on behalf of a person who may see it.
func (s *service) do(c *ctx, id int64, fn func(*act) error) error {
	return s.change(c.UID(), func(db store) (Row, error) { return meetingOf(db, c, id) }, fn)
}

// host changes a meeting on behalf of the person who set it up.
func (s *service) host(c *ctx, id int64, fn func(*act) error) error {
	return s.do(c, id, func(a *act) error {
		if !hosts(c, a.m) {
			return platform.ErrForbidden
		}
		return fn(a)
	})
}

// lead changes a meeting on behalf of its host or a manager.
func (s *service) lead(c *ctx, id int64, fn func(*act) error) error {
	return s.do(c, id, func(a *act) error {
		if !leads(c, a.m) {
			return platform.ErrForbidden
		}
		return fn(a)
	})
}

// own changes a meeting on behalf of the program itself.
func (s *service) own(id int64, fn func(*act) error) error {
	return s.change(0, func(db store) (Row, error) {
		m, err := db.One("SELECT * FROM meetings WHERE id=?", id)
		if err == nil && m == nil {
			err = platform.ErrNotFound
		}
		return m, err
	}, fn)
}

// set changes columns of the meeting and of the copy in memory.
func (a *act) set(r Row) error {
	sets, args := []string{}, []any{}
	for k, v := range r {
		sets, args = append(sets, k+"=?"), append(args, v)
		a.m[k] = v
	}
	return a.Run("UPDATE meetings SET "+strings.Join(sets, ",")+" WHERE id=?", append(args, a.m.I("id"))...)
}

// tell lets open pages know that a meeting changed. It carries a number and no text.
func (s *service) tell(id int64) {
	m, _ := s.a.DB.One("SELECT * FROM meetings WHERE id=?", id)
	if m == nil {
		return
	}
	if !m.B("private") {
		s.a.Hub.Publish(fmt.Sprintf("ws:%d", m.I("workspace_id")), "meeting", Row{"id": id})
		return
	}
	ps, _ := s.a.DB.All("SELECT user_id FROM seats WHERE meeting_id=? AND user_id>0 UNION SELECT ?", id, m.I("user_id"))
	for _, p := range ps {
		s.a.Hub.Publish(fmt.Sprintf("user:%d", p.I("user_id")), "meeting", Row{"id": id})
	}
}

// notify tells a person something once the change is stored, unless it was their own doing.
func (a *act) notify(uid int64, title, href string) {
	if uid > 0 && uid != a.uid {
		a.later(func() { a.s.a.Notify(uid, title, href) })
	}
}

func (a *act) href() string { return fmt.Sprintf("/app/meetings/%d", a.m.I("id")) }

// seat loads a seat of this meeting.
func (a *act) seat(id int64) (Row, error) {
	r, err := a.One("SELECT * FROM seats WHERE id=? AND meeting_id=?", id, a.m.I("id"))
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

// mySeat finds the seat of the person who acts.
func (a *act) mySeat() (Row, error) {
	r, err := a.One("SELECT s.* FROM seats s WHERE s.meeting_id=? AND s.user_id=? AND s.status='active' AND s.kind='person' AND "+here, a.m.I("id"), a.uid)
	if err == nil && r == nil {
		err = userErr("You do not have a seat in this meeting.")
	}
	return r, err
}

// roomOf reads a meeting into the form in which the rules work on it.
func roomOf(db reader, m Row) (*room.Room, error) {
	r := &room.Room{Mode: m.S("mode"), Chair: m.I("chair_seat"), MaxTurns: m.I("max_turns"), Phrase: m.S("phrase"), PhraseSeat: m.I("phrase_seat"), Agreement: m.B("agreement"), Circles: m.B("circles"), From: m.I("circles_from")}
	id := m.I("id")
	ss, err := db.All("SELECT * FROM seats WHERE meeting_id=? ORDER BY pos,id", id)
	if err != nil {
		return nil, err
	}
	for _, s := range ss {
		r.Seats = append(r.Seats, seatOf(s))
	}
	us, err := db.All("SELECT * FROM rules WHERE meeting_id=? ORDER BY pos,id", id)
	if err != nil {
		return nil, err
	}
	for _, u := range us {
		r.Rules = append(r.Rules, room.Rule{When: u.S("when_kind"), Value: u.S("value"), Seat: u.I("seat_id"), Then: u.I("then_seat")})
	}
	ps, err := db.All("SELECT * FROM points WHERE meeting_id=? ORDER BY n", id)
	if err != nil {
		return nil, err
	}
	news, objects := map[int64]int{}, map[int64]bool{}
	for _, p := range ps {
		r.Points = append(r.Points, room.Point{N: p.I("n"), Turn: p.I("turn_n"), Seat: p.I("seat_id"), Against: p.I("against"), Kind: p.S("kind"), Open: p.S("status") == "open"})
		news[p.I("turn_n")]++
		objects[p.I("turn_n")] = objects[p.I("turn_n")] || p.S("kind") == room.Objection
	}
	ts, err := db.All("SELECT n,seat_id,kind,body,asks,stance FROM turns WHERE meeting_id=? AND side_id=0 ORDER BY n", id)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		r.Turns = append(r.Turns, room.Turn{N: t.I("n"), Seat: t.I("seat_id"), Body: t.S("body"), Asks: t.I("asks"), Stance: int(t.I("stance")), Pass: t.S("kind") == "pass", Note: slices.Contains([]string{"note", "side", "passed"}, t.S("kind")), Points: news[t.I("n")], Objects: objects[t.I("n")]})
	}
	hs, err := db.All("SELECT * FROM hands WHERE meeting_id=? ORDER BY created_at,seat_id", id)
	if err != nil {
		return nil, err
	}
	for _, h := range hs {
		r.Hands = append(r.Hands, room.Hand{Seat: h.I("seat_id"), Reason: h.S("reason")})
	}
	return r, nil
}

func seatOf(s Row) room.Seat {
	return room.Seat{ID: s.I("id"), Name: s.S("name"), Person: s.S("kind") == person, Active: s.S("status") == "active", Topics: room.Words(s.S("topics")), MustAgree: s.B("must_agree")}
}

// model is the connection a workspace uses, its own or the shared one.
func (s *service) model(ws int64) agent.Model {
	t := .4
	w, _ := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	return s.modelOf(w, &t)
}

func (s *service) modelOf(w Row, t *float64) agent.Model {
	if w.S("llm_base") != "" && w.S("llm_model") != "" {
		return agent.Model{Base: w.S("llm_base"), Name: w.S("llm_model"), Key: s.a.Open(w.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, Temperature: t, MaxTokens: answerTokens}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true, Temperature: t, MaxTokens: answerTokens}
}

// tick keeps meetings honest while nobody looks: end times pass and people leave.
func (s *service) tick(context.Context) {
	ms, err := s.a.DB.All("SELECT m.id FROM meetings m WHERE m.status='running' AND (m.ends_at>0 AND m.ends_at<=? OR EXISTS(SELECT 1 FROM seats s WHERE s.meeting_id=m.id AND s.kind='person' AND s.status='active' AND NOT "+here+"))", s.now())
	if err != nil {
		return
	}
	for _, m := range ms {
		_ = s.own(m.I("id"), func(*act) error { return nil })
	}
	_, _ = s.a.DB.Run("UPDATE meetings SET share='',share_until=0 WHERE share<>'' AND share_until>0 AND share_until<=?", s.now())
}

// Setup adds the product to the platform.
func Setup(bg context.Context, a *platform.App) error {
	s := newService(bg, a)
	if err := s.prepare(); err != nil {
		return err
	}
	s.start()
	return nil
}

func (s *service) prepare() error {
	if _, err := s.a.DB.Exec(schema); err != nil {
		return err
	}
	if err := s.modules(); err != nil {
		return err
	}
	s.meetingRoutes()
	s.setupRoutes()
	s.talkRoutes()
	s.boardRoutes()
	s.voteRoutes()
	s.sideRoutes()
	s.minuteRoutes()
	s.branchRoutes()
	s.rehearsalRoutes()
	s.formatRoutes()
	s.costRoutes()
	s.apiRoutes()
	s.a.Dashboard = s.desk
	return s.recover()
}

// modules are the shared library: texts and tables that participants may be allowed to read.
func (s *service) modules() error {
	if err := s.a.AddResource(&platform.Resource{Key: "papers", Title: "Papers", Singular: "paper", Icon: "file", Desc: "Texts for meetings, such as an offer, a contract or a report. Everybody in the workspace can read them. A participant that is not a person reads only the papers it was given.",
		Fields: []platform.Field{{Name: "title", Label: "Title", Type: "text", Required: true, List: true}, {Name: "body", Label: "Text", Type: "textarea", Required: true, Help: "Paragraphs are separated by empty lines. The look-up finds paragraphs."}},
		Check: func(_ *ctx, r Row) error {
			if len([]rune(r.S("body"))) > 100000 {
				return userErr("A paper has at most 100,000 characters.")
			}
			return nil
		}}); err != nil {
		return err
	}
	return s.a.AddResource(&platform.Resource{Key: "tables", Title: "Tables", Singular: "table", Icon: "list", Desc: "Lists for the look-up, such as prices, rooms or measurements, as CSV text with a heading line.",
		Fields: []platform.Field{{Name: "name", Label: "Name", Type: "text", Required: true, List: true}, {Name: "about", Label: "What it holds", Type: "text", List: true}, {Name: "rows", Label: "CSV text", Type: "textarea", Required: true, Help: "The first line holds the headings."}},
		Check: func(_ *ctx, r Row) error {
			if len(r.S("rows")) > 500000 {
				return userErr("A table has at most 500,000 characters.")
			}
			if _, err := room.Table(r.S("rows")); err != nil {
				return userErr("This is not a table: " + err.Error() + ".")
			}
			return nil
		}})
}
