package processrunner

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"testing"
	"time"
)

// TestInvocationLayout protects the original exported positional layout.
func TestInvocationLayout(t *testing.T) {
	value := Invocation{nil, nil, "", "go", []string{"version"}, "", nil, 0, 0, false}
	if value.Binary != "go" {
		t.Fatal(value)
	}
	typeInfo := reflect.TypeOf(value)
	for i := 0; i < typeInfo.NumField(); i++ {
		if !typeInfo.Field(i).IsExported() {
			t.Fatalf("private field added: %s", typeInfo.Field(i).Name)
		}
	}
}

// TestExitConfirmationBounds distinguishes an observed failed exit from no exit.
func TestExitConfirmationBounds(t *testing.T) {
	for _, test := range []struct {
		name   string
		result error
		send   bool
		want   error
	}{
		{"success", nil, true, nil},
		{"failed exit", &exec.ExitError{}, true, nil},
		{"wait failure", context.Canceled, true, context.Canceled},
		{"unconfirmed", nil, false, ErrExitUnconfirmed},
	} {
		t.Run(test.name, func(t *testing.T) {
			done := make(chan error, 1)
			if test.send {
				done <- test.result
			}
			if err := waitProcessExit(done, time.Millisecond); !errors.Is(err, test.want) {
				t.Fatalf("wait=%v want=%v", err, test.want)
			}
		})
	}
}
