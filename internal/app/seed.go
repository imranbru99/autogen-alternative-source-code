package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/imranbru99/autogen-alternative-source-code/internal/platform"
)

// stage performs the demo: every line goes through the same functions as a real meeting, on a clock that starts some
// days ago. No model is needed, because the participants that are not people have written lines.
type stage struct {
	s     *service
	ws    int64
	clock int64
	who   map[string]int64
	names map[string]string
	id    int64
	err   error
}

func (p *stage) act(who string, fn func(*act) error) {
	if p.err != nil {
		return
	}
	p.clock += 240
	p.err = p.s.change(p.who[who], func(db store) (Row, error) { return db.One("SELECT * FROM meetings WHERE id=?", p.id) }, fn)
	if p.err != nil {
		p.err = fmt.Errorf("demo meeting %d, %s: %w", p.id, who, p.err)
	}
}

func (p *stage) open(host string, daysAgo int64, title, question, background string, f Format) {
	if p.err != nil {
		return
	}
	p.clock = platform.Now() - daysAgo*86400 - 5400
	p.id, p.err = p.s.build(p.ws, p.who[host], p.names[host], Row{"title": title, "question": question, "background": background}, f)
}

// sit puts people on the seats that are still free and gives the others their lines.
func (p *stage) sit(people map[string]string, scripts, votes map[string]string) {
	p.act("", func(a *act) error {
		a.still = true
		for name, who := range people {
			if err := a.Run("UPDATE seats SET user_id=?,name=? WHERE meeting_id=? AND name=?", p.who[who], p.names[who], p.id, name); err != nil {
				return err
			}
		}
		for name, s := range scripts {
			if err := a.Run("UPDATE seats SET script=?,votes=? WHERE meeting_id=? AND name=?", s, votes[name], p.id, name); err != nil {
				return err
			}
		}
		return nil
	})
}

func (p *stage) say(who, body string) {
	p.act(who, func(a *act) error {
		me, err := a.mySeat()
		if err != nil {
			return err
		}
		if a.m.I("floor_seat") != me.I("id") || a.m.B("floor_choose") || a.m.S("status") != running {
			f, _ := a.seat(a.m.I("floor_seat"))
			return fmt.Errorf("%s has no floor for “%s”; it is %s's (%s, %s %s)", who, short(body), f.S("name"), a.m.S("floor_why"), a.m.S("status"), a.m.S("halt"))
		}
		return a.say(me, turn{Body: body, User: p.who[who]})
	})
}

func (p *stage) call(who, name string) {
	p.act(who, func(a *act) error {
		ok, err := a.choose(nil, name, "Called by "+p.names[who])
		if err == nil && !ok {
			err = fmt.Errorf("no participant %s", name)
		}
		return err
	})
}

func (p *stage) vote(host string, v Row, ballots map[string][2]any) {
	p.act(host, func(a *act) error {
		if err := a.freeFloor(); err != nil {
			return err
		}
		v["meeting_id"], v["user_id"], v["created_at"] = p.id, p.who[host], p.clock
		_, err := a.Insert("votes", v)
		return err
	})
	for _, who := range []string{"olivia", "mahin", "elena"} {
		b, ok := ballots[who]
		if !ok {
			continue
		}
		p.act(who, func(a *act) error {
			me, err := a.mySeat()
			if err != nil {
				return err
			}
			v, err := a.One("SELECT * FROM votes WHERE meeting_id=? AND status='open'", p.id)
			if err != nil {
				return err
			}
			return a.ballot(v, me, int64(b[0].(int)), b[1].(string))
		})
	}
}

// Seed fills the demo workspace.
func Seed(a *platform.App, ws, owner int64) error {
	s := newService(context.Background(), a)
	p := &stage{s: s, ws: ws, who: map[string]int64{"": 0}, names: map[string]string{}}
	s.now = func() int64 { return p.clock }
	ms, err := a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=?", ws)
	if err != nil {
		return err
	}
	for _, m := range ms {
		key := strings.ToLower(strings.Fields(m.S("name"))[0])
		p.who[key], p.names[key] = m.I("id"), m.S("name")
	}
	p.who["olivia"] = owner
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	long := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2 January") }
	now := platform.Now()
	table, err := a.DB.Insert("tables", Row{"workspace_id": ws, "created_by": owner, "created_at": now, "updated_at": now, "name": "Van offers", "about": "Both offers for the delivery van, in dollars", "rows": "Supplier,Vehicle,Price,Energy per 100 km,Service per year,Delivery in weeks\nMarlow Motors,electric van E-Cargo,38400,4.60,310,9\nHarbour Vans,diesel van D20,29900,11.90,620,3\n"})
	if err != nil {
		return err
	}
	freezer, err := a.DB.Insert("tables", Row{"workspace_id": ws, "created_by": owner, "created_at": now, "updated_at": now, "name": "Freezer log", "about": "Temperature in the cold room, night of the incident", "rows": "Time,Degrees Celsius,Door,Compressor\n22:00,-19,closed,on\n00:00,-19,closed,on\n02:00,-14,open,on\n04:00,-8,open,on\n06:00,-5,open,off\n06:20,-5,closed,on\n"})
	if err != nil {
		return err
	}
	paper, err := a.DB.Insert("papers", Row{"workspace_id": ws, "created_by": owner, "created_at": now, "updated_at": now, "title": "What the van has to do", "body": "The van brings food from four supermarkets to the food bank and from there to three villages. It drives about 24,000 km a year and should last five years.\n\nThe longest route is 164 km. It is driven on Tuesdays and Fridays and stops for half an hour at the school in Linden.\n\nIt carries up to 900 kg. One person has to be able to load it alone, so the floor may be at most 60 cm high."})
	if err != nil {
		return err
	}

	// 1: an ended search for a cause, with a vote and a dissenting opinion
	incident := Format{Mode: "chair", Chair: 1, MaxTurns: 40, Circles: true, Seats: []FormatSeat{{Name: "Chair", Title: "Chair", Job: "Keeps apart what is known and what is assumed.", Kind: person}, {Name: "Mahin", Title: "Building", Job: "Knows the building and the people who have keys.", Kind: person}, {Name: "Timeline", Title: "Order of events", Job: "Puts what happened in order of time.", Kind: written}, {Name: "Second look", Title: "Other explanations", Job: "Names an observation that would prove the present explanation wrong.", Kind: written}}}
	p.open("olivia", 12, "Why did the cold room warm up?", "What was the cause on Thursday night, and what keeps it from happening again?", "On Friday morning the cold room was at 5 degrees below zero instead of 19. We had to throw away 140 kg of food.", incident)
	p.sit(map[string]string{"Mahin": "mahin"}, map[string]string{
		"Timeline":    "At midnight everything was normal. At two the door was open and the room five degrees warmer.\n/table Freezer log: open\nClaim: The door stood open from some time before two until twenty past six.\n\nThe alarm goes to a phone that lay in the office that night.\nClaim: Nobody could have heard the alarm before six.\nTask for " + p.names["mahin"] + " by " + day(-6) + ": send the alarm to two phones that are taken home",
		"Second look": "Objection to #1: An open door explains the first hours. It does not explain why the compressor was off at six.\nOpen: Did the compressor stop because of the warmth, or does it have a fault of its own?",
	}, map[string]string{"Timeline": "vote: Door left open | The log shows it.", "Second look": "vote: Not known yet | The compressor was off at six, and nobody has looked at it."})
	p.act("olivia", func(a *act) error {
		if err := a.Run("INSERT INTO seat_reads(seat_id,kind,item_id) SELECT id,'tables',? FROM seats WHERE meeting_id=? AND name='Timeline'", freezer, p.id); err != nil {
			return err
		}
		return a.begin()
	})
	p.call("olivia", "Timeline")
	p.call("olivia", "Second look")
	p.call("olivia", p.names["mahin"])
	p.say("mahin", "The compressor switches itself off when it runs too long. The manual says after four hours.\nClaim: The compressor stopped to protect itself.\nTask for "+p.names["mahin"]+" by "+day(3)+": fit a spring that closes the door")
	p.call("olivia", "Timeline")
	p.vote("olivia", Row{"question": "What was the cause?", "options": "Door left open\nFault of the compressor\nNot known yet", "need": "half", "ends": 1}, map[string][2]any{"olivia": {0, "Both facts fit together."}, "mahin": {0, "The manual explains the rest."}})
	if p.err == nil {
		token := platform.Token(24)
		_, p.err = a.DB.Run("UPDATE meetings SET share=?,short=?,share_until=? WHERE id=?", platform.Hash(token), a.Seal(token), now+60*86400, p.id)
	}

	// 2 and 3: the same meeting with two courses
	fair := Format{Mode: "turn", MaxTurns: 30, Agreement: true, Circles: true, Seats: []FormatSeat{{Name: "Elena", Title: "Organisation", Job: "Holds the plan together.", Kind: person, MustAgree: true}, {Name: "Guests", Title: "Guests", Job: "Speaks for somebody who comes for the first time.", Kind: written}, {Name: "Purse", Title: "Money", Job: "Keeps the sum of all costs.", Kind: written, MustAgree: true}}}
	p.open("elena", 6, "Where do we hold the open day?", "Hall or yard, and what does it cost?", "About 120 guests on a Saturday in spring, from eleven to four. We can spend 900 dollars.", fair)
	guests, purse := "From the street nobody sees the hall. Somebody who comes for the first time will turn round at the gate.\nObjection to #1: New guests will not find the hall.", "The hall costs 260 dollars for the day, and signs at the gate 45.\n/calc 260 + 45\n\nagree: 305 dollars leave enough for food.\n/calc 900 - 305"
	p.sit(nil, map[string]string{"Guests": guests + "\n\nWith a person at the gate it works for me.", "Purse": purse}, nil)
	p.act("elena", func(a *act) error { return a.begin() })
	p.say("elena", "The hall is dry, has toilets and a kitchen.\nClaim: The hall is the safer choice.")
	first := p.id
	p.say("elena", "Then we put signs at the gate, and two of us stand there and greet people.\nProposal: We take the hall, with signs and two people at the gate.")
	if p.err == nil {
		p.act("elena", func(a *act) error { return nil })
	}
	if p.err == nil {
		c := &ctx{App: a, User: Row{"id": p.who["elena"], "name": p.names["elena"]}, WS: Row{"id": ws, "plan": "team"}, Role: "editor"}
		if w, err := a.DB.One("SELECT * FROM workspaces WHERE id=?", ws); err == nil {
			c.WS = w
		}
		p.clock = now - 5*86400
		p.id, p.err = s.branch(c, first, 2)
	}
	p.act("elena", func(a *act) error {
		a.still = true
		return a.Run("UPDATE seats SET script=?,script_at=0 WHERE meeting_id=? AND name='Purse'", "The yard is free. Two tents cost 180 dollars each.\n/calc 2 * 180\nClaim: The yard with two tents costs 55 dollars more than the hall.\n/calc 360 - 305\n\nagree: It is dearer, and still within the 900 dollars.\n/calc 900 - 360", p.id)
	})
	p.act("elena", func(a *act) error { return a.resume("", "") })
	p.say("elena", "If people do not come in, a dry hall is of no use.\nProposal: We take the yard and rent two tents.\nTask for "+p.names["elena"]+" by "+day(9)+": reserve two tents")

	// 4: going in circles
	circle := Format{Mode: "turn", MaxTurns: 40, Circles: true, Seats: []FormatSeat{{Name: "Olivia", Title: "Host", Kind: person}, {Name: "Brush", Title: "Colours", Kind: written}, {Name: "Serif", Title: "Letters", Kind: written}}}
	p.open("olivia", 3, "A sign for the front door", "What do we write on the sign, and in which colour?", "", circle)
	p.sit(nil, map[string]string{"Brush": "Dark blue on white can be read from the other side of the street.\n\nThank you, that is a wonderful point about large letters on the sign.\n\nI completely agree, and thank you again.", "Serif": "Large letters and only two lines: the name, and when we are open.\n\nThank you very much. The dark blue is a great idea as well.\n\nAbsolutely. I appreciate it."}, nil)
	p.act("olivia", func(a *act) error { return a.begin() })
	p.say("olivia", "The old sign is hard to read in the evening. What would be better?")
	p.say("olivia", "Good. Is there anything else?")
	p.say("olivia", "Thank you both, that is very helpful.")

	// 5: prepared, with rehearsals
	review := builtin[1]
	p.open("olivia", 1, "Safety sheet for new volunteers", "Can we hand out this sheet on Saturday?", "Lift with your knees. Two people carry everything above 20 kg. Gloves are next to the cold room. If the alarm rings, leave through the yard and wait at the gate.", review)
	if p.err == nil {
		for _, r := range [][3]string{
			{"An objection goes back to the author", p.names["olivia"] + ": Here is the sheet. It has four sentences.\nFacts: Objection: The sheet does not say where the scales are, so nobody knows what weighs 20 kg.\n" + p.names["olivia"] + ": True. I will add it.\nFacts: Then I have nothing more.\nNewcomer: Which yard is meant?\n" + p.names["olivia"] + ": The one behind the kitchen. With that it is ready to go out.", "phrase"},
			{"The newcomer reads before the editor", p.names["olivia"] + ": Here is the sheet.\nFacts: The weights are right.\nEditor: The second sentence is long.", "open"},
		} {
			if _, err := a.DB.Insert("rehearsals", Row{"meeting_id": p.id, "user_id": owner, "name": r[0], "script": r[1], "ends": r[2], "created_at": now}); err != nil {
				return err
			}
		}
	}

	// 6: the running one, which waits for the owner
	van := Format{Mode: "hands", MaxTurns: 40, Agreement: true, Circles: true, Seats: []FormatSeat{
		{Name: "Olivia", Title: "Decision", Job: "Has to live with the result.", Kind: person, MustAgree: true}, {Name: "Elena", Title: "Driver", Job: "Knows the routes and the people along them.", Kind: person, MustAgree: true},
		{Name: "Ledger", Title: "Money", Job: "Compares the full price over the whole time of use and shows the calculation.", Kind: written, Topics: "price, cost, dollars", MustAgree: true}, {Name: "Rota", Title: "Daily use", Job: "Speaks for those who load and drive the van every day.", Kind: written, Topics: "km, route, weeks, winter"}, {Name: "Gainsay", Title: "Counter-arguments", Job: "Looks for what speaks against the offer that is ahead.", Kind: written, Topics: "best, clear"}}}
	p.open("olivia", 0, "Which van do we buy?", "Do we take the electric van or the diesel van?", "The old van has to pass its inspection by "+long(43)+" and will not. We need another one for the next five years.", van)
	p.sit(map[string]string{"Elena": "elena"}, map[string]string{
		"Ledger":  "Over five years and 24,000 km a year, the dearer van is the cheaper one.\n/table Van offers: van\n/calc 38400 + 1200*4.60 + 5*310\n/calc 29900 + 1200*11.90 + 5*620\nClaim: The electric van costs less over five years, although it is 8,500 dollars more today.\n\nThen it is a question of the route and not of money.\nOpen: Can the van be charged during the stop in Linden?\n\nWe save 1,810 dollars with the electric van. That pays for a rented van in between.\nProposal: We order the electric van from Marlow Motors and rent a van until it arrives.\nAsk " + p.names["olivia"] + ": can you live with that?",
		"Rota":    "Objection to #1: The longest route is 164 km. In winter the electric van manages about 150.\n/paper longest route\n\nWe stop there for half an hour anyway. That would be enough for 60 km.\nAsk " + p.names["elena"] + ": would the school let us use its charger?\n\nThe gap is shorter than it sounds.\n/date " + day(11) + " + 9 weeks\n/date " + day(43) + " to " + day(74) + "\nTask for " + p.names["elena"] + " by " + day(8) + ": ask two rental firms what a van costs for a month",
		"Gainsay": "Everybody likes the electric van by now, so I looked at the other side.\nObjection: The electric van arrives nine weeks after the order. The old one may only drive until " + long(43) + ".",
	}, nil)
	if p.err == nil {
		for _, n := range []string{"Ledger", "Rota", "Gainsay"} {
			for kind, id := range map[string]int64{"tables": table, "papers": paper} {
				if _, err := a.DB.Run("INSERT INTO seat_reads(seat_id,kind,item_id) SELECT id,?,? FROM seats WHERE meeting_id=? AND name=?", kind, id, p.id, n); err != nil {
					return err
				}
			}
		}
	}
	p.act("olivia", func(a *act) error {
		me, err := a.mySeat()
		if err != nil {
			return err
		}
		if err := a.Run("INSERT INTO hands(seat_id,meeting_id,reason,created_at) VALUES(?,?,'I open the meeting',?)", me.I("id"), p.id, p.clock); err != nil {
			return err
		}
		return a.begin()
	})
	p.say("olivia", "We have two offers. What do they cost over the whole time in which we will use the van?")
	p.say("elena", "I asked them. The charger is behind the gym, and we may use it on Tuesdays and Fridays. Those are our two long days.")
	p.say("elena", "I will ask them tomorrow. Last year the price was about 40 dollars a day.")
	p.act("elena", func(a *act) error {
		me, err := a.mySeat()
		if err != nil {
			return err
		}
		if err := a.Run("INSERT INTO hands(seat_id,meeting_id,reason,created_at) VALUES(?,?,'The school wants it in writing',?)", me.I("id"), p.id, p.clock); err != nil {
			return err
		}
		id, err := a.Insert("sides", Row{"meeting_id": p.id, "user_id": p.who["elena"], "title": "Who tells the drivers?", "at_n": a.m.I("turn_n"), "created_at": p.clock})
		if err != nil {
			return err
		}
		if err := a.Run("INSERT INTO side_seats(side_id,seat_id) SELECT ?,id FROM seats WHERE meeting_id=? AND kind='person'", id, p.id); err != nil {
			return err
		}
		_, err = a.add(turn{Seat: me.I("id"), User: p.who["elena"], Side: id, Kind: "say", Body: "Two of the drivers do not like the idea of an electric van. I would rather talk to them before they read it in the minutes."}, 0, 0)
		return err
	})
	if p.err != nil {
		return p.err
	}
	for i := len(posts) - 1; i >= 0; i-- { // the oldest first, because the blog lists by number
		x := posts[i]
		slug := strings.ReplaceAll(strings.ToLower(strings.NewReplacer(",", "", "?", "").Replace(x.Title)), " ", "-")
		if _, err := a.DB.Insert("posts", Row{"slug": slug, "title": x.Title, "summary": x.Summary, "body": x.Body, "published": 1, "created_at": now - int64(i+1)*6*86400}); err != nil {
			return err
		}
	}
	return nil
}
