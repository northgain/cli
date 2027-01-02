package lock

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func TestTake_ASecondTakeIsRefusedUntilTheFirstIsReleased(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	first := take(t, locks, "scratch")

	_, held, heldErr := locks.Take(t.Context(), "scratch")
	other := take(t, locks, "other")
	releaseErr := first.Close()
	again := take(t, locks, "scratch")

	if held || heldErr != nil {
		t.Errorf("second Take = %t, %v, want it held by the first", held, heldErr)
	}
	if releaseErr != nil {
		t.Errorf("Close: %v", releaseErr)
	}
	for _, lock := range []io.Closer{other, again} {
		if err := lock.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}
}

func TestTake_KeepsItsFilesPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "locks")
	held := take(t, New(dir), "scratch")
	t.Cleanup(func() { _ = held.Close() }) //nolint:errcheck // the test is over

	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "scratch.lock"): 0o600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %v, want %v", path, got, want)
		}
	}
}

func TestTake_RefusesANameThatCannotNameAnAgent(t *testing.T) {
	dir := t.TempDir()

	_, _, err := New(filepath.Join(dir, "locks")).Take(t.Context(), "../escape")

	if err == nil {
		t.Error("Take(../escape) took a lock, want it refused")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "escape.lock")); statErr == nil {
		t.Error("Take wrote a lock outside its directory")
	}
}

func take(t *testing.T, locks Dir, target string) io.Closer {
	t.Helper()
	release, taken, err := locks.Take(t.Context(), target)
	if err != nil || !taken {
		t.Fatalf("Take(%s) = %t, %v, want it taken", target, taken, err)
	}
	return release
}

const cliAddress = "https://github.com/northgain/cli"

func TestTakeMirror_WaitsForTheHolderToReleaseThenTakesIt(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	repo := ngtest.Repo(cliAddress)
	first := takeMirror(t, locks, repo)
	waits := 0
	locks.pause = func(context.Context) error {
		waits++
		return first.Close()
	}

	second, err := locks.TakeMirror(t.Context(), repo)

	if err != nil || waits != 1 {
		t.Fatalf("TakeMirror = %v after %d waits, want it taken after waiting once for the holder", err, waits)
	}
	if err := second.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestTakeMirror_StopsWaitingWhenTheRunIsCancelled(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	repo := ngtest.Repo(cliAddress)
	held := takeMirror(t, locks, repo)
	t.Cleanup(func() { _ = held.Close() }) //nolint:errcheck // the test is over
	cancelled, cancel := context.WithCancel(t.Context())
	locks.pause = func(ctx context.Context) error {
		cancel()
		return ctx.Err()
	}

	_, err := locks.TakeMirror(cancelled, repo)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("TakeMirror = %v, want it to wait, then stop with the cancellation", err)
	}
}

func TestTakeMirror_OneRepoDoesNotHoldBackAnotherNorAnAgent(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	cli := takeMirror(t, locks, ngtest.Repo(cliAddress))
	other := takeMirror(t, locks, ngtest.Repo("https://github.com/northgain/monorepo"))
	elsewhere := takeMirror(t, locks, ngtest.Repo("https://gitlab.com/northgain/cli"))
	agent := take(t, locks, "cli")

	for _, lock := range []io.Closer{cli, other, elsewhere, agent} {
		if err := lock.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}
}

func TestTakeMirror_KeepsItsFilesPrivateAndApartFromTheAgents(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "locks")
	held := takeMirror(t, New(dir), ngtest.Repo(cliAddress))
	t.Cleanup(func() { _ = held.Close() }) //nolint:errcheck // the test is over

	want := map[string]os.FileMode{
		filepath.Join(dir, "mirrors", "github.com", "northgain"):                 0o700,
		filepath.Join(dir, "mirrors", "github.com", "northgain", "cli.git.lock"): 0o600,
	}
	for path, mode := range want {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != mode {
			t.Errorf("%s has mode %v, want %v", path, got, mode)
		}
	}
}

func TestTakeMirror_RefusesARepoNameThatCouldLeaveItsDirectory(t *testing.T) {
	dir := t.TempDir()

	_, err := New(filepath.Join(dir, "locks")).TakeMirror(t.Context(), ng.Repo{Name: "github.com/../../escape"})

	if err == nil {
		t.Error("TakeMirror(github.com/../../escape) took a lock, want it refused")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "escape.lock")); statErr == nil {
		t.Error("TakeMirror wrote a lock outside its directory")
	}
}

func takeMirror(t *testing.T, locks Dir, repo ng.Repo) io.Closer {
	t.Helper()
	release, err := locks.TakeMirror(t.Context(), repo)
	if err != nil {
		t.Fatalf("TakeMirror(%s) = %v, want it taken", repo.Name, err)
	}
	return release
}

func TestTakeMirror_WaitsOnItsOwnWhenNothingSetsHowToPause(t *testing.T) {
	locks := Dir{path: filepath.Join(t.TempDir(), "locks")}
	repo := ngtest.Repo(cliAddress)
	held := takeMirror(t, locks, repo)
	t.Cleanup(func() { _ = held.Close() }) //nolint:errcheck // the test is over
	waiting, stop := context.WithTimeout(t.Context(), time.Millisecond)
	defer stop()

	_, err := locks.TakeMirror(waiting, repo)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("TakeMirror = %v, want it to wait until its context ended", err)
	}
}

func TestTakeHub_WaitsForTheHolderAndHoldsNoOtherHubNorAgent(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	first, err := locks.TakeHub(t.Context(), "ng-hub")
	if err != nil {
		t.Fatalf("TakeHub: %v", err)
	}
	other, err := locks.TakeHub(t.Context(), "ng-hub-0123456789abcdef")
	if err != nil {
		t.Fatalf("TakeHub of another build's hub = %v, want it taken at once", err)
	}
	t.Cleanup(func() { _ = other.Close() }) //nolint:errcheck // the test is over
	waits := 0
	locks.pause = func(context.Context) error {
		waits++
		return first.Close()
	}

	second, err := locks.TakeHub(t.Context(), "ng-hub")

	if err != nil || waits != 1 {
		t.Fatalf("TakeHub = %v after %d waits, want it taken after waiting once for the holder", err, waits)
	}
	if err := second.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestTakeLaunchAgent_WaitsForTheHolderAndTakesOnlyALaunchAgentsName(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	first, err := locks.TakeLaunchAgent(t.Context(), "com.northgain.ng")
	if err != nil {
		t.Fatalf("TakeLaunchAgent: %v", err)
	}
	waits := 0
	locks.pause = func(context.Context) error {
		waits++
		return first.Close()
	}

	second, err := locks.TakeLaunchAgent(t.Context(), "com.northgain.ng")

	if err != nil || waits != 1 {
		t.Fatalf("TakeLaunchAgent = %v after %d waits, want it taken after waiting once for the holder", err, waits)
	}
	if err := second.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if _, err := locks.TakeLaunchAgent(t.Context(), "../com.northgain.ng"); err == nil {
		t.Error("TakeLaunchAgent took a name that leaves its directory")
	}
}

func TestTakeHub_RefusesANameThatCouldLeaveItsDirectory(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"../escape", "a/b", ""} {
		if _, err := New(filepath.Join(dir, "locks")).TakeHub(t.Context(), name); err == nil {
			t.Errorf("TakeHub(%q) took a lock, want it refused", name)
		}
	}
}

func TestTakeService_RefusesAtOnceOrWaitsAsAsked(t *testing.T) {
	locks := Dir{path: filepath.Join(t.TempDir(), "locks")}
	held, taken, err := locks.TakeService(t.Context(), monorepoService("postgres-18"), false)
	if err != nil || !taken {
		t.Fatalf("first TakeService = %t, %v, want it taken", taken, err)
	}
	t.Cleanup(func() { _ = held.Close() }) //nolint:errcheck // the test is over

	_, refused, refusedErr := locks.TakeService(t.Context(), monorepoService("postgres-18"), false)
	other, otherTaken, otherErr := locks.TakeService(t.Context(), monorepoService("redis-8"), false)
	waiting, stop := context.WithTimeout(t.Context(), time.Millisecond)
	defer stop()
	_, _, waitErr := locks.TakeService(waiting, monorepoService("postgres-18"), true)

	if refused || refusedErr != nil {
		t.Errorf("TakeService without waiting = %t, %v, want it refused at once", refused, refusedErr)
	}
	if !otherTaken || otherErr != nil {
		t.Errorf("TakeService(redis-8) = %t, %v, want one service never to hold back another", otherTaken, otherErr)
	} else if err := other.Close(); err != nil {
		t.Error(err)
	}
	if !errors.Is(waitErr, context.DeadlineExceeded) {
		t.Errorf("TakeService waiting = %v, want it to wait until its context ended", waitErr)
	}
}

func TestTakeService_TakesOnceTheHolderLetsGo(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	held, _, err := locks.TakeService(t.Context(), monorepoService("postgres-18"), false)
	if err != nil {
		t.Fatal(err)
	}
	locks.pause = func(context.Context) error { return held.Close() }

	release, taken, err := locks.TakeService(t.Context(), monorepoService("postgres-18"), true)

	if err != nil || !taken {
		t.Fatalf("TakeService waiting = %t, %v, want it taken once released", taken, err)
	}
	if err := release.Close(); err != nil {
		t.Error(err)
	}
}

func TestTakeService_RefusesANameThatCannotNameAService(t *testing.T) {
	dir := t.TempDir()

	_, _, err := New(filepath.Join(dir, "locks")).TakeService(t.Context(), ng.Service{Repo: ngtest.Repo(cliAddress), Name: "../escape-1"}, false)

	if err == nil {
		t.Error("TakeService(../escape-1) took a lock, want it refused")
	}
}

func TestTakeService_OneReposServiceNeverHoldsBackAnothers(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	held, _, err := locks.TakeService(t.Context(), monorepoService("postgres-18"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Close() }) //nolint:errcheck // the test is over

	other, taken, err := locks.TakeService(t.Context(), ng.Service{Repo: ngtest.Repo(cliAddress), Name: "postgres-18"}, false)

	if err != nil || !taken {
		t.Fatalf("TakeService of another repo's = %t, %v, want it taken at once", taken, err)
	}
	if err := other.Close(); err != nil {
		t.Error(err)
	}
}

func monorepoService(name string) ng.Service {
	return ng.Service{Repo: ngtest.Repo("https://github.com/northgain/monorepo"), Name: name}
}

func TestTakeRunner_OneRunsAtATimeAndALookSaysWhetherOneDoes(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	locks.pause = func(context.Context) error { return nil }
	runs := func() bool {
		t.Helper()
		found, err := locks.RunnerRuns(t.Context(), "ng-hub")
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	before := runs()
	first, taken, err := locks.TakeRunner(t.Context(), "ng-hub")
	if err != nil || !taken {
		t.Fatalf("TakeRunner() = %t, %v, want it taken", taken, err)
	}

	_, again, againErr := locks.TakeRunner(t.Context(), "ng-hub")
	during := runs()
	other, otherTaken, otherErr := locks.TakeRunner(t.Context(), "ng-hub-0123456789abcdef")
	if err := errors.Join(first.Close(), other.Close()); err != nil {
		t.Fatal(err)
	}

	if again || againErr != nil || !otherTaken || otherErr != nil {
		t.Errorf("a second runner took the lock %t (%v), and another hub's %t (%v); want only another hub's", again, againErr, otherTaken, otherErr)
	}
	if after := runs(); before || !during || after {
		t.Errorf("RunnerRuns() = %t before, %t during and %t after, want only during", before, during, after)
	}
}

func TestTakeRunner_ALookDoesNotKeepARunnerFromStarting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "locks")
	locks := New(dir)
	first, _, err := locks.TakeRunner(t.Context(), "ng-hub")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	look, err := os.Open(filepath.Join(dir, "runners", "ng-hub.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(look.Fd()), syscall.LOCK_SH); err != nil {
		t.Fatal(err)
	}
	locks.pause = func(context.Context) error { return look.Close() }

	release, taken, err := locks.TakeRunner(t.Context(), "ng-hub")

	if err != nil || !taken {
		t.Fatalf("TakeRunner() = %t, %v, want it taken once the look ended", taken, err)
	}
	if err := release.Close(); err != nil {
		t.Error(err)
	}
}

func TestReserveWorker_CountsTheOtherStartsUnderWayUntilEachIsReleased(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	reserve := func(target string) (io.Closer, []string) {
		t.Helper()
		var others []string
		release, err := locks.ReserveWorker(t.Context(), target, func(starting []string) error {
			others = starting
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return release, others
	}
	first, beforeFirst := reserve("one")
	second, beforeSecond := reserve("two")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	third, beforeThird := reserve("three")
	held, heldErr := locks.StartsHeld(t.Context())
	if err := errors.Join(heldErr, second.Close(), third.Close()); err != nil {
		t.Fatal(err)
	}

	if len(beforeFirst) != 0 || !slices.Equal(beforeSecond, []string{"one"}) || !slices.Equal(beforeThird, []string{"two"}) {
		t.Errorf("the starts under way were %v, %v and %v; want none, one and two", beforeFirst, beforeSecond, beforeThird)
	}
	if slices.Sort(held); !slices.Equal(held, []string{"three", "two"}) {
		t.Errorf("StartsHeld() = %v, want the two not released yet", held)
	}
}

func TestReserveWorker_TwoAtOnceNeverCountTogether(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	counting, countedFirst := make(chan struct{}), make(chan struct{})
	waited := make(chan struct{}, 1)
	locks.pause = func(context.Context) error {
		select {
		case waited <- struct{}{}:
		default:
		}
		return nil
	}
	firstDone := make(chan error, 1)
	go func() {
		_, err := locks.ReserveWorker(t.Context(), "one", func([]string) error {
			close(counting)
			<-countedFirst
			return nil
		})
		firstDone <- err
	}()
	<-counting
	var others []string
	secondDone := make(chan error, 1)
	go func() {
		_, err := locks.ReserveWorker(t.Context(), "two", func(starting []string) error {
			others = starting
			return nil
		})
		secondDone <- err
	}()
	<-waited
	close(countedFirst)

	if err := errors.Join(<-firstDone, <-secondDone); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(others, []string{"one"}) {
		t.Errorf("the second counted %v, want the first's start", others)
	}
}

func TestReserveWorker_ACountThatFailsReservesNothing(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	failed := errors.New("docker is down")

	_, err := locks.ReserveWorker(t.Context(), "one", func([]string) error { return failed })
	var others []string
	release, againErr := locks.ReserveWorker(t.Context(), "two", func(starting []string) error {
		others = starting
		return nil
	})

	if !errors.Is(err, failed) || againErr != nil || len(others) != 0 {
		t.Errorf("ReserveWorker() = %v, then %v counting %v; want the failure, and then nothing under way", err, againErr, others)
	}
	if err := release.Close(); err != nil {
		t.Error(err)
	}
}
