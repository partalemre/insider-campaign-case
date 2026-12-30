package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PeopleCount is how many made-up customers the seed holds.
const PeopleCount = 5000

// The two event kinds and the two channels, as the database stores them.
const (
	CartAdd  = "cart_add"
	Purchase = "purchase"
	SMS      = "sms"
	Email    = "email"
)

// Person is one made-up customer. Nothing in it depends on the day of the
// installation: an event says how many days before that day it happened.
type Person struct {
	ID        int64
	FirstName string // "" means no name on record
	City      string
	BirthDate time.Time
	Gender    string
	Phone     string // "" means none
	Email     string
	// A channel that is missing here has no consent record at all.
	Consents map[string]string
	Events   []Event
	// How many days before the installation they became a member: before
	// their first event. 0 for a person a test made up without one.
	JoinedDaysAgo int
}

type Event struct {
	Kind    string
	DaysAgo int // at least 1: no event on the day of the installation, so none is in the future
	Minute  int // minute of that day in Istanbul
	// What was put in the cart or bought. For an order also what it cost,
	// in TL, and whether it was bought at a discount.
	Category   string
	Amount     int
	Discounted bool
}

// SeedVersion is the version of the seed this program loads. Version 2 added
// the joining day, two years of older orders, and a category, an amount and
// a discount to every event. The people and their events of the last 90
// days are those of version 1, untouched.
const SeedVersion = 2

// Categories are what the shop sells, with the usual price of a piece in TL.
var Categories = []struct {
	Name  string
	Price int
}{
	{"elbise", 1400}, {"üst giyim", 600}, {"alt giyim", 850}, {"dış giyim", 2600}, {"ayakkabı", 1900},
	{"çanta", 1500}, {"aksesuar", 350}, {"spor", 1100}, {"çocuk", 550},
}

// Each field of a person comes from the person's number and the field's own
// number, never from the fields before it. Adding a field later (a language,
// say) therefore changes nobody.
const (
	fGender = iota + 1
	fName
	fNameless
	fCity
	fBirth
	fNoPhone
	fNoEmail
	fSharedPhone
	fConsentSMS
	fConsentEmail
	fCartCount
	fPurchaseCount
	fCartDay      = 100 // +0, +1, +2
	fCartMinute   = 110
	fPurchaseDay  = 120
	fPurchaseTime = 130
	// Version 2 of the seed. New numbers only, so nothing above changes.
	fJoined       = 200
	fNewMember    = 201
	fShopper      = 202
	fOlderOrders  = 203
	fOlderCarts   = 204
	fFavourite    = 205 // +0, +1
	fThrift       = 207
	fOlderDay     = 300 // + the order's number, up to 28
	fOlderMinute  = 330
	fOlderCartDay = 360 // +0, +1, +2
	fCategory     = 400 // + the event's number, up to 40
	fPrice        = 450
	fDiscounted   = 500
)

// pick is a fixed mixing function (splitmix64): the same person and field
// give the same number on every machine.
func pick(id int64, field uint64) uint64 {
	x := uint64(id)*0x9E3779B97F4A7C15 + field*0xD1B54A32D192ED03
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return x
}

var (
	womenNames = []string{"Ece", "Zeynep", "Ayşe", "Elif", "Fatma", "Selin", "Defne", "İpek", "Gül", "Şule", "Nur Banu", "Özge", "Çağla", "Büşra", "Ilgın"}
	menNames   = []string{"Mert", "Ali", "Can", "Emre", "Burak", "Oğuz", "Ümit", "İsmail", "Çınar", "Şahin", "Muhammed Abdurrahman", "Kerem", "Yiğit", "Ömer", "Işık"}
	// A city appears as often as its weight.
	cities = []struct {
		name   string
		weight uint64
	}{
		{"İstanbul", 30}, {"Ankara", 12}, {"İzmir", 10}, {"Bursa", 6}, {"Antalya", 5}, {"Adana", 4},
		{"Konya", 4}, {"Gaziantep", 4}, {"Şanlıurfa", 3}, {"Kocaeli", 3}, {"Mersin", 3}, {"Diyarbakır", 3},
		{"Kayseri", 3}, {"Eskişehir", 2}, {"Samsun", 2}, {"Trabzon", 2}, {"Çanakkale", 2}, {"Muğla", 2},
	}
)

// People returns every customer of the seed. It is the same list on every
// call; the first ones are written by hand so that tests can name them.
func People() []Person {
	people := witnesses()
	for id := int64(len(people) + 1); id <= PeopleCount; id++ {
		people = append(people, generated(id))
	}
	for i := range people {
		history(&people[i])
	}
	return people
}

// history gives a person what version 2 of the seed added: the day they
// joined, their older orders and carts, and what every event was about.
// Most people bought little and a few bought a lot, as in a real shop.
// Every event it adds is older than 90 days, so whoever a rule about the
// last 90 days chose before is chosen now.
func history(p *Person) {
	id := p.ID
	p.Events = slices.Clone(p.Events) // some witnesses share one list
	oldest := 0
	for _, e := range p.Events {
		oldest = max(oldest, e.DaysAgo)
	}
	// The ten witnesses joined on one day and have no older history: tests
	// name them, and what they did is written out where they are made.
	witness := id <= 10
	switch {
	case witness:
		p.JoinedDaysAgo = 400
	case len(p.Events) == 0 && pick(id, fNewMember)%100 < 35:
		p.JoinedDaysAgo = 1 + int(pick(id, fJoined)%75) // a new member, who has done nothing yet
	default:
		earliest := max(95, oldest+1)
		p.JoinedDaysAgo = earliest + int(pick(id, fJoined)%uint64(1500-earliest+1))
	}
	if !witness && p.JoinedDaysAgo > 120 {
		orders := 0
		switch kind := pick(id, fShopper) % 100; {
		case kind < 30:
		case kind < 65:
			orders = 1 + int(pick(id, fOlderOrders)%2)
		case kind < 88:
			orders = 3 + int(pick(id, fOlderOrders)%4)
		case kind < 98:
			orders = 7 + int(pick(id, fOlderOrders)%8)
		default:
			orders = 15 + int(pick(id, fOlderOrders)%14)
		}
		// Between 91 days ago and two years ago, and after the day they joined.
		span := uint64(min(730, p.JoinedDaysAgo-1) - 90)
		for i := range uint64(orders) {
			p.Events = append(p.Events, Event{Kind: Purchase, DaysAgo: 91 + int(pick(id, fOlderDay+i)%span), Minute: int(pick(id, fOlderMinute+i) % (24 * 60))})
		}
		for i := range pick(id, fOlderCarts) % 4 {
			p.Events = append(p.Events, Event{Kind: CartAdd, DaysAgo: 91 + int(pick(id, fOlderCartDay+i)%span), Minute: int(pick(id, fOlderMinute+28+i) % (24 * 60))})
		}
	}
	// A person has two favourite categories, and a habit of buying at a discount.
	favourites := [2]uint64{pick(id, fFavourite) % uint64(len(Categories)), pick(id, fFavourite+1) % uint64(len(Categories))}
	thrift := []uint64{5, 20, 35, 60, 95}[pick(id, fThrift)%5]
	factors := []int{50, 65, 80, 90, 100, 100, 110, 125, 150, 200}
	for i := range p.Events {
		e, n := &p.Events[i], uint64(i)
		which := pick(id, fCategory+n)
		category := Categories[which/16%uint64(len(Categories))]
		if which%10 < 7 {
			category = Categories[favourites[which/16%2]]
		}
		e.Category = category.Name
		if e.Kind != Purchase {
			continue
		}
		e.Discounted = pick(id, fDiscounted+n)%100 < thrift
		amount := category.Price * factors[pick(id, fPrice+n)%10] / 100
		if e.Discounted {
			amount = amount * 3 / 4
		}
		e.Amount = (amount + 5) / 10 * 10
	}
}

func generated(id int64) Person {
	p := Person{ID: id, Consents: map[string]string{}}

	switch g := pick(id, fGender) % 100; {
	case g < 48:
		p.Gender = "female"
	case g < 96:
		p.Gender = "male"
	default:
		p.Gender = "unspecified"
	}
	names := womenNames
	if p.Gender == "male" || (p.Gender == "unspecified" && pick(id, fName)%2 == 0) {
		names = menNames
	}
	if pick(id, fNameless)%50 != 0 {
		p.FirstName = names[pick(id, fName)%uint64(len(names))]
	}

	var total uint64
	for _, c := range cities {
		total += c.weight
	}
	at := pick(id, fCity) % total
	for _, c := range cities {
		if at < c.weight {
			p.City = c.name
			break
		}
		at -= c.weight
	}

	// Born between 1956 and 2007.
	p.BirthDate = time.Date(1956, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(pick(id, fBirth)%(52*365)))

	if pick(id, fNoPhone)%33 != 0 {
		owner := id
		if pick(id, fSharedPhone)%60 == 0 {
			owner = id - 1 // shares the phone of the person before
		}
		p.Phone = fmt.Sprintf("+90555%07d", owner)
	}
	if pick(id, fNoEmail)%25 != 0 {
		p.Email = fmt.Sprintf("musteri%d@example.com", id)
	}

	for channel, field := range map[string]uint64{SMS: fConsentSMS, Email: fConsentEmail} {
		switch c := pick(id, field) % 100; {
		case c < 70:
			p.Consents[channel] = "granted"
		case c < 85:
			p.Consents[channel] = "refused"
		}
	}

	for i := uint64(0); i < pick(id, fCartCount)%4; i++ {
		p.Events = append(p.Events, Event{Kind: CartAdd, DaysAgo: 1 + int(pick(id, fCartDay+i)%90), Minute: int(pick(id, fCartMinute+i) % (24 * 60))})
	}
	for i := uint64(0); i < pick(id, fPurchaseCount)%3; i++ {
		p.Events = append(p.Events, Event{Kind: Purchase, DaysAgo: 1 + int(pick(id, fPurchaseDay+i)%90), Minute: int(pick(id, fPurchaseTime+i) % (24 * 60))})
	}
	return p
}

// witnesses are the people tests point at by number. The first six match the
// sample brief of the case: a cart in the last 30 days, no purchase in the
// last 30 days, in İstanbul.
func witnesses() []Person {
	born := time.Date(1990, 5, 17, 0, 0, 0, 0, time.UTC)
	both := map[string]string{SMS: "granted", Email: "granted"}
	cart := []Event{{Kind: CartAdd, DaysAgo: 3, Minute: 10 * 60}}
	return []Person{
		{ID: 1, FirstName: "Ece", City: "İstanbul", BirthDate: born, Gender: "female", Phone: "+905550000001", Email: "musteri1@example.com", Consents: both, Events: cart},
		// Refused SMS: gets the e-mail only.
		{ID: 2, FirstName: "Mert", City: "İstanbul", BirthDate: born, Gender: "male", Phone: "+905550000002", Email: "musteri2@example.com", Consents: map[string]string{SMS: "refused", Email: "granted"}, Events: cart},
		// No consent record on either channel: gets nothing.
		{ID: 3, FirstName: "Zeynep", City: "İstanbul", BirthDate: born, Gender: "female", Phone: "+905550000003", Email: "musteri3@example.com", Consents: map[string]string{}, Events: cart},
		// No name on record.
		{ID: 4, City: "İstanbul", BirthDate: born, Gender: "unspecified", Phone: "+905550000004", Email: "musteri4@example.com", Consents: both, Events: cart},
		// Two people who share one phone.
		{ID: 5, FirstName: "Ali", City: "İstanbul", BirthDate: born, Gender: "male", Phone: "+905550000005", Email: "musteri5@example.com", Consents: both, Events: cart},
		{ID: 6, FirstName: "Ayşe", City: "İstanbul", BirthDate: born, Gender: "female", Phone: "+905550000005", Email: "musteri6@example.com", Consents: both, Events: cart},
		// The edges of "the last 30 days": a cart exactly 30 days ago counts, one 31 days ago does not.
		{ID: 7, FirstName: "Selin", City: "İstanbul", BirthDate: born, Gender: "female", Phone: "+905550000007", Email: "musteri7@example.com", Consents: both, Events: []Event{{Kind: CartAdd, DaysAgo: 30, Minute: 1}}},
		{ID: 8, FirstName: "Emre", City: "İstanbul", BirthDate: born, Gender: "male", Phone: "+905550000008", Email: "musteri8@example.com", Consents: both, Events: []Event{{Kind: CartAdd, DaysAgo: 31, Minute: 23*60 + 59}}},
		// Bought after adding to the cart: does not match.
		{ID: 9, FirstName: "Deniz", City: "İstanbul", BirthDate: born, Gender: "unspecified", Phone: "+905550000009", Email: "musteri9@example.com", Consents: both, Events: []Event{{Kind: CartAdd, DaysAgo: 3, Minute: 600}, {Kind: Purchase, DaysAgo: 2, Minute: 600}}},
		// Another city: does not match.
		{ID: 10, FirstName: "Can", City: "Ankara", BirthDate: born, Gender: "male", Phone: "+905550000010", Email: "musteri10@example.com", Consents: both, Events: cart},
	}
}

// Seed loads the people on the first start, brings an older seed up to date
// on a later one, and otherwise does nothing. The day of the first start is
// stored, and every event is dated from it.
func Seed(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return SeedPeople(ctx, pool, now, People())
}

// SeedPeople is Seed with a chosen list of people. Tests use it with a few.
//
// An installation that has an older version of the seed is brought up to
// date: the customers get their joining day and the events are written
// again, all of them, dated from the day of the installation as before.
// Nothing else is touched: campaigns, texts and messages stay.
func SeedPeople(ctx context.Context, pool *pgxpool.Pool, now time.Time, people []Person) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", startLock); err != nil {
			return err
		}
		var version int
		var installed time.Time
		err := tx.QueryRow(ctx, "SELECT seed_version, installed_on FROM installation").Scan(&version, &installed)
		fresh := errors.Is(err, pgx.ErrNoRows)
		switch {
		case err != nil && !fresh:
			return err
		case !fresh && version >= SeedVersion:
			return nil
		case fresh:
			// Noon, so that the day is the same day in Istanbul whatever the zone of the value.
			installed = DayStart(now, 0).Add(12 * time.Hour)
			if _, err := tx.Exec(ctx, "INSERT INTO installation (installed_on, seed_version) VALUES ($1, $2)", installed.Format(time.DateOnly), SeedVersion); err != nil {
				return err
			}
		default:
			installed = time.Date(installed.Year(), installed.Month(), installed.Day(), 12, 0, 0, 0, Istanbul)
			if _, err := tx.Exec(ctx, "UPDATE installation SET seed_version = $1", SeedVersion); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM customer_events"); err != nil {
				return err
			}
		}
		day := func(daysAgo int) any {
			if daysAgo == 0 {
				return nil
			}
			return DayStart(installed, daysAgo).Format(time.DateOnly)
		}

		var customers, consents, events, joined [][]any
		for _, p := range people {
			customers = append(customers, []any{p.ID, orNull(p.FirstName), p.City, p.BirthDate, p.Gender, orNull(p.Phone), orNull(p.Email), day(p.JoinedDaysAgo)})
			joined = append(joined, []any{p.ID, day(p.JoinedDaysAgo)})
			for channel, status := range p.Consents {
				consents = append(consents, []any{p.ID, channel, status, DayStart(installed, 0).AddDate(0, 0, -100)})
			}
			for _, e := range p.Events {
				events = append(events, []any{p.ID, e.Kind, DayStart(installed, e.DaysAgo).Add(time.Duration(e.Minute) * time.Minute), e.Category, e.Amount, e.Discounted})
			}
		}
		type load struct {
			table   string
			columns []string
			rows    [][]any
		}
		loads := []load{
			{"customers", []string{"id", "first_name", "city", "birth_date", "gender", "phone", "email", "joined_on"}, customers},
			{"consents", []string{"customer_id", "channel", "status", "changed_at"}, consents},
		}
		if !fresh {
			// The customers are there already: only their joining day is new.
			if _, err := tx.Exec(ctx, "CREATE TEMPORARY TABLE joined (id bigint, joined_on date) ON COMMIT DROP"); err != nil {
				return err
			}
			loads = []load{{"joined", []string{"id", "joined_on"}, joined}}
		}
		loads = append(loads, load{"customer_events", []string{"customer_id", "kind", "occurred_at", "category", "amount", "discounted"}, events})
		for _, load := range loads {
			if _, err := tx.CopyFrom(ctx, pgx.Identifier{load.table}, load.columns, pgx.CopyFromRows(load.rows)); err != nil {
				return fmt.Errorf("seed %s: %w", load.table, err)
			}
		}
		if !fresh {
			_, err = tx.Exec(ctx, "UPDATE customers c SET joined_on = j.joined_on FROM joined j WHERE j.id = c.id")
			return err
		}
		return nil
	})
}

func orNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}
