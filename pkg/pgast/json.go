package pgast

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
)

// The nodes read and write the JSON of libpg_query's pg_query_parse with
// encoding/json: a Node is an object with one key, the name of the node's
// struct; enums are written by name; a nil Node field or an empty list is
// left out, as are other fields with zero values, except enums and those
// whose json tag has no omitempty. Decoding refuses unknown keys inside every
// Node.

// decodeStrict decodes the single JSON value data into v, refusing keys
// that v has no field for.
func decodeStrict(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errors.New("pgast: data after the JSON value")
	}
	return nil
}

// jsonNode is a Node in the JSON of libpg_query: an object with one key,
// the name of the node's struct, that holds the node, as in
// {"ColumnRef":{...}}. A nil Node, or a nil pointer in it, is {}.
type jsonNode struct {
	n Node
}

// IsZero makes a field tagged omitzero left out for a nil Node only: a nil
// pointer in it is written as {}, as encoding/json writes an interface
// that is not nil under omitempty.
func (j jsonNode) IsZero() bool {
	return j.n == nil
}

// MarshalJSON writes the node keyed by the name of its struct.
func (j jsonNode) MarshalJSON() ([]byte, error) {
	if isNil(j.n) {
		return []byte("{}"), nil
	}
	data, err := json.Marshal(j.n)
	if err != nil {
		return nil, err
	}
	name := reflect.TypeOf(j.n).Elem().Name()
	out := make([]byte, 0, len(name)+len(data)+5)
	out = append(out, `{"`...)
	out = append(out, name...)
	out = append(out, `":`...)
	out = append(out, data...)
	return append(out, '}'), nil
}

// UnmarshalJSON reads a node keyed by the name of its struct, and {} as a
// nil Node. It refuses null, as libpg_query never writes it, and a second
// key, even a repeated one.
func (j *jsonNode) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil {
		return err
	} else if t != json.Delim('{') {
		return errors.New("pgast: a Node is not a JSON object")
	}
	j.n = nil
	if !d.More() {
		return nil
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	name, _ := t.(string)
	n := newNode(name)
	if n == nil {
		return fmt.Errorf("pgast: unknown node %q", name)
	}
	var raw json.RawMessage
	if err := d.Decode(&raw); err != nil {
		return err
	}
	if d.More() {
		return errors.New("pgast: a Node object has more than one key")
	}
	if bytes.Equal(raw, []byte("null")) {
		return fmt.Errorf("pgast: node %s is null", name)
	}
	if err := decodeStrict(raw, n); err != nil {
		return err
	}
	j.n = n
	return nil
}

// wrapNodes returns the list ns for encoding, nil for nil.
func wrapNodes(ns []Node) []jsonNode {
	if ns == nil {
		return nil
	}
	js := make([]jsonNode, len(ns))
	for i, n := range ns {
		js[i] = jsonNode{n}
	}
	return js
}

// unwrapNodes returns the nodes of a decoded list, nil for nil.
func unwrapNodes(js []jsonNode) []Node {
	if js == nil {
		return nil
	}
	ns := make([]Node, len(js))
	for i, j := range js {
		ns[i] = j.n
	}
	return ns
}

// MarshalJSON writes x as _outAConst of libpg_query does: either isnull or
// the value, with a false Boolean as an empty object, and the location
// even when it is zero.
func (x *A_Const) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	value := func(key string, v any) error {
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%q:%s,", key, data)
		return nil
	}
	var err error
	switch {
	case x.Isnull:
		b.WriteString(`"isnull":true,`)
	case isNil(x.Val):
		// No value: libpg_query writes only the location.
	default:
		switch v := x.Val.(type) {
		case *Integer:
			err = value("ival", v)
		case *Float:
			err = value("fval", v)
		case *Boolean:
			if v.GetBoolval() {
				b.WriteString(`"boolval":{"boolval":true},`)
			} else {
				b.WriteString(`"boolval":{},`)
			}
		case *String:
			err = value("sval", v)
		case *BitString:
			err = value("bsval", v)
		}
	}
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&b, `"location":%d}`, x.Location)
	return b.Bytes(), nil
}

// UnmarshalJSON reads x as libpg_query writes it: isnull, the location and
// at most one value, refusing unknown keys.
func (x *A_Const) UnmarshalJSON(data []byte) error {
	var j struct {
		Isnull   bool       `json:"isnull"`
		Location int32      `json:"location"`
		Ival     *Integer   `json:"ival"`
		Fval     *Float     `json:"fval"`
		Boolval  *Boolean   `json:"boolval"`
		Sval     *String    `json:"sval"`
		Bsval    *BitString `json:"bsval"`
	}
	if err := decodeStrict(data, &j); err != nil {
		return err
	}
	*x = A_Const{Isnull: j.Isnull, Location: j.Location}
	// Each value is checked apart: a nil pointer in Value is not nil.
	var vals []Value
	if j.Ival != nil {
		vals = append(vals, j.Ival)
	}
	if j.Fval != nil {
		vals = append(vals, j.Fval)
	}
	if j.Boolval != nil {
		vals = append(vals, j.Boolval)
	}
	if j.Sval != nil {
		vals = append(vals, j.Sval)
	}
	if j.Bsval != nil {
		vals = append(vals, j.Bsval)
	}
	switch len(vals) {
	case 0:
	case 1:
		x.Val = vals[0]
	default:
		return errors.New("pgast: A_Const holds more than one value")
	}
	if x.Isnull && x.Val != nil {
		return errors.New("pgast: A_Const is null and holds a value")
	}
	return nil
}

type enumError struct {
	enum, value string
}

func (e *enumError) Error() string {
	return fmt.Sprintf("pgast: %q is not a value of %s", e.value, e.enum)
}
