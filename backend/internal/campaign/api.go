package campaign

import "time"

// The types in this file are what the API sends and receives. The frontend
// has the same types written by hand in TypeScript; contract/api.json is one
// example that tests on both sides compare themselves with, so the two
// cannot drift apart unnoticed.

// The states of a campaign, in the order it goes through them.
const (
	Understanding = "understanding" // the plan is being made
	Asking        = "asking"        // a question waits for the marketer
	Writing       = "writing"       // the texts are being written
	Ready         = "ready"         // waits for approval
	Sending       = "sending"
	Done          = "done"
	Failed        = "failed" // could not be prepared; Error says why
)

var Statuses = []string{Understanding, Asking, Writing, Ready, Sending, Done, Failed}

// View is everything the screen shows about one campaign. The same view is
// the answer of GET /api/campaigns/{id} and the data of every SSE event.
type View struct {
	ID        int64     `json:"id"`
	Brief     string    `json:"brief"`
	Status    string    `json:"status"`
	Version   int       `json:"version"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
	// The model that made the plan; "" until there is a plan.
	WrittenBy string `json:"written_by"`
	// The brief in pieces. Before there is a plan it is one piece.
	Parts     []Part     `json:"parts"`
	Rules     []RuleView `json:"rules"`
	Questions []string   `json:"questions"`
	// Null while a question is open: the audience is not known yet.
	Audience *Audience  `json:"audience"`
	Texts    []TextView `json:"texts"`
	// Null before the approval.
	Sending *Progress `json:"sending"`
}

type RuleView struct {
	// "audience" decides who gets the message, "message" shapes the text.
	Scope   string `json:"scope"`
	Reading string `json:"reading"`
}

type Audience struct {
	// People the rules match, whatever their consent.
	Matching int `json:"matching"`
	// Of those, the people who will get a message on each channel: they
	// have consented to it and have an address for it.
	SMS   int `json:"sms"`
	Email int `json:"email"`
}

type TextView struct {
	ID        int64  `json:"id"`
	Channel   string `json:"channel"`
	Language  string `json:"language"`
	Variant   string `json:"variant"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
	Status    string `json:"status"` // "writing" or "ready"
	WrittenBy string `json:"written_by"`
}

type Progress struct {
	SMS   Counts `json:"sms"`
	Email Counts `json:"email"`
}

// Counts has one number for each state a message can be in. Total is their
// sum: every message is in exactly one state.
type Counts struct {
	Queued           int `json:"queued"`
	Retrying         int `json:"retrying"`
	Unknown          int `json:"unknown"`
	Sent             int `json:"sent"`
	Failed           int `json:"failed"`
	ConsentWithdrawn int `json:"consent_withdrawn"`
	Total            int `json:"total"`
}

// Summary is one line of the list of earlier campaigns.
type Summary struct {
	ID        int64     `json:"id"`
	Brief     string    `json:"brief"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// Approval is what the marketer approves: the version they saw and the
// numbers they saw. If any of them is no longer true, nothing is sent.
type Approval struct {
	Version int `json:"version"`
	SMS     int `json:"sms"`
	Email   int `json:"email"`
}

// AppInfo is what the screen needs before any campaign exists.
type AppInfo struct {
	// The model the texts are written by.
	Writer string `json:"writer"`
}

// Failure is the body of every answer that is not a success.
type Failure struct {
	Error string `json:"error"` // in Turkish, for the marketer
}
