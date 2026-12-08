package exporter

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/theoremus-urban-solutions/netex-gtfs-converter/model"
)

// stopPlaceLookup is the stop place access the default repositories add to NetexRepository.
type stopPlaceLookup interface {
	GetStopPlaceById(id string) *model.StopPlace
	GetQuaysByStopPlaceId(id string) []*model.Quay
}

// operatingPeriodLookup is the operating period access the default repositories add to NetexRepository.
type operatingPeriodLookup interface {
	GetOperatingPeriodById(id string) *model.OperatingPeriod
}

// maxPeriodDays caps how many days one operating period may expand to.
const maxPeriodDays = 366 * 20

// epipState holds what the trip, stop and calendar steps share during one conversion.
type epipState struct {
	serviceDates  map[string][]string
	stopIDs       map[string]string
	fallbackStops map[string]bool
	patternPoints map[string]map[string]*model.StopPointInJourneyPattern
}

func (e *DefaultGtfsExporter) state() *epipState {
	if e.epip == nil {
		e.epip = &epipState{
			serviceDates:  map[string][]string{},
			stopIDs:       map[string]string{},
			fallbackStops: map[string]bool{},
			patternPoints: map[string]map[string]*model.StopPointInJourneyPattern{},
		}
	}
	return e.epip
}

// sortedServiceJourneys returns the service journeys ordered by id.
func (e *DefaultGtfsExporter) sortedServiceJourneys() []*model.ServiceJourney {
	sjs := e.netexRepository.GetServiceJourneys()
	sort.Slice(sjs, func(i, j int) bool { return sjs[i].ID < sjs[j].ID })
	return sjs
}

// lineRefForJourney finds a journey's line: directly, through its pattern's RouteView, or through the pattern's route.
func (e *DefaultGtfsExporter) lineRefForJourney(sj *model.ServiceJourney, jp *model.JourneyPattern) string {
	if sj.LineRef.Ref != "" {
		return sj.LineRef.Ref
	}
	if jp == nil {
		return ""
	}
	if jp.LineRef != "" {
		return string(jp.LineRef)
	}
	if jp.RouteRef != "" {
		if route := e.netexRepository.GetRouteById(string(jp.RouteRef)); route != nil {
			return route.LineRef.Ref
		}
	}
	return ""
}

// headsignForPattern returns the destination display of a journey pattern.
func (e *DefaultGtfsExporter) headsignForPattern(jp *model.JourneyPattern) *model.DestinationDisplay {
	if jp == nil || jp.DestinationDisplayRef == "" {
		return nil
	}
	return e.netexRepository.GetDestinationDisplayById(string(jp.DestinationDisplayRef))
}

// builtStop is a GTFS stop with the kind of NeTEx element it came from: stopplace or quay.
type builtStop struct {
	stop *model.Stop
	kind string
}

// buildStops returns the GTFS stops and the stop places folded into their only quay, asking skip whether to go on past a stop the producer fails on.
func (e *DefaultGtfsExporter) buildStops(skip func(kind, id string, err error) bool) (stops []builtStop, folded int, differing []string, err error) {
	failed := func(kind, id string, perr error) bool { return skip == nil || !skip(kind, id, perr) }
	lookup, _ := e.netexRepository.(stopPlaceLookup)
	stopPlaces := e.netexRepository.GetAllStopPlaces()
	sort.Slice(stopPlaces, func(i, j int) bool { return stopPlaces[i].ID < stopPlaces[j].ID })

	done := map[string]bool{}
	for _, sp := range stopPlaces {
		if sp == nil {
			continue
		}
		var quays []*model.Quay
		if lookup != nil {
			quays = append(quays, lookup.GetQuaysByStopPlaceId(sp.ID)...)
		}
		sort.Slice(quays, func(i, j int) bool { return quays[i].ID < quays[j].ID })
		switch {
		case len(quays) == 0:
			stop, perr := e.stopProducer.ProduceStopFromStopPlace(sp)
			if perr != nil {
				if failed("stopplace", sp.ID, perr) {
					return nil, 0, nil, perr
				}
				continue
			}
			if stop != nil {
				stop.LocationType = "0"
				stops = append(stops, builtStop{stop, "stopplace"})
			}
		case len(quays) == 1:
			folded++
			if !samePlace(sp, quays[0]) {
				differing = append(differing, sp.ID)
			}
		default:
			station, perr := e.stopProducer.ProduceStopFromStopPlace(sp)
			if perr != nil && failed("stopplace", sp.ID, perr) {
				return nil, 0, nil, perr
			}
			if station != nil {
				stops = append(stops, builtStop{station, "stopplace"})
			}
		}
		for _, q := range quays {
			stop, perr := e.stopProducer.ProduceStopFromQuay(q)
			done[q.ID] = true
			if perr != nil {
				if failed("quay", q.ID, perr) {
					return nil, 0, nil, perr
				}
				continue
			}
			if stop == nil {
				continue
			}
			if stop.StopName == "" {
				stop.StopName = firstNonEmpty(sp.Name, sp.ShortName)
			}
			stop.ParentStation = ""
			if len(quays) > 1 {
				stop.ParentStation = sp.ID
			}
			stops = append(stops, builtStop{stop, "quay"})
		}
	}

	// Quays outside any stop place of this file, such as those of a separate stops file.
	quays := append([]*model.Quay{}, e.stopAreaRepository.GetAllQuays()...)
	quays = append(quays, e.netexRepository.GetAllQuays()...)
	sort.Slice(quays, func(i, j int) bool { return quays[i].ID < quays[j].ID })
	for _, q := range quays {
		if q == nil || done[q.ID] {
			continue
		}
		done[q.ID] = true
		stop, perr := e.stopProducer.ProduceStopFromQuay(q)
		if perr != nil {
			if failed("quay", q.ID, perr) {
				return nil, 0, nil, perr
			}
			continue
		}
		if stop != nil {
			stops = append(stops, builtStop{stop, "quay"})
		}
	}
	return stops, folded, differing, nil
}

// samePlace reports whether a stop place has its quay's name and position.
func samePlace(sp *model.StopPlace, q *model.Quay) bool {
	if sp.Name != "" && q.Name != "" && sp.Name != q.Name {
		return false
	}
	a, b := centroid(sp.Centroid), centroid(q.Centroid)
	if a == nil || b == nil {
		return a == b
	}
	return a.Latitude == b.Latitude && a.Longitude == b.Longitude
}

func centroid(c *model.Centroid) *model.Location {
	if c == nil {
		return nil
	}
	return c.Location
}

// stopIDForPoint resolves a scheduled stop point to its assigned quay, else its stop place, else itself.
func (e *DefaultGtfsExporter) stopIDForPoint(sspRef string) string {
	st := e.state()
	if id, ok := st.stopIDs[sspRef]; ok {
		return id
	}
	id := e.resolveStopID(sspRef)
	st.stopIDs[sspRef] = id
	return id
}

func (e *DefaultGtfsExporter) resolveStopID(sspRef string) string {
	ssp := e.netexRepository.GetScheduledStopPointById(sspRef)
	if ssp == nil {
		return sspRef
	}
	if ssp.QuayRef != "" {
		if e.netexRepository.GetQuayById(ssp.QuayRef) != nil || e.stopAreaRepository.GetQuayById(ssp.QuayRef) != nil {
			return ssp.QuayRef
		}
	}
	if lookup, ok := e.netexRepository.(stopPlaceLookup); ok && ssp.StopPlaceRef != "" {
		if sp := lookup.GetStopPlaceById(ssp.StopPlaceRef); sp != nil {
			quays := lookup.GetQuaysByStopPlaceId(sp.ID)
			if len(quays) == 0 {
				return sp.ID
			}
			first := quays[0]
			for _, q := range quays[1:] {
				if q.ID < first.ID {
					first = q
				}
			}
			return first.ID
		}
	}
	e.state().fallbackStops[sspRef] = true
	return sspRef
}

// fallbackStops returns a stop for each scheduled stop point that had no quay or stop place.
func (e *DefaultGtfsExporter) fallbackStops() []*model.Stop {
	ids := make([]string, 0, len(e.state().fallbackStops))
	for id := range e.state().fallbackStops {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	stops := make([]*model.Stop, 0, len(ids))
	for _, id := range ids {
		ssp := e.netexRepository.GetScheduledStopPointById(id)
		stop := &model.Stop{StopID: id, LocationType: "0"}
		if ssp != nil {
			stop.StopName = ssp.Name
			if ssp.Location != nil {
				stop.StopLat = ssp.Location.Latitude
				stop.StopLon = ssp.Location.Longitude
			}
		}
		stops = append(stops, stop)
	}
	return stops
}

// patternPoints indexes a journey pattern's stop points by id.
func (e *DefaultGtfsExporter) patternPoints(jp *model.JourneyPattern) map[string]*model.StopPointInJourneyPattern {
	if jp == nil {
		return nil
	}
	st := e.state()
	if m, ok := st.patternPoints[jp.ID]; ok {
		return m
	}
	m := map[string]*model.StopPointInJourneyPattern{}
	for _, sp := range jp.PointsInSequence.StopPoints() {
		m[sp.ID] = sp
	}
	st.patternPoints[jp.ID] = m
	return m
}

// buildStopTimes turns a journey's passing times into stop times; problems names each passing time left out.
func (e *DefaultGtfsExporter) buildStopTimes(sj *model.ServiceJourney, tripID string, jp *model.JourneyPattern) (out []*model.StopTime, problems []string) {
	if sj.PassingTimes == nil {
		return nil, []string{"no passing times"}
	}
	points := e.patternPoints(jp)
	orders := make([]int, 0, len(sj.PassingTimes.TimetabledPassingTime))
	for i := range sj.PassingTimes.TimetabledPassingTime {
		pt := &sj.PassingTimes.TimetabledPassingTime[i]
		ref := string(pt.PointInJourneyPatternRef)
		sp := points[ref]
		if sp == nil && ref != "" {
			sp = e.netexRepository.GetStopPointInJourneyPatternById(ref)
		}
		sspRef := ""
		if sp != nil {
			sspRef = string(sp.ScheduledStopPointRef)
		}
		if sspRef == "" && ref != "" {
			sspRef = e.netexRepository.GetScheduledStopPointRefByPointInJourneyPatternRef(ref)
		}
		if sspRef == "" {
			problems = append(problems, fmt.Sprintf("passing time %d: no stop for point %q", i+1, ref))
			continue
		}
		st := &model.StopTime{
			TripID:        tripID,
			StopID:        e.stopIDForPoint(sspRef),
			ArrivalTime:   withDayOffset(pt.ArrivalTime, firstNonZero(pt.ArrivalDayOffset, pt.DayOffset)),
			DepartureTime: withDayOffset(pt.DepartureTime, firstNonZero(pt.DepartureDayOffset, pt.DayOffset)),
			PickupType:    "0",
			DropOffType:   "0",
			Timepoint:     "1",
		}
		if st.ArrivalTime == "" {
			st.ArrivalTime = st.DepartureTime
		}
		if st.DepartureTime == "" {
			st.DepartureTime = st.ArrivalTime
		}
		order := 0
		if sp != nil {
			order = sp.Order
			if !sp.ForBoarding {
				st.PickupType = "1"
			}
			if !sp.ForAlighting {
				st.DropOffType = "1"
			}
		}
		orders = append(orders, order)
		out = append(out, st)
	}
	// Use the pattern's order as stop_sequence when it rises along the journey, else the position.
	rising := true
	for i, o := range orders {
		if o <= 0 || (i > 0 && o <= orders[i-1]) {
			rising = false
			break
		}
	}
	for i, st := range out {
		if rising {
			st.StopSequence = orders[i]
		} else {
			st.StopSequence = i + 1
		}
	}
	return out, problems
}

// serviceForJourney returns the service id of a journey's day types and makes sure their dates are known.
func (e *DefaultGtfsExporter) serviceForJourney(sj *model.ServiceJourney) (string, bool) {
	if sj.DayTypes == nil || len(sj.DayTypes.DayTypeRef) == 0 {
		return "", false
	}
	refs := make([]string, 0, len(sj.DayTypes.DayTypeRef))
	for _, r := range sj.DayTypes.DayTypeRef {
		if r != "" {
			refs = append(refs, string(r))
		}
	}
	if len(refs) == 0 {
		return "", false
	}
	sort.Strings(refs)
	id := strings.Join(refs, "+")
	st := e.state()
	if dates, ok := st.serviceDates[id]; ok {
		return id, len(dates) > 0
	}
	set := map[string]bool{}
	for _, r := range refs {
		for d := range e.dayTypeDates(r) {
			set[d] = true
		}
	}
	dates := make([]string, 0, len(set))
	for d := range set {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	st.serviceDates[id] = dates
	return id, len(dates) > 0
}

// dayTypeDates expands a day type's assignments into dates as YYYYMMDD; a date not available on any assignment is removed.
func (e *DefaultGtfsExporter) dayTypeDates(dayTypeID string) map[string]bool {
	dt := e.netexRepository.GetDayTypeById(dayTypeID)
	key := dt
	if key == nil {
		key = &model.DayType{ID: dayTypeID}
	}
	weekdays := map[time.Weekday]bool{}
	for _, w := range dt.Weekdays() {
		for _, wd := range expandWeekday(w) {
			weekdays[wd] = true
		}
	}
	periods, _ := e.netexRepository.(operatingPeriodLookup)

	add, remove := map[string]bool{}, map[string]bool{}
	for _, a := range e.netexRepository.GetDayTypeAssignmentsByDayType(key) {
		if a == nil {
			continue
		}
		target := add
		if !a.IsAvailable {
			target = remove
		}
		if a.Date != "" {
			if d, ok := parseNetexDate(a.Date); ok {
				target[d.Format("20060102")] = true
			}
		}
		if a.OperatingDayRef != "" {
			if od := e.netexRepository.GetOperatingDayById(string(a.OperatingDayRef)); od != nil {
				if d, ok := parseNetexDate(od.CalendarDate); ok {
					target[d.Format("20060102")] = true
				}
			}
		}
		if a.OperatingPeriodRef != "" && periods != nil {
			if p := periods.GetOperatingPeriodById(string(a.OperatingPeriodRef)); p != nil {
				for _, d := range periodDates(p, weekdays) {
					target[d] = true
				}
			}
		}
	}
	for d := range remove {
		delete(add, d)
	}
	return add
}

// periodDates lists a period's days: those its day bits mark, or, without bits, those on the given weekdays.
func periodDates(p *model.OperatingPeriod, weekdays map[time.Weekday]bool) []string {
	from, ok := parseNetexDate(p.FromDate)
	if !ok {
		return nil
	}
	var out []string
	if p.ValidDayBits != "" {
		for i, c := range p.ValidDayBits {
			if i >= maxPeriodDays {
				break
			}
			if c == '1' {
				out = append(out, from.AddDate(0, 0, i).Format("20060102"))
			}
		}
		return out
	}
	to, ok := parseNetexDate(p.ToDate)
	if !ok {
		return nil
	}
	for d, n := from, 0; !d.After(to) && n < maxPeriodDays; d, n = d.AddDate(0, 0, 1), n+1 {
		if len(weekdays) == 0 || weekdays[d.Weekday()] {
			out = append(out, d.Format("20060102"))
		}
	}
	return out
}

// calendarDates returns one added date row per service day, ordered by service and date.
func (e *DefaultGtfsExporter) calendarDates() (rows []*model.CalendarDate, services int) {
	st := e.state()
	ids := make([]string, 0, len(st.serviceDates))
	for id, dates := range st.serviceDates {
		if len(dates) > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, d := range st.serviceDates[id] {
			rows = append(rows, &model.CalendarDate{ServiceID: id, Date: d, ExceptionType: 1})
		}
	}
	return rows, len(ids)
}

// serviceDateRange returns the first and last service day, or empty strings when there are none.
func (e *DefaultGtfsExporter) serviceDateRange() (first, last string) {
	for _, dates := range e.state().serviceDates {
		if len(dates) == 0 {
			continue
		}
		if first == "" || dates[0] < first {
			first = dates[0]
		}
		if last == "" || dates[len(dates)-1] > last {
			last = dates[len(dates)-1]
		}
	}
	return first, last
}

func parseNetexDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 10 {
		return time.Time{}, false
	}
	d, err := time.Parse("2006-01-02", s[:10])
	return d, err == nil
}

func expandWeekday(w string) []time.Weekday {
	switch w {
	case "monday":
		return []time.Weekday{time.Monday}
	case "tuesday":
		return []time.Weekday{time.Tuesday}
	case "wednesday":
		return []time.Weekday{time.Wednesday}
	case "thursday":
		return []time.Weekday{time.Thursday}
	case "friday":
		return []time.Weekday{time.Friday}
	case "saturday":
		return []time.Weekday{time.Saturday}
	case "sunday":
		return []time.Weekday{time.Sunday}
	case "weekdays":
		return []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}
	case "weekend":
		return []time.Weekday{time.Saturday, time.Sunday}
	case "everyday":
		return []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}
	}
	return nil
}

// withDayOffset adds 24 hours per day of offset to an HH:MM:SS time.
func withDayOffset(t string, offset int) string {
	if t == "" || offset <= 0 {
		return t
	}
	parts := strings.Split(t, ":")
	if len(parts) != 3 {
		return t
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil {
		return t
	}
	return fmt.Sprintf("%02d:%s:%s", h+24*offset, parts[1], parts[2])
}

func firstNonZero(values ...int) int {
	for _, v := range values {
		if v != 0 {
			return v
		}
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
