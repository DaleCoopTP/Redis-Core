package server

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/codecrafters-io/redis-starter-go/internal/geo"
	"github.com/codecrafters-io/redis-starter-go/internal/resp"
	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

func parsePoint(longitudeText, latitudeText string) (geo.Point, error) {
	longitude, err := parseFloat(longitudeText)
	if err != nil {
		return geo.Point{}, err
	}
	latitude, err := parseFloat(latitudeText)
	if err != nil {
		return geo.Point{}, err
	}
	point := geo.Point{Longitude: longitude, Latitude: latitude}
	if !point.Valid() {
		return geo.Point{}, fmt.Errorf("invalid longitude,latitude pair %f,%f", longitude, latitude)
	}
	return point, nil
}

func metersPerUnit(unit string) (float64, error) {
	switch strings.ToLower(unit) {
	case "m":
		return 1, nil
	case "km":
		return 1000, nil
	case "mi":
		return 1609.34, nil
	case "ft":
		return 0.3048, nil
	default:
		return 0, errors.New("unsupported unit provided. please use M, KM, FT, MI")
	}
}

func (s *Server) geoAdd(_ *client, args []string) (resp.Value, error) {
	key, places := args[0], args[1:]
	if len(places)%3 != 0 {
		return nil, errSyntax
	}
	members := make([]store.Member, 0, len(places)/3)
	for place := range slices.Chunk(places, 3) {
		point, err := parsePoint(place[0], place[1])
		if err != nil {
			return nil, err
		}
		members = append(members, store.Member{Name: place[2], Score: point.Score()})
	}
	return s.addMembers(key, members)
}

func (s *Server) geoPos(_ *client, args []string) (resp.Value, error) {
	set, err := s.sortedSet(args[0])
	if err != nil {
		return nil, err
	}
	names := args[1:]
	reply := make(resp.Array, len(names))
	for i, name := range names {
		score, exists := set.Score(name)
		if !exists {
			reply[i] = resp.NullArray
			continue
		}
		point := geo.PointFromScore(score)
		reply[i] = resp.BulkStrings(formatCoordinate(point.Longitude), formatCoordinate(point.Latitude))
	}
	return reply, nil
}

func formatCoordinate(degrees float64) string {
	return strconv.FormatFloat(degrees, 'f', -1, 64)
}

func (s *Server) geoDist(_ *client, args []string) (resp.Value, error) {
	unit := "m"
	if len(args) == 4 {
		unit = args[3]
	}
	unitMeters, err := metersPerUnit(unit)
	if err != nil {
		return nil, err
	}
	set, err := s.sortedSet(args[0])
	if err != nil {
		return nil, err
	}
	firstScore, firstExists := set.Score(args[1])
	secondScore, secondExists := set.Score(args[2])
	if !firstExists || !secondExists {
		return resp.NullBulkString, nil
	}
	distance := geo.PointFromScore(firstScore).DistanceTo(geo.PointFromScore(secondScore))
	return resp.BulkString(strconv.FormatFloat(distance/unitMeters, 'f', 4, 64)), nil
}

func (s *Server) geoSearch(_ *client, args []string) (resp.Value, error) {
	if len(args) != 7 || !strings.EqualFold(args[1], "FROMLONLAT") || !strings.EqualFold(args[4], "BYRADIUS") {
		return nil, errSyntax
	}
	center, err := parsePoint(args[2], args[3])
	if err != nil {
		return nil, err
	}
	radius, err := parseFloat(args[5])
	if err != nil {
		return nil, errors.New("need numeric radius")
	}
	if radius < 0 {
		return nil, errors.New("radius cannot be negative")
	}
	unitMeters, err := metersPerUnit(args[6])
	if err != nil {
		return nil, err
	}
	set, err := s.sortedSet(args[0])
	if err != nil {
		return nil, err
	}
	reply := resp.Array{}
	for _, member := range set.Members() {
		if center.DistanceTo(geo.PointFromScore(member.Score)) <= radius*unitMeters {
			reply = append(reply, resp.BulkString(member.Name))
		}
	}
	return reply, nil
}
