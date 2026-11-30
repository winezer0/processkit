package processrunner

import (
	"context"
	"errors"
	"os"
	"time"
)

// Stdio exposes interactive byte streams owned by the associated Handle.
type Stdio struct {
	Stdin  *os.File
	Stdout *os.File
}

// close releases interactive endpoints after the owned process tree has exited.
func (streams *Stdio) close() error {
	if streams == nil {
		return nil
	}
	return errors.Join(closeInteractivePipe(streams.Stdin), closeInteractivePipe(streams.Stdout))
}

// closeInteractivePipe accepts endpoints already closed by their protocol consumer.
func closeInteractivePipe(file *os.File) error {
	err := file.Close()
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}

// StartStdio starts interactive stdio under the same tree ownership as Start.
// Protocol stdout bypasses capture, redaction and output callbacks.
func StartStdio(ctx context.Context, invocation Invocation) (*Handle, *Stdio, error) {
	return StartStdioWithOptions(ctx, invocation, StartOptions{})
}

// StartStdioWithOptions combines interactive streams and enforced tree limits.
func StartStdioWithOptions(ctx context.Context, invocation Invocation, options StartOptions) (*Handle, *Stdio, error) {
	input, writer, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	reader, output, err := os.Pipe()
	if err != nil {
		return nil, nil, errors.Join(err, input.Close(), writer.Close())
	}
	config := invocationConfig{Invocation: invocation, stdin: input, stdout: output, settings: options}
	streams := &Stdio{Stdin: writer, Stdout: reader}
	config.stdio = streams
	handle, err := start(ctx, config, options.RunOptions, true)
	closeErr := errors.Join(input.Close(), output.Close())
	if err != nil {
		return nil, nil, errors.Join(err, closeErr, writer.Close(), reader.Close())
	}
	if closeErr != nil {
		handle.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, waitErr := handle.Wait(waitCtx)
		return nil, nil, errors.Join(closeErr, waitErr, streams.close())
	}
	return handle, streams, nil
}
