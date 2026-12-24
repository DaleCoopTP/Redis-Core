package geo

import (
	"math"
	"testing"
)

var (
	paris  = Point{Longitude: 2.2944692, Latitude: 48.8584625}
	london = Point{Longitude: -0.0884948, Latitude: 51.506479}
)

func TestScoreMatchesRedis(t *testing.T) {
	if got := paris.Score(); got != 3663832614298053 {
		t.Errorf("got %.0f", got)
	}
}

func TestScoreRoundTrip(t *testing.T) {
	for _, point := range []Point{paris, london, {-180, minLatitude}, {0, 0}, {179.9, 85}} {
		decoded := PointFromScore(point.Score())
		if math.Abs(decoded.Longitude-point.Longitude) > 1e-5 || math.Abs(decoded.Latitude-point.Latitude) > 1e-5 {
			t.Errorf("%v decoded as %v", point, decoded)
		}
	}
}

func TestDistance(t *testing.T) {
	if got := paris.DistanceTo(london); math.Abs(got-339500) > 1000 {
		t.Errorf("got %f meters between Paris and London", got)
	}
	if got := paris.DistanceTo(paris); got > 1e-6 {
		t.Errorf("got %f meters to the same point", got)
	}
}

func TestValid(t *testing.T) {
	for _, point := range []Point{{181, 0}, {0, 86}, {math.NaN(), 0}} {
		if point.Valid() {
			t.Errorf("%v must be invalid", point)
		}
	}
}
