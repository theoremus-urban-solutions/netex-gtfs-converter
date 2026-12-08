# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.1.0] - 2026-12-08

NeTEx written by gtfs-netex-converter (EPIP profile) now converts back to GTFS with its trips, stops and service days. Sofia's feed comes back with all 26,862 trips, 621,664 stop times, 4,262 stops and 135,489 service dates matching the original, where v1.0.0 gave back its 179 routes and no trips or stops.

### Fixed
- **Trips come back.** References are read from the `ref` attribute as well as element text (`AuthorityRef`, `DayTypeRef`, `ScheduledStopPointRef` and others), and `ServiceJourneyPatternRef`, `StopPointInJourneyPatternRef` and the `order` attribute are read. Lines find their authority and journeys their pattern and day types. The line of a journey is taken from `ServiceJourneyPattern/RouteView/LineRef` when the journey has none.
- **Stops come back.** Lowercase EPIP lists are read: `quays` inside `StopPlace`, `properties` inside `DayType`, `isAvailable` on `DayTypeAssignment`.
- **Each stop time points at its real stop.** Each passing time is linked through its journey pattern stop and `PassengerStopAssignment` to its quay. Before, stop times took the quay at the same position in the file.
- **Real service days.** Service days are built from `DayType`, `UicOperatingPeriod` (`ValidDayBits`), dated assignments and removed dates, written as `calendar_dates.txt`. Before, every trip ran on an invented 2024 calendar.
- **Times after midnight.** `ArrivalDayOffset` and `DepartureDayOffset` are read, so times after midnight come out as 24:05:00 and so on.
- The trip headsign comes from the journey pattern's `DestinationDisplay`.
- The feed time zone comes from `FrameDefaults/DefaultLocale/TimeZone` instead of always Europe/Oslo.
- `feed_info.txt` is dated by the first and last service day instead of 20240101-20251231.
- Route names: when a line's `Name` equals its short code, the short name is kept and `Description` becomes the long name.
- Route types are the basic GTFS types the route producer asks for: tram 0, metro 1, trolleybus 11 and so on, not 900, 401 and 800. A tram route is no longer turned into a bus route.
- `shape_dist_traveled` is left empty instead of invented distances.
- `DefaultGtfsExporter` uses the streaming loader, so it reads real NeTEx files and not only zipped ones with uppercase frames.

### Added
- `PassengerStopAssignment`, `UicOperatingPeriod` and `DefaultLocale` are loaded, and journey patterns keep their `RouteView`.
- `model.Ref`, `PointsInSequence.StopPoints()`, `DayType.Weekdays()` and the route type `model.Trolleybus` (11).
- The NeTEx repository gains `GetStopPlaceById`, `GetQuaysByStopPlaceId` and `GetOperatingPeriodById`.
- A round-trip test runs both exporters on a file gtfs-netex-converter wrote and compares every GTFS row, including an overnight trip, pickup and drop-off limits and a removed date.

### Changed
- A stop place with one quay is written as that quay, and one with several quays as a station with its quays as platforms. The report counts the folded stop places and names each whose own name or position differs from its quay.
- A journey with no service day or fewer than two timed stops is left out and named in the report.
- Agencies, stops, routes and trips are written sorted by id.

### Upgrading
- Reference fields are now `model.Ref`, a string type, and `DayTypes.DayTypeRef` is `[]model.Ref`. Code that assigns or compares plain strings needs `string(ref)` or `model.Ref(s)`.
- `calendar.txt` is no longer written. Each service is a set of `calendar_dates.txt` rows, and its `service_id` is the day type id (several joined with `+`) instead of the journey id.
- `SetServiceCalendarProducer` and `SetServiceCalendarDateProducer` still compile, but the exporters no longer call those producers.
- A stop place with one quay no longer gets a station row, and its trips point at the quay id. Recheck any matching on stop ids against the new output.

## [1.0.0] - 2025-08-21

### Added
- Comprehensive test coverage across all modules
- Performance benchmarking suite with memory profiling
- Advanced stop time production algorithms
- Enhanced error recovery mechanisms
- Memory optimization features with streaming processing
- Sophisticated calendar management with holiday detection
- Geometry utilities for shape generation and spatial processing
- European NeTEx profile extensions
- Optimized data repositories for improved performance
- Comprehensive validation framework with detailed reporting
- Integration tests for end-to-end validation
- Edge case handling in producers
- Focused coverage testing for critical components

### Enhanced
- CLI interface with improved argument handling and validation
- Error handling with detailed context and recovery strategies
- Documentation generation with proper API reference
- Build system with comprehensive Make targets
- Project structure reorganization for better maintainability
- Producer pattern implementation for extensibility
- Repository layer with optimized data access patterns
- Export functionality with multiple output formats
- Loader implementations with streaming capabilities

### Fixed
- Documentation generation issues in Makefile
- Memory leaks in large dataset processing
- Route type mapping inconsistencies
- Calendar service edge cases
- Stop area repository performance bottlenecks

### Developer Experience
- Complete Makefile with development, testing, and release targets
- Development tools setup automation
- Code quality checks (linting, formatting, security analysis)
- Automated testing with coverage reporting
- Cross-platform build support
- CI/CD pipeline configuration
- Comprehensive benchmarking suite

## [0.1.0] - Initial Release

### Added
- Initial Go implementation of NeTEx to GTFS converter
- European NeTEx profile support
- Core conversion functionality:
  - Agency conversion from NeTEx Authority
  - Route conversion from NeTEx Line  
  - Trip conversion from NeTEx ServiceJourney
  - Stop conversion from NeTEx Quay
  - Stop time conversion from NeTEx TimetabledPassingTime
  - Service calendar generation
  - Transfer conversion from interchanges
- CLI application with command-line interface
- Basic error handling and validation
- GTFS output with ZIP archive generation
- Route type mapping for European transit modes
- Producer pattern architecture
- Repository-based data access
- XML parsing and data loading capabilities

### Features
- Convert NeTEx datasets to GTFS format
- Support for European NeTEx profile specifications
- Command-line tool for batch processing
- Extensible producer architecture
- Memory-efficient data processing
- GTFS compliance validation
- ZIP archive input/output handling

[Unreleased]: https://github.com/theoremus-urban-solutions/netex-gtfs-converter/compare/v1.1.0...HEAD
[1.1.0]: https://github.com/theoremus-urban-solutions/netex-gtfs-converter/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/theoremus-urban-solutions/netex-gtfs-converter/releases/tag/v1.0.0

---

## Guidelines for Future Releases

### Version Numbering
- **Major (X.0.0)**: Breaking API changes, major feature additions
- **Minor (X.Y.0)**: New features, backwards compatible
- **Patch (X.Y.Z)**: Bug fixes, documentation updates

### Change Categories
- **Added**: New features
- **Changed**: Changes in existing functionality  
- **Deprecated**: Soon-to-be removed features
- **Removed**: Features removed in this release
- **Fixed**: Bug fixes
- **Security**: Security vulnerability fixes

### Release Process
1. Update version in relevant files
2. Update CHANGELOG.md with release notes
3. Run `make release-prep` to validate
4. Create release with `make release`
5. Update documentation if needed

### Breaking Changes
Breaking changes should be clearly marked and include:
- Description of the change
- Migration guide for users
- Rationale for the change
- Timeline for deprecation (if applicable)