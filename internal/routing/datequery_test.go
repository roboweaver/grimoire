package routing_test

import (
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/routing"
)

// M16 task 6.1 -- TDD RED step for the ?m= date query parser.
//
// ParseDateQuery and DateQuery do not exist yet (task 6.2), so this file is
// expected NOT to compile; the compile failure naming those two symbols is the
// correct RED signal.

func TestParseDateQuery_Accepts(t *testing.T) {
	cases := []struct {
		in   string
		want routing.DateRef
	}{
		{"2024", routing.DateRef{Year: 2024}},
		{"202405", routing.DateRef{Year: 2024, Month: 5}},
		{"20240517", routing.DateRef{Year: 2024, Month: 5, Day: 17}},
		{"20240229", routing.DateRef{Year: 2024, Month: 2, Day: 29}}, // leap day
		{"202402", routing.DateRef{Year: 2024, Month: 2}},
		{"0999", routing.DateRef{Year: 999}}, // zero-padded year; Range accepts Year > 0
	}
	for _, c := range cases {
		got, ok := routing.ParseDateQuery(c.in)
		if !ok || got != c.want {
			t.Errorf("ParseDateQuery(%q) = %+v, %v; want %+v, true", c.in, got, ok, c.want)
		}
	}
}

func TestParseDateQuery_Rejects(t *testing.T) {
	cases := []string{
		"", "202", "20245", "2024051", "202405170",
		"202413", "202400", "20240230", "20240500", "20230229",
		"+20240", "2024 05", " 2024", "2024-05",
		"２０２４",   // full-width digits
		"2024\n", // trailing newline
		"0000",   // year 0: DateRef.Range rejects Year <= 0
	}
	for _, in := range cases {
		if got, ok := routing.ParseDateQuery(in); ok {
			t.Errorf("ParseDateQuery(%q) = %+v, true; want rejected", in, got)
		}
	}
}

// Every accepted value must be consistent with DateRef.Range, the calendar
// authority: an accepted DateRef always has a valid Range.
func TestParseDateQuery_AcceptedImpliesRange(t *testing.T) {
	for _, in := range []string{"2024", "202405", "20240517", "20240229", "202402"} {
		d, ok := routing.ParseDateQuery(in)
		if !ok {
			t.Fatalf("ParseDateQuery(%q) rejected", in)
		}
		if _, _, rok := d.Range(); !rok {
			t.Errorf("ParseDateQuery(%q) = %+v but Range() is not ok", in, d)
		}
	}
}

func TestDateQuery_RoundTrip(t *testing.T) {
	for _, in := range []string{"2024", "202405", "20240517", "20240229", "202402", "0999"} {
		d, ok := routing.ParseDateQuery(in)
		if !ok {
			t.Fatalf("ParseDateQuery(%q) rejected", in)
		}
		if got := routing.DateQuery(d); got != in {
			t.Errorf("DateQuery(ParseDateQuery(%q)) = %q", in, got)
		}
	}
}

func TestDateQuery_Granularity(t *testing.T) {
	cases := []struct {
		d    routing.DateRef
		want string
	}{
		{routing.DateRef{Year: 2024}, "2024"},
		{routing.DateRef{Year: 2024, Month: 5}, "202405"},
		{routing.DateRef{Year: 2024, Month: 5, Day: 7}, "20240507"},
	}
	for _, c := range cases {
		if got := routing.DateQuery(c.d); got != c.want {
			t.Errorf("DateQuery(%+v) = %q; want %q", c.d, got, c.want)
		}
	}
}

// M27 PR 2 task 6.1: the hour, minute and second forms of ?m=.
func TestParseDateQueryTime(t *testing.T) {
	accept := []struct {
		in   string
		want routing.DateRef
	}{
		{"2024051700", routing.DateRef{Year: 2024, Month: 5, Day: 17, Level: routing.TimeHour}},
		{"2024051712", routing.DateRef{Year: 2024, Month: 5, Day: 17, Hour: 12, Level: routing.TimeHour}},
		{"2024051723", routing.DateRef{Year: 2024, Month: 5, Day: 17, Hour: 23, Level: routing.TimeHour}},
		{"202405171259", routing.DateRef{Year: 2024, Month: 5, Day: 17, Hour: 12, Minute: 59, Level: routing.TimeMinute}},
		{"202405170000", routing.DateRef{Year: 2024, Month: 5, Day: 17, Level: routing.TimeMinute}},
		{"20240517235959", routing.DateRef{Year: 2024, Month: 5, Day: 17, Hour: 23, Minute: 59, Second: 59, Level: routing.TimeSecond}},
		{"20240229000000", routing.DateRef{Year: 2024, Month: 2, Day: 29, Level: routing.TimeSecond}},
	}
	for _, c := range accept {
		got, ok := routing.ParseDateQuery(c.in)
		if !ok || got != c.want {
			t.Errorf("ParseDateQuery(%q) = %+v, %v; want %+v, true", c.in, got, ok, c.want)
		}
	}
	reject := []string{
		"2024051724", "202405171260", "20240517126000", "20240517120060",
		"20240517123460", "202405171", "20240517123", "2024051712345", "202405171234567",
		"2024051７12", "2024051712 ", "20240517 12", "20230229120000", "2024051a12",
	}
	for _, in := range reject {
		if got, ok := routing.ParseDateQuery(in); ok {
			t.Errorf("ParseDateQuery(%q) = %+v, true; want rejected", in, got)
		}
	}
}
func TestDateQueryRoundTripTime(t *testing.T) {
	for _, in := range []string{"2024051700", "2024051723", "202405170000", "202405172359", "20240517000000", "20240517235959"} {
		d, ok := routing.ParseDateQuery(in)
		if !ok {
			t.Fatalf("ParseDateQuery(%q) rejected", in)
		}
		if got := routing.DateQuery(d); got != in {
			t.Errorf("DateQuery(ParseDateQuery(%q)) = %q", in, got)
		}
	}
}
func TestDateRefRangeTime(t *testing.T) {
	cases := []struct {
		in         string
		start, end time.Time
	}{
		{"2024051712", time.Date(2024, 5, 17, 12, 0, 0, 0, time.UTC), time.Date(2024, 5, 17, 13, 0, 0, 0, time.UTC)},
		{"2024051723", time.Date(2024, 5, 17, 23, 0, 0, 0, time.UTC), time.Date(2024, 5, 18, 0, 0, 0, 0, time.UTC)},
		{"202405171259", time.Date(2024, 5, 17, 12, 59, 0, 0, time.UTC), time.Date(2024, 5, 17, 13, 0, 0, 0, time.UTC)},
		{"20240517235959", time.Date(2024, 5, 17, 23, 59, 59, 0, time.UTC), time.Date(2024, 5, 18, 0, 0, 0, 0, time.UTC)},
		{"20240229235959", time.Date(2024, 2, 29, 23, 59, 59, 0, time.UTC), time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		d, ok := routing.ParseDateQuery(c.in)
		if !ok {
			t.Fatalf("ParseDateQuery(%q) rejected", c.in)
		}
		s, e, ok := d.Range()
		if !ok || !s.Equal(c.start) || !e.Equal(c.end) {
			t.Errorf("Range(%q) = %v, %v, %v; want %v, %v", c.in, s, e, ok, c.start, c.end)
		}
	}
	// A time without a day names nothing; an impossible date stays impossible.
	for _, d := range []routing.DateRef{
		{Year: 2024, Month: 5, Hour: 3, Level: routing.TimeHour},
		{Year: 2023, Month: 2, Day: 29, Hour: 3, Level: routing.TimeHour},
		{Year: 2024, Month: 5, Day: 17, Hour: 24, Level: routing.TimeHour},
		{Year: 2024, Month: 5, Day: 17, Minute: 60, Level: routing.TimeMinute},
	} {
		if _, _, ok := d.Range(); ok {
			t.Errorf("Range(%+v) ok, want not ok", d)
		}
	}
}
func TestDatePathTimeIsEmpty(t *testing.T) {
	st, err := routing.Parse("/%postname%/", "", "")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := routing.ParseDateQuery("2024051712")
	if got := st.DatePath(d); got != "" {
		t.Errorf("DatePath(hour form) = %q, want empty", got)
	}
	if got := st.DatePath(routing.DateRef{Year: 2024, Month: 5, Day: 17}); got != "/2024/05/17/" {
		t.Errorf("DatePath(day form) = %q", got)
	}
}
