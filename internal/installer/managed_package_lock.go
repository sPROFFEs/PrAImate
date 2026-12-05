package installer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

func lockManagedPackage(ctx context.Context, root string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(root, "install.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			f.Close()
			return nil, err
		}
		err = tryPackageLock(f)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, errPackageBusy) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}
