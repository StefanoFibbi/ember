package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/StefanoFibbi/ember/internal/ask"
	"github.com/StefanoFibbi/ember/internal/events"
	"github.com/StefanoFibbi/ember/internal/monitor"
	"github.com/StefanoFibbi/ember/internal/term"
	"github.com/StefanoFibbi/ember/internal/transcript"
)

// The reply page answers what a session waits for, without leaving ember:
// a tool approval, Claude's questions, or a plan. When the session is
// waiting for your next prompt instead, it types the prompt into the
// session's tab.

// reply is the state of the reply page.
type reply struct {
	from    view
	session string
	title   string
	req     *ask.Request // nil when writing a prompt
	sel     int          // highlighted option
	qIdx    int          // question being answered (AskUserQuestion)
	answers map[string]string
	multi   map[int]bool // options ticked on a multi-select question
	typing  bool         // the text box is open
	// readonly explains why ember can only show this prompt, not answer it.
	readonly string
	input    textinput.Model
}

// replyOption is one choice on the page.
type replyOption struct {
	label string
	note  string
	text  string // placeholder: picking it opens the text box
	pick  func(m *Model, typed string) tea.Cmd
}

// sentMsg reports how sending a reply went.
type sentMsg struct{ text string }

// openReply opens the reply page for s: its oldest waiting prompt, or a
// new prompt when it waits for one.
func (m *Model) openReply(s *monitor.Session) tea.Cmd {
	if s == nil {
		return nil
	}
	r := &reply{from: m.view, session: s.ID, title: s.Title, answers: map[string]string{}, multi: map[int]bool{}}
	r.input = textinput.New()
	r.input.Prompt = "› "
	r.input.CharLimit = 4000
	r.input.Width = max(20, m.width-6)
	if reqs := m.asks[s.ID]; len(reqs) > 0 {
		req := reqs[0]
		r.req = &req
	} else {
		switch s.State {
		case monitor.NeedsApproval, monitor.NeedsAnswer:
			reason := m.cantAnswer(s)
			n := len(s.Conv.Pending)
			if n == 0 {
				m.flash = reason
				return nil
			}
			p := s.Conv.Pending[n-1]
			r.req = &ask.Request{SessionID: s.ID, Tool: p.Name, Input: p.Input}
			r.readonly = reason
		case monitor.Working:
			m.flash = "Claude is still working. You can reply once it's done."
			return nil
		case monitor.Ended:
			m.flash = "This session has ended. To continue it: claude --resume " + s.ID
			return nil
		}
		if r.req == nil {
			if _, ok := term.Load(events.Dir(), s.ID); !ok {
				m.flash = "ember doesn't know this session's tab yet. It learns it the next time the session does something."
				return nil
			}
			r.typing = true
			r.input.Placeholder = "Your next prompt for Claude"
		}
	}
	m.reply = r
	m.view = replyView
	m.flash = ""
	m.refreshReply(true)
	if r.typing {
		return r.input.Focus()
	}
	return nil
}

// options lists the choices for the current prompt.
func (m *Model) replyOptions() []replyOption {
	r := m.reply
	if r == nil || r.req == nil {
		return nil
	}
	req := *r.req
	send := func(a ask.Answer, said string) tea.Cmd {
		return m.sendAnswer(req.ID, a, said)
	}
	switch req.Kind() {
	case ask.Question:
		qs := req.Questions()
		if r.qIdx >= len(qs) {
			return nil
		}
		q := qs[r.qIdx]
		var opts []replyOption
		for i, o := range q.Options {
			i, label := i, o.Label
			opts = append(opts, replyOption{label: label, note: o.Description, pick: func(m *Model, _ string) tea.Cmd {
				if q.MultiSelect {
					m.reply.multi[i] = !m.reply.multi[i]
					return nil
				}
				return m.answerQuestion(q.Question, label)
			}})
		}
		opts = append(opts, replyOption{label: "Type something", text: "Your answer", pick: func(m *Model, typed string) tea.Cmd {
			return m.answerQuestion(q.Question, typed)
		}})
		if q.MultiSelect {
			opts = append(opts, replyOption{label: "Submit the ticked options", pick: func(m *Model, _ string) tea.Cmd {
				var picked []string
				for i, o := range q.Options {
					if m.reply.multi[i] {
						picked = append(picked, o.Label)
					}
				}
				if len(picked) == 0 {
					m.flash = "Tick at least one option (enter on it), or type an answer."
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
			{label: "No, keep planning", text: "What should Claude change? (optional)", pick: func(m *Model, typed string) tea.Cmd {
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
	opts = append(opts, replyOption{label: "No", text: "Tell Claude what to do instead (optional)", pick: func(m *Model, typed string) tea.Cmd {
		if typed == "" {
			return send(ask.Answer{Message: "The user denied this from ember.", Interrupt: true}, "denied "+req.Tool)
		}
		return send(ask.Answer{Message: "The user denied this. Instead: " + typed}, "denied "+req.Tool+" and told Claude what to do")
	}})
	return opts
}

// answerQuestion records the answer to the current question and sends
// them all after the last one.
func (m *Model) answerQuestion(question, answer string) tea.Cmd {
	r := m.reply
	if strings.TrimSpace(answer) == "" {
		m.flash = "Type an answer first."
		return nil
	}
	r.answers[question] = answer
	qs := r.req.Questions()
	if r.qIdx+1 < len(qs) {
		r.qIdx++
		r.sel, r.multi = 0, map[int]bool{}
		m.refreshReply(true)
		return nil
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
	return m.sendAnswer(r.req.ID, ask.Answer{Allow: true, UpdatedInput: in}, "answered Claude's question")
}

func (m *Model) sendAnswer(id string, a ask.Answer, said string) tea.Cmd {
	title := m.reply.title
	m.closeReply()
	return func() tea.Msg {
		if err := ask.Reply(events.Dir(), id, a); err != nil {
			return sentMsg{"Couldn't answer: " + err.Error()}
		}
		return sentMsg{"You " + said + " in " + clip(title, 40) + "."}
	}
}

func (m *Model) sendPrompt(text string) tea.Cmd {
	r := m.reply
	in, _ := term.Load(events.Dir(), r.session)
	title := clip(r.title, 40)
	m.closeReply()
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

func (m *Model) closeReply() {
	if m.reply == nil {
		return
	}
	m.view = m.reply.from
	m.reply = nil
	if m.view == convView {
		m.vp.SetContent("")
	}
	m.refreshDetail(true)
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

// replyKey handles keys on the reply page.
func (m Model) replyKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	r := m.reply
	if r.typing {
		switch k.String() {
		case "esc":
			if r.req == nil {
				m.closeReply()
				return m, m.scan()
			}
			r.typing = false
			r.input.Blur()
			m.refreshReply(false)
			return m, nil
		case "enter":
			text := strings.TrimSpace(r.input.Value())
			if r.req == nil {
				if text == "" {
					return m, nil
				}
				return m, m.sendPrompt(text)
			}
			opts := m.replyOptions()
			if r.sel < len(opts) {
				return m, opts[r.sel].pick(&m, text)
			}
			return m, nil
		case "ctrl+c":
			return m, tea.Quit
		}
		var cmd tea.Cmd
		r.input, cmd = r.input.Update(k)
		return m, cmd
	}
	opts := m.replyOptions()
	switch key := k.String(); key {
	case "esc", "q":
		m.closeReply()
		return m, m.scan()
	case "ctrl+c":
		return m, tea.Quit
	case "up", "k", "shift+tab":
		if r.sel > 0 {
			r.sel--
		}
	case "down", "j", "tab":
		if r.sel < len(opts)-1 {
			r.sel++
		}
	case "enter", " ":
		return m, m.pickOption(opts)
	case "o":
		return m, m.jump(m.sessionByID(r.session))
	default:
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			if i := int(key[0] - '1'); i < len(opts) {
				r.sel = i
				return m, m.pickOption(opts)
			}
		}
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(k)
		return m, cmd
	}
	m.refreshReply(false)
	return m, nil
}

func (m *Model) pickOption(opts []replyOption) tea.Cmd {
	r := m.reply
	if r.readonly != "" {
		m.flash = r.readonly
		return nil
	}
	if r.sel >= len(opts) {
		return nil
	}
	o := opts[r.sel]
	if o.text != "" {
		r.typing = true
		r.input.SetValue("")
		r.input.Placeholder = o.text
		m.refreshReply(false)
		return r.input.Focus()
	}
	cmd := o.pick(m, "")
	if m.reply != nil {
		m.refreshReply(false)
	}
	return cmd
}

func (m *Model) sessionByID(id string) *monitor.Session {
	for _, s := range m.all {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// refreshReply redraws the reply page.
func (m *Model) refreshReply(top bool) {
	r := m.reply
	if r == nil {
		return
	}
	w := m.width
	if w <= 20 {
		w = 100
	}
	var b strings.Builder
	b.WriteString(heading.Render(r.title) + "\n")
	if r.req == nil {
		b.WriteString(dim.Render("Claude is waiting for your next prompt. ember types it into the session's tab and presses Return.") + "\n")
		if s := m.sessionByID(r.session); s != nil && s.Conv.LastText != "" {
			b.WriteString("\n" + m.section("Claude's last message") + "\n" + markdown(s.Conv.LastText, w) + "\n")
		}
		m.vp.SetContent(b.String())
		m.vp.GotoBottom()
		return
	}
	req := *r.req
	who := "Claude"
	if req.AgentType != "" {
		who = "Sub-agent " + req.AgentType
	}
	switch req.Kind() {
	case ask.Question:
		qs := req.Questions()
		if r.qIdx < len(qs) {
			q := qs[r.qIdx]
			count := ""
			if len(qs) > 1 {
				count = fmt.Sprintf(" (%d of %d)", r.qIdx+1, len(qs))
			}
			b.WriteString(stateStyle(monitor.NeedsAnswer).Render("? "+who+" asks"+count) + "  " + dim.Render(q.Header) + "\n\n")
			b.WriteString(markdown(q.Question, w) + "\n\n")
			if q.MultiSelect {
				b.WriteString(dim.Render("  Pick any number: enter ticks an option, then choose Submit.") + "\n")
			}
		}
	case ask.Plan:
		b.WriteString(stateStyle(monitor.NeedsAnswer).Render("? "+who+" has a plan, and asks whether to go ahead") + "\n\n")
		plan, _ := req.Input["plan"].(string)
		b.WriteString(markdown(plan, w) + "\n\n")
	default:
		b.WriteString(stateStyle(monitor.NeedsApproval).Render("! "+who+" wants to use "+toolName(req.Tool)) + "\n\n")
		e := transcript.Entry{Kind: transcript.EntryTool, Tool: req.Tool, Input: req.Input}
		if d, _ := req.Input["description"].(string); d != "" {
			b.WriteString("  " + d + "\n")
		}
		detail := toolInput(e)
		if detail == "" {
			detail = toolInputAll(req.Input)
		}
		b.WriteString(indentBlock(detail, w, 40) + "\n\n")
	}
	if r.readonly != "" {
		b.WriteString(warnSt.Render(wrapPlain("ember can't answer this one. "+r.readonly, w)) + "\n\n")
	}
	for i, o := range m.replyOptions() {
		mark := "  "
		if req.Kind() == ask.Question && r.multi[i] {
			mark = okMark.Render("✓ ")
		}
		line := fmt.Sprintf("%s%d. %s", mark, i+1, o.label)
		if i == r.sel {
			line = selected.Render("> " + line)
		} else {
			line = "  " + line
		}
		b.WriteString(line + "\n")
		if o.note != "" {
			b.WriteString("       " + dim.Render(clip(o.note, max(10, w-10))) + "\n")
		}
	}
	m.vp.SetContent(b.String())
	if top {
		m.vp.GotoTop()
	}
	// Keep the options in sight under a long plan.
	if m.vp.TotalLineCount() > m.vp.Height && !top {
		m.vp.GotoBottom()
	}
}

// toolInputAll lists every field of a tool's input.
func toolInputAll(in map[string]any) string {
	return toolInput(transcript.Entry{Tool: "?", Input: in})
}

// replyFooter is the text box, when open.
func (m Model) replyFooter() string {
	if m.reply == nil || !m.reply.typing {
		return ""
	}
	return m.reply.input.View()
}

// checkReply closes the reply page when its prompt is gone: answered in
// the terminal, or the session moved on.
func (m *Model) checkReply() {
	r := m.reply
	if r == nil || r.req == nil {
		return
	}
	if r.readonly != "" {
		// Shown from the transcript: close once the session moves on.
		if s := m.sessionByID(r.session); s == nil || (s.State != monitor.NeedsAnswer && s.State != monitor.NeedsApproval) {
			m.closeReply()
			m.flash = "That prompt was answered in the terminal."
		}
		return
	}
	for _, a := range m.asks[r.session] {
		if a.ID == r.req.ID {
			return
		}
	}
	m.closeReply()
	m.flash = "That prompt was answered in the terminal."
}

// cantAnswer explains why ember has no waiting hook for s's prompt.
func (m *Model) cantAnswer(s *monitor.Session) string {
	if m.act.HooksInstalled != nil && !m.act.HooksInstalled() {
		return "Its hooks are off or out of date: press esc, then s, and turn Live status off and on."
	}
	last, ok := ask.LastRun(events.Dir(), s.ID)
	switch {
	case !ok:
		return "Claude Code hasn't run ember's reply hook in this session, probably because the session started before the hook was added. Answer this prompt in its tab (o), then restart the session (/exit, then claude --resume " + s.ID + ") so ember can answer the next ones."
	case last.Outcome == "ember closed":
		return "The prompt appeared while ember was closed, so ember's hook didn't wait for it. Answer it in its tab (o)."
	}
	return "ember's hook stopped waiting for it (" + last.Outcome + "). Answer it in its tab (o)."
}

// wrapPlain wraps text to the width, without the indent wrap adds.
func wrapPlain(s string, width int) string {
	return lipgloss.NewStyle().Width(max(20, width-2)).Render(s)
}
