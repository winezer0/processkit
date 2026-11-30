package processrunner

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"testing"
	"time"
)

// TestInvocationLayout verifies configuration uses public keyed fields.
func TestInvocationLayout(t *testing.T) {
	value := Invocation{Binary: "go", Args: []string{"version"}, HideWindow: true,
		Limits: ResourceLimits{CPUPercent: 25}}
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

// TestInvocationLimitsReachEveryEntry verifies policy cannot be bypassed by entry choice.
func TestInvocationLimitsReachEveryEntry(t *testing.T) {
	invocation := Invocation{Binary: "go", Args: []string{"version"},
		Limits: ResourceLimits{CPUPercent: 101}, HideWindow: true}
	for _, entry := range []struct {
		name string
		run  func(*testing.T) error
	}{
		{"Run", func(t *testing.T) error {
			_, err := Run(t.Context(), invocation, RunOptions{})
			return err
		}},
		{"Start", func(t *testing.T) error {
			handle, err := Start(t.Context(), invocation, RunOptions{})
			if handle != nil {
				handle.Stop()
				_, waitErr := handle.Wait(context.Background())
				t.Fatalf("invalid policy started a process: %v", waitErr)
			}
			return err
		}},
		{"StartStdio", func(t *testing.T) error {
			handle, streams, err := StartStdio(t.Context(), invocation)
			if handle != nil {
				handle.Stop()
				_, waitErr := handle.Wait(context.Background())
				t.Fatalf("invalid policy started a process: %v", waitErr)
			}
			if streams != nil {
				t.Fatal("failed startup returned streams")
			}
			return err
		}},
	} {
		t.Run(entry.name, func(t *testing.T) {
			if err := entry.run(t); err == nil {
				t.Fatal("invalid resource policy accepted")
			}
		})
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
