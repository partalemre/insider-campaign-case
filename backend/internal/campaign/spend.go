package campaign

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
	"campaign/internal/llm"
)

// Spend keeps what the requests to the model cost, a day at a time, and
// stops new requests when the day's limit is reached. It is in the database,
// so a restart does not empty it. The amounts are about right, from the
// tokens each answer reports and the list prices; they are no invoice.
type Spend struct {
	Pool *pgxpool.Pool
	// The most a day may cost, in dollars; 0 is no limit.
	LimitUSD float64
	Now      func() time.Time
}

// ErrSpent is the day's limit: nothing more is sent to the model today.
var ErrSpent = errors.New("the day's spending limit is reached")

// Before says whether one more request may be sent.
func (s Spend) Before(ctx context.Context) error {
	if s.LimitUSD <= 0 {
		return nil
	}
	var micro int64
	err := s.Pool.QueryRow(ctx, "SELECT micro_usd FROM spend WHERE day = $1", db.DayStart(s.Now(), 0)).Scan(&micro)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return err
	case float64(micro)/1e6 >= s.LimitUSD:
		return fmt.Errorf("%w: about $%.2f of $%.2f", ErrSpent, float64(micro)/1e6, s.LimitUSD)
	}
	return nil
}

// After adds what a request used to the day.
func (s Spend) After(ctx context.Context, used llm.Usage) {
	_, err := s.Pool.Exec(ctx, `INSERT INTO spend (day, micro_usd, requests, tokens_in, tokens_out) VALUES ($1, $2, 1, $3, $4)
		ON CONFLICT (day) DO UPDATE SET micro_usd = spend.micro_usd + EXCLUDED.micro_usd, requests = spend.requests + 1,
			tokens_in = spend.tokens_in + EXCLUDED.tokens_in, tokens_out = spend.tokens_out + EXCLUDED.tokens_out`,
		db.DayStart(s.Now(), 0), int64(used.USD*1e6), used.Input, used.Output)
	if err != nil {
		log.Printf("spend: what a request cost was not stored: %v", err)
	}
}
