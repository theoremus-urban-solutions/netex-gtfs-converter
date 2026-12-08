package model

import (
	"encoding/xml"
	"strings"
)

// Ref is a NeTEx reference, read from its ref attribute or, when it has none, from its text.
type Ref string

// UnmarshalXML reads the ref attribute, falling back to the element text.
func (r *Ref) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	for _, a := range start.Attr {
		if a.Name.Local == "ref" {
			*r = Ref(a.Value)
			return d.Skip()
		}
	}
	var text string
	if err := d.DecodeElement(&text, &start); err != nil {
		return err
	}
	*r = Ref(strings.TrimSpace(text))
	return nil
}

// String returns the referenced id.
func (r Ref) String() string { return string(r) }

// UnmarshalXML reads the stop points of a pointsInSequence into the untyped list the producers walk.
func (p *PointsInSequence) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var raw struct {
		StopPoints []StopPointInJourneyPattern `xml:"StopPointInJourneyPattern"`
	}
	if err := d.DecodeElement(&raw, &start); err != nil {
		return err
	}
	p.XMLName = start.Name
	p.PointInJourneyPatternOrStopPointInJourneyPatternOrTimingPointInJourneyPattern = make([]interface{}, 0, len(raw.StopPoints))
	for i := range raw.StopPoints {
		p.PointInJourneyPatternOrStopPointInJourneyPatternOrTimingPointInJourneyPattern = append(
			p.PointInJourneyPatternOrStopPointInJourneyPatternOrTimingPointInJourneyPattern, &raw.StopPoints[i])
	}
	return nil
}

// StopPoints returns the stop points of a journey pattern in file order.
func (p *PointsInSequence) StopPoints() []*StopPointInJourneyPattern {
	if p == nil {
		return nil
	}
	out := make([]*StopPointInJourneyPattern, 0, len(p.PointInJourneyPatternOrStopPointInJourneyPatternOrTimingPointInJourneyPattern))
	for _, v := range p.PointInJourneyPatternOrStopPointInJourneyPatternOrTimingPointInJourneyPattern {
		if sp, ok := v.(*StopPointInJourneyPattern); ok && sp != nil {
			out = append(out, sp)
		}
	}
	return out
}

// UnmarshalXML takes boarding and alighting as allowed unless the file says otherwise, and reads order from the attribute too.
func (s *StopPointInJourneyPattern) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	type plain StopPointInJourneyPattern
	p := plain{ForAlighting: true, ForBoarding: true}
	if err := d.DecodeElement(&p, &start); err != nil {
		return err
	}
	if p.Order == 0 {
		p.Order = p.OrderAttr
	}
	*s = StopPointInJourneyPattern(p)
	return nil
}

// UnmarshalXML also reads EPIP's ServiceJourneyPatternRef as the journey pattern reference.
func (sj *ServiceJourney) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	type plain ServiceJourney
	var p plain
	if err := d.DecodeElement(&p, &start); err != nil {
		return err
	}
	if p.JourneyPatternRef.Ref == "" && p.PatternRef != "" {
		p.JourneyPatternRef.Ref = string(p.PatternRef)
	}
	*sj = ServiceJourney(p)
	return nil
}

// UnmarshalXML also reads StopPointInJourneyPatternRef as the point reference.
func (t *TimetabledPassingTime) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	type plain TimetabledPassingTime
	var p plain
	if err := d.DecodeElement(&p, &start); err != nil {
		return err
	}
	if p.PointInJourneyPatternRef == "" {
		p.PointInJourneyPatternRef = p.StopPointInJourneyPatternRef
	}
	*t = TimetabledPassingTime(p)
	return nil
}

// UnmarshalXML takes the line from RouteView when the pattern has one.
func (jp *JourneyPattern) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	type plain JourneyPattern
	var p plain
	if err := d.DecodeElement(&p, &start); err != nil {
		return err
	}
	if p.RouteView != nil {
		p.LineRef = p.RouteView.LineRef
	}
	*jp = JourneyPattern(p)
	return nil
}

// UnmarshalXML reads the lowercase quays list EPIP writes.
func (sp *StopPlace) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	type plain StopPlace
	var p plain
	if err := d.DecodeElement(&p, &start); err != nil {
		return err
	}
	if p.Quays == nil {
		p.Quays = p.QuaysList
	}
	p.QuaysList = nil
	*sp = StopPlace(p)
	return nil
}

// UnmarshalXML reads the lowercase properties list EPIP writes.
func (dt *DayType) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	type plain DayType
	var p plain
	if err := d.DecodeElement(&p, &start); err != nil {
		return err
	}
	if p.Properties == nil {
		p.Properties = p.PropertiesList
	}
	p.PropertiesList = nil
	*dt = DayType(p)
	return nil
}

// UnmarshalXML takes an assignment as available unless the file says otherwise, as NeTEx does.
func (a *DayTypeAssignment) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	type plain DayTypeAssignment
	p := plain{IsAvailable: true}
	if err := d.DecodeElement(&p, &start); err != nil {
		return err
	}
	if p.IsAvailableList != nil {
		p.IsAvailable = *p.IsAvailableList
	}
	*a = DayTypeAssignment(p)
	return nil
}

// Weekdays returns the days of week a day type names, such as "Monday Tuesday", in lowercase.
func (dt *DayType) Weekdays() []string {
	if dt == nil || dt.Properties == nil {
		return nil
	}
	var out []string
	for _, p := range dt.Properties.PropertyOfDay {
		for _, f := range strings.Fields(p.DaysOfWeek) {
			out = append(out, strings.ToLower(f))
		}
	}
	return out
}
