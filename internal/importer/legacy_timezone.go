package importer

import (
	"fmt"
	"sort"
	"time"
)

// legacyZoneResolver infers the local wall-clock timezone history of legacy
// files from timestamp samples that still carry their original UTC offset.
// This lets the importer handle data generated on a machine whose timezone
// changed (for example Europe/Riga before a move to a UTC server).
//
// If every sample is UTC, the resolver stays inactive and legacy day/hour keys
// are interpreted in the current process timezone, preserving the original
// legacy semantics for data that was always stored in UTC.
type legacyZoneResolver struct {
	samples      []zoneSample
	hasNonUTCOff bool
}

type zoneSample struct {
	wallNs int64
	offset int
}

func newLegacyZoneResolver() *legacyZoneResolver {
	return &legacyZoneResolver{}
}

func (r *legacyZoneResolver) add(t time.Time) {
	if t.IsZero() {
		return
	}
	_, offset := t.Zone()
	if offset != 0 {
		r.hasNonUTCOff = true
	}
	wall := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
	r.samples = append(r.samples, zoneSample{wallNs: wall.UnixNano(), offset: offset})
}

func (r *legacyZoneResolver) finalize() {
	if len(r.samples) <= 1 {
		return
	}
	sort.Slice(r.samples, func(i, j int) bool {
		if r.samples[i].wallNs != r.samples[j].wallNs {
			return r.samples[i].wallNs < r.samples[j].wallNs
		}
		return r.samples[i].offset < r.samples[j].offset
	})
	// Remove duplicate wall/offset pairs.
	out := r.samples[:0]
	for _, sample := range r.samples {
		if len(out) > 0 && out[len(out)-1] == sample {
			continue
		}
		out = append(out, sample)
	}
	r.samples = out
}

func (r *legacyZoneResolver) active() bool {
	return r != nil && r.hasNonUTCOff && len(r.samples) > 0
}

func (r *legacyZoneResolver) offsetForWall(wall time.Time) int {
	if r == nil || len(r.samples) == 0 {
		return 0
	}
	wallNs := wall.UTC().UnixNano()
	idx := sort.Search(len(r.samples), func(i int) bool {
		return r.samples[i].wallNs >= wallNs
	})
	if idx == 0 {
		return r.samples[0].offset
	}
	if idx >= len(r.samples) {
		return r.samples[len(r.samples)-1].offset
	}
	before := r.samples[idx-1]
	after := r.samples[idx]
	if wallNs-before.wallNs <= after.wallNs-wallNs {
		return before.offset
	}
	return after.offset
}

func (r *legacyZoneResolver) resolveHourKey(key string) (string, int64, error) {
	wall, err := time.ParseInLocation("2006-01-02 15:00", key, time.UTC)
	if err != nil {
		return "", 0, fmt.Errorf("invalid legacy hour key %q: %w", key, err)
	}
	if !r.active() {
		local, err := time.ParseInLocation("2006-01-02 15:00", key, time.Local)
		if err != nil {
			return "", 0, fmt.Errorf("invalid legacy hour key %q: %w", key, err)
		}
		return key, local.Unix(), nil
	}
	offset := r.offsetForWall(wall)
	instant := time.Unix(wall.Unix()-int64(offset), 0).UTC()
	return instant.In(time.Local).Format("2006-01-02 15:00"), instant.Unix(), nil
}

func (r *legacyZoneResolver) resolveDayKey(day string) (string, error) {
	wall, err := time.ParseInLocation("2006-01-02 15:04", day+" 12:00", time.UTC)
	if err != nil {
		return "", fmt.Errorf("invalid legacy day key %q: %w", day, err)
	}
	if !r.active() {
		return day, nil
	}
	offset := r.offsetForWall(wall)
	instant := time.Unix(wall.Unix()-int64(offset), 0).UTC()
	return instant.In(time.Local).Format("2006-01-02"), nil
}

func legacyHourKey(t time.Time) string {
	return t.Format("2006-01-02 15:00")
}

func legacyDayKey(t time.Time) string {
	return t.Format("2006-01-02")
}

func currentHourKey(t time.Time) string {
	return t.In(time.Local).Format("2006-01-02 15:00")
}

// convertLegacyHourlyMap translates an old local-hour map into the current
// process timezone. Raw events are distributed using their real UTC instants;
// only the legacy surplus (old count minus raw events in the same old wall
// bucket) is placed using the resolver.
func convertLegacyHourlyMap(
	old map[string]int,
	rawDist map[string]map[string]int,
	resolver *legacyZoneResolver,
	scope string,
	warnings *[]string,
) (map[string]int, error) {
	if !resolver.active() {
		return copyIntMap(old), nil
	}
	keySet := make(map[string]struct{}, len(old)+len(rawDist))
	for key := range old {
		keySet[key] = struct{}{}
	}
	for key := range rawDist {
		keySet[key] = struct{}{}
	}
	keys := make([]string, 0, len(keySet))
	for key := range keySet {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	out := make(map[string]int)
	for _, key := range keys {
		stored := old[key]
		dist := rawDist[key]
		rawWallCount := 0
		for _, count := range dist {
			rawWallCount += count
		}
		if rawWallCount > 0 {
			if stored < rawWallCount {
				*warnings = append(*warnings, fmt.Sprintf(
					"irreconcilable %s hourly %q: stored=%d, derived from events=%d (negative difference); using raw events instead of clamping",
					scope, key, stored, rawWallCount))
			}
			for currentKey, count := range dist {
				out[currentKey] += count
			}
			surplus := stored - rawWallCount
			if surplus > 0 {
				currentKey, _, err := resolver.resolveHourKey(key)
				if err != nil {
					return nil, err
				}
				out[currentKey] += surplus
			}
			continue
		}
		if stored == 0 {
			continue
		}
		currentKey, _, err := resolver.resolveHourKey(key)
		if err != nil {
			return nil, err
		}
		out[currentKey] += stored
	}
	return out, nil
}

// convertLegacyDailyMap builds a daily map in the current timezone from the
// already converted hourly map plus the legacy day-only residual.
func convertLegacyDailyMap(
	oldDaily, oldHourly, convertedHourly map[string]int,
	rawDist map[string]map[string]int,
	resolver *legacyZoneResolver,
	scope string,
	warnings *[]string,
) (map[string]int, error) {
	if !resolver.active() {
		return copyIntMap(oldDaily), nil
	}
	oldHourByDay := make(map[string]int)
	daySet := make(map[string]struct{})
	for key, count := range oldHourly {
		if len(key) < 10 {
			continue
		}
		rawWallCount := 0
		for _, n := range rawDist[key] {
			rawWallCount += n
		}
		if rawWallCount > count {
			count = rawWallCount
		}
		oldHourByDay[key[:10]] += count
		daySet[key[:10]] = struct{}{}
	}
	for key, dist := range rawDist {
		if len(key) < 10 {
			continue
		}
		if _, ok := oldHourly[key]; ok {
			continue
		}
		rawWallCount := 0
		for _, n := range dist {
			rawWallCount += n
		}
		oldHourByDay[key[:10]] += rawWallCount
		daySet[key[:10]] = struct{}{}
	}
	for day := range oldDaily {
		daySet[day] = struct{}{}
	}
	days := make([]string, 0, len(daySet))
	for day := range daySet {
		days = append(days, day)
	}
	sort.Strings(days)

	out := make(map[string]int)
	for key, count := range convertedHourly {
		if len(key) < 10 {
			continue
		}
		out[key[:10]] += count
	}
	for _, day := range days {
		stored := oldDaily[day]
		hourlySum := oldHourByDay[day]
		residual := stored - hourlySum
		if residual < 0 {
			*warnings = append(*warnings, fmt.Sprintf(
				"irreconcilable %s daily %q: stored=%d, derived from hourly=%d (negative difference); using hourly events instead of clamping",
				scope, day, stored, hourlySum))
			continue
		}
		if residual > 0 {
			currentDay, err := resolver.resolveDayKey(day)
			if err != nil {
				return nil, err
			}
			out[currentDay] += residual
		}
	}
	return out, nil
}
