package storage

import (
	"bytes"
	"context"
	"testing"
)

func FuzzCryptRoundTrip(f *testing.F) {
	f.Add([]byte(""), uint32(0))
	f.Add([]byte("hello"), uint32(3))
	f.Add(bytes.Repeat([]byte{7}, chunkSize), uint32(chunkSize))
	f.Add(bytes.Repeat([]byte{9}, chunkSize+1), uint32(headerLen+chunkSize+tagSize+2))
	f.Fuzz(func(t *testing.T, data []byte, flip uint32) {
		e, fs := newEnc(t)
		key, _ := blob(t, "acme", data)
		if err := e.Put(context.Background(), key, bytes.NewReader(data), int64(len(data))); err != nil {
			t.Fatal(err)
		}
		got, err := readAll(e, key)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("round trip of %d bytes: %v (got %d bytes)", len(data), err, len(got))
		}
		err = tamper(t, e, fs, key, func(b []byte) []byte {
			b[int(flip%uint32(len(b)))] ^= 1 << (flip % 8)
			return b
		})
		if err == nil {
			t.Fatalf("bit flip at %d of %d not detected", flip%uint32(CiphertextSize(int64(len(data)))), CiphertextSize(int64(len(data))))
		}
	})
}
