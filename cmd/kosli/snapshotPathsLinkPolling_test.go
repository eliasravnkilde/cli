package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rjeczalik/notify"
	"github.com/stretchr/testify/require"
)

func TestPathsWatchPollsRepointedSpecLinkWithoutAnEvent(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.yml"), filepath.Join(dir, "second.yml")
	for _, path := range []string{first, second} {
		require.NoError(t, os.WriteFile(path, []byte("version: 1"), 0o600))
	}
	link := filepath.Join(dir, "paths.yml")
	require.NoError(t, os.Symlink(first, link))

	w, err := startPathsWatch(nil)
	require.NoError(t, err)
	require.NoError(t, w.watchSpecFile(link))
	// Simulate a filesystem that misses the link replacement event.
	originalEvents := w.events
	w.events = make(chan notify.EventInfo)
	defer notify.Stop(originalEvents)
	defer w.close()

	reloaded := make(chan bool, 4)
	w.reload = func(always bool) (bool, error) {
		reloaded <- always
		return true, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	reports := make(chan struct{}, 4)
	go func() {
		done <- w.run(ctx, func() error { reports <- struct{}{}; return nil },
			watchTiming{debounce: 10 * time.Millisecond, repointCheck: 20 * time.Millisecond})
	}()
	defer func() { cancel(); require.NoError(t, <-done) }()

	replaceSymlink(t, second, link)
	select {
	case always := <-reloaded:
		require.True(t, always, "a changed paths file must be reloaded even if its artifacts are unchanged")
	case <-time.After(2 * time.Second):
		t.Fatal("the paths file link was not reloaded")
	}
	select {
	case <-reports:
	case <-time.After(2 * time.Second):
		t.Fatal("the changed paths file was not reported")
	}
}

func TestSpecLinkRepointedToRegularFileIsReportedOnce(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "target.yml"), filepath.Join(dir, "paths.yml")
	require.NoError(t, os.WriteFile(target, []byte("version: 1"), 0o600))
	require.NoError(t, os.Symlink(target, link))
	w, err := startPathsWatch(nil)
	require.NoError(t, err)
	defer w.close()
	require.NoError(t, w.watchSpecFile(link))

	replacement := filepath.Join(dir, "replacement.yml")
	require.NoError(t, os.WriteFile(replacement, []byte("invalid: ["), 0o600))
	require.NoError(t, os.Rename(replacement, link))
	require.True(t, w.specLinkRepointed())
	require.False(t, w.specLinkRepointed(), "the same target must not be reloaded every tick")
}
