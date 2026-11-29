package service

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

type UserRepository interface {
	UserByID(ctx context.Context, id string) (User, error)
}

const sessionLifetime = 8 * time.Hour

type session struct {
	userID    string
	expiresAt time.Time
}

type Sessions struct {
	repo   UserRepository
	mu     sync.Mutex
	active map[string]session
}

func NewSessions(repo UserRepository) *Sessions {
	return &Sessions{repo: repo, active: make(map[string]session)}
}

func (s *Sessions) Login(ctx context.Context, profileID, previousToken string) (User, string, error) {
	switch profileID {
	case "user_1", "user_2", "eng_1":
	default:
		return User{}, "", ErrNotFound
	}
	user, err := s.repo.UserByID(ctx, profileID)
	if err != nil {
		return User{}, "", err
	}

	token := rand.Text()
	now := time.Now()
	s.mu.Lock()
	for key, entry := range s.active {
		if !now.Before(entry.expiresAt) {
			delete(s.active, key)
		}
	}
	delete(s.active, previousToken)
	s.active[token] = session{userID: user.ID, expiresAt: now.Add(sessionLifetime)}
	s.mu.Unlock()
	return user, token, nil
}

func (s *Sessions) Resolve(ctx context.Context, token string) (User, error) {
	s.mu.Lock()
	entry, ok := s.active[token]
	if ok && !time.Now().Before(entry.expiresAt) {
		delete(s.active, token)
		ok = false
	}
	s.mu.Unlock()
	if !ok {
		return User{}, ErrUnauthorized
	}
	user, err := s.repo.UserByID(ctx, entry.userID)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrUnauthorized
	}
	return user, err
}
