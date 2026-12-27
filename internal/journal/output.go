package journal

import (
	"bufio"
	"context"
	"io"
	"os"
	"strings"
	"time"
)

// Write to a private sibling first. Neither a failed write nor cancellation
// should leave a partial file that looks like a finished backup or export.
func writeLocalFile(ctx context.Context, dir, prefix, extension string, encode func(io.Writer) error) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := privateDir(dir); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, prefix+time.Now().Format("20060102-150405")+"-*.tmp")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	w := bufio.NewWriterSize(f, 64<<10)
	err = encode(w)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = w.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	final := strings.TrimSuffix(tmp, ".tmp") + "." + extension
	// Link publishes the complete file without replacing an existing one.
	if err := os.Link(tmp, final); err != nil {
		return "", err
	}
	return final, nil
}
