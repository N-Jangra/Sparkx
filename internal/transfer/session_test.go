package transfer

import "testing"

func TestSessionChunkTracking(t *testing.T) {
	files := []SessionFile{
		{ID: "f1", Name: "test.bin", Size: 10_000_000, ChunkSize: 2_000_000, ChunkCount: 5},
	}
	session := NewSession("s1", files)

	if session.IsComplete() {
		t.Error("session should not be complete initially")
	}

	missing := session.MissingChunks("f1")
	if len(missing) != 5 {
		t.Errorf("missing = %d, want 5", len(missing))
	}

	for i := 0; i < 5; i++ {
		size := 2_000_000
		if i == 4 {
			size = 2_000_000
		}
		if err := session.MarkChunkReceived("f1", i, size); err != nil {
			t.Fatalf("mark chunk %d: %v", i, err)
		}
	}

	if !session.IsComplete() {
		t.Error("session should be complete after all chunks received")
	}

	missing = session.MissingChunks("f1")
	if len(missing) != 0 {
		t.Errorf("missing = %d, want 0", len(missing))
	}
}

func TestSessionDuplicateChunk(t *testing.T) {
	files := []SessionFile{
		{ID: "f1", Name: "test.bin", Size: 4_000_000, ChunkSize: 2_000_000, ChunkCount: 2},
	}
	session := NewSession("s2", files)

	if err := session.MarkChunkReceived("f1", 0, 2_000_000); err != nil {
		t.Fatal(err)
	}

	if err := session.MarkChunkReceived("f1", 0, 2_000_000); err == nil {
		t.Error("expected error on duplicate chunk")
	}
}

func TestSessionProgress(t *testing.T) {
	files := []SessionFile{
		{ID: "f1", Name: "a.bin", Size: 6_000_000, ChunkSize: 2_000_000, ChunkCount: 3},
	}
	session := NewSession("s3", files)

	received, total := session.Progress()
	if received != 0 || total != 6_000_000 {
		t.Errorf("initial progress = %d/%d, want 0/6000000", received, total)
	}

	_ = session.MarkChunkReceived("f1", 0, 2_000_000)
	received, _ = session.Progress()
	if received != 2_000_000 {
		t.Errorf("after 1 chunk: received = %d, want 2000000", received)
	}
}
