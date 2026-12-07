package api

import (
	"context"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

const reapQueueSize = 10000

type reapItem struct {
	eng, etag string
	due       time.Time
}

func (s *Server) reap(eng, etag string) {
	if etag == "" || s.cfg.ReapDelay < 0 {
		return
	}
	s.reapOnce.Do(func() {
		s.reapQ = make(chan reapItem, reapQueueSize)
		s.jobWG.Add(1)
		go func() {
			defer s.jobWG.Done()
			s.reapLoop(s.ctx)
		}()
	})
	select {
	case s.reapQ <- reapItem{eng: eng, etag: etag, due: time.Now().Add(s.cfg.ReapDelay)}:
	default:
	}
}

func (s *Server) reapReplaced(eng, prev, cur string) {
	if prev != cur {
		s.reap(eng, prev)
	}
}

func (s *Server) reapLoop(ctx context.Context) {

	var pending []reapItem
	for {
		var due <-chan time.Time
		var t *time.Timer
		if len(pending) > 0 {
			t = time.NewTimer(time.Until(pending[0].due))
			due = t.C
		}
		select {
		case <-ctx.Done():
			return
		case it := <-s.reapQ:
			if len(pending) < reapQueueSize {
				pending = append(pending, it)
			}
		case <-due:
		}
		if t != nil {
			t.Stop()
		}
		now := time.Now()
		i := 0
		for i < len(pending) && i < 500 && !pending[i].due.After(now) {
			i++
		}
		if i > 0 {
			s.reapBatch(ctx, pending[:i])
			pending = append(pending[:0:0], pending[i:]...)
		}
	}
}

func (s *Server) reapBatch(ctx context.Context, batch []reapItem) {
	var n int
	for _, it := range batch {
		if ctx.Err() != nil {
			return
		}
		s.blobMu.Lock()
		ok, err := s.reapOne(ctx, it.eng, it.etag)
		s.blobMu.Unlock()
		if err != nil {
			s.log.Warn("reclaim replaced content", "eng", it.eng, "err", err)
			continue
		}
		if ok {
			n++
		}
	}
	if n > 0 {
		s.log.Debug("reclaimed replaced content", "blobs", n)
	}
}

func (s *Server) reapOne(ctx context.Context, eng, etag string) (bool, error) {
	st, err := s.store.EngagementState(ctx, eng)
	if err != nil {
		return false, err
	}
	if st.State != meta.StateActive {
		return false, nil
	}
	if used, err := s.store.ETagInUse(ctx, eng, etag); err != nil || used {
		return false, err
	}
	key, err := storage.BlobKey(eng, etag)
	if err != nil {
		return false, err
	}
	if err := s.blobs.Delete(ctx, key); err != nil {
		return false, err
	}
	return true, nil
}
