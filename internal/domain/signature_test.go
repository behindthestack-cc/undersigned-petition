package domain

import (
	"reflect"
	"testing"
)

func TestPublicSignatureHasNoEmailField(t *testing.T) {
	ps := PublicSignature{}
	tp := reflect.TypeOf(ps)
	for i := 0; i < tp.NumField(); i++ {
		if tp.Field(i).Name == "Email" {
			t.Fatalf("PublicSignature must not have an Email field — Email is never public per CONTEXT.md. See ADR-0013.")
		}
	}
}
