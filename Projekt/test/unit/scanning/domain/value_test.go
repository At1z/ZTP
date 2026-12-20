package domain_test

import (
	"testing"

	"iacscanner/internal/scanning/domain"
)

func TestKnownValueReadsOnlyAsItsOwnKind(t *testing.T) {
	v := domain.String("public-read")
	if s, ok := v.AsString(); !ok || s != "public-read" {
		t.Errorf("AsString() = %q, %v; want public-read", s, ok)
	}
	if _, ok := v.AsBool(); ok {
		t.Error("a string reads as a bool")
	}
	if _, ok := v.AsList(); ok {
		t.Error("a string reads as a list")
	}
	if !v.IsKnown() {
		t.Error("a string is not known")
	}
}

func TestUnknownValueReadsAsNothing(t *testing.T) {
	v := domain.Unknown
	if v.IsKnown() {
		t.Error("Unknown is known")
	}
	if _, ok := v.AsString(); ok {
		t.Error("Unknown reads as a string")
	}
	if _, ok := v.AsBool(); ok {
		t.Error("Unknown reads as a bool")
	}
	if _, ok := v.AsNumber(); ok {
		t.Error("Unknown reads as a number")
	}
	if _, ok := v.AsList(); ok {
		t.Error("Unknown reads as a list")
	}
	if _, ok := v.AsObject(); ok {
		t.Error("Unknown reads as an object")
	}
}

func TestEmptyListAndObjectAreKnown(t *testing.T) {
	if !domain.List(nil).IsKnown() {
		t.Error("empty list is not known")
	}
	if !domain.Object(nil).IsKnown() {
		t.Error("empty object is not known")
	}
}

func TestAttributeDistinguishesNotSetFromUnknown(t *testing.T) {
	b := domain.Body{Attributes: map[string]domain.Value{"encrypted": domain.Unknown}}
	v, ok := b.Attribute("encrypted")
	if !ok || v.IsKnown() {
		t.Errorf("encrypted = %v, %v; want set and Unknown", v, ok)
	}
	if _, ok := b.Attribute("kms_key_id"); ok {
		t.Error("kms_key_id is set, want not set")
	}
}
