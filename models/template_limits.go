package models

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/template"
	"text/template/parse"
)

// The variables of a template are short texts. These limits are far above what
// can be done with them, and keep a template from filling the memory.
const (
	// maxTemplateActions limits how deep conditions can be put into each other
	maxTemplateActions = 50_000
	// maxTemplateGrowth is how much longer than the template a text can get
	maxTemplateGrowth = 32 << 20
	// maxFunctionText is the length of the texts a function takes and returns
	maxFunctionText = 64 << 10
	maxFormat       = 500
)

var (
	errTemplateActions = fmt.Errorf("a template can have up to %d expressions in {{ }}", maxTemplateActions)
	errTemplateLoop    = errors.New("range, template and block can't be used, as all variables are plain texts")
	errTemplateSize    = errors.New("the text gets too long")
)

// parseTemplate reads a template that is executed once, with limits.
func parseTemplate(text string) (*template.Template, *templateBudget, error) {
	if strings.Count(text, "{{") > maxTemplateActions {
		return nil, nil, errTemplateActions
	}
	budget := &templateBudget{left: maxTemplateGrowth + len(text)}
	tmpl, err := template.New("template").Funcs(template.FuncMap{
		"print":    budget.limit(fmt.Sprint),
		"println":  budget.limit(fmt.Sprintln),
		"html":     budget.limit(template.HTMLEscaper),
		"js":       budget.limit(template.JSEscaper),
		"urlquery": budget.limit(template.URLQueryEscaper),
		"printf": func(format string, args ...interface{}) (string, error) {
			if len(format) > maxFormat {
				return "", errTemplateSize
			}
			return budget.limit(func(args ...interface{}) string { return fmt.Sprintf(format, args...) })(args...)
		},
	}).Parse(text)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range tmpl.Templates() {
		if repeats(t.Root) {
			return nil, nil, errTemplateLoop
		}
	}
	return tmpl, budget, nil
}

// repeats reports whether a part of the template can be executed repeatedly.
func repeats(list *parse.ListNode) bool {
	if list == nil {
		return false
	}
	for _, node := range list.Nodes {
		switch n := node.(type) {
		case *parse.RangeNode, *parse.TemplateNode:
			return true
		case *parse.IfNode:
			if repeats(n.List) || repeats(n.ElseList) {
				return true
			}
		case *parse.WithNode:
			if repeats(n.List) || repeats(n.ElseList) {
				return true
			}
		}
	}
	return false
}

// templateBudget is how much text a template can still produce.
type templateBudget struct {
	left int
}

func (b *templateBudget) take(n int) error {
	if b.left -= n; b.left < 0 {
		return errTemplateSize
	}
	return nil
}

// limit keeps a function from making texts longer and longer.
func (b *templateBudget) limit(f func(...interface{}) string) func(...interface{}) (string, error) {
	return func(args ...interface{}) (string, error) {
		size := 0
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				size += len(s)
			}
		}
		if size > maxFunctionText {
			return "", errTemplateSize
		}
		text := f(args...)
		if len(text) > maxFunctionText {
			return "", errTemplateSize
		}
		return text, b.take(len(text))
	}
}

// budgetWriter fails when the budget is used up.
type budgetWriter struct {
	io.Writer
	budget *templateBudget
}

func (w budgetWriter) Write(p []byte) (int, error) {
	if err := w.budget.take(len(p)); err != nil {
		return 0, err
	}
	return w.Writer.Write(p)
}
