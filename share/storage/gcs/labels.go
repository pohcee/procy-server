// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs

import (
	"context"
	"net/http"
	"net/url"
)

// maxLabels bounds the labels of an answer (Google allows 64).
const maxLabels = 64

// Labels returns the bucket's labels (storage.buckets.get); an empty map for none.
func (c *Client) Labels(ctx context.Context) (map[string]string, error) {
	var b struct {
		Labels map[string]string `json:"labels"`
	}
	rq := request{method: http.MethodGet,
		url: c.endpoint.String() + "/storage/v1/b/" + url.PathEscape(c.bucket) + "?fields=labels"}
	if err := c.call(ctx, "bucket", "", rq, &b); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(b.Labels))
	for k, v := range b.Labels {
		if len(out) >= maxLabels {
			break
		}
		out[k] = v
	}
	return out, nil
}
