package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

func (c *Client) SetTeamRole(ctx context.Context, eng, team, role string) error {
	return c.postJSON(ctx, "/v1/admin/members", map[string]string{"engagement": eng, "team": team, "role": role}, nil)
}

func (c *Client) DetachTeam(ctx context.Context, eng, team string) error {
	q := url.Values{"engagement": {eng}, "team": {team}}
	err := c.do(ctx, http.MethodDelete, "/v1/admin/members?"+q.Encode(), nil, nil, nil)
	return err
}

type Job struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Eng      string         `json:"engagement"`
	State    string         `json:"state"`
	Progress string         `json:"progress"`
	Error    string         `json:"error"`
	Result   map[string]any `json:"result"`
}

func (c *Client) StartJob(ctx context.Context, eng, kind string) (Job, error) {
	var j Job
	err := c.postJSON(ctx, "/v1/admin/engagements/"+url.PathEscape(eng)+"/"+kind, map[string]string{}, &j)
	return j, err
}

func (c *Client) GetJob(ctx context.Context, id string) (Job, error) {
	var j Job
	err := c.do(ctx, http.MethodGet, "/v1/admin/jobs/"+url.PathEscape(id), nil, nil, &j)
	return j, err
}

func (c *Client) WaitJob(ctx context.Context, id string, progress func(string)) (Job, error) {
	last := ""
	for {
		j, err := c.GetJob(ctx, id)
		if err != nil {
			return j, err
		}
		if j.Progress != last && progress != nil {
			last = j.Progress
			progress(last)
		}
		switch j.State {
		case "done":
			return j, nil
		case "failed":
			return j, fmt.Errorf("%s failed: %s", j.Kind, j.Error)
		}
		select {
		case <-ctx.Done():
			return j, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (c *Client) DownloadExport(ctx context.Context, id string, w io.Writer) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v1/admin/exports/"+url.PathEscape(id), nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return 0, err
	}
	return io.Copy(w, resp.Body)
}
