package people

import (
	"bytes"
	"encoding/json"
)

// opt distinguishes an absent JSON key (Set=false) from an explicit null (Set=true, Val=nil)
// and from a value. PATCH bodies use it so clearing a field is possible.
type opt struct {
	Set bool
	Val *string
}

func (o *opt) UnmarshalJSON(b []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		o.Val = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	o.Val = &s
	return nil
}

// MarshalJSON keeps encoding symmetric (used by tests).
func (o opt) MarshalJSON() ([]byte, error) {
	if o.Val == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*o.Val)
}

// str returns the trimmed value ("" when null or absent).
func (o opt) str() string {
	if o.Val == nil {
		return ""
	}
	return trimSpace(*o.Val)
}

// clear is true when the key was sent as null or as an empty string.
func (o opt) clear() bool { return o.Set && o.str() == "" }
