package domain

// Value is an attribute value. It is either known (a string, bool, number, list or object)
// or Unknown: set to something the scanner cannot compute without running the tool,
// e.g. a variable or a reference to another resource. Rules must not treat Unknown as "not set".
type Value struct {
	raw any // string, bool, float64, []Value or map[string]Value; nil when unknown
}

// Unknown is a value the scanner cannot compute.
var Unknown = Value{}

// String returns a known string value.
func String(s string) Value { return Value{s} }

// Bool returns a known bool value.
func Bool(b bool) Value { return Value{b} }

// Number returns a known number value.
func Number(f float64) Value { return Value{f} }

// List returns a known list; its items may still be Unknown.
func List(items []Value) Value {
	if items == nil {
		items = []Value{}
	}
	return Value{items}
}

// Object returns a known object (a map such as tags); its fields may still be Unknown.
func Object(fields map[string]Value) Value {
	if fields == nil {
		fields = map[string]Value{}
	}
	return Value{fields}
}

// IsKnown reports whether the scanner could compute the value.
func (v Value) IsKnown() bool { return v.raw != nil }

// AsString returns the value as a string, if it is a known string.
func (v Value) AsString() (string, bool) {
	s, ok := v.raw.(string)
	return s, ok
}

// AsBool returns the value as a bool, if it is a known bool.
func (v Value) AsBool() (bool, bool) {
	b, ok := v.raw.(bool)
	return b, ok
}

// AsNumber returns the value as a number, if it is a known number.
func (v Value) AsNumber() (float64, bool) {
	f, ok := v.raw.(float64)
	return f, ok
}

// AsList returns the items, if the value is a known list.
func (v Value) AsList() ([]Value, bool) {
	l, ok := v.raw.([]Value)
	return l, ok
}

// AsObject returns the fields, if the value is a known object.
func (v Value) AsObject() (map[string]Value, bool) {
	m, ok := v.raw.(map[string]Value)
	return m, ok
}
