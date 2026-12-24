package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"slices"
	"strings"
)

const defaultUsername = "default"

type user struct {
	noPassword     bool
	passwordHashes []string
}

func newUser(password string) user {
	if password == "" {
		return user{noPassword: true}
	}
	return user{passwordHashes: []string{hashPassword(password)}}
}

func hashPassword(password string) string {
	sum := sha256.Sum256([]byte(password))
	return hex.EncodeToString(sum[:])
}

func (u user) requiresPassword() bool {
	return !u.noPassword
}

func (u user) accepts(password string) bool {
	if u.noPassword {
		return true
	}
	hash := []byte(hashPassword(password))
	return slices.ContainsFunc(u.passwordHashes, func(known string) bool {
		return subtle.ConstantTimeCompare([]byte(known), hash) == 1
	})
}

func (u user) flags() []string {
	if u.noPassword {
		return []string{"on", "nopass"}
	}
	return []string{"on"}
}

func (u user) withRule(rule string) (updated user, ok bool) {
	password, isPassword := strings.CutPrefix(rule, ">")
	switch {
	case isPassword:
		hash := hashPassword(password)
		u.noPassword = false
		if !slices.Contains(u.passwordHashes, hash) {
			u.passwordHashes = append(slices.Clone(u.passwordHashes), hash)
		}
		return u, true
	case rule == "nopass":
		return user{noPassword: true}, true
	case rule == "resetpass":
		return user{}, true
	default:
		return u, false
	}
}
