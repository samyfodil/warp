package runtime

// Date conformance: construction forms, the get/set method families, formatting, parsing,
// NaN/Invalid-Date handling, and brand checks. runClass drives parse->compile->run.
//
// Every row here must hold in ANY host time zone: a row that reads a local field either builds the date
// from LOCAL components or relates the two sides through getTimezoneOffset; it never asserts a bare
// equality between a UTC instant and a local reading.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestDate(t *testing.T) {
	cases := []struct{ name, src string }{
		// Construction.
		{"epoch number", `new Date(0).getTime()===0`},
		{"from millis", `new Date(1000).getTime()===1000`},
		{"components", `new Date(Date.UTC(2021,6,5,12,30,15,500)).getTime()===1625488215500`},
		{"two-digit year maps to 1900s", `new Date(99,0,1).getFullYear()===1999 && new Date(0,0,1).getFullYear()===1900`},
		{"copy from date", `var a=new Date(123); new Date(a).getTime()===123`},
		{"invalid string", `isNaN(new Date('not a date').getTime())`},
		{"call returns string", `typeof Date()==='string'`},
		{"brand", `Object.prototype.toString.call(new Date(0))==='[object Date]' && new Date(0) instanceof Date`},

		// Getters (UTC).
		{"getUTC components", `var d=new Date(Date.UTC(2021,6,5,12,30,15,500)); d.getUTCFullYear()===2021 && d.getUTCMonth()===6 && d.getUTCDate()===5 && d.getUTCHours()===12 && d.getUTCMinutes()===30 && d.getUTCSeconds()===15 && d.getUTCMilliseconds()===500`},
		{"getUTCDay", `new Date(Date.UTC(2021,6,5)).getUTCDay()===1`}, // 2021-07-05 is a Monday
		// The local getters read LocalTime(t) = t + LocalTZA(t); getTimezoneOffset is the same shift with the
		// opposite sign, in minutes. Reassembling the local fields therefore lands exactly that far from the
		// instant, in every zone.
		{"local fields differ from UTC by exactly getTimezoneOffset", `var d=new Date(Date.UTC(2021,6,5,12));
			Date.UTC(d.getFullYear(),d.getMonth(),d.getDate(),d.getHours(),d.getMinutes(),d.getSeconds(),d.getMilliseconds())
				- d.getTime() === -d.getTimezoneOffset()*60000`},
		{"getTime on invalid is NaN", `isNaN(new Date(NaN).getUTCHours())`},

		// Setters.
		// setFullYear writes the LOCAL year, so it is getFullYear that must read it back.
		{"setFullYear", `var d=new Date(0); d.setFullYear(2000); d.getFullYear()===2000`},
		{"setUTCFullYear", `var d=new Date(0); d.setUTCFullYear(2000); d.getUTCFullYear()===2000`},
		{"setMonth rollover", `var d=new Date(Date.UTC(2021,0,1)); d.setUTCMonth(13); d.getUTCFullYear()===2022 && d.getUTCMonth()===1`},
		{"setHours cascade", `var d=new Date(0); d.setUTCHours(1,2,3,4); d.getUTCHours()===1 && d.getUTCMinutes()===2 && d.getUTCSeconds()===3 && d.getUTCMilliseconds()===4`},
		{"setTime", `var d=new Date(0); d.setTime(5000)===5000 && d.getTime()===5000`},
		{"setMilliseconds rollback", `var d=new Date(Date.UTC(2016,6,6,14,6,0,0)); d.setUTCMilliseconds(-1); d.getUTCMinutes()===5 && d.getUTCSeconds()===59 && d.getUTCMilliseconds()===999`},
		{"set on invalid stays NaN", `var d=new Date(NaN); isNaN(d.setUTCHours(5)) && isNaN(d.getTime())`},

		// Statics.
		{"now is finite", `var n=Date.now(); typeof n==='number' && isFinite(n)`},
		{"UTC no arg is NaN", `isNaN(Date.UTC())`},
		{"parse ISO", `Date.parse('2021-07-05T12:30:15.500Z')===1625488215500`},
		{"parse date-only is UTC", `Date.parse('1970-01-02')===86400000`},
		{"parse with offset", `Date.parse('1970-01-01T05:00:00+05:00')===0`},
		// The Date Time String Format defines DD as "01 to 31" in terms of MakeDay, which rolls over, so
		// 2021-02-30 is a WELL-FORMED string naming 2021-03-02, not a NaN.
		{"parse rolls an over-long day over", `Date.parse('2021-02-30')===Date.parse('2021-03-02')`},
		{"parse out-of-range month is NaN", `isNaN(Date.parse('2021-13-01')) && isNaN(Date.parse('2021-01-32'))`},
		{"parse garbage NaN", `isNaN(Date.parse('hello'))`},

		// Formatting.
		{"toISOString", `new Date(0).toISOString()==='1970-01-01T00:00:00.000Z'`},
		{"toISOString invalid throws", `var t=false; try{new Date(NaN).toISOString()}catch(e){t=e instanceof RangeError} t`},
		{"toUTCString", `new Date(0).toUTCString()==='Thu, 01 Jan 1970 00:00:00 GMT'`},
		// toDateString prints the LOCAL date, so the date has to be built from local components; from
		// Date.UTC(2021,6,5) it reads "Sun Jul 04 2021" anywhere west of Greenwich.
		{"toDateString", `new Date(2021,6,5).toDateString()==='Mon Jul 05 2021'`},
		{"toString invalid", `new Date(NaN).toString()==='Invalid Date'`},
		{"toJSON invalid is null", `new Date(NaN).toJSON()===null`},
		{"toJSON valid", `new Date(0).toJSON()==='1970-01-01T00:00:00.000Z'`},
		{"toGMTString aliases toUTCString", `new Date(0).toGMTString()===new Date(0).toUTCString()`},

		// @@toPrimitive.
		{"toPrimitive default is string", `typeof (new Date(0)+'')==='string' && (new Date(0)+'').length>10`},
		{"toPrimitive number", `(new Date(5)*1)===5`},

		// Brand checks.
		{"getTime not generic", `var t=false; try{Date.prototype.getTime.call({})}catch(e){t=e instanceof TypeError} t`},
		{"getTime on Number throws", `var t=false; try{Date.prototype.getTime.call(new Number(5))}catch(e){t=e instanceof TypeError} t`},

		// Identity.
		{"ctor length", `Date.length===7 && Date.prototype.getUTCHours.length===0 && Date.prototype.setHours.length===4`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runClass(t, c.src); got != value.True {
				t.Errorf("%s: %q => %v, want true", c.name, c.src, got)
			}
		})
	}
}
