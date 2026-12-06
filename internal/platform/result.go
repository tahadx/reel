package platform

import (
	"encoding/json"
	"fmt"
	"io"
)

// Result is a command's view model: the JSON document when --json was asked
// for, and the human text otherwise. Callers render it with Render.
type Result struct {
	JSON   any
	Text   string
	Pretty bool
}

// Render writes the result to w. A JSON document wins when present; otherwise
// the human text is printed.
func (r Result) Render(w io.Writer) error {
	if r.JSON != nil {
		return renderJSON(w, r.JSON, r.Pretty)
	}
	return renderText(w, r.Text)
}

// renderJSON encodes a JSON document. HTML escaping stays disabled so the
// wire text the panel parses does not change.
func renderJSON(w io.Writer, value any, pretty bool) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	if pretty {
		encoder.SetIndent("", "  ")
	}
	return encoder.Encode(value)
}

// renderText prints text with one trailing newline.
func renderText(w io.Writer, text string) error {
	if text == "" {
		return nil
	}
	if text[len(text)-1] == '\n' {
		_, err := io.WriteString(w, text)
		return err
	}
	_, err := fmt.Fprintln(w, text)
	return err
}
