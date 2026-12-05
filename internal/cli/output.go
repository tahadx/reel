package cli

import (
	"encoding/json"
	"fmt"
	"io"
)

// writeResult encodes a Result for the terminal. A JSON document wins when
// present; otherwise the human text is printed.
func writeResult(w io.Writer, result Result) error {
	if result.JSON != nil {
		return writeJSON(w, result.JSON, result.Pretty)
	}
	return writeText(w, result.Text)
}

// writeJSON encodes a JSON document. HTML escaping stays disabled so the
// wire text the panel parses does not change.
func writeJSON(w io.Writer, value any, pretty bool) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	if pretty {
		encoder.SetIndent("", "  ")
	}
	return encoder.Encode(value)
}

// writeText prints text with one trailing newline.
func writeText(w io.Writer, text string) error {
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
