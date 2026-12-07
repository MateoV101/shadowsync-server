package httpx

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/MateoV101/shadowsync-server/internal/meta"
)

func BroadcastQuery(r *http.Request) (after int64, limit int, err error) {
	q := r.URL.Query()
	limit = meta.BroadcastListDefault
	if v := q.Get("after"); v != "" {
		if after, err = strconv.ParseInt(v, 10, 64); err != nil || after < -1 {
			return 0, 0, errors.New("after must be an integer >= -1")
		}
	}
	if v := q.Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil {
			return 0, 0, errors.New("limit must be an integer")
		}
		if limit <= 0 {
			limit = meta.BroadcastListDefault
		}
		limit = min(limit, meta.BroadcastListMax)
	}
	return after, limit, nil
}
