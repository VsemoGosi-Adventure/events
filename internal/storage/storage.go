package storage

import (
	"context"
	"github.com/VsemoGosi-Adventure/events/internal/repo/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (s *Storage) InTransaction(ctx context.Context, run func(*db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := run(s.Queries.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type Storage struct {
	pool             *pgxpool.Pool
	Queries          *db.Queries
	notifyNewTimepad bool
}

func (s *Storage) EnableNewTimepadNotifications() {
	s.notifyNewTimepad = true
}

func NewStorage(pool *pgxpool.Pool) *Storage {
	return &Storage{
		pool:    pool,
		Queries: db.New(pool),
	}
}

func (s *Storage) Close() error {
	if s.pool != nil {
		s.pool.Close()
	}
	return nil
}
