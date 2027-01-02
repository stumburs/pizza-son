package storage

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"
)

const (
	localDayFormat  = "2006-01-02"
	localHourFormat = "2006-01-02 15:00"
)

func init() {
	register := func(name string, fn func(time.Time) string, fromNS bool) {
		err := sqlite.RegisterScalarFunction(name, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if len(args) != 1 || args[0] == nil {
				return nil, nil
			}
			var ts time.Time
			switch v := args[0].(type) {
			case int64:
				if fromNS {
					ts = time.Unix(0, v)
				} else {
					ts = time.Unix(v, 0)
				}
			case float64:
				if fromNS {
					ts = time.Unix(0, int64(v))
				} else {
					ts = time.Unix(int64(v), 0)
				}
			default:
				return nil, fmt.Errorf("unexpected timestamp argument type %T", args[0])
			}
			return fn(ts.In(time.Local)), nil
		})
		if err != nil {
			panic(fmt.Sprintf("register sqlite function %s: %v", name, err))
		}
	}

	register("pizza_local_day_ns", func(t time.Time) string { return t.Format(localDayFormat) }, true)
	register("pizza_local_hour_ns", func(t time.Time) string { return t.Format(localHourFormat) }, true)
	register("pizza_local_day_s", func(t time.Time) string { return t.Format(localDayFormat) }, false)
	register("pizza_local_hour_s", func(t time.Time) string { return t.Format(localHourFormat) }, false)

	registerDateParser := func(name string, loc *time.Location) {
		err := sqlite.RegisterScalarFunction(name, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if len(args) != 1 || args[0] == nil {
				return nil, nil
			}
			var text string
			switch v := args[0].(type) {
			case string:
				text = v
			case []byte:
				text = string(v)
			default:
				return nil, nil
			}
			if unix, ok := parseDateText(text, loc); ok {
				return unix, nil
			}
			return nil, nil
		})
		if err != nil {
			panic(fmt.Sprintf("register sqlite function %s: %v", name, err))
		}
	}
	registerDateParser("pizza_date_to_unix_s", time.UTC)
	registerDateParser("pizza_local_day_to_unix_s", time.Local)
}

var dateTextLayouts = []string{
	localDayFormat,
	"2006-1-2",
	"2006/01/02",
	"Jan 2 2006",
	"Jan 2, 2006",
	"January 2 2006",
	"January 2, 2006",
	"2 Jan 2006",
	time.RFC3339,
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
}

func parseDateText(value string, loc *time.Location) (int64, bool) {
	text := strings.TrimSpace(value)
	if text == "" {
		return 0, false
	}
	normalized := strings.Join(strings.Fields(text), " ")
	for _, layout := range dateTextLayouts {
		var parsed time.Time
		var err error
		if layout == time.RFC3339 {
			parsed, err = time.Parse(layout, normalized)
		} else {
			parsed, err = time.ParseInLocation(layout, normalized, loc)
		}
		if err == nil {
			return parsed.Unix(), true
		}
	}
	return 0, false
}

func dateTextToUnixUTC(value string) int64 {
	unix, _ := parseDateText(value, time.UTC)
	return unix
}

func unixToDateTextUTC(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format(localDayFormat)
}

func dateTextToUnixLocal(value string) int64 {
	unix, _ := parseDateText(value, time.Local)
	return unix
}

func localDayToUnix(value string) (int64, error) {
	day := strings.TrimSpace(value)
	if day == "" {
		return 0, fmt.Errorf("empty local day")
	}
	parsed, err := time.ParseInLocation(localDayFormat, day, time.Local)
	if err != nil {
		return 0, fmt.Errorf("invalid local day %q: %w", value, err)
	}
	return parsed.Unix(), nil
}

func unixToLocalDay(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).In(time.Local).Format(localDayFormat)
}
