package exporter

import (
	"fmt"
	"io"

	"github.com/theoremus-urban-solutions/netex-gtfs-converter/errors"
	"github.com/theoremus-urban-solutions/netex-gtfs-converter/loader"
	"github.com/theoremus-urban-solutions/netex-gtfs-converter/model"
	"github.com/theoremus-urban-solutions/netex-gtfs-converter/producer"
	"github.com/theoremus-urban-solutions/netex-gtfs-converter/repository"
)

// EnhancedGtfsExporter extends DefaultGtfsExporter with error recovery capabilities
type EnhancedGtfsExporter struct {
	*DefaultGtfsExporter
	recoveryManager     *errors.RecoveryManager
	conversionResult    *errors.ConversionResult
	continueOnError     bool
	maxErrorsPerEntity  int
	errorCountsByEntity map[string]int
}

// NewEnhancedGtfsExporter creates a new enhanced GTFS exporter with error recovery
func NewEnhancedGtfsExporter(codespace string, stopAreaRepository producer.StopAreaRepository) *EnhancedGtfsExporter {
	// Use optimized repositories that can handle concurrent access
	netexRepo := repository.NewOptimizedNetexRepository()
	gtfsRepo := repository.NewOptimizedGtfsRepository()

	base := &DefaultGtfsExporter{
		codespace:          codespace,
		netexRepository:    netexRepo,
		gtfsRepository:     gtfsRepo,
		stopAreaRepository: stopAreaRepository,
		lineIdToGtfsRoute:  make(map[string]*model.GtfsRoute),
	}
	base.initializeDefaultProducers()

	result := errors.NewConversionResult()

	enhanced := &EnhancedGtfsExporter{
		DefaultGtfsExporter: base,
		conversionResult:    result,
		recoveryManager:     errors.NewRecoveryManager(result),
		continueOnError:     true,
		maxErrorsPerEntity:  10,
		errorCountsByEntity: make(map[string]int),
	}

	return enhanced
}

// SetContinueOnError sets whether to continue processing after encountering errors
func (e *EnhancedGtfsExporter) SetContinueOnError(continueOnError bool) {
	e.continueOnError = continueOnError
}

// SetMaxErrorsPerEntity sets the maximum number of errors per entity type before stopping
func (e *EnhancedGtfsExporter) SetMaxErrorsPerEntity(max int) {
	e.maxErrorsPerEntity = max
}

// GetConversionResult returns the detailed conversion result
func (e *EnhancedGtfsExporter) GetConversionResult() *errors.ConversionResult {
	return e.conversionResult
}

// ConvertTimetablesToGtfsWithRecovery converts with error recovery
func (e *EnhancedGtfsExporter) ConvertTimetablesToGtfsWithRecovery(netexData io.Reader) (io.Reader, *errors.ConversionResult, error) {
	e.conversionResult = errors.NewConversionResult()
	e.recoveryManager = errors.NewRecoveryManager(e.conversionResult)

	if e.codespace == "" {
		e.conversionResult.AddError("validation", "exporter", "codespace",
			fmt.Errorf("codespace is required"), false)
		e.conversionResult.Finalize()
		return nil, e.conversionResult, ErrMissingCodespace
	}

	// Load NeTEx data with recovery
	if err := e.loadNetexWithRecovery(netexData); err != nil {
		if !e.continueOnError || e.conversionResult.HasFatalErrors() {
			e.conversionResult.Finalize()
			return nil, e.conversionResult, err
		}
	}

	// Convert to GTFS with recovery
	if err := e.convertNetexToGtfsWithRecovery(); err != nil {
		if !e.continueOnError || e.conversionResult.HasFatalErrors() {
			e.conversionResult.Finalize()
			return nil, e.conversionResult, err
		}
	}

	// Write GTFS archive
	result, err := e.gtfsRepository.WriteGtfs()
	e.conversionResult.Finalize()

	if err != nil {
		e.conversionResult.AddError("output", "gtfs", "archive", err, false)
		if !e.continueOnError {
			return nil, e.conversionResult, err
		}
	}

	// Return result even with non-fatal errors if continueOnError is true
	return result, e.conversionResult, nil
}

// ConvertStopsToGtfsWithRecovery converts stops with error recovery
func (e *EnhancedGtfsExporter) ConvertStopsToGtfsWithRecovery() (io.Reader, *errors.ConversionResult, error) {
	e.conversionResult = errors.NewConversionResult()
	e.recoveryManager = errors.NewRecoveryManager(e.conversionResult)

	if err := e.convertStopsWithRecovery(false); err != nil {
		if !e.continueOnError || e.conversionResult.HasFatalErrors() {
			e.conversionResult.Finalize()
			return nil, e.conversionResult, err
		}
	}

	if err := e.ensureDefaultAgencyWithRecovery(); err != nil {
		if !e.continueOnError || e.conversionResult.HasFatalErrors() {
			e.conversionResult.Finalize()
			return nil, e.conversionResult, err
		}
	}

	if err := e.addFeedInfoWithRecovery(); err != nil {
		if !e.continueOnError || e.conversionResult.HasFatalErrors() {
			e.conversionResult.Finalize()
			return nil, e.conversionResult, err
		}
	}

	result, err := e.gtfsRepository.WriteGtfs()
	e.conversionResult.Finalize()

	if err != nil {
		e.conversionResult.AddError("output", "gtfs", "archive", err, false)
	}

	return result, e.conversionResult, err
}

// loadNetexWithRecovery loads NeTEx data with error handling
func (e *EnhancedGtfsExporter) loadNetexWithRecovery(netexData io.Reader) error {
	// Use streaming loader which handles ZIP files and different XML structures better
	streamingLoader := loader.NewStreamingNetexDatasetLoader()

	// Progress monitoring would be implemented here if available in the loader
	// TODO: Add progress callback functionality to NetexDatasetLoader

	err := streamingLoader.Load(netexData, e.netexRepository)
	if err != nil {
		e.conversionResult.AddError("loading", "netex", "dataset", err, false)
		// Don't return error immediately - let recovery handle it
		if !e.continueOnError {
			return err
		}
	}

	return nil
}

// convertNetexToGtfsWithRecovery orchestrates conversion with recovery
func (e *EnhancedGtfsExporter) convertNetexToGtfsWithRecovery() error {
	// Convert agencies with recovery
	if err := e.convertAgenciesWithRecovery(); err != nil && !e.continueOnError {
		return err
	}

	// Convert stops with recovery
	if err := e.convertStopsWithRecovery(true); err != nil && !e.continueOnError {
		return err
	}

	// Convert routes with recovery
	if err := e.convertRoutesWithRecovery(); err != nil && !e.continueOnError {
		return err
	}

	// Convert services and trips with recovery
	if err := e.convertServicesWithRecovery(); err != nil && !e.continueOnError {
		return err
	}

	// Convert calendars with recovery
	if err := e.convertCalendarsWithRecovery(); err != nil && !e.continueOnError {
		return err
	}

	// Convert transfers with recovery
	if err := e.convertTransfersWithRecovery(); err != nil && !e.continueOnError {
		return err
	}

	// Add feed info with recovery
	if err := e.ensureDefaultAgencyWithRecovery(); err != nil && !e.continueOnError {
		return err
	}

	return e.addFeedInfoWithRecovery()
}

// convertAgenciesWithRecovery converts agencies with error recovery
func (e *EnhancedGtfsExporter) convertAgenciesWithRecovery() error {
	lines := e.netexRepository.GetLines()
	if len(lines) == 0 {
		e.conversionResult.AddWarning("agencies", "line", "all", "No lines found, will create default agency")
		return nil
	}

	authorityIDs := make(map[string]bool)

	// Collect unique authority IDs from lines
	for _, line := range lines {
		if line == nil {
			e.conversionResult.IncrementSkipped("line")
			continue
		}

		authorityID := e.recoveryManager.SafeFieldAccess("line", line.ID, "authority_ref",
			func() (interface{}, error) {
				id := e.netexRepository.GetAuthorityIdForLine(line)
				if id == "" {
					return nil, fmt.Errorf("no authority reference found")
				}
				return id, nil
			})

		if authID, ok := authorityID.(string); ok && authID != "" {
			authorityIDs[authID] = true
		}
	}

	if len(authorityIDs) == 0 {
		e.conversionResult.AddWarning("agencies", "authority", "all", "No authorities found, will create default agency")
		return nil
	}

	// Convert each authority to GTFS agency
	for authorityID := range authorityIDs {
		if e.shouldSkipDueToErrors("authority") {
			continue
		}

		authority := e.netexRepository.GetAuthorityById(authorityID)
		if authority == nil {
			e.conversionResult.AddWarning("agencies", "authority", authorityID, "Authority not found")
			continue
		}

		// Validate and recover authority data
		validatedAuthority, ok := e.recoveryManager.ValidateAndRecover("authority", authorityID, authority,
			func(data interface{}) error {
				auth := data.(*model.Authority)
				if auth.Name == "" {
					return fmt.Errorf("authority name is required")
				}
				return nil
			})

		if !ok {
			e.incrementErrorCount("authority")
			continue
		}

		authority = validatedAuthority.(*model.Authority)

		agency, err := e.agencyProducer.Produce(authority)
		if err != nil {
			recoveredAgency, recovered := e.recoveryManager.TryRecover("agencies", "authority", authorityID, err, authority)
			if recovered {
				if recoveredAgency != nil {
					agency = recoveredAgency.(*model.Agency)
				} else {
					e.conversionResult.IncrementSkipped("authority")
					continue
				}
			} else {
				e.incrementErrorCount("authority")
				if !e.continueOnError {
					return err
				}
				continue
			}
		}

		if agency == nil {
			e.conversionResult.IncrementSkipped("authority")
			continue
		}

		// Validate required fields with recovery
		if agency.AgencyName == "" {
			recoveredName := e.recoveryManager.SafeFieldAccess("authority", authorityID, "agency_name",
				func() (interface{}, error) {
					return "Unknown Agency", nil
				})
			if name, ok := recoveredName.(string); ok {
				agency.AgencyName = name
			}
		}

		if agency.AgencyTimezone == "" {
			recoveredTZ := e.recoveryManager.SafeFieldAccess("authority", authorityID, "agency_timezone",
				func() (interface{}, error) {
					tz := e.netexRepository.GetTimeZone()
					if tz == "" {
						tz = defaultTimezone
					}
					return tz, nil
				})
			if tz, ok := recoveredTZ.(string); ok {
				agency.AgencyTimezone = tz
			}
		}

		if agency.AgencyURL == "" {
			recoveredURL := e.recoveryManager.SafeFieldAccess("authority", authorityID, "agency_url",
				func() (interface{}, error) {
					return "https://example.com", nil
				})
			if url, ok := recoveredURL.(string); ok {
				agency.AgencyURL = url
			}
		}

		if err := e.gtfsRepository.SaveEntity(agency); err != nil {
			e.conversionResult.AddError("agencies", "authority", authorityID, err, true)
			e.incrementErrorCount("authority")
			if !e.continueOnError {
				return err
			}
		} else {
			e.conversionResult.IncrementProcessed("authority")
		}
	}

	return nil
}

// convertStopsWithRecovery converts quays and stop places to GTFS stops; every stop is written, used or not.
func (e *EnhancedGtfsExporter) convertStopsWithRecovery(exportOnlyUsedStops bool) error {
	stops, folded, differing, err := e.buildStops(func(kind, id string, perr error) bool {
		e.conversionResult.AddError("stops", kind, id, perr, true)
		e.incrementErrorCount(kind)
		return e.continueOnError
	})
	if err != nil {
		return err
	}
	if len(stops) == 0 && folded == 0 {
		e.conversionResult.AddWarning("stops", "quay", "all", "No quays found")
		return nil
	}

	for _, b := range stops {
		if e.shouldSkipDueToErrors(b.kind) {
			continue
		}
		if b.stop.StopLat == 0 && b.stop.StopLon == 0 {
			e.conversionResult.AddError("stops", b.kind, b.stop.StopID, fmt.Errorf("%s location is required", b.kind), true)
			e.incrementErrorCount(b.kind)
			continue
		}
		if err := e.gtfsRepository.SaveEntity(b.stop); err != nil {
			e.conversionResult.AddError("stops", b.kind, b.stop.StopID, err, true)
			e.incrementErrorCount(b.kind)
			if !e.continueOnError {
				return err
			}
			continue
		}
		e.conversionResult.IncrementProcessed(b.kind)
	}

	if folded > 0 {
		e.conversionResult.AddWarning("stops", "stopplace", "all",
			fmt.Sprintf("%d stop places with one quay written as that quay", folded))
	}
	for _, id := range differing {
		e.conversionResult.AddWarning("stops", "stopplace", id,
			"Stop place with one quay written as that quay: its own name or position is left out")
	}
	return nil
}

// convertRoutesWithRecovery converts routes with error recovery
func (e *EnhancedGtfsExporter) convertRoutesWithRecovery() error {
	lines := e.netexRepository.GetLines()
	if len(lines) == 0 {
		e.conversionResult.AddWarning("routes", "line", "all", "No lines found")
		return nil
	}

	for _, line := range lines {
		if e.shouldSkipDueToErrors("line") {
			continue
		}

		if line == nil {
			e.conversionResult.IncrementSkipped("line")
			continue
		}

		// Validate and recover line data
		validatedLine, ok := e.recoveryManager.ValidateAndRecover("line", line.ID, line,
			func(data interface{}) error {
				l := data.(*model.Line)
				if l.Name == "" && l.ShortName == "" && l.PublicCode == "" {
					return fmt.Errorf("line must have at least one name")
				}
				return nil
			})

		if !ok {
			e.incrementErrorCount("line")
			continue
		}

		line = validatedLine.(*model.Line)

		route, err := e.routeProducer.Produce(line)
		if err != nil {
			recoveredRoute, recovered := e.recoveryManager.TryRecover("routes", "line", line.ID, err, line)
			if recovered && recoveredRoute != nil {
				route = recoveredRoute.(*model.GtfsRoute)
			} else {
				e.incrementErrorCount("line")
				if !e.continueOnError {
					return err
				}
				continue
			}
		}

		if route == nil {
			e.conversionResult.IncrementSkipped("line")
			continue
		}

		// Apply recovery for required fields
		if route.RouteID == "" {
			route.RouteID = line.ID
		}

		if route.RouteShortName == "" && route.RouteLongName == "" {
			switch {
			case line.ShortName != "":
				route.RouteShortName = line.ShortName
			case line.Name != "":
				route.RouteLongName = line.Name
			default:
				route.RouteShortName = line.PublicCode
			}
		}

		if route.RouteType == int(model.Tram) && line.TransportMode != "tram" {
			// Apply default route type (bus)
			route.RouteType = 3
			e.conversionResult.AddWarning("routes", "line", line.ID, "Applied default route type (bus)")
		}

		if err := e.gtfsRepository.SaveEntity(route); err != nil {
			e.conversionResult.AddError("routes", "line", line.ID, err, true)
			e.incrementErrorCount("line")
			if !e.continueOnError {
				return err
			}
		} else {
			e.conversionResult.IncrementProcessed("line")
			e.lineIdToGtfsRoute[line.ID] = route
		}
	}

	return nil
}

// convertServicesWithRecovery converts service journeys to trips and stop times; each journey left out is named in the report.
func (e *EnhancedGtfsExporter) convertServicesWithRecovery() error {
	serviceJourneys := e.sortedServiceJourneys()

	if len(serviceJourneys) == 0 {
		e.conversionResult.AddWarning("services", "servicejourney", "all", "No service journeys found")
		return nil
	}

	for _, sj := range serviceJourneys {
		if e.shouldSkipDueToErrors("servicejourney") {
			continue
		}

		if sj == nil {
			e.conversionResult.IncrementSkipped("servicejourney")
			continue
		}

		if err := e.processServiceJourneyWithRecovery(sj); err != nil && !e.continueOnError {
			return err
		}
	}

	for _, stop := range e.fallbackStops() {
		if err := e.gtfsRepository.SaveEntity(stop); err != nil {
			e.conversionResult.AddError("stops", "stop", stop.StopID, err, true)
			continue
		}
		e.conversionResult.IncrementProcessed("stop")
		e.conversionResult.AddWarning("stops", "scheduledstoppoint", stop.StopID,
			"No quay or stop place assigned: written as a stop of its own")
	}
	return nil
}

// processServiceJourneyWithRecovery turns one service journey into a trip with its stop times.
func (e *EnhancedGtfsExporter) processServiceJourneyWithRecovery(sj *model.ServiceJourney) error {
	jp := e.netexRepository.GetJourneyPatternById(sj.JourneyPatternRef.Ref)
	if jp == nil && sj.JourneyPatternRef.Ref != "" {
		e.conversionResult.AddWarning("services", "servicejourney", sj.ID,
			fmt.Sprintf("Journey pattern %s not found", sj.JourneyPatternRef.Ref))
	}

	lineRef := e.lineRefForJourney(sj, jp)
	if lineRef == "" {
		e.conversionResult.AddError("validation", "servicejourney", sj.ID,
			fmt.Errorf("service journey must reference a line directly or through journey pattern"), true)
		e.incrementErrorCount("servicejourney")
		return nil
	}

	gtfsRoute, err := e.routeForLine(lineRef)
	if err != nil || gtfsRoute == nil {
		e.conversionResult.AddError("services", "servicejourney", sj.ID,
			fmt.Errorf("could not resolve route for line %s", lineRef), true)
		e.incrementErrorCount("servicejourney")
		return nil
	}

	if sj.ServiceAlteration == "cancelled" {
		e.conversionResult.AddWarning("services", "servicejourney", sj.ID, "Cancelled journey left out")
		e.conversionResult.IncrementSkipped("servicejourney")
		return nil
	}

	serviceID, ok := e.serviceForJourney(sj)
	if !ok {
		e.conversionResult.AddWarning("services", "servicejourney", sj.ID,
			"No service day in its day types: journey left out")
		e.conversionResult.IncrementSkipped("servicejourney")
		return nil
	}

	trip, err := e.tripProducer.Produce(producer.TripInput{
		ServiceJourney:     sj,
		GtfsRoute:          gtfsRoute,
		DestinationDisplay: e.headsignForPattern(jp),
	})
	if err != nil {
		recoveredTrip, recovered := e.recoveryManager.TryRecover("services", "servicejourney", sj.ID, err, sj)
		if !recovered || recoveredTrip == nil {
			e.incrementErrorCount("servicejourney")
			return nil
		}
		trip = recoveredTrip.(*model.Trip)
	}
	if trip == nil {
		e.conversionResult.IncrementSkipped("servicejourney")
		return nil
	}
	trip.ServiceID = serviceID

	stopTimes, problems, err := e.stopTimesForTrip(sj, trip, jp, nil)
	if err != nil {
		problems = append(problems, err.Error())
	}
	for _, p := range problems {
		e.conversionResult.AddWarning("stoptimes", "servicejourney", sj.ID, p)
	}
	if len(stopTimes) < 2 {
		e.conversionResult.AddWarning("services", "servicejourney", sj.ID,
			fmt.Sprintf("Only %d timed stops: journey left out", len(stopTimes)))
		e.conversionResult.IncrementSkipped("servicejourney")
		return nil
	}

	if err := e.gtfsRepository.SaveEntity(trip); err != nil {
		e.conversionResult.AddError("services", "servicejourney", sj.ID, err, true)
		e.incrementErrorCount("servicejourney")
		return nil
	}
	for _, st := range stopTimes {
		if err := e.gtfsRepository.SaveEntity(st); err != nil {
			e.conversionResult.AddError("stoptimes", "servicejourney", sj.ID, err, true)
			continue
		}
		e.conversionResult.IncrementProcessed("stoptime")
	}

	e.conversionResult.IncrementProcessed("servicejourney")
	return nil
}

// convertCalendarsWithRecovery writes one calendar_dates row per day each used service runs.
func (e *EnhancedGtfsExporter) convertCalendarsWithRecovery() error {
	rows, services := e.calendarDates()
	for _, cd := range rows {
		if err := e.gtfsRepository.SaveEntity(cd); err != nil {
			e.conversionResult.AddError("calendar", "calendardate", cd.ServiceID+" "+cd.Date, err, true)
			if !e.continueOnError {
				return err
			}
			continue
		}
		e.conversionResult.IncrementProcessed("calendardate")
	}
	for i := 0; i < services; i++ {
		e.conversionResult.IncrementProcessed("calendar")
	}
	return nil
}

// convertTransfersWithRecovery converts transfers with error recovery
func (e *EnhancedGtfsExporter) convertTransfersWithRecovery() error {
	interchanges := e.netexRepository.GetServiceJourneyInterchanges()

	for _, interchange := range interchanges {
		if e.shouldSkipDueToErrors("interchange") {
			continue
		}

		if interchange == nil {
			e.conversionResult.IncrementSkipped("interchange")
			continue
		}

		transfer, err := e.transferProducer.Produce(interchange)
		if err != nil {
			recoveredTransfer, recovered := e.recoveryManager.TryRecover("transfers", "interchange",
				interchange.ID, err, interchange)
			if recovered && recoveredTransfer != nil {
				transfer = recoveredTransfer.(*model.Transfer)
			} else {
				e.incrementErrorCount("interchange")
				if !e.continueOnError {
					return err
				}
				continue
			}
		}

		if transfer != nil {
			if err := e.gtfsRepository.SaveEntity(transfer); err != nil {
				e.conversionResult.AddError("transfers", "interchange", interchange.ID, err, true)
				e.incrementErrorCount("interchange")
			} else {
				e.conversionResult.IncrementProcessed("interchange")
			}
		}
	}

	return nil
}

// ensureDefaultAgencyWithRecovery creates default agency with recovery
func (e *EnhancedGtfsExporter) ensureDefaultAgencyWithRecovery() error {
	if e.gtfsRepository.GetDefaultAgency() != nil {
		return nil
	}

	tz := e.recoveryManager.SafeFieldAccess("agency", "default", "agency_timezone",
		func() (interface{}, error) {
			timezone := e.netexRepository.GetTimeZone()
			if timezone == "" {
				timezone = "UTC"
			}
			return timezone, nil
		})

	timezone := "UTC"
	if tz != nil {
		if tzStr, ok := tz.(string); ok {
			timezone = tzStr
		}
	}

	agency := &model.Agency{
		AgencyID:       "default",
		AgencyName:     "Default Agency",
		AgencyTimezone: timezone,
	}

	if err := e.gtfsRepository.SaveEntity(agency); err != nil {
		e.conversionResult.AddError("agency", "agency", "default", err, false)
		return err
	}

	e.conversionResult.IncrementProcessed("agency")
	return nil
}

// addFeedInfoWithRecovery adds feed info with recovery
func (e *EnhancedGtfsExporter) addFeedInfoWithRecovery() error {
	if e.feedInfoProducer != nil {
		feedInfo, err := e.feedInfoProducer.ProduceFeedInfo()
		if err != nil {
			recoveredFeedInfo, recovered := e.recoveryManager.TryRecover("feedinfo", "feedinfo", "default", err, nil)
			if recovered && recoveredFeedInfo != nil {
				feedInfo = recoveredFeedInfo.(*model.FeedInfo)
			} else {
				e.conversionResult.AddError("feedinfo", "feedinfo", "default", err, true)
				if !e.continueOnError {
					return err
				}
				return nil
			}
		}

		if feedInfo != nil {
			e.dateFeedInfo(feedInfo)
			if err := e.gtfsRepository.SaveEntity(feedInfo); err != nil {
				e.conversionResult.AddError("feedinfo", "feedinfo", "default", err, true)
			} else {
				e.conversionResult.IncrementProcessed("feedinfo")
			}
		}
	}
	return nil
}

// Helper methods

// shouldSkipDueToErrors checks if processing should be skipped due to too many errors
func (e *EnhancedGtfsExporter) shouldSkipDueToErrors(entityType string) bool {
	return e.errorCountsByEntity[entityType] >= e.maxErrorsPerEntity
}

// incrementErrorCount increments error count for entity type
func (e *EnhancedGtfsExporter) incrementErrorCount(entityType string) {
	e.errorCountsByEntity[entityType]++
}
