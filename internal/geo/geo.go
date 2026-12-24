package geo

import "math"

const (
	minLongitude      = -180.0
	maxLongitude      = 180.0
	minLatitude       = -85.05112878
	maxLatitude       = 85.05112878
	cellsPerAxis      = 1 << 26
	earthRadiusMeters = 6372797.560856
)

type Point struct {
	Longitude float64
	Latitude  float64
}

func (p Point) Valid() bool {
	return p.Longitude >= minLongitude && p.Longitude <= maxLongitude &&
		p.Latitude >= minLatitude && p.Latitude <= maxLatitude
}

func (p Point) Score() float64 {
	column := cellIndex(p.Longitude, minLongitude, maxLongitude)
	row := cellIndex(p.Latitude, minLatitude, maxLatitude)
	return float64(spreadBits(row) | spreadBits(column)<<1)
}

func (p Point) DistanceTo(other Point) float64 {
	latitude, otherLatitude := radians(p.Latitude), radians(other.Latitude)
	latitudeSine := math.Sin((otherLatitude - latitude) / 2)
	longitudeSine := math.Sin((radians(other.Longitude) - radians(p.Longitude)) / 2)
	haversine := latitudeSine*latitudeSine + math.Cos(latitude)*math.Cos(otherLatitude)*longitudeSine*longitudeSine
	return 2 * earthRadiusMeters * math.Asin(math.Sqrt(min(haversine, 1)))
}

func PointFromScore(score float64) Point {
	bits := uint64(score)
	return Point{
		Longitude: cellCenter(gatherBits(bits>>1), minLongitude, maxLongitude),
		Latitude:  cellCenter(gatherBits(bits), minLatitude, maxLatitude),
	}
}

func radians(degrees float64) float64 {
	return degrees * (math.Pi / 180)
}

func cellIndex(value, lowest, highest float64) uint32 {
	return uint32((value - lowest) / (highest - lowest) * cellsPerAxis)
}

func cellCenter(index uint32, lowest, highest float64) float64 {
	scale := highest - lowest
	start := lowest + float64(float64(index)/cellsPerAxis*scale)
	end := lowest + float64((float64(index)+1)/cellsPerAxis*scale)
	return max(lowest, min(highest, (start+end)/2))
}

func spreadBits(value uint32) uint64 {
	bits := uint64(value)
	bits = (bits | bits<<16) & 0x0000FFFF0000FFFF
	bits = (bits | bits<<8) & 0x00FF00FF00FF00FF
	bits = (bits | bits<<4) & 0x0F0F0F0F0F0F0F0F
	bits = (bits | bits<<2) & 0x3333333333333333
	return (bits | bits<<1) & 0x5555555555555555
}

func gatherBits(bits uint64) uint32 {
	bits &= 0x5555555555555555
	bits = (bits | bits>>1) & 0x3333333333333333
	bits = (bits | bits>>2) & 0x0F0F0F0F0F0F0F0F
	bits = (bits | bits>>4) & 0x00FF00FF00FF00FF
	bits = (bits | bits>>8) & 0x0000FFFF0000FFFF
	return uint32(bits | bits>>16)
}
