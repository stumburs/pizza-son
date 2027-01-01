package storage

import (
	"database/sql/driver"
	"fmt"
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
}
