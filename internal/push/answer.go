package push

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tsoporan/pocketewe/internal/answer"
)

// questionTimeout bounds the Question hooks of one step, so reading the
// screens never holds up a blocked alert by more than this (sendTimeout and
// this stay well inside the 10 s an alert has to reach the phone). A var
// for the tests.
var questionTimeout = 2 * time.Second

// The option labels a notification offers, as answer.Build maps them.
const (
	labelAllow = "Allow once"
	labelDeny  = "Don’t allow" // U+2019, as answer.Build writes it
)

// Who is a subscription's tailnet identity, as last seen by the server
// (Service.Identify): what Config.CanAct decides a role from. Login is the
// subscription's owner string, which for a tagged node is login/node.
type Who struct {
	Login, Node string
	UserID      int64
	Tags        []string
}

// answerKeys is a blocked push's optional answer object: the two option
// digits the notification's buttons send. Never labels or command text.
type answerKeys struct {
	PaneID     string `json:"pane_id"`
	QuestionID string `json:"question_id"`
	Allow      string `json:"allow"`
	Deny       string `json:"deny"`
}

// NotifyKeys returns the keys of a question's "Allow once" and "Don't allow"
// options when it may be answered from a notification: a permission prompt
// for a command whose option 1 is "Allow once", which the notification shows
// whole, from an agent that is known. Anything else, such as a question or an edit, is answered in
// the app.
func NotifyKeys(q *answer.Question) (allow, deny string, ok bool) {
	if q == nil || q.Kind != answer.KindPermission || q.Command == nil || *q.Command == "" || q.ScreenOnly || q.Asker != nil && !q.Asker.Known() || tooLong(q) {
		return "", "", false
	}
	key := func(label string) string {
		if i := slices.IndexFunc(q.Options, func(o answer.Option) bool { return o.Label == label }); i >= 0 {
			return q.Options[i].Key
		}
		return ""
	}
	allow, deny = key(labelAllow), key(labelDeny)
	if allow != "1" || !isDigit(deny) || allow == deny {
		return "", "", false
	}
	return allow, deny, true
}

// maxBodyLines is how many lines of a command a notification surely shows.
const maxBodyLines = 4

// hidesSome matches a blank line or a long gap, which could push the rest of
// a command out of sight.
var hidesSome = regexp.MustCompile(`\n[ \t]*\n|[ \t]{4,}`)

// unseen reports whether a rune draws nothing, or changes how its neighbours
// are drawn: a control or format character (a bidi override, say), any space
// but the plain one, and the few letters and symbols that are blank.
func unseen(r rune) bool {
	switch r {
	case '\n', '\t':
		return false
	case '\u115f', '\u1160', '\u2800', '\u3164', '\uffa0':
		return true
	}
	return !unicode.IsPrint(r)
}

// tooLong reports whether a notification might not show the question's
// command whole.
func tooLong(q *answer.Question) bool {
	body := questionBody(q)
	return utf8.RuneCountInString(body) > maxBody || strings.Count(body, "\n") >= maxBodyLines ||
		hidesSome.MatchString(body) || strings.ContainsFunc(body, unseen)
}

func isDigit(k string) bool { return len(k) == 1 && k[0] >= '1' && k[0] <= '9' }

// addAnswers gives blocked alerts the question as their body, and those
// that may carry buttons (CanAct) their answer object. It calls the hooks
// outside s.mu (the hub calls Observe with its own lock held, and Question
// takes that lock), reads each pane's question once, all at once, and waits
// at most questionTimeout in all. A failed, slow or missing hook only means
// the plain body and no buttons.
func (s *Service) addAnswers(ctx context.Context, jobs []job) {
	if s.cfg.Question == nil {
		return
	}
	var want []int
	act := make([]bool, len(jobs))  // may carry buttons
	view := make([]bool, len(jobs)) // may carry the question as its body
	panes := map[string]bool{}
	for i, j := range jobs {
		if j.msg.Kind != kindBlocked {
			continue
		}
		act[i] = s.cfg.CanAct != nil && s.cfg.CanAct(j.who)
		view[i] = s.canView(j.who)
		if act[i] || view[i] {
			want = append(want, i)
			panes[j.agent.PaneID] = true
		}
	}
	if len(want) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, questionTimeout)
	defer cancel()
	var mu sync.Mutex
	questions := map[string]*answer.Question{}
	done := make(chan struct{}, len(panes))
	for pane := range panes {
		// Not waited for: a hook that ignores ctx may outlive the step, and
		// its result is then dropped.
		go func() {
			defer func() { done <- struct{}{} }()
			q, err := s.cfg.Question(ctx, pane)
			if err != nil {
				s.cfg.Logf("push: question for %s: %v; no answer buttons", pane, err)
				return
			}
			mu.Lock()
			questions[pane] = q
			mu.Unlock()
		}()
	}
wait:
	for range panes {
		select {
		case <-done:
		case <-ctx.Done():
			s.cfg.Logf("push: reading the questions timed out; no answer buttons for some alerts")
			break wait
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, i := range want {
		j := &jobs[i]
		q := questions[j.agent.PaneID]
		if body := questionBody(q); body != "" && view[i] {
			j.msg.Body = body
		}
		if who := askedBy(q); who != "" && view[i] {
			j.msg.Title, j.msg.Name = who+" "+wantsWhat(q), who
			j.msg.Body += "\n" + whereFrom(q, j.agent)
		}
		allow, deny, ok := NotifyKeys(q)
		if !ok || !act[i] {
			s.cfg.Logf("push: blocked %s without buttons: %s", j.msg.Tag, noButtonsReason(q, act[i]))
			continue
		}
		s.cfg.Logf("push: blocked %s with buttons, question %s", j.msg.Tag, ShortID(q.ID))
		j.msg.Answer = &answerKeys{PaneID: j.agent.PaneID, QuestionID: q.ID, Allow: allow, Deny: deny}
	}
}

// ShortID is the start of a question id, enough to match a push to a tap in
// the logs.
func ShortID(id string) string { return id[:min(len(id), 8)] }

// noButtonsReason says, for the log, why a blocked push has no buttons.
// Never the command or the prompt.
func noButtonsReason(q *answer.Question, canAct bool) string {
	switch {
	case !canAct:
		return "this subscriber may not answer"
	case q == nil:
		return "no question read"
	case q.Kind != answer.KindPermission:
		return "question kind " + string(q.Kind)
	case q.Command == nil || *q.Command == "":
		return "a permission without a command"
	case tooLong(q):
		return "the command is too long to show whole"
	case q.ScreenOnly:
		return "the session hasn't confirmed the command"
	case q.Asker != nil && !q.Asker.Known():
		return "it isn't certain which agent asks"
	}
	return "its options are not Allow once and Don't allow"
}

// askedBy names the subagent that asks q, "" when the main agent does.
func askedBy(q *answer.Question) string {
	if q == nil || q.Asker == nil {
		return ""
	}
	return q.Asker.Who()
}

// wantsWhat is what it asks for, after its name in the title.
func wantsWhat(q *answer.Question) string {
	switch {
	case q.Kind == answer.KindUnknown:
		return "is waiting for you"
	case q.Command != nil:
		return "wants to run a command"
	case q.Title == answer.TitleChange:
		return "wants to change a file"
	case q.Kind == answer.KindPermission:
		return "asks for your OK"
	}
	return "asks you something"
}

// whereFrom is the body's last line: the session it belongs to, its workflow's
// phase, and how many more wait.
func whereFrom(q *answer.Question, a Agent) string {
	line := agentTitle(a)
	if g := q.Asker.Group; g != nil && g.Phase != "" {
		line += " › " + g.Phase
	}
	if n := q.Asker.More; n > 0 {
		line += fmt.Sprintf(" · %d more waiting", n)
	}
	return line
}

// questionBody is a blocked push's body: the command it wants to run, with
// what the agent says about it, or the question it asks; "" for a question with neither (the plain body
// stays).
func questionBody(q *answer.Question) string {
	switch {
	case q == nil || q.Kind == answer.KindUnknown:
		return ""
	case q.Command != nil && *q.Command != "":
		body := strings.TrimSpace(*q.Command)
		if askedBy(q) == "" { // else the title says so
			body = "Wants to run: " + body
		}
		if q.Context != "" {
			body += "\n" + q.Context // the agent's warning, or its reason
		}
		return body
	case q.Context != "":
		// What it's about, whole or cut by the body's length: the diff, the
		// path or the URL.
		where := ""
		if q.Title == answer.TitleChange {
			where = " " + q.Where
		}
		return q.Title + where + "\n" + q.Context
	default:
		return q.Title
	}
}
