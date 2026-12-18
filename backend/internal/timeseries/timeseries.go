// Package timeseries maps a named range to a bucket size for trend charts.
package timeseries

import (
	"net/http"
	"time"
)

type Range struct {
	Name   string        `json:"name"`
	Span   time.Duration `json:"-"`
	Bucket time.Duration `json:"-"`
	// BucketSQL is a PostgreSQL interval literal for date_bin.
	BucketSQL string    `json:"bucket"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
}

var ranges = map[string]struct {
	span   time.Duration
	bucket time.Duration
	sql    string
}{
	"24h": {24 * time.Hour, time.Hour, "1 hour"},
	"7d":  {7 * 24 * time.Hour, 6 * time.Hour, "6 hours"},
	"30d": {30 * 24 * time.Hour, 24 * time.Hour, "1 day"},
	"90d": {90 * 24 * time.Hour, 24 * time.Hour, "1 day"},
}

// Parse reads ?range= (24h, 7d, 30d, 90d). The window ends at the end of the
// current bucket so the last bar is the bucket in progress.
func Parse(r *http.Request, def string) Range {
	name := r.URL.Query().Get("range")
	spec, ok := ranges[name]
	if !ok {
		name = def
		spec = ranges[def]
	}
	end := time.Now().UTC().Truncate(spec.bucket).Add(spec.bucket)
	return Range{Name: name, Span: spec.span, Bucket: spec.bucket, BucketSQL: spec.sql, From: end.Add(-spec.span), To: end}
}
