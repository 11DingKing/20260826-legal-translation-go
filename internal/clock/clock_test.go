package clock

import (
	"sync"
	"testing"
	"time"
)

func TestFakeClockTracksUTCAndAdvance(t *testing.T) {
	t.Parallel()
	location := time.FixedZone("client", 8*60*60)
	start := time.Date(2026, time.August, 26, 9, 30, 0, 0, location)
	clock := NewFake(start)
	if got, want := clock.Now(), start.UTC(); !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("Now() = %v (%v), want %v UTC", got, got.Location(), want)
	}
	clock.Advance(90 * time.Minute)
	if got, want := clock.Now(), start.UTC().Add(90*time.Minute); !got.Equal(want) {
		t.Fatalf("Now() after advance = %v, want %v", got, want)
	}
	next := time.Date(2027, time.January, 2, 3, 4, 5, 0, location)
	clock.Set(next)
	if got := clock.Now(); !got.Equal(next.UTC()) {
		t.Fatalf("Now() after Set = %v, want %v", got, next.UTC())
	}
}

func TestFakeClockSupportsConcurrentReadersAndWriter(t *testing.T) {
	start := time.Date(2026, time.August, 26, 0, 0, 0, 0, time.UTC)
	clock := NewFake(start)
	const readers = 16
	const advances = 100
	var wg sync.WaitGroup
	for reader := 0; reader < readers; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			previous := start
			for iteration := 0; iteration < advances; iteration++ {
				current := clock.Now()
				if current.Before(previous) {
					t.Errorf("clock moved backward: previous=%v current=%v", previous, current)
					return
				}
				previous = current
			}
		}()
	}
	for iteration := 0; iteration < advances; iteration++ {
		clock.Advance(time.Second)
	}
	wg.Wait()
	if got, want := clock.Now(), start.Add(advances*time.Second); !got.Equal(want) {
		t.Fatalf("final time = %v, want %v", got, want)
	}
}

func TestRealClockReturnsCurrentUTCInstant(t *testing.T) {
	before := time.Now().UTC().Add(-time.Second)
	got := (Real{}).Now()
	after := time.Now().UTC().Add(time.Second)
	if got.Before(before) || got.After(after) {
		t.Fatalf("real clock returned %v outside [%v,%v]", got, before, after)
	}
	if got.Location() != time.UTC {
		t.Fatalf("real clock location = %v, want UTC", got.Location())
	}
}
