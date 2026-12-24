package pgast

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// The nodes read and write the JSON of libpg_query's pg_query_parse with
// encoding/json: a Node is an object with one key, the name of the node it
// holds; enums are written by name; fields with zero values are left out,
// except those whose json tag has no omitempty. Decoding refuses unknown
// keys inside every Node.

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
	if x.Isnull {
		b.WriteString(`"isnull":true,`)
	} else {
		switch v := x.Val.(type) {
		case *A_Const_Ival:
			err = value("ival", v.Ival)
		case *A_Const_Fval:
			err = value("fval", v.Fval)
		case *A_Const_Boolval:
			if v.Boolval.GetBoolval() {
				b.WriteString(`"boolval":{"boolval":true},`)
			} else {
				b.WriteString(`"boolval":{},`)
			}
		case *A_Const_Sval:
			err = value("sval", v.Sval)
		case *A_Const_Bsval:
			err = value("bsval", v.Bsval)
		}
	}
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&b, `"location":%d}`, x.Location)
	return b.Bytes(), nil
}

type enumError struct {
	enum, value string
}

func (e *enumError) Error() string {
	return fmt.Sprintf("pgast: %q is not a value of %s", e.value, e.enum)
}

type oneofError struct {
	message string
}

func (e *oneofError) Error() string {
	return fmt.Sprintf("pgast: %s holds more than one variant", e.message)
}
