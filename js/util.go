package js

import (
	"errors"
	"math"
	"strconv"
)

var errNotFunction = errors.New("undefined is not a function")

func nan() float64 { return math.NaN() }

func itoa(i int) string { return strconv.Itoa(i) }
