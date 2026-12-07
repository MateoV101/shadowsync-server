package api

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

type EngagementMetrics struct {
	ID          string           `json:"id"`
	State       string           `json:"state"`
	Members     int              `json:"members"`
	Teams       int              `json:"teams"`
	Files       int64            `json:"files"`
	LiveBytes   int64            `json:"live_bytes"`
	Changes     int64            `json:"changes"`
	LastWrite   time.Time        `json:"last_write,omitzero"`
	PerOperator map[string]int64 `json:"per_operator_bytes"`

	StoredBytes   int64     `json:"stored_bytes"`
	StoredObjects int64     `json:"stored_objects"`
	Reclaimable   int64     `json:"reclaimable_bytes"`
	ArchiveBytes  int64     `json:"archive_bytes"`
	ArchivedAt    time.Time `json:"archived_at,omitzero"`
	SavedPercent  float64   `json:"saved_percent,omitempty"`
	ScannedAt     time.Time `json:"scanned_at,omitzero"`
	Encrypted     bool      `json:"encrypted"`
}

type MetricsTotals struct {
	Engagements  int   `json:"engagements"`
	Archived     int   `json:"archived"`
	LiveBytes    int64 `json:"live_bytes"`
	StoredBytes  int64 `json:"stored_bytes"`
	Reclaimable  int64 `json:"reclaimable_bytes"`
	ArchiveBytes int64 `json:"archive_bytes"`
}

var archiveName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*/archive/[0-9A-Za-z._-]+\.zip$`)

func (s *Server) encrypted() bool {
	_, ok := s.blobs.(*storage.Encrypted)
	return ok
}

func (s *Server) storedSize(n int64) int64 {
	if s.encrypted() {
		return storage.CiphertextSize(n)
	}
	return n
}

func (s *Server) ScanStorage(ctx context.Context, eng string) (meta.StorageScan, error) {
	sc := meta.StorageScan{ScannedAt: time.Now().UTC()}
	lister, ok := s.blobs.(storage.Lister)
	if !ok {
		return sc, nil
	}
	err := lister.List(ctx, eng+"/", func(o storage.Object) error {
		switch {
		case blobName.MatchString(o.Key):
			sc.BlobObjects++
			sc.BlobBytes += o.Size
		case archiveName.MatchString(o.Key):
			sc.ArchiveObjects++
			sc.ArchiveBytes += o.Size
		}
		return nil
	})
	if err != nil {
		return sc, err
	}
	return sc, s.store.SaveStorageScan(ctx, eng, sc)
}

func (s *Server) Metrics(ctx context.Context, refresh bool) ([]EngagementMetrics, MetricsTotals, error) {
	var tot MetricsTotals
	engs, err := s.store.ListEngagements(ctx)
	if err != nil {
		return nil, tot, err
	}
	teams, err := s.store.ListTeams(ctx)
	if err != nil {
		return nil, tot, err
	}
	out := make([]EngagementMetrics, 0, len(engs))
	for _, e := range engs {
		st, err := s.store.EngagementState(ctx, e.ID)
		if err != nil {
			return nil, tot, err
		}
		m, err := s.store.EngagementMetrics(ctx, e.ID)
		if err != nil {
			return nil, tot, err
		}
		var sc meta.StorageScan
		var have bool
		if refresh {
			if sc, err = s.ScanStorage(ctx, e.ID); err != nil {
				return nil, tot, err
			}
			have = true
		} else if sc, have, err = s.store.GetStorageScan(ctx, e.ID); err != nil {
			return nil, tot, err
		}
		em := EngagementMetrics{ID: e.ID, State: st.State, Members: len(e.Members), Files: m.Files, LiveBytes: m.LiveBytes,
			Changes: m.Changes, LastWrite: m.LastWrite, PerOperator: m.PerOperator, Encrypted: s.encrypted(), ArchivedAt: st.ArchivedAt}
		for _, t := range teams {
			if _, ok := t.Engagements[e.ID]; ok {
				em.Teams++
			}
		}
		var liveStored int64
		for _, n := range m.DistinctSizes {
			liveStored += s.storedSize(n)
		}
		if have {
			em.StoredBytes, em.StoredObjects, em.ScannedAt = sc.BlobBytes, sc.BlobObjects, sc.ScannedAt
			em.ArchiveBytes = sc.ArchiveBytes
			if st.State == meta.StateArchived {
				em.Reclaimable = sc.BlobBytes
			} else if r := sc.BlobBytes - liveStored; r > 0 {
				em.Reclaimable = r
			}
		}
		if st.State == meta.StateArchived {
			if st.ArchiveBytes > 0 {
				em.ArchiveBytes = st.ArchiveBytes
			}
			if base := st.LiveBytesAtArch; base > 0 && em.ArchiveBytes > 0 {
				em.SavedPercent = 100 * (1 - float64(em.ArchiveBytes)/float64(base))
			}
			tot.Archived++
		}
		tot.Engagements++
		tot.LiveBytes += em.LiveBytes
		tot.StoredBytes += em.StoredBytes
		tot.Reclaimable += em.Reclaimable
		tot.ArchiveBytes += em.ArchiveBytes
		out = append(out, em)
	}
	return out, tot, nil
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r, "metrics", "") {
		return
	}
	ms, tot, err := s.Metrics(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"engagements": ms, "totals": tot})
}

func (s *Server) ConsoleMetrics(ctx context.Context, refresh bool, keep func(eng string) bool) (any, error) {
	ms, tot, err := s.Metrics(ctx, refresh)
	if err != nil {
		return nil, err
	}
	if keep != nil {
		var vis []EngagementMetrics
		tot = MetricsTotals{}
		for i := range ms {
			m := &ms[i]
			if !keep(m.ID) {
				continue
			}
			vis = append(vis, *m)
			tot.Engagements++
			if m.State == meta.StateArchived {
				tot.Archived++
			}
			tot.LiveBytes += m.LiveBytes
			tot.StoredBytes += m.StoredBytes
			tot.Reclaimable += m.Reclaimable
			tot.ArchiveBytes += m.ArchiveBytes
		}
		ms = vis
	}
	if ms == nil {
		ms = []EngagementMetrics{}
	}
	return map[string]any{"engagements": ms, "totals": tot}, nil
}
