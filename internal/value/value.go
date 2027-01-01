// Package value holds JSON whose objects keep the order of their keys.
//
// Notion tells the order of columns and options only by the order in its answers.
// Reading something that is not there is never an error: it gives a value that is not set.
package value

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// Value is null, a bool, a number, a string, a list or an object.
type Value struct{ data any }

type object struct {
	keys  []string
	items map[string]Value
}

// Parse reads a JSON document.
func Parse(data []byte) (Value, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	result, err := read(decoder)
	if err != nil {
		return Value{}, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return Value{}, fmt.Errorf("unexpected data after the JSON document")
	}
	return result, nil
}

func read(decoder *json.Decoder) (Value, error) {
	token, err := decoder.Token()
	if err != nil {
		return Value{}, err
	}
	switch token {
	case json.Delim('{'):
		result := object{items: map[string]Value{}}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return Value{}, err
			}
			item, err := read(decoder)
			if err != nil {
				return Value{}, err
			}
			result.set(key.(string), item)
		}
		_, err = decoder.Token()
		return Value{&result}, err
	case json.Delim('['):
		list := []Value{}
		for decoder.More() {
			item, err := read(decoder)
			if err != nil {
				return Value{}, err
			}
			list = append(list, item)
		}
		_, err = decoder.Token()
		return Value{list}, err
	}
	return Value{token}, nil
}

func (o *object) set(key string, item Value) {
	if _, exists := o.items[key]; !exists {
		o.keys = append(o.keys, key)
	}
	o.items[key] = item
}

// Of wraps nil, a bool, an int, a float64, a string or a list of values.
func Of(data any) Value {
	switch data := data.(type) {
	case int:
		return Value{json.Number(strconv.Itoa(data))}
	case float64:
		return Value{json.Number(strconv.FormatFloat(data, 'g', -1, 64))}
	case []Value, bool, string, json.Number, nil:
		return Value{data}
	}
	panic(fmt.Sprintf("value.Of does not accept %T", data))
}

// Object makes an object from keys and what Of accepts, in turn. Values are accepted as well.
func Object(pairs ...any) Value {
	result := object{items: map[string]Value{}}
	for i := 0; i < len(pairs); i += 2 {
		item, ok := pairs[i+1].(Value)
		if !ok {
			item = Of(pairs[i+1])
		}
		result.set(pairs[i].(string), item)
	}
	return Value{&result}
}

// With returns a copy of an object with one entry changed or added.
func (v Value) With(key string, item Value) Value {
	result := object{items: map[string]Value{}}
	for _, name := range v.Keys() {
		result.set(name, v.Get(name))
	}
	result.set(key, item)
	return Value{&result}
}

// Get follows keys through nested objects.
func (v Value) Get(path ...string) Value {
	for _, key := range path {
		o, ok := v.data.(*object)
		if !ok {
			return Value{}
		}
		v = o.items[key]
	}
	return v
}

// Keys of an object, in their order.
func (v Value) Keys() []string {
	if o, ok := v.data.(*object); ok {
		return o.keys
	}
	return nil
}

// List gives the items of a list.
func (v Value) List() []Value {
	list, _ := v.data.([]Value)
	return list
}

// Field collects one entry of every item of a list that has it.
func (v Value) Field(key string) []Value {
	var found []Value
	for _, item := range v.List() {
		if entry := item.Get(key); entry.IsSet() {
			found = append(found, entry)
		}
	}
	return found
}

// IsSet tells whether there is a value other than null.
func (v Value) IsSet() bool { return v.data != nil }

// IsObject tells whether the value has keys.
func (v Value) IsObject() bool { _, ok := v.data.(*object); return ok }

// IsList tells whether the value is a list.
func (v Value) IsList() bool { _, ok := v.data.([]Value); return ok }

// IsNumber tells whether the value is a number.
func (v Value) IsNumber() bool { _, ok := v.data.(json.Number); return ok }

// IsString tells whether the value is a text.
func (v Value) IsString() bool { _, ok := v.data.(string); return ok }

// Bool is true for true and for everything that is neither empty nor zero.
func (v Value) Bool() bool {
	switch data := v.data.(type) {
	case bool:
		return data
	case string:
		return data != "" && data != "0"
	case json.Number:
		return v.Float() != 0
	case []Value:
		return len(data) > 0
	case *object:
		return len(data.keys) > 0
	}
	return false
}

// Float reads a number, also from a text.
func (v Value) Float() float64 {
	switch data := v.data.(type) {
	case json.Number:
		number, _ := data.Float64()
		return number
	case string:
		number, _ := strconv.ParseFloat(strings.TrimSpace(data), 64)
		return number
	}
	return 0
}

// Int reads a number without its fraction.
func (v Value) Int() int { return int(v.Float()) }

// String gives a text or number as text, and nothing for everything else.
func (v Value) String() string {
	switch data := v.data.(type) {
	case string:
		return data
	case json.Number:
		if number, err := data.Int64(); err == nil {
			return strconv.FormatInt(number, 10)
		}
		return Number(v.Float())
	}
	return ""
}

// Or returns the value, or the text if there is none.
func (v Value) Or(text string) string {
	if v.IsSet() {
		return v.String()
	}
	return text
}

// Number writes a number with up to 14 digits, so that 0.1 + 0.2 is 0.3.
func Number(number float64) string {
	if number == 0 || math.IsNaN(number) || math.IsInf(number, 0) {
		if math.Signbit(number) {
			return "-0"
		}
		return "0"
	}
	if size := math.Abs(number); size >= 1e-4 && size < 1e15 {
		rounded, _ := strconv.ParseFloat(strconv.FormatFloat(number, 'g', 14, 64), 64)
		return strconv.FormatFloat(rounded, 'f', -1, 64)
	}
	return strconv.FormatFloat(number, 'G', -1, 64)
}

// MarshalJSON keeps the order of the keys.
func (v Value) MarshalJSON() ([]byte, error) {
	o, ok := v.data.(*object)
	if !ok {
		return encode(v.data)
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := encode(key)
		if err != nil {
			return nil, err
		}
		item, err := o.items[key].MarshalJSON()
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(item)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// UnmarshalJSON reads any document.
func (v *Value) UnmarshalJSON(data []byte) error {
	result, err := Parse(data)
	*v = result
	return err
}

func encode(data any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(data)
	return bytes.TrimRight(out.Bytes(), "\n"), err
}
