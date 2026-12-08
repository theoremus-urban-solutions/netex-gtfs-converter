package exporter

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/theoremus-urban-solutions/netex-gtfs-converter/repository"
)

// epipSample is NeTEx that gtfs-netex-converter v1.1.1 (stream.ConvertZip) wrote from a small GTFS feed:
// two routes, a weekday trip, an overnight trip, a trip with pickup and drop-off limits, a station with
// two platforms, a station with one platform and a weekday service with 25 December taken away.
const epipSample = "testdata/epip-writer-sample.xml"

// epipWant is the GTFS both entry points must give back for epipSample, file by file.
var epipWant = map[string]string{
	"agency.txt": `agency_id,agency_name,agency_url,agency_timezone,agency_lang,agency_phone,agency_fare_url,agency_email
BG::Authority:authority_A1::,Test Agency,https://example.com,Europe/Sofia,,,,
`,
	"routes.txt": `route_id,agency_id,route_short_name,route_long_name,route_desc,route_type,route_url,route_color,route_text_color,route_sort_order,continuous_pickup,continuous_drop_off
BG::Line:line_R1::,BG::Authority:authority_A1::,1,First - Third,,3,,,,0,,
BG::Line:line_R2::,BG::Authority:authority_A1::,5,Fourth - Sixth,,0,,,,0,,
`,
	"stops.txt": `stop_id,stop_code,stop_name,stop_desc,stop_lat,stop_lon,zone_id,stop_url,location_type,parent_station,wheelchair_boarding,level_id,platform_code
BG::Quay:quay_S1::,,First,,42.6977,23.3219,,,0,,,,
BG::Quay:quay_S2::,,Second,,42.7,23.33,,,0,,,,
BG::Quay:quay_S3::,,Third,,42.71,23.34,,,0,,,,
BG::Quay:quay_S4::,,Fourth,,42.6901,23.3101,,,0,BG::StopPlace:stop_place_ST1::,,,
BG::Quay:quay_S5::,,Fifth,,42.6902,23.3102,,,0,BG::StopPlace:stop_place_ST1::,,,
BG::Quay:quay_S6::,,Sixth,,42.6805,23.3005,,,0,,,,
BG::StopPlace:stop_place_ST1::,,Central,,42.69,23.31,,,1,,,,
`,
	"trips.txt": `route_id,service_id,trip_id,trip_headsign,trip_short_name,direction_id,block_id,shape_id,wheelchair_accessible,bikes_allowed
BG::Line:line_R1::,BG::DayType:day_type_WK::,BG::ServiceJourney:TRIP_T1::,Third,,,,,,
BG::Line:line_R1::,BG::DayType:day_type_WK::,BG::ServiceJourney:TRIP_T2::,First,,,,,,
BG::Line:line_R2::,BG::DayType:day_type_SAT::,BG::ServiceJourney:TRIP_T3::,Sixth,,,,,,
`,
	"stop_times.txt": `trip_id,arrival_time,departure_time,stop_id,stop_sequence,stop_headsign,pickup_type,drop_off_type,continuous_pickup,continuous_drop_off,shape_dist_traveled,timepoint
BG::ServiceJourney:TRIP_T1::,08:00:00,08:00:00,BG::Quay:quay_S1::,1,,0,0,,,,1
BG::ServiceJourney:TRIP_T1::,08:10:00,08:10:00,BG::Quay:quay_S2::,2,,0,0,,,,1
BG::ServiceJourney:TRIP_T1::,08:20:00,08:20:00,BG::Quay:quay_S3::,3,,0,0,,,,1
BG::ServiceJourney:TRIP_T2::,23:50:00,23:50:00,BG::Quay:quay_S3::,1,,0,0,,,,1
BG::ServiceJourney:TRIP_T2::,24:05:00,24:06:00,BG::Quay:quay_S2::,2,,0,0,,,,1
BG::ServiceJourney:TRIP_T2::,24:15:00,24:15:00,BG::Quay:quay_S1::,3,,0,0,,,,1
BG::ServiceJourney:TRIP_T3::,09:00:00,09:00:00,BG::Quay:quay_S4::,1,,0,1,,,,1
BG::ServiceJourney:TRIP_T3::,09:05:00,09:05:00,BG::Quay:quay_S5::,2,,0,0,,,,1
BG::ServiceJourney:TRIP_T3::,09:12:00,09:12:00,BG::Quay:quay_S6::,3,,1,0,,,,1
`,
	"calendar_dates.txt": `service_id,date,exception_type
BG::DayType:day_type_SAT::,20261226,1
BG::DayType:day_type_SAT::,20270102,1
BG::DayType:day_type_WK::,20261221,1
BG::DayType:day_type_WK::,20261222,1
BG::DayType:day_type_WK::,20261223,1
BG::DayType:day_type_WK::,20261224,1
BG::DayType:day_type_WK::,20261228,1
BG::DayType:day_type_WK::,20261229,1
BG::DayType:day_type_WK::,20261230,1
BG::DayType:day_type_WK::,20261231,1
`,
	"feed_info.txt": `feed_publisher_name,feed_publisher_url,feed_lang,feed_start_date,feed_end_date,feed_version,feed_contact_email,feed_contact_url
NeTEx to GTFS Converter (Go),https://github.com/entur/netex-gtfs-converter-java,en,20261221,20270102,1.0.0,,
`,
}

func TestEPIPWriterRoundTrip_Enhanced(t *testing.T) {
	data := readSample(t)
	e := NewEnhancedGtfsExporter("BG", repository.NewDefaultStopAreaRepository())
	out, result, err := e.ConvertTimetablesToGtfsWithRecovery(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ConvertTimetablesToGtfsWithRecovery() error: %v", err)
	}
	if len(result.Errors) != 0 {
		t.Errorf("got %d errors, first: %v", len(result.Errors), result.Errors[0])
	}
	checkGtfs(t, out)

	for key, want := range map[string]int{
		"authority": 1, "line": 2, "quay": 6, "stopplace": 1, "servicejourney": 3,
		"stoptime": 9, "calendar": 2, "calendardate": 10,
	} {
		if got := result.ProcessedCount[key]; got != want {
			t.Errorf("processed %s = %d, want %d", key, got, want)
		}
	}
	var named bool
	for _, w := range result.Warnings {
		if w.EntityID == "BG::StopPlace:stop_place_ST2::" {
			named = true
		}
	}
	if !named {
		t.Error("the one-platform station whose position differs from its platform is not named in the report")
	}
}

func TestEPIPWriterRoundTrip_Default(t *testing.T) {
	data := readSample(t)
	e := NewDefaultGtfsExporter("BG", repository.NewDefaultStopAreaRepository())
	out, err := e.ConvertTimetablesToGtfs(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ConvertTimetablesToGtfs() error: %v", err)
	}
	checkGtfs(t, out)
}

func readSample(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(epipSample)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// checkGtfs compares every file of a GTFS zip with epipWant and fails on files epipWant does not list.
func checkGtfs(t *testing.T, out io.Reader) {
	t.Helper()
	raw, err := io.ReadAll(out)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range zr.File {
		seen[f.Name] = true
		want, ok := epipWant[f.Name]
		if !ok {
			t.Errorf("unexpected file %s", f.Name)
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if g := strings.ReplaceAll(string(got), "\r\n", "\n"); g != want {
			t.Errorf("%s:\ngot\n%s\nwant\n%s", f.Name, g, want)
		}
	}
	for name := range epipWant {
		if !seen[name] {
			t.Errorf("missing file %s", name)
		}
	}
}
