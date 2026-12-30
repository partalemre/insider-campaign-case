package provider

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Fault is something that goes wrong with the next messages, as it is asked
// for with POST /faults.
type Fault struct {
	// Fault is one of the kinds below.
	Fault string `json:"fault"`
	// Times is how many messages it happens to; 1 when it is left out.
	Times int `json:"times"`
	// To limits it to the messages to one address. Several messages are on
	// their way at once, so without it the next one to arrive is hit.
	To string `json:"to"`
	// DelayMS is how late a late answer is; 2000 when it is left out.
	DelayMS int `json:"delay_ms"`

	over context.Context // the end of a fault of the panel (panel.go)
}

const (
	// The message is not taken: nothing is written to the ledger.
	fault500     = "500"
	fault503     = "503"
	fault429     = "429"      // Retry-After in seconds
	fault429Date = "429-date" // Retry-After as an HTTP date
	faultAddress = "invalid-address"
	// The message is taken and is in the ledger.
	faultLate = "late" // the answer comes late
	faultDrop = "drop" // the connection is closed with no answer
)

// ownFaults are the kinds that also happen by themselves. An address does
// not become invalid by itself.
var ownFaults = []string{fault500, fault503, fault429, fault429Date, faultLate, faultDrop}

const (
	lateMS     = 2000            // well under the five seconds the worker waits
	retryAfter = 2 * time.Second // what a 429 asks for

	// The faults of its own accord: one message in ownRarity starts a run of
	// at most ownLongest of the same kind, and at least ownRest messages go
	// well after it.
	ownRarity  = 200
	ownLongest = 3
	ownRest    = 50
)

// Faults decides what goes wrong with each message.
type Faults struct {
	mu    sync.Mutex
	asked []Fault
	own   *rand.Rand
	run   Fault // what is left of the current run of its own accord
	rest  int

	pressed Fault // what the panel switched on last, over or not
	release context.CancelFunc
}

// NewFaults returns the faults of a provider: those that are asked for and,
// unless own is nil, now and then one of its own accord.
func NewFaults(own *rand.Rand) *Faults {
	return &Faults{own: own}
}

// Ask lines up a fault behind those that were asked for before.
func (f *Faults) Ask(fault Fault) error {
	if fault.Times == 0 {
		fault.Times = 1
	}
	switch {
	case fault.Fault != faultAddress && !slices.Contains(ownFaults, fault.Fault):
		return errors.New("fault must be 500, 503, 429, 429-date, invalid-address, late or drop")
	case fault.Times < 1 || fault.Times > 10_000:
		return errors.New("times must be from 1 to 10000")
	case fault.DelayMS != 0 && fault.Fault != faultLate:
		return errors.New("delay_ms is for the fault late only")
	case fault.DelayMS < 0 || fault.DelayMS > 60_000:
		return errors.New("delay_ms must be from 1 to 60000")
	}
	if fault.Fault == faultLate && fault.DelayMS == 0 {
		fault.DelayMS = lateMS
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, fault)
	return nil
}

// next says what goes wrong with a message to this address. The zero Fault
// is nothing. What the panel switched on comes first and uses up nothing of
// what was asked for, which goes on when the panel's is over. What was asked
// for comes before what happens by itself.
func (f *Faults) next(to string) Fault {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pressed.left() > 0 {
		return f.pressed
	}
	for i, fault := range f.asked {
		if fault.To != "" && fault.To != to {
			continue
		}
		if f.asked[i].Times--; f.asked[i].Times == 0 {
			f.asked = slices.Delete(f.asked, i, i+1)
		}
		return fault
	}
	switch {
	case f.own == nil:
		return Fault{}
	case f.run.Times == 0 && f.rest > 0:
		f.rest--
		return Fault{}
	case f.run.Times == 0:
		if f.own.IntN(ownRarity) != 0 {
			return Fault{}
		}
		f.run = Fault{Fault: ownFaults[f.own.IntN(len(ownFaults))], Times: 1 + f.own.IntN(ownLongest), DelayMS: lateMS}
		f.rest = ownRest
	}
	f.run.Times--
	return f.run
}

// refuse answers the message when the fault is one that does not take it,
// and tells whether it did.
func (f Fault) refuse(w http.ResponseWriter) bool {
	switch f.Fault {
	case fault500:
		writeError(w, http.StatusInternalServerError, "something went wrong, the message was not taken")
	case fault503:
		writeError(w, http.StatusServiceUnavailable, "out of service for a moment, the message was not taken")
	case fault429:
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter/time.Second)))
		writeError(w, http.StatusTooManyRequests, "too many messages, this one was not taken")
	case fault429Date:
		w.Header().Set("Retry-After", time.Now().Add(retryAfter).UTC().Format(http.TimeFormat))
		writeError(w, http.StatusTooManyRequests, "too many messages, this one was not taken")
	case faultAddress:
		writeError(w, http.StatusBadRequest, errInvalidAddress.Error())
	default:
		return false
	}
	return true
}

// disturb does what goes wrong after the message was taken and before it is
// answered.
func (f Fault) disturb(r *http.Request) {
	switch f.Fault {
	case faultLate:
		select {
		case <-time.After(time.Duration(f.DelayMS) * time.Millisecond):
		case <-r.Context().Done(): // nobody waits for the answer any more
		}
	case faultDrop:
		// The server closes the connection and writes nothing.
		panic(http.ErrAbortHandler)
	}
}
