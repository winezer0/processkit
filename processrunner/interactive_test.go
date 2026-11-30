package processrunner

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestManagedStdio verifies raw transport and cleanup through one shared Handle.
func TestManagedStdio(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "lifecycle.exe")
	source := os.Getenv("PROCESSKIT_LIFECYCLE_FIXTURE")
	if source == "" {
		source = "../../mgcodesec/vulndemo/others/process-lifecycle/main.go"
	}
	build := exec.Command("go", "build", "-o", binary, source)
	if body, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build shared fixture: %v\n%s", err, body)
	}
	t.Run("raw echo", func(t *testing.T) {
		handle, streams, err := StartStdio(t.Context(), Invocation{Binary: binary, Args: []string{"-mode", "echo"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(handle.Stop)
		const want = "Content-Length: 2\r\n\r\n{}"
		if _, err := io.WriteString(streams.Stdin, want); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, len(want))
		if _, err := io.ReadFull(streams.Stdout, got); err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("raw protocol=%q, want %q", got, want)
		}
		_ = streams.Stdin.Close()
		result, err := handle.Wait(t.Context())
		if err != nil || len(result.Output) != 0 || handle.CleanupError() != nil {
			t.Fatalf("result=%+v err=%v cleanup=%v", result, err, handle.CleanupError())
		}
	})
	t.Run("concurrent stop and wait", func(t *testing.T) {
		handle, _, err := StartStdio(t.Context(), Invocation{Binary: binary, Args: []string{"-behavior", "ignore-initialize"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(handle.Stop)
		var group sync.WaitGroup
		for range 12 {
			group.Go(func() {
				handle.Stop()
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				if _, err := handle.Wait(ctx); !errors.Is(err, context.Canceled) {
					t.Errorf("Wait=%v", err)
				}
			})
		}
		group.Wait()
		if err := handle.CleanupError(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("startup failure", func(t *testing.T) {
		handle, streams, err := StartStdio(t.Context(), Invocation{Binary: filepath.Join(t.TempDir(), "missing")})
		if err == nil || handle != nil || streams != nil {
			t.Fatalf("startup=%v,%v,%v", handle, streams, err)
		}
	})
}

// TestParseEnvironment validates complete values, invalid names and duplicate overrides.
func TestParseEnvironment(t *testing.T) {
	values, err := ParseEnvironment([]string{"FIXTURE=first", "FIXTURE=second=value", "EMPTY="})
	if err != nil || values["FIXTURE"] != "second=value" || values["EMPTY"] != "" {
		t.Fatalf("environment=%v err=%v", values, err)
	}
	for _, entry := range []string{"missing-separator", "=invalid", "NUL=\x00"} {
		if _, err := ParseEnvironment([]string{entry}); err == nil {
			t.Fatalf("accepted %q", entry)
		}
	}
}
