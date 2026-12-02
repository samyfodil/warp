package hostos

import "golang.org/x/sys/windows"

func (realProc) TimeZoneInformation() (TimeZoneInformation, error) {
	var z windows.Timezoneinformation
	if _, err := windows.GetTimeZoneInformation(&z); err != nil {
		return TimeZoneInformation{}, err
	}
	date := func(t windows.Systemtime) SystemTime {
		return SystemTime{t.Year, t.Month, t.DayOfWeek, t.Day, t.Hour, t.Minute, t.Second, t.Milliseconds}
	}
	return TimeZoneInformation{
		Bias: z.Bias, StandardBias: z.StandardBias, DaylightBias: z.DaylightBias,
		StandardName: windows.UTF16ToString(z.StandardName[:]), DaylightName: windows.UTF16ToString(z.DaylightName[:]),
		StandardDate: date(z.StandardDate), DaylightDate: date(z.DaylightDate),
	}, nil
}
