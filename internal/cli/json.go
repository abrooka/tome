package cli

import (
	"encoding/json"
	"io"
)

// writeJSON writes value as indented JSON with a trailing newline.
func writeJSON(out io.Writer, value any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}
