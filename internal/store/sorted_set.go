package store

import (
	"cmp"
	"slices"
)

type Member struct {
	Name  string
	Score float64
}

func (m Member) compare(other Member) int {
	return cmp.Or(cmp.Compare(m.Score, other.Score), cmp.Compare(m.Name, other.Name))
}

type SortedSet struct {
	scores  map[string]float64
	ordered []Member
}

func NewSortedSet(members ...Member) *SortedSet {
	set := &SortedSet{scores: make(map[string]float64, len(members))}
	for _, member := range members {
		set.scores[member.Name] = member.Score
	}
	for name, score := range set.scores {
		set.ordered = append(set.ordered, Member{Name: name, Score: score})
	}
	slices.SortFunc(set.ordered, Member.compare)
	return set
}

func (*SortedSet) TypeName() string { return "zset" }

func (s *SortedSet) Len() int {
	return len(s.ordered)
}

func (s *SortedSet) Members() []Member {
	return s.ordered
}

func (s *SortedSet) Score(name string) (float64, bool) {
	score, exists := s.scores[name]
	return score, exists
}

func (s *SortedSet) Rank(name string) (int, bool) {
	score, exists := s.scores[name]
	if !exists {
		return 0, false
	}
	return slices.BinarySearchFunc(s.ordered, Member{Name: name, Score: score}, Member.compare)
}

func (s *SortedSet) Add(member Member) (added, changed bool) {
	current, exists := s.scores[member.Name]
	if exists && current == member.Score {
		return false, false
	}
	s.Remove(member.Name)
	index, _ := slices.BinarySearchFunc(s.ordered, member, Member.compare)
	s.ordered = slices.Insert(s.ordered, index, member)
	s.scores[member.Name] = member.Score
	return !exists, true
}

func (s *SortedSet) Remove(name string) bool {
	index, exists := s.Rank(name)
	if !exists {
		return false
	}
	s.ordered = slices.Delete(s.ordered, index, index+1)
	delete(s.scores, name)
	return true
}
