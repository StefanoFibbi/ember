package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/StefanoFibbi/ember/internal/ask"
	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/term"
	"github.com/StefanoFibbi/ember/internal/transcript"
)

// The chat page is a session's home: the whole conversation, whatever Claude
// is asking right now with its options under it, and a box to type into.
//
//   - When Claude asks something (a tool approval, questions, a plan), pick
//     an option with ↑/↓ and enter or its number, or type your own answer.
//   - When Claude has finished, what you type is sent as your next prompt:
//     ember types it into the session's tab and presses Return.

// reply is the state of the chat page's prompt and text box.
type reply struct {
	session string
	title   string
	req     *ask.Request // what Claude is asking; nil when nothing
	sel     int          // highlighted option
	qIdx    int          // question being answered (AskUserQuestion); len(questions) is the Submit tab
	answers map[string]string
	multi   map[int]bool   // options ticked on a multi-select question
	drafts  map[int]string // text typed for a question you moved away from
	// readonly explains why ember can only show this prompt, not answer it.
	readonly string
	input    textinput.Model
}

// replyOption is one choice under a prompt.
type replyOption struct {
	label string
	note  string
	// typed marks the option your typed text answers ("Type something",
	// "No, and tell Claude…"). needsText means it can't be picked empty.
	typed     bool
	needsText bool
	pick      func(m *Model, typed string) tea.Cmd
}

// sentMsg reports how sending a reply went.
type sentMsg struct{ text string }

// openChat opens the chat page for s.
func (m *Model) openChat(s *monitor.Session) tea.Cmd {
	if s == nil {
		return nil
	}
	m.open = s.ID
	_ = monitor.MarkSeen(s.ID)
	r := &reply{session: s.ID, title: s.Title, answers: map[string]string{}, multi: map[int]bool{}}
	r.input = textinput.New()
	r.input.Prompt = "› "
	r.input.CharLimit = 4000
	r.input.Width = max(20, m.width-6)
	m.reply = r
	m.flash = ""
	load := m.openConversation(s.Conv.Path, s.Title)
	m.syncPrompt()
	return tea.Batch(load, r.input.Focus())
}

// syncPrompt picks up what the open session is asking now: a prompt ember's
// hook is holding, or else (shown, not answerable) the one in the
// transcript.
func (m *Model) syncPrompt() {
	r := m.reply
	if r == nil {
		return
	}
	s := m.sessionByID(r.session)
	var want *ask.Request
	readonly := ""
	if reqs := m.asks[r.session]; len(reqs) > 0 {
		req := reqs[0]
		want = &req
	} else if s != nil && (s.State == monitor.NeedsAnswer || s.State == monitor.NeedsApproval) {
		if n := len(s.Conv.Pending); n > 0 {
			p := s.Conv.Pending[n-1]
			want = &ask.Request{SessionID: s.ID, Tool: p.Name, Input: p.Input, ID: "transcript:" + p.ID}
			readonly = m.cantAnswer(s)
		}
	}
	switch {
	case want == nil && r.req != nil:
		if r.readonly == "" {
			m.flash = "That prompt was answered in the terminal."
		}
		r.req = nil
	case want != nil && (r.req == nil || r.req.ID != want.ID):
		r.req = want
		// Answers you gave to the same questions carry over, in case the
		// prompt came back (ember's hook restarted, or the hook went away
		// for a moment).
		kept := r.answers
		r.sel, r.qIdx, r.answers, r.multi, r.drafts = 0, 0, map[string]string{}, map[int]bool{}, map[int]string{}
		for _, q := range want.Questions() {
			if a, ok := kept[q.Question]; ok {
				r.answers[q.Question] = a
			}
		}
		if len(r.answers) > 0 {
			m.gotoQuestion(0)
		}
	}
	r.readonly = readonly
	if r.req == nil {
		r.readonly = ""
	}
	r.input.Placeholder = m.placeholder()
	if s != nil {
		r.title = s.Title
	}
	m.setChat()
}

// placeholder says what typing in the box does right now.
func (m *Model) placeholder() string {
	r := m.reply
	if r.req == nil {
		if s := m.sessionByID(r.session); s != nil && s.State == monitor.Working {
			return "Type your next prompt (Claude Code queues it while it works)"
		}
		return "Type your next prompt for Claude"
	}
	switch r.req.Kind() {
	case ask.Question:
		if r.qIdx >= len(r.req.Questions()) {
			return "Press enter to send your answers"
		}
		return "…or type your own answer"
	case ask.Plan:
		return "…or type what to change, to keep planning"
	}
	return "…or type what Claude should do instead"
}

// setChat draws the page: the conversation, then the prompt and its
// options. It follows the end while you're there.
func (m *Model) setChat() {
	if m.view != convView || m.conv == nil || m.reply == nil {
		return
	}
	atBottom := m.vp.AtBottom() || !m.conv.loadedAny
	var b strings.Builder
	b.WriteString(heading.Render(m.reply.title) + "\n")
	if s := m.sessionByID(m.reply.session); s != nil {
		b.WriteString(m.chatStatus(s) + "\n")
	}
	b.WriteString("\n")
	if m.conv.loadedAny {
		b.WriteString(m.conv.content)
	} else {
		b.WriteString(dim.Render("  Reading the conversation…") + "\n")
	}
	if p := m.promptBlock(); p != "" {
		// Pad to the tallest question, so the page doesn't jump up and down
		// as you move between them.
		if n := m.promptHeight() - lipgloss.Height(p); n > 0 {
			p += strings.Repeat("\n", n)
		}
		b.WriteString("\n" + m.section("Claude is waiting on you") + "\n" + p)
	}
	m.vp.SetContent(b.String())
	if atBottom {
		m.vp.GotoBottom()
	}
}

// promptHeight is the height of the tallest tab of a multi-question
// prompt (0 for anything else).
func (m *Model) promptHeight() int {
	r := m.reply
	if r == nil || r.req == nil || r.req.Kind() != ask.Question {
		return 0
	}
	qs := r.req.Questions()
	if len(qs) < 2 {
		return 0
	}
	saved := r.qIdx
	defer func() { r.qIdx = saved }()
	h := 0
	for i := 0; i <= len(qs); i++ {
		r.qIdx = i
		h = max(h, lipgloss.Height(m.promptBlock()))
	}
	return h
}

// chatStatus is the line under the title: state, cache, warming, tab.
func (m *Model) chatStatus(s *monitor.Session) string {
	now := time.Now()
	parts := []string{stateStyle(s.State).Render(stateIcon(s.State) + " " + s.State.String())}
	if c := m.cacheLong(s, now); c != "" {
		parts = append(parts, "cache "+c)
	}
	if w := m.warmLong(s, now); w != "" && !strings.HasPrefix(w, "no") {
		parts = append(parts, "kept warm "+w)
	}
	if in, ok := term.Load(events.Dir(), s.ID); ok && in.Where() != "" {
		parts = append(parts, in.Where())
	}
	if n := len(s.Subagents); n > 0 {
		parts = append(parts, fmt.Sprintf("%d sub-agent%s (ctrl+d)", n, plural(n)))
	}
	return dim.Render(strings.Join(parts, " · "))
}

// promptBlock draws what Claude is asking and the options under it.
func (m *Model) promptBlock() string {
	r := m.reply
	if r == nil || r.req == nil {
		return ""
	}
	w := m.width
	if w <= 20 {
		w = 100
	}
	var b strings.Builder
	req := *r.req
	who := "Claude"
	if req.AgentType != "" {
		who = "Sub-agent " + req.AgentType
	}
	switch req.Kind() {
	case ask.Question:
		qs := req.Questions()
		if len(qs) > 1 {
			b.WriteString(m.questionTabs(qs, w) + "\n\n")
		}
		switch {
		case r.qIdx < len(qs):
			q := qs[r.qIdx]
			b.WriteString(stateStyle(monitor.NeedsAnswer).Render("? "+who+" asks") + "  " + dim.Render(q.Header) + "\n")
			b.WriteString(markdown(q.Question, w) + "\n\n")
			if q.MultiSelect {
				b.WriteString(dim.Render("  Pick any number: space or enter ticks an option, then choose Done.") + "\n")
			}
		default:
			b.WriteString(stateStyle(monitor.NeedsAnswer).Render("? Review your answers") + "\n\n")
			for _, q := range qs {
				a, ok := r.answers[q.Question]
				if !ok {
					a = warnSt.Render("not answered yet")
				}
				b.WriteString("  " + bold.Render(firstNonEmpty(q.Header, transcript.FirstLine(q.Question, 40))) + "  " + a + "\n")
			}
			b.WriteString("\n")
		}
	case ask.Plan:
		b.WriteString(stateStyle(monitor.NeedsAnswer).Render("? "+who+" has a plan, and asks whether to go ahead") + "\n")
		if plan, _ := req.Input["plan"].(string); plan != "" {
			b.WriteString(markdown(plan, w) + "\n")
		}
		b.WriteString("\n")
	default:
		b.WriteString(stateStyle(monitor.NeedsApproval).Render("! "+who+" wants to use "+toolName(req.Tool)) + "\n")
		if d, _ := req.Input["description"].(string); d != "" {
			b.WriteString("  " + d + "\n")
		}
		detail := toolInput(transcript.Entry{Tool: req.Tool, Input: req.Input})
		if detail == "" {
			detail = toolInput(transcript.Entry{Tool: "?", Input: req.Input})
		}
		b.WriteString(indentBlock(detail, w, 40) + "\n\n")
	}
	if r.readonly != "" {
		b.WriteString(warnSt.Render(wrapPlain("ember can't answer this one. "+r.readonly, w)) + "\n\n")
	}
	chosen := m.chosenOption()
	for i, o := range m.replyOptions() {
		ticked := req.Kind() == ask.Question && (r.multi[i] || i == chosen)
		mark, label := "  ", o.label
		if ticked {
			mark = "✓ "
		}
		suffix := ""
		if i == chosen {
			suffix = "  " + okMark.Render("← your answer")
			if o.typed {
				o.note = "you wrote: " + r.answers[r.req.Questions()[r.qIdx].Question]
			}
		}
		var line string
		switch {
		case i == r.sel && r.readonly == "":
			line = selected.Render(fmt.Sprintf("> %s%d. %s", mark, i+1, label))
		case ticked:
			line = "  " + okMark.Render(fmt.Sprintf("%s%d. %s", mark, i+1, label))
		default:
			line = fmt.Sprintf("  %s%d. %s", mark, i+1, label)
		}
		line += suffix
		b.WriteString(line + "\n")
		if o.note != "" {
			b.WriteString("       " + dim.Render(clip(o.note, max(10, w-10))) + "\n")
		}
	}
	return b.String()
}

// chosenOption is the option holding the answer you already gave to the
// question on screen (the "Type something" option for a typed answer), or
// -1. Multi-select answers show as ticks instead.
func (m *Model) chosenOption() int {
	r := m.reply
	if r == nil || r.req == nil || r.req.Kind() != ask.Question {
		return -1
	}
	qs := r.req.Questions()
	if r.qIdx >= len(qs) {
		return -1
	}
	q := qs[r.qIdx]
	a, ok := r.answers[q.Question]
	if !ok {
		return -1
	}
	for i, o := range q.Options {
		if q.MultiSelect && r.multi[i] {
			return -1 // ticks show it
		}
		if !q.MultiSelect && o.Label == a {
			return i
		}
	}
	return len(q.Options)
}

// replyOptions lists the choices for the current prompt.
func (m *Model) replyOptions() []replyOption {
	r := m.reply
	if r == nil || r.req == nil {
		return nil
	}
	req := *r.req
	send := func(a ask.Answer, said string) tea.Cmd { return m.sendAnswer(req.ID, a, said) }
	switch req.Kind() {
	case ask.Question:
		qs := req.Questions()
		if r.qIdx >= len(qs) {
			return []replyOption{{label: "Submit answers", pick: func(m *Model, _ string) tea.Cmd { return m.submitAnswers() }}}
		}
		q := qs[r.qIdx]
		var opts []replyOption
		for i, o := range q.Options {
			i, label := i, o.Label
			opts = append(opts, replyOption{label: label, note: o.Description, pick: func(m *Model, _ string) tea.Cmd {
				if q.MultiSelect {
					// Ticks count as your answer right away, so they stay
					// when you move to another question.
					m.reply.multi[i] = !m.reply.multi[i]
					var picked []string
					for j, o := range q.Options {
						if m.reply.multi[j] {
							picked = append(picked, o.Label)
						}
					}
					if len(picked) > 0 {
						m.reply.answers[q.Question] = strings.Join(picked, ", ")
					} else {
						delete(m.reply.answers, q.Question)
					}
					return nil
				}
				return m.answerQuestion(q.Question, label)
			}})
		}
		opts = append(opts, replyOption{label: "Type something", note: "type your answer in the box below", typed: true, needsText: true, pick: func(m *Model, typed string) tea.Cmd {
			return m.answerQuestion(q.Question, typed)
		}})
		if q.MultiSelect {
			opts = append(opts, replyOption{label: "Done", note: "answer with the ticked options", pick: func(m *Model, _ string) tea.Cmd {
				var picked []string
				for i, o := range q.Options {
					if m.reply.multi[i] {
						picked = append(picked, o.Label)
					}
				}
				if len(picked) == 0 {
					m.flash = "Tick at least one option first, or type an answer."
					return nil
				}
				return m.answerQuestion(q.Question, strings.Join(picked, ", "))
			}})
		}
		return opts
	case ask.Plan:
		mode := func(mode string) []map[string]any {
			return []map[string]any{{"type": "setMode", "mode": mode, "destination": "session"}}
		}
		return []replyOption{
			{label: "Yes, and auto-accept edits", pick: func(m *Model, _ string) tea.Cmd {
				return send(ask.Answer{Allow: true, UpdatedInput: req.Input, UpdatedPermissions: mode("acceptEdits")}, "accepted the plan (auto-accept edits)")
			}},
			{label: "Yes, and approve each edit", pick: func(m *Model, _ string) tea.Cmd {
				return send(ask.Answer{Allow: true, UpdatedInput: req.Input, UpdatedPermissions: mode("default")}, "accepted the plan")
			}},
			{label: "No, keep planning", note: "type what to change in the box below", typed: true, pick: func(m *Model, typed string) tea.Cmd {
				msg := "The user wants to keep planning and did not approve the plan."
				if typed != "" {
					msg = "The user did not approve the plan. Their feedback: " + typed
				}
				return send(ask.Answer{Message: msg}, "sent the plan back")
			}},
		}
	}
	opts := []replyOption{{label: "Yes", pick: func(m *Model, _ string) tea.Cmd {
		return send(ask.Answer{Allow: true}, "allowed "+req.Tool)
	}}}
	if len(req.Suggestions) > 0 {
		opts = append(opts, replyOption{label: "Yes, and don't ask again", note: describeSuggestions(req.Suggestions), pick: func(m *Model, _ string) tea.Cmd {
			return send(ask.Answer{Allow: true, UpdatedPermissions: req.Suggestions}, "allowed "+req.Tool+" from now on")
		}})
	}
	opts = append(opts, replyOption{label: "No", note: "or type what Claude should do instead", typed: true, pick: func(m *Model, typed string) tea.Cmd {
		if typed == "" {
			return send(ask.Answer{Message: "The user denied this from ember.", Interrupt: true}, "denied "+req.Tool)
		}
		return send(ask.Answer{Message: "The user denied this. Instead: " + typed}, "denied "+req.Tool+" and told Claude what to do")
	}})
	return opts
}

// answerQuestion records the answer to the current question. With one
// question it is sent at once; with several, it moves on to the next one
// without an answer, or to the Submit tab once all have one.
func (m *Model) answerQuestion(question, answer string) tea.Cmd {
	r := m.reply
	if strings.TrimSpace(answer) == "" {
		m.flash = "Type your answer in the box below, then press enter."
		return nil
	}
	r.answers[question] = answer
	r.input.SetValue("")
	qs := r.req.Questions()
	if len(qs) == 1 {
		return m.submitAnswers()
	}
	next := len(qs) // the Submit tab
	for i := 1; i <= len(qs); i++ {
		j := (r.qIdx + i) % len(qs)
		if _, ok := r.answers[qs[j].Question]; !ok {
			next = j
			break
		}
	}
	m.gotoQuestion(next)
	return nil
}

// gotoQuestion shows question i (len(questions) is the Submit tab), with
// its earlier answer, if any, selected.
func (m *Model) gotoQuestion(i int) {
	r := m.reply
	qs := r.req.Questions()
	if i < 0 || i > len(qs) || len(qs) < 2 && i > 0 {
		return
	}
	// Keep what you were typing for this question, in case you come back.
	if r.drafts == nil {
		r.drafts = map[int]string{}
	}
	if v := r.input.Value(); v != "" && r.qIdx < len(qs) {
		r.drafts[r.qIdx] = v
	} else {
		delete(r.drafts, r.qIdx)
	}
	r.input.SetValue("")
	r.qIdx, r.sel, r.multi = i, 0, map[int]bool{}
	if i < len(qs) {
		q := qs[i]
		if a, ok := r.answers[q.Question]; ok {
			picked := map[string]bool{}
			for _, p := range strings.Split(a, ", ") {
				picked[p] = true
			}
			matched := false
			for j, o := range q.Options {
				if q.MultiSelect && picked[o.Label] {
					if !matched {
						r.sel = j
					}
					r.multi[j], matched = true, true
				} else if !q.MultiSelect && o.Label == a {
					r.sel, matched = j, true
				}
			}
			if !matched {
				r.sel = len(q.Options) // "Type something", which shows what you wrote
			}
		}
		if d, ok := r.drafts[i]; ok {
			r.sel = len(q.Options)
			r.input.SetValue(d)
			r.input.CursorEnd()
		}
	}
	r.input.Placeholder = m.placeholder()
	m.setChat()
}

// submitAnswers sends every answer, once each question has one.
func (m *Model) submitAnswers() tea.Cmd {
	r := m.reply
	qs := r.req.Questions()
	for i, q := range qs {
		if _, ok := r.answers[q.Question]; !ok {
			m.flash = "Answer every question first: " + firstNonEmpty(q.Header, transcript.FirstLine(q.Question, 40)) + " has no answer yet."
			m.gotoQuestion(i)
			return nil
		}
	}
	in := map[string]any{}
	for k, v := range r.req.Input {
		in[k] = v
	}
	answers := map[string]any{}
	for k, v := range r.answers {
		answers[k] = v
	}
	in["answers"] = answers
	return m.sendAnswer(r.req.ID, ask.Answer{Allow: true, UpdatedInput: in}, "answered Claude's question"+plural(len(qs)))
}

// questionTabs is the row of questions above the current one, like Claude
// Code's: ☐ unanswered, ☒ answered, the current one highlighted.
func (m *Model) questionTabs(qs []ask.QuestionItem, width int) string {
	r := m.reply
	var parts []string
	for i, q := range qs {
		_, done := r.answers[q.Question]
		name := clip(firstNonEmpty(q.Header, transcript.FirstLine(q.Question, 20)), 20)
		var label string
		switch {
		case i == r.qIdx && done:
			label = selected.Render(" ☒ " + name + " ")
		case i == r.qIdx:
			label = selected.Render(" ☐ " + name + " ")
		case done:
			label = okMark.Render("☒ " + name)
		default:
			label = "☐ " + name
		}
		parts = append(parts, label)
	}
	submit := "✔ Submit"
	if r.qIdx == len(qs) {
		submit = selected.Render(" " + submit + " ")
	}
	parts = append(parts, submit)
	return ansi.Truncate(dim.Render("← ")+strings.Join(parts, "  ")+dim.Render(" →"), max(20, width-1), "…")
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func (m *Model) sendAnswer(id string, a ask.Answer, said string) tea.Cmd {
	r := m.reply
	title := r.title
	r.req, r.readonly, r.answers, r.drafts = nil, "", map[string]string{}, map[int]string{}
	r.input.SetValue("")
	r.input.Placeholder = m.placeholder()
	m.setChat()
	return func() tea.Msg {
		if err := ask.Reply(events.Dir(), id, a); err != nil {
			return sentMsg{"Couldn't answer: " + err.Error()}
		}
		return sentMsg{"You " + said + " in " + clip(title, 40) + "."}
	}
}

func (m *Model) sendPrompt(text string) tea.Cmd {
	r := m.reply
	s := m.sessionByID(r.session)
	if s != nil && s.State == monitor.Ended {
		m.flash = "This session has ended. To continue it: claude --resume " + s.ID
		return nil
	}
	in, ok := term.Load(events.Dir(), r.session)
	if !ok {
		m.flash = "ember doesn't know this session's tab yet. It learns it the next time the session does something."
		return nil
	}
	title := clip(r.title, 40)
	r.input.SetValue("")
	return func() tea.Msg {
		how, err := term.Type(in, text)
		switch {
		case err != nil:
			return sentMsg{"Couldn't send the prompt: " + err.Error()}
		case how == term.Message:
			return sentMsg{"Sent to " + title + " as a message from another session (ember can't type into " + nameOf(in) + ")."}
		}
		return sentMsg{"Sent your prompt to " + title + "."}
	}
}

func nameOf(in term.Info) string {
	if n := term.AppName(in); n != "" {
		return n
	}
	return "its terminal"
}

// closeChat goes back to the session list.
func (m *Model) closeChat() tea.Cmd {
	m.reply = nil
	m.view = listView
	return m.scan()
}

func describeSuggestions(s []map[string]any) string {
	var parts []string
	for _, e := range s {
		switch e["type"] {
		case "addRules":
			rules, _ := e["rules"].([]any)
			for _, r := range rules {
				rm, _ := r.(map[string]any)
				name, _ := rm["toolName"].(string)
				if c, _ := rm["ruleContent"].(string); c != "" {
					name += "(" + c + ")"
				}
				parts = append(parts, name)
			}
		case "setMode":
			parts = append(parts, fmt.Sprintf("switch to %v mode", e["mode"]))
		case "addDirectories":
			dirs, _ := e["directories"].([]any)
			for _, d := range dirs {
				parts = append(parts, fmt.Sprintf("access to %v", d))
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "allows " + strings.Join(parts, ", ")
}

// chatKey handles keys on the chat page. Letters go to the text box; the
// page's own keys are arrows, enter, esc and ctrl combinations.
func (m Model) chatKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	r := m.reply
	opts := m.replyOptions()
	text := strings.TrimSpace(r.input.Value())
	m.flash = ""
	switch key := k.String(); key {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if r.input.Value() != "" {
			r.input.SetValue("")
			return m, nil
		}
		return m, m.closeChat()
	case "enter":
		if text == "" {
			return m, m.pickOption(opts)
		}
		if r.req == nil {
			return m, m.sendPrompt(text)
		}
		if r.readonly != "" {
			m.flash = r.readonly
			return m, nil
		}
		for _, o := range opts {
			if o.typed {
				return m, o.pick(&m, text)
			}
		}
		return m, nil
	case "left", "right", "tab", "shift+tab":
		if r.req != nil && r.req.Kind() == ask.Question && len(r.req.Questions()) > 1 && (text == "" || key == "tab" || key == "shift+tab") {
			if key == "left" || key == "shift+tab" {
				m.gotoQuestion(r.qIdx - 1)
			} else {
				m.gotoQuestion(r.qIdx + 1)
			}
			return m, nil
		}
	case "up", "down":
		if len(opts) > 0 && r.readonly == "" {
			if key == "up" && r.sel > 0 {
				r.sel--
			}
			if key == "down" && r.sel < len(opts)-1 {
				r.sel++
			}
			m.setChat()
			return m, nil
		}
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(k)
		return m, cmd
	case "pgup", "pgdown", "ctrl+u":
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(k)
		return m, cmd
	case "ctrl+home":
		m.vp.GotoTop()
		return m, nil
	case "ctrl+end":
		m.vp.GotoBottom()
		return m, nil
	case "ctrl+o":
		return m, m.jump(m.sessionByID(r.session))
	case "ctrl+t":
		m.conv.tools = !m.conv.tools
		return m, m.loadConversation(true)
	case "ctrl+w":
		return m, m.toggleWarm(m.sessionByID(r.session))
	case "ctrl+d":
		if s := m.sessionByID(r.session); s != nil {
			m.view, m.agentIdx = sessionView, 0
			m.refreshDetail(true)
		}
		return m, nil
	case " ":
		if text == "" && r.req != nil && r.req.Kind() == ask.Question && r.sel < len(opts) && !opts[r.sel].typed {
			return m, m.pickOption(opts)
		}
	default:
		if text == "" && len(key) == 1 && key[0] >= '1' && key[0] <= '9' && len(opts) > 0 {
			if i := int(key[0] - '1'); i < len(opts) {
				r.sel = i
				return m, m.pickOption(opts)
			}
		}
	}
	var cmd tea.Cmd
	r.input, cmd = r.input.Update(k)
	return m, cmd
}

func (m *Model) pickOption(opts []replyOption) tea.Cmd {
	r := m.reply
	if r.req == nil || r.sel >= len(opts) {
		return nil
	}
	if r.readonly != "" {
		m.flash = r.readonly
		return nil
	}
	o := opts[r.sel]
	if o.needsText {
		m.flash = "Type your answer in the box below, then press enter."
		return nil
	}
	cmd := o.pick(m, "")
	if m.reply != nil {
		m.setChat()
	}
	return cmd
}

func (m *Model) sessionByID(id string) *monitor.Session {
	for _, s := range m.all {
		if s.ID == id {
			return s
		}
	}
	for _, s := range m.sessions {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// chatFooter is the flash line (if any) and the text box.
func (m Model) chatFooter() string {
	if m.reply == nil {
		return ""
	}
	box := m.reply.input.View()
	if m.picking != "" {
		return m.pickerLine() + "\n" + box
	}
	if m.flash != "" {
		return heading.Render(clip(m.flash, max(10, m.width-2))) + "\n" + box
	}
	return box
}

// cantAnswer explains why ember has no waiting hook for s's prompt.
func (m *Model) cantAnswer(s *monitor.Session) string {
	if m.act.HooksInstalled != nil && !m.act.HooksInstalled() {
		return "Its hooks are off or out of date: press esc, then s, and turn Live status off and on."
	}
	last, ok := ask.LastRun(events.Dir(), s.ID)
	switch {
	case !ok:
		return "Claude Code hasn't run ember's reply hook in this session, probably because the session started before the hook was added. Answer this prompt in its tab (ctrl+o), then restart the session (/exit, then claude --resume " + s.ID + ") so ember can answer the next ones."
	case last.Outcome == "ember closed" || last.Outcome == "ember closed while waiting":
		return "An older ember stopped waiting for this prompt when ember was closed. Answer it in its tab (ctrl+o). From now on, prompts wait for you even while ember is closed."
	}
	return "ember's hook stopped waiting for it (" + last.Outcome + "). Answer it in its tab (ctrl+o)."
}

// wrapPlain wraps text to the width.
func wrapPlain(s string, width int) string {
	return lipgloss.NewStyle().Width(max(20, width-2)).Render(s)
}
