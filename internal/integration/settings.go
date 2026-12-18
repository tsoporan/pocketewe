package integration

// Editing a settings file somebody else owns: the file is theirs, in their
// order and layout, so an entry is put in and taken out as text and every
// other byte stays as it was.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// item is one member of a JSON object, or one element of an array.
type item struct {
	key        string // "" in an array
	start, end int    // from its key, or its value in an array, to its value's end
	value      int    // where its value starts
}

// list reads the object or array that starts at b[at]. end is its closing
// bracket.
func list(b []byte, at int) (items []item, end int, err error) {
	dec := json.NewDecoder(bytes.NewReader(b[at:]))
	open, err := dec.Token()
	if err != nil {
		return nil, 0, err
	}
	if open != json.Delim('{') && open != json.Delim('[') {
		return nil, 0, errors.New("not an object or a list")
	}
	prev := at + int(dec.InputOffset())
	for dec.More() {
		var it item
		it.start = prev + len(b[prev:]) - len(bytes.TrimLeft(b[prev:], " \t\r\n,"))
		if open == json.Delim('{') {
			k, err := dec.Token()
			if err != nil {
				return nil, 0, err
			}
			it.key, _ = k.(string)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, 0, err
		}
		it.end = at + int(dec.InputOffset())
		it.value = it.end - len(v)
		items = append(items, it)
		prev = it.end
	}
	if _, err := dec.Token(); err != nil {
		return nil, 0, err
	}
	return items, at + int(dec.InputOffset()) - 1, nil
}

func find(items []item, key string) (item, bool) {
	for _, it := range items {
		if it.key == key {
			return it, true
		}
	}
	return item{}, false
}

// indentAt is the white space a line starts with, when nothing else is before
// b[at] on it; ok is false when something is, as in a file on one line.
func indentAt(b []byte, at int) (indent string, ok bool) {
	i := bytes.LastIndexByte(b[:at], '\n')
	if i < 0 {
		return "", false
	}
	s := string(b[i+1 : at])
	return s, strings.TrimLeft(s, " \t") == ""
}

// put adds text, an item, at the end of the object or array at b[at], laid out
// like its neighbours. text gets the indent of its line.
func put(b []byte, at int, unit string, text func(indent string) string) ([]byte, error) {
	items, end, err := list(b, at)
	if err != nil {
		return nil, err
	}
	var add string
	from, to := end, end
	if len(items) > 0 {
		last := items[len(items)-1]
		from, to = last.end, last.end
		if in, ok := indentAt(b, last.start); ok {
			add = ",\n" + in + text(in)
		} else {
			add = ", " + text("")
		}
	} else {
		outer := lineIndent(b, at)
		from = at + 1
		add = "\n" + outer + unit + text(outer+unit) + "\n" + outer
	}
	return splice(b, from, to, add), nil
}

func lineIndent(b []byte, at int) string {
	line := b[bytes.LastIndexByte(b[:at], '\n')+1 : at]
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}

// cut takes items[i] out of the object or array at b[at], with its comma.
func cut(b []byte, at, i int) ([]byte, error) {
	items, end, err := list(b, at)
	if err != nil {
		return nil, err
	}
	switch {
	case len(items) == 1:
		return splice(b, at+1, end, ""), nil
	case i > 0:
		return splice(b, items[i-1].end, items[i].end, ""), nil
	}
	return splice(b, items[0].start, items[1].start, ""), nil
}

func splice(b []byte, from, to int, s string) []byte {
	return append(append(append([]byte{}, b[:from]...), s...), b[to:]...)
}

func render(v any, indent, unit string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent(indent, unit)
	_ = enc.Encode(v) // maps, slices and strings only; cannot fail
	return strings.TrimSpace(buf.String())
}

// hookGroup is one entry under an event in Claude Code's "hooks".
type hookGroup struct {
	Hooks []hookCommand `json:"hooks"`
}

type hookCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Async   bool   `json:"async"`
	Timeout int    `json:"timeout"`
}

// where finds the event's list in the settings and the groups in it that run
// script; list positions are 0 where there is none.
type where struct {
	root, hooks, event int
	ours               []int // indices in the event's list
	text               []string
}

func locate(b []byte, event, script string) (w where, err error) {
	w.root = len(b) - len(bytes.TrimLeft(b, " \t\r\n"))
	if w.root == len(b) || b[w.root] != '{' || !json.Valid(b) {
		return w, errors.New("it isn't a JSON object")
	}
	top, _, err := list(b, w.root)
	if err != nil {
		return w, err
	}
	h, ok := find(top, "hooks")
	if !ok {
		return w, nil
	}
	if b[h.value] != '{' {
		return w, errors.New(`its "hooks" isn't an object`)
	}
	w.hooks = h.value
	events, _, err := list(b, h.value)
	if err != nil {
		return w, err
	}
	e, ok := find(events, event)
	if !ok {
		return w, nil
	}
	if b[e.value] != '[' {
		return w, fmt.Errorf("its %q hooks aren't a list", event)
	}
	w.event = e.value
	groups, _, err := list(b, e.value)
	if err != nil {
		return w, err
	}
	for i, g := range groups {
		var group struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		}
		if json.Unmarshal(b[g.value:g.end], &group) == nil && len(group.Hooks) == 1 && strings.Contains(group.Hooks[0].Command, script) {
			w.ours = append(w.ours, i)
			w.text = append(w.text, string(b[g.value:g.end]))
		}
	}
	return w, nil
}

// without takes every group that runs script out of the event's hooks, and
// what that leaves empty.
func without(b []byte, event, script string) ([]byte, error) {
	w, err := locate(b, event, script)
	if err != nil || len(w.ours) == 0 {
		return b, err
	}
	for i := len(w.ours) - 1; i >= 0; i-- {
		if b, err = cut(b, w.event, w.ours[i]); err != nil {
			return nil, err
		}
	}
	for _, up := range []struct {
		at  int
		key string
	}{{w.hooks, event}, {w.root, "hooks"}} {
		items, _, err := list(b, up.at)
		if err != nil {
			return nil, err
		}
		for i, it := range items {
			if it.key != up.key {
				continue
			}
			if inner, _, err := list(b, it.value); err != nil || len(inner) > 0 {
				return b, err
			}
			if b, err = cut(b, up.at, i); err != nil {
				return nil, err
			}
			break
		}
	}
	return b, nil
}

// with puts group into the event's hooks, in place of any that run script.
func with(b []byte, event, script string, group hookGroup) ([]byte, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		b = []byte("{}\n")
	}
	w, err := locate(b, event, script)
	if err != nil {
		return nil, err
	}
	if len(w.ours) == 1 && sameValue(w.text[0], group) {
		return b, nil
	}
	if b, err = without(b, event, script); err != nil {
		return nil, err
	}
	if w, err = locate(b, event, script); err != nil {
		return nil, err
	}
	unit := "  "
	if top, _, err := list(b, w.root); err == nil && len(top) > 0 {
		if in, ok := indentAt(b, top[0].start); ok && in != "" {
			unit = in
		}
	}
	at, value := w.event, any(group)
	key := ""
	if at == 0 {
		at, key, value = w.hooks, event, []hookGroup{group}
	}
	if at == 0 {
		at, key, value = w.root, "hooks", map[string]any{event: value}
	}
	return put(b, at, unit, func(indent string) string {
		v := render(value, indent, unit)
		if key != "" {
			v = `"` + key + `": ` + v
		}
		return v
	})
}

func sameValue(text string, v any) bool {
	var a, b any
	_ = json.Unmarshal([]byte(text), &a)
	_ = json.Unmarshal([]byte(render(v, "", "")), &b)
	return reflect.DeepEqual(a, b)
}
