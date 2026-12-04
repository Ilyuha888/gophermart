// AI-log: written by an agent (Claude) from the owner's design; the owner chose the function, its signature and the rule that one value is the whole body.

package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// decodeJSON reads the body into v. Anything but space after the value is an error.
func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return err
	}
	// The first Decode stops at the end of its value and leaves the rest unread.
	err := dec.Decode(new(json.RawMessage))
	if err == nil {
		return errors.New("more than one value")
	}
	if !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}
