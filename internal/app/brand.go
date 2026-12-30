package app

import "github.com/imranbru99/autogen-alternative-source-code/internal/platform"

// Brand is the product text.
var Brand = platform.Brand{
	Name:        "Folkmoot",
	Tagline:     "A meeting room for people and models",
	Description: "People and language models talk a question through at one table. You set who may speak next, when it is finished and what counts as decided, and the program keeps to it.",
	Repo:        "https://github.com/imranbru99/autogen-alternative-source-code",
	Mark:        "users",
	Features: []platform.Feature{
		{Icon: "users", Title: "Seats with a task", Text: "Every participant has a name, a role, a task and a list of papers it may read. A person, a language model or written lines speak for a seat."},
		{Icon: "share", Title: "Five ways to the next speaker", Text: "In turn, by rules on what was just said, by raised hands with a reason, by a chair, or by you. The reason is written next to every turn."},
		{Icon: "check", Title: "An end you agreed on", Text: "Named participants agree, somebody says the closing words, the turns, the time or the money run out, or the talk goes in circles."},
		{Icon: "list", Title: "A board of sentences", Text: "Claims, objections, proposals, open points and tasks stand next to the conversation. Each one leads back to the sentence it came from."},
		{Icon: "mail", Title: "Questions that can wait", Text: "When a person has the floor, the meeting waits, for a minute or for a week. Nothing is spent in the meantime."},
		{Icon: "shield", Title: "Side talks", Text: "Two or three people and models clear something up apart. Nobody else reads it, not even the host. A person writes the summary that comes back."},
		{Icon: "chart", Title: "Votes that keep the minority", Text: "Votes are covered until the count. Whoever differs is named with the reason, also in the minutes."},
		{Icon: "book", Title: "Minutes without a model", Text: "Decisions, tasks and open points are put together by the program from what was voted and marked. Nothing is invented on the way."},
		{Icon: "clock", Title: "Go back to any turn", Text: "Continue from an earlier turn with other rules or other participants, and compare both courses side by side."},
		{Icon: "play", Title: "Rehearsals", Text: "Play written lines against your rules and see at which line somebody else would have had the floor. No model is asked."},
		{Icon: "card", Title: "Ceilings that hold", Text: "Limits in dollars for a participant, a meeting and the month. A cautious estimate of the price is reserved before a request is sent."},
		{Icon: "search", Title: "Figures from the program", Text: "Sums with exact decimals, dates, and look-ups in your papers and tables are worked out by the program and shown under the turn."},
	},
	FAQ: []platform.QA{
		{Q: "Does it work without a language model?", A: "Yes. People and written lines can hold every kind of meeting, with all rules, votes, side talks, minutes and rehearsals. If a seat is played by a model and none is connected, the meeting pauses and says so."},
		{Q: "Which models can be connected?", A: "Any service with an OpenAI-compatible chat interface, also one on your own computer. It is set for the whole server or for one workspace."},
		{Q: "Can a participant talk the program into breaking the rules?", A: "No. What people, models, papers and tables say is treated as text. The floor, limits, votes and rights are decided by the program and are not read from an answer. If a model starts to speak for somebody else, that part is cut off."},
		{Q: "How safe are private notes?", A: "Only the participant and the host get them. Before an answer enters the conversation, it is compared with the notes: six words in a row or a figure with three or more digits hold it back until the host has looked. A paraphrase cannot be recognised, so do not give a model a note that must never leak."},
		{Q: "What happens if the server stops while a request is out?", A: "The request is marked as unknown and stays counted, because it may have been charged. The meeting pauses. The program never sends it a second time by itself."},
		{Q: "What does “going in circles” mean?", A: "Four turns in a row that add no point to the board and hardly any word that was not used before. Thanks and agreement do not count as something new. The meeting is held, and the host decides."},
		{Q: "Can people outside read a meeting?", A: "They can read the minutes if the host makes a link. In it, people appear with their role and not with their name. The conversation, the notes and the side talks are never part of it."},
		{Q: "Does it run code?", A: "No. The tools are sums, dates and look-ups in the papers and tables of the workspace."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Bench", Blurb: "For trying it with a real question.", Limits: map[string]int64{"meetings": 10, "requests": 100, "seats": 4}, Perks: []string{"10 new meetings a month", "100 model requests a month", "4 people"}},
		{Key: "team", Name: "Round table", Blurb: "For a team that decides together.", Price: 2100, Limits: map[string]int64{"meetings": 150, "requests": 4000, "seats": 20}, Perks: []string{"150 new meetings a month", "4,000 model requests a month", "20 people"}},
		{Key: "hall", Name: "Town hall", Blurb: "For organisations.", Price: 7500, Limits: map[string]int64{"meetings": -1, "requests": -1, "seats": -1}, Perks: []string{"Unlimited meetings", "Unlimited model requests", "Unlimited people"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/meetings", Label: "Meetings", Icon: "users", Min: "viewer"}, {Href: "/app/formats", Label: "Formats", Icon: "list", Min: "viewer"}, {Href: "/app/papers", Label: "Papers", Icon: "file", Min: "viewer"}, {Href: "/app/tables", Label: "Tables", Icon: "chart", Min: "viewer"}, {Href: "/app/costs", Label: "Costs", Icon: "card", Min: "manager"},
	},
	Metrics: map[string]string{"requests": "model requests", "meetings": "new meetings"},
	About: []string{
		"A folkmoot was an assembly at which people of a place met to settle what concerned them all. It had an order: who speaks, when it is enough, and what was agreed.",
		"Language models are quick to talk and slow to stop. Put several of them in one conversation and they thank each other, agree, and spend money. This program gives them a table with an order, and puts people at the same table.",
		"The order does not come from a model. Who has the floor, what counts as finished and what stands in the minutes is worked out by plain rules that you can read, change and rehearse.",
	},
	DocsIntro: "Read meetings, prepare new ones, speak at your seat and fetch the minutes. A key acts for the person who made it, and this person sees only the meetings that are open to them.",
	Post:      platform.Post{Title: "What a good meeting rule looks like", Summary: "Three questions to settle before anybody says a word.", Body: "Most meetings have rules, but nobody has written them down. The person with the loudest voice speaks next, the clock decides when it is over, and whoever writes the summary decides what was agreed.\n\nIt helps to settle three questions first. Who speaks next? For a round in which everybody reports, it is enough to go in turn. For a dispute it is better to give the floor to whoever was just contradicted. For a search for a cause, let one person decide, because somebody has to keep apart what is known and what is assumed.\n\nWhen is it finished? “When we have an answer” is not a rule, because everybody has a different idea of an answer. “When these three people agree with a proposal that is written down” is one.\n\nWhat is kept? A decision without its counter-arguments looks stronger than it was. Write down who saw it differently and why. If the decision turns out to be wrong, this is the first sentence you will look for.\n\nThen try the rules with a conversation that you make up. Write six lines, say who should speak them, and see whether your rules agree. It takes five minutes and shows the gaps before anybody sits at the table."},
}

var posts = []platform.Post{
	{Title: "Why models thank each other, and how to stop it", Summary: "A conversation can be busy without saying anything new.", Body: "Let two language models talk to each other and after a while they start to thank each other. One calls the point excellent, the other appreciates the kind words. It can go on until somebody turns it off, and every line costs money.\n\nA limit on the number of turns ends this, but it also ends a good discussion at the same place. It is better to ask whether something new was said.\n\nThis can be counted. Leave out words of courtesy and short filler words, and look at what remains. If a turn has hardly any word that was not used before, and adds no claim, no objection and no task, it brought nothing new. One such turn is normal. Four in a row are a circle.\n\nThe right answer to a circle is a pause and not an end. Sometimes the group is finished and only needs somebody to say so. Sometimes one participant has a fact that nobody asked for. A person can see the difference within a minute."},
	{Title: "Keep the person who disagreed in the minutes", Summary: "A vote tells you what was decided. The dissent tells you what to watch.", Body: "Three of four vote for the same option, and the minutes say “decided”. The fourth person had a reason. A month later nobody remembers it.\n\nThat reason is often the most useful sentence of the whole meeting. It names the way in which the decision can go wrong, and it was written by somebody who had thought about it. You do not have to follow it. You only have to be able to find it.\n\nA covered vote helps to get honest reasons. If people see the count while it is running, the last ones join the majority. So collect all votes first, then show them together with the names.\n\nFor each dissent, write down one observation that would show that this person was right. Then look at it once, on a date that you set today."},
}
