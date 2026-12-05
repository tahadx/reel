package platform

// Result is a command's view model: the JSON document when --json was asked
// for, and the human text otherwise. The CLI prints it.
type Result struct {
	JSON   any
	Text   string
	Pretty bool
}
