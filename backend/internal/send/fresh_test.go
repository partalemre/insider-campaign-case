package send_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"campaign/internal/campaign"
)

// A provider that answers slowly keeps the four lanes of a worker busy, and
// the rest of the eight messages it took wait for a lane. A consent that is
// withdrawn while they wait must still count: a reviewer withdrew one 4.5
// seconds before the request left, and the message went. A message that
// waited longer than a moment is given back and looked at again.
func TestAMessageThatWaitedForALaneIsLookedAtAgainBeforeItLeaves(t *testing.T) {
	ctx := context.Background()
	pool, p := crowd(t, 8, 0), startProvider(t)
	// Every request is on its way for a second.
	watch(t, pool, p, func(int, http.ResponseWriter, *http.Request) bool {
		time.Sleep(time.Second)
		return false
	})
	w := worker(pool, p)
	w.Timeout, w.Hold, w.Fresh = 5*time.Second, 15*time.Second, 200*time.Millisecond

	var withdrawn []int64
	run(t, func() bool {
		if withdrawn == nil && len(p.Requests()) >= 4 {
			// Four are on their way. The other four say no now.
			withdrawn = one[[]int64](t, pool, "SELECT array_agg(customer_id) FROM messages WHERE NOT doubt")
			if len(withdrawn) != 4 {
				t.Fatalf("%d messages were not handed over yet, the test wants 4", len(withdrawn))
			}
			for _, customer := range withdrawn {
				if found, err := campaign.Withdraw(ctx, pool, customer, "sms", time.Now()); err != nil || !found {
					t.Fatal(found, err)
				}
			}
		}
		return withdrawn != nil && one[string](t, pool, "SELECT status FROM campaigns WHERE id = 1") == campaign.Done
	}, w)

	if got := one[int](t, pool, "SELECT count(*) FROM messages WHERE customer_id = ANY($1) AND status = 'consent_withdrawn' AND reason = 'refused'", withdrawn); got != 4 {
		t.Errorf("%d of the 4 who said no while their message waited for a lane were held back, want all: %v", got,
			one[[]string](t, pool, "SELECT array_agg(status ORDER BY customer_id) FROM messages WHERE customer_id = ANY($1)", withdrawn))
	}
	p.onceEach(4)
}
