package api

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

type GCReport struct {
	Engagements int   `json:"engagements"`
	Scanned     int   `json:"scanned"`
	Deleted     int   `json:"deleted"`
	FreedBytes  int64 `json:"freed_bytes"`
	Kept        int   `json:"kept"`
	Young       int   `json:"skipped_young"`
}

const historyRetention = 90 * 24 * time.Hour

var blobName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*/(blobs|e)/[0-9a-f]{2}/[0-9a-f]{64}$`)

func (s *Server) GC(ctx context.Context, grace time.Duration) (GCReport, error) {
	var rep GCReport
	lister, ok := s.blobs.(storage.Lister)
	if !ok {
		return rep, fmt.Errorf("storage backend can't list objects; garbage collection unavailable")
	}
	engs, err := s.store.EngagementIDs(ctx)
	if err != nil {
		return rep, err
	}
	cutoff := time.Now().Add(-grace)
	for _, eng := range engs {
		if err := s.gcEngagement(ctx, lister, eng, cutoff, &rep); err != nil {
			return rep, fmt.Errorf("gc %s: %w", eng, err)
		}
		rep.Engagements++
	}
	return rep, nil
}

func (s *Server) gcEngagement(ctx context.Context, lister storage.Lister, eng string, cutoff time.Time, rep *GCReport) error {
	var listed []storage.Object
	if err := lister.List(ctx, eng+"/", func(o storage.Object) error {
		if blobName.MatchString(o.Key) {
			listed = append(listed, o)
		}
		return nil
	}); err != nil {
		return err
	}
	s.blobMu.Lock()
	defer s.blobMu.Unlock()
	st, err := s.store.EngagementState(ctx, eng)
	if err != nil {
		return err
	}
	var etags []string
	switch st.State {
	case meta.StateArchiving, meta.StateRestoring:
		return nil
	case meta.StateArchived:

	default:
		if etags, err = s.store.LiveETags(ctx, eng); err != nil {
			return err
		}
	}
	keep := make(map[string]bool, len(etags))
	for _, e := range etags {
		logical, err := storage.BlobKey(eng, e)
		if err != nil {
			return err
		}
		phys, err := storage.PhysicalKey(ctx, s.blobs, logical)
		if err != nil {
			return err
		}
		keep[phys] = true
	}
	var doomed []storage.Object
	kept := 0
	for _, o := range listed {
		rep.Scanned++
		switch {
		case keep[o.Key]:
			kept++
		case o.ModTime.After(cutoff):
			rep.Young++
		default:
			doomed = append(doomed, o)
		}
	}
	rep.Kept += kept
	if len(keep) > 0 && kept == 0 && len(doomed) > 0 {

		return fmt.Errorf("none of %d referenced blobs were listed; refusing to delete", len(keep))
	}
	for _, o := range doomed {
		if err := storage.DeletePhysical(ctx, s.blobs, o.Key); err != nil {
			return err
		}
		rep.Deleted++
		rep.FreedBytes += o.Size
	}
	return nil
}

func (s *Server) RunGCLoop(ctx context.Context, interval, grace time.Duration) {
	s.pruneAudit(ctx)
	s.pruneBroadcasts(ctx)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}

		if err := s.GCEnrollCodes(ctx); err != nil {
			s.log.Error("enrollment code gc", "err", err)
		}
		s.pruneAudit(ctx)
		s.pruneBroadcasts(ctx)
		if err := s.store.PruneHistory(ctx, time.Now().Add(-historyRetention)); err != nil {
			s.log.Error("change history retention", "err", err)
		}
		rep, err := s.GC(ctx, grace)
		if err != nil {
			s.log.Error("storage gc", "err", err)
			continue
		}
		if rep.Deleted > 0 {
			s.audit(ctx, meta.AuditEntry{Actor: "system", Action: "storage-gc", Allowed: true, Reason: fmt.Sprintf("deleted %d blobs, %d bytes", rep.Deleted, rep.FreedBytes)})
		}
		s.log.Info("storage gc", "deleted", rep.Deleted, "freed", rep.FreedBytes, "kept", rep.Kept)

		if engs, err := s.store.EngagementIDs(ctx); err == nil {
			for _, e := range engs {
				_, _ = s.ScanStorage(ctx, e)
			}
		}
	}
}

func (s *Server) pruneAudit(ctx context.Context) {
	if s.cfg.AuditRetention <= 0 {
		return
	}
	n, err := s.store.PruneAudit(ctx, time.Now().Add(-s.cfg.AuditRetention))
	if err != nil {
		s.log.Error("audit retention", "err", err)
		return
	}
	if n > 0 {
		s.log.Info("audit retention", "deleted", n, "kept", s.cfg.AuditRetention.String())
	}
}

func (s *Server) pruneBroadcasts(ctx context.Context) {
	if s.cfg.BroadcastRetention <= 0 {
		return
	}
	n, err := s.store.PruneBroadcasts(ctx, time.Now().Add(-s.cfg.BroadcastRetention))
	if err != nil {
		s.log.Error("broadcast retention", "err", err)
		return
	}
	if n > 0 {
		s.log.Info("broadcast retention", "deleted", n, "kept", s.cfg.BroadcastRetention.String())
	}
}
