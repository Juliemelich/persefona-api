package files

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestUploadGateHasTwoSlotsAndHonorsCancellation(t *testing.T) {
	if cap(pdfUploadGate.slots) != PDFUploadSlots || PDFUploadSlots != 2 {
		t.Fatalf("the PDF upload gate must have 2 slots, has %d", cap(pdfUploadGate.slots))
	}
	gate := newUploadGate(2)
	releaseA, err := gate.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	releaseB, err := gate.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// A third upload waits and leaves the queue when its request ends.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := gate.acquire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the wait to end with the context, got %v", err)
	}

	// After a release the next upload gets the slot.
	got := make(chan error, 1)
	go func() {
		release, err := gate.acquire(context.Background())
		if err == nil {
			release()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("third upload must wait while both slots are taken, got %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	releaseA()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("third upload did not get the released slot")
	}
	releaseB()
	if len(gate.slots) != 0 {
		t.Fatalf("expected all slots free, %d taken", len(gate.slots))
	}
}

func TestUploadGateRejectsAnAlreadyCancelledContext(t *testing.T) {
	gate := newUploadGate(2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := gate.acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if len(gate.slots) != 0 {
		t.Fatal("a cancelled request must not keep a slot")
	}
}
