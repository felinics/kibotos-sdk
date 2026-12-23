package guest

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// statement is a pipeline. After && or || it depends on the status so far.
type statement struct {
	after    string
	pipeline []step
}

// step is one part of a pipeline: a command, or an if when it has branches.
// The words of an if are its redirections.
type step struct {
	words    []word
	branches []branch
}

// branch is a condition with what runs when it holds. The one of else has no
// condition.
type branch struct{ condition, body []statement }

// word is an operator, or text in parts that differ in how they are expanded.
type word struct {
	operator string
	parts    []part
}

type part struct {
	text   string
	quoted bool // no splitting into words
	raw    bool // no variables either
}

// is reports whether the word is a keyword. A quoted one is ordinary text.
func (w word) is(keywords ...string) bool {
	return w.operator == "" && len(w.parts) == 1 && !w.parts[0].quoted && slices.Contains(keywords, w.parts[0].text)
}

// parse reads a script.
func parse(text string) ([]statement, error) {
	words, err := split(text)
	if err != nil {
		return nil, err
	}
	p := &parser{words}
	statements, err := p.list()
	if err == nil && len(p.words) > 0 {
		err = p.unexpected()
	}
	return statements, err
}

type parser struct{ words []word }

func (p *parser) unexpected() error {
	switch {
	case len(p.words) == 0:
		return errors.New("syntax error: unexpected end")
	case p.words[0].operator != "":
		return fmt.Errorf("syntax error: %q unexpected", p.words[0].operator)
	}
	return fmt.Errorf("syntax error: %q unexpected", p.words[0].parts[0].text)
}

// operator takes the next word if it is the operator.
func (p *parser) operator(operator string) bool {
	if len(p.words) == 0 || p.words[0].operator != operator {
		return false
	}
	p.words = p.words[1:]
	return true
}

// keyword takes the next word if it is the keyword.
func (p *parser) keyword(keyword string) bool {
	if len(p.words) == 0 || !p.words[0].is(keyword) {
		return false
	}
	p.words = p.words[1:]
	return true
}

// list reads statements up to the end or to a keyword that ends a part of an
// if.
func (p *parser) list() ([]statement, error) {
	var found []statement
	after := ""
	for {
		for p.operator(";") {
		}
		if len(p.words) == 0 || p.words[0].is("then", "elif", "else", "fi") {
			if after != "" {
				return nil, p.unexpected()
			}
			return found, nil
		}
		next := statement{after: after}
		for more := true; more; more = p.operator("|") {
			part, err := p.step()
			if err != nil {
				return nil, err
			}
			next.pipeline = append(next.pipeline, part)
		}
		found, after = append(found, next), ""
		switch {
		case p.operator("&&"):
			after = "&&"
		case p.operator("||"):
			after = "||"
		}
	}
}

func (p *parser) step() (step, error) {
	var found step
	compound := p.keyword("if")
	if compound {
		var err error
		if found.branches, err = p.branches(); err != nil {
			return step{}, err
		}
	}
	for len(p.words) > 0 {
		next := p.words[0]
		file := false
		switch next.operator {
		case "<", ">", ">>", "2>":
			file = true
		case "2>&1", ">&2":
		case "":
			if compound {
				return found, p.end()
			}
		default:
			if len(found.words) == 0 && !compound {
				return step{}, p.unexpected()
			}
			return found, nil
		}
		found.words, p.words = append(found.words, next), p.words[1:]
		if file {
			if len(p.words) == 0 || p.words[0].operator != "" {
				return step{}, p.unexpected()
			}
			found.words, p.words = append(found.words, p.words[0]), p.words[1:]
		}
	}
	if len(found.words) == 0 && !compound {
		return step{}, p.unexpected()
	}
	return found, nil
}

// end checks the word after fi: only a keyword that ends an outer if may
// follow without a separator.
func (p *parser) end() error {
	if p.words[0].is("then", "elif", "else", "fi") {
		return nil
	}
	return p.unexpected()
}

// branches reads an if from its condition to fi.
func (p *parser) branches() ([]branch, error) {
	var found []branch
	for {
		condition, err := p.part("then")
		if err != nil {
			return nil, err
		}
		body, err := p.part("elif", "else", "fi")
		if err != nil {
			return nil, err
		}
		found = append(found, branch{condition, body})
		if p.keyword("elif") {
			continue
		}
		if p.keyword("else") {
			if body, err = p.part("fi"); err != nil {
				return nil, err
			}
			found = append(found, branch{nil, body})
		} else {
			p.keyword("fi")
		}
		return found, nil
	}
}

// part reads statements, at least one, up to a keyword. A single keyword is
// taken, of several the caller takes the one it finds.
func (p *parser) part(until ...string) ([]statement, error) {
	found, err := p.list()
	if err != nil {
		return nil, err
	}
	if len(found) == 0 || len(p.words) == 0 || !p.words[0].is(until...) {
		return nil, p.unexpected()
	}
	if len(until) == 1 {
		p.keyword(until[0])
	}
	return found, nil
}

// operators, the longer ones first.
var operators = []string{"2>&1", "1>&2", "&&", "||", ">>", ">&2", "2>", "1>", "|", ";", "\n", ">", "<"}

// split cuts a script into words and operators.
func split(text string) ([]word, error) {
	var words []word
	var current *word
	add := func(p part) {
		if current == nil {
			current = &word{}
		}
		if n := len(current.parts); n > 0 && !p.quoted && !current.parts[n-1].quoted {
			current.parts[n-1].text += p.text
			return
		}
		current.parts = append(current.parts, p)
	}
	end := func() {
		if current != nil {
			words, current = append(words, *current), nil
		}
	}
scan:
	for i := 0; i < len(text); {
		for _, operator := range operators {
			digit := operator[0] == '1' || operator[0] == '2'
			if strings.HasPrefix(text[i:], operator) && (!digit || current == nil) {
				end()
				i += len(operator)
				switch operator {
				case "1>&2":
					operator = ">&2"
				case "1>":
					operator = ">"
				case "\n":
					operator = ";"
				}
				words = append(words, word{operator: operator})
				continue scan
			}
		}
		switch text[i] {
		case ' ', '\t', '\r':
			end()
			i++
		case '#':
			if current != nil {
				add(part{text: "#"})
				i++
				break
			}
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case '\'':
			length := strings.IndexByte(text[i+1:], '\'')
			if length < 0 {
				return nil, errors.New("unterminated quoted string")
			}
			add(part{text: text[i+1 : i+1+length], quoted: true, raw: true})
			i += length + 2
		case '"':
			var content strings.Builder
			for i++; i < len(text) && text[i] != '"'; i++ {
				if text[i] == '\\' && i+1 < len(text) && strings.IndexByte("\"\\$`", text[i+1]) >= 0 {
					i++
					if text[i] == '$' { // an escaped dollar sign is no variable
						add(part{text: content.String(), quoted: true})
						content.Reset()
						add(part{text: "$", quoted: true, raw: true})
						continue
					}
				}
				content.WriteByte(text[i])
			}
			if i == len(text) {
				return nil, errors.New("unterminated quoted string")
			}
			add(part{text: content.String(), quoted: true})
			i++
		case '\\':
			if i+1 < len(text) {
				add(part{text: text[i+1 : i+2], quoted: true, raw: true})
			}
			i += 2
		default:
			add(part{text: text[i : i+1]})
			i++
		}
	}
	end()
	return words, nil
}
