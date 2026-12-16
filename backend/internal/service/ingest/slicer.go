package ingest

import (
	"context"
	"fmt"
	"time"
)

const (
	// BackfillSliceStep leaves 1s margin under Xiaohongshu's strict 24h timeType=1 cap.
	BackfillSliceStep = 24*time.Hour - time.Second
	// IncrementalSliceStep leaves 5m margin under Xiaohongshu's strict 30m timeType=2 cap.
	IncrementalSliceStep = 25 * time.Minute
	// IncrementalOverlap rewinds the start watermark by 5m to guard against boundary drift.
	IncrementalOverlap = 5 * time.Minute
	// MinAdaptiveSlice prevents infinite bisection if a single minute still hits upstream cap.
	MinAdaptiveSlice = 1 * time.Minute
)

// TimeWindow represents an inclusive [Start, End] query slice.
type TimeWindow struct {
	Start time.Time
	End   time.Time
}

// BuildSlices splits [from, to] into contiguous windows not exceeding step.
func BuildSlices(from, to time.Time, step time.Duration) []TimeWindow {
	if !to.After(from) || step <= 0 {
		return nil
	}
	var out []TimeWindow
	cur := from
	for cur.Before(to) {
		next := cur.Add(step)
		if next.After(to) {
			next = to
		}
		out = append(out, TimeWindow{Start: cur, End: next})
		cur = next
	}
	return out
}

// FetchIDsFn fetches external IDs for a single [start, end] window.
type FetchIDsFn func(ctx context.Context, start, end time.Time) (ids []string, hitCap bool, err error)

// CollectIDsAdaptive executes fetch over [start, end] and automatically bisects the window
// whenever upstream hits its pagination cap (e.g., 10,000 rows / 100 pages), deduplicating IDs in order.
func CollectIDsAdaptive(ctx context.Context, start, end time.Time, fetch FetchIDsFn) ([]string, error) {
	seen := make(map[string]struct{})
	var ordered []string

	var walk func(s, e time.Time) error
	walk = func(s, e time.Time) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		ids, hitCap, err := fetch(ctx, s, e)
		if err != nil {
			return err
		}
		if hitCap && e.Sub(s) > MinAdaptiveSlice {
			mid := s.Add(e.Sub(s) / 2)
			if mid.After(s) && mid.Before(e) {
				if err := walk(s, mid); err != nil {
					return err
				}
				return walk(mid, e)
			}
		}
		for _, id := range ids {
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ordered = append(ordered, id)
		}
		return nil
	}

	if err := walk(start, end); err != nil {
		return nil, fmt.Errorf("adaptive collect [%s..%s]: %w", start.Format(time.RFC3339), end.Format(time.RFC3339), err)
	}
	return ordered, nil
}
