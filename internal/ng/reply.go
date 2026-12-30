package ng

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// decodeReply reads what a script printed as one JSON object into into, refusing a key into has no field for.
// Each error completes "the reply".
func decodeReply(reply []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(reply))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("is not one JSON object: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("holds more than one JSON object")
	}
	return nil
}
