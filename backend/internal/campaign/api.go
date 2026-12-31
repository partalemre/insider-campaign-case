package campaign

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// The types in this file are what the API sends and receives. The frontend
// has the same types written by hand in TypeScript; contract/api.json is one
// example that tests on both sides compare themselves with, so the two
// cannot drift apart unnoticed.

// The states of a campaign, in the order it goes through them.
const (
	Understanding = "understanding" // the plan is being made
	Asking        = "asking"        // a question waits for the marketer
	Chosen        = "chosen"        // the audience is known; the texts wait to be asked for
	Writing       = "writing"       // the texts are being written
	Ready         = "ready"         // waits for approval
	Scheduled     = "scheduled"     // approved; waits for its hour (SendAt)
	Sending       = "sending"
	Done          = "done"
	Failed        = "failed" // could not be prepared; Error says why
)

var Statuses = []string{Understanding, Asking, Chosen, Writing, Ready, Scheduled, Sending, Done, Failed}

// View is everything the screen shows about one campaign. The same view is
// the answer of GET /api/campaigns/{id} and the data of every SSE event.
type View struct {
	ID      int64  `json:"id"`
	Brief   string `json:"brief"`
	Status  string `json:"status"`
	Version int    `json:"version"`
	// Goes up with every change to the campaign and its texts. Of two views
	// the one with the higher number is the newer: the screen never puts an
	// older view over a newer one, from wherever they arrive. (Version says
	// what the marketer decided on; it does not change while a text grows.)
	Rev       int64     `json:"rev"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
	// The model that made the plan; "" until there is a plan.
	WrittenBy string `json:"written_by"`
	// The brief in pieces. Before there is a plan it is one piece.
	Parts     []Part     `json:"parts"`
	Rules     []RuleView `json:"rules"`
	Questions []Question `json:"questions"`
	// Words of the brief that no rule uses, and why.
	Unused []Unused `json:"unused"`
	// What the marketer has answered, chosen or accepted so far, in order.
	Answers []Answer `json:"answers"`
	// Null while a question about who is open: the audience is not known yet.
	Audience *Audience  `json:"audience"`
	Texts    []TextView `json:"texts"`
	// The people the messages are for, written down when the texts were
	// ready. Null until then.
	List *Recipients `json:"list"`
	// Null before the approval.
	Sending *Progress `json:"sending"`
	// What the words of each text that is ready rest on (revise.go).
	Notes []Note `json:"notes"`
	// The second text of each channel; null for a campaign with one.
	Second *Second `json:"second"`
	// When the sending starts, while the campaign waits for its hour
	// (Scheduled); null otherwise.
	SendAt *time.Time `json:"send_at"`
	// A moment the brief itself speaks of ("yarın sabah"), while the campaign
	// waits for approval: the approval proposes it, the marketer chooses.
	// Null when the brief names none.
	Suggested *Suggested `json:"suggested"`
}

// Suggested is a moment for the sending that code read in the brief.
type Suggested struct {
	// As Approval.At is written: "2006-01-02T15:04" on Istanbul's clock. ""
	// when the moment has passed or is too far away to propose: the approval
	// still asks when, and proposes nothing.
	At string `json:"at"`
	// The words of the brief it was read from.
	Phrase string `json:"phrase"`
}

// AtLayout is how a moment for the sending is written, on Istanbul's clock:
// what an <input type="datetime-local"> gives.
const AtLayout = "2006-01-02T15:04"

// Recipients is the frozen list of recipients: what the marketer reads on
// the approval step and approves. Nobody who is not on it gets a message.
type Recipients struct {
	// When it was written down. A list older than ListAge is not approved.
	At time.Time `json:"at"`
	// How many people are on it for each channel.
	SMS   int `json:"sms"`
	Email int `json:"email"`
	// Of them, the people another campaign already sent the same message to
	// (decision 40), and when the last of those messages was written; zeros
	// and null when there are none, and after the approval.
	Repeat   Channels   `json:"repeat"`
	RepeatAt *time.Time `json:"repeat_at"`
	// The people of the list who did not have the same message before: who
	// gets one when the marketer chooses not to send it twice.
	Fresh Channels `json:"fresh"`
	// What the marketer chose about them at the approval: "", "skip" or "send".
	Choice string `json:"choice"`
	// After the approval: the people of the list who got no message after
	// all, by channel and reason; empty when everybody got theirs.
	Dropped []Drop `json:"dropped"`
}

// Drop is how many people of the list got no message on a channel for one
// reason: one of ChannelText.Blocked, "left" (they no longer fit the rules)
// or "repeat" (they had the same message before and the marketer chose not
// to send it again).
type Drop struct {
	Channel string `json:"channel"`
	Why     string `json:"why"`
	N       int    `json:"n"`
}

type RuleView struct {
	// "audience" decides who gets the message, "offer" is what the message
	// promises, "message" shapes the text.
	Scope   string `json:"scope"`
	Reading string `json:"reading"`
	// What the rule looks at in a customer's record: "everyone", "cart",
	// "order", "city", "gender", "age", "birthday", "spend", "top_orders",
	// "top_spend" or "joined"; "" for a rule that shapes the text. The screen writes that fact of a person beside the rule.
	About string `json:"about"`
	// What a rule counts, as a sentence about one person begins with it: the
	// period ("Son 30 günde"), and the categories and the price when the
	// rule has them; "" for a rule that counts nothing.
	Span string `json:"span"`
	// What the model chose because the brief did not say, and up to three
	// things the marketer may choose instead. "" and none when the brief said it.
	Assumed      string   `json:"assumed"`
	Alternatives []string `json:"alternatives"`
	// The marketer's answer the rule came from, when no word of the brief says it.
	Answer string `json:"answer"`
	// "Everyone", or a promise, that neither the brief nor an answer says.
	// The texts are not written until the marketer accepts it.
	Unconfirmed bool `json:"unconfirmed"`
}

// Said is what the marketer does on the audience step besides going on: one
// of Question, Rule and Answer names what it is about, counted from 1.
type Said struct {
	// The version of the campaign on their screen. If it is another by now,
	// nothing changes.
	Version int `json:"version"`
	// Answers this question, with Text.
	Question int `json:"question"`
	// Chooses the alternative Text of this rule's assumption; with an empty
	// Text, accepts the rule as the model proposed it.
	Rule int `json:"rule"`
	// Changes this earlier answer to Text; with an empty Text, takes it back.
	Answer int `json:"answer"`
	// Goes on without these unused words, which code found by itself and
	// which wait for the marketer's word (Unused.Unconfirmed).
	Unused int    `json:"unused"`
	Text   string `json:"text"`
}

type Audience struct {
	// Every customer on record, before any rule.
	Total int `json:"total"`
	// The people left after each audience rule, in the order of the rules.
	Steps []Step `json:"steps"`
	// People the rules match, whatever their consent: the last step.
	Matching int `json:"matching"`
	// The matching people by what they may be sent. The four add up to Matching.
	Groups Groups `json:"groups"`
	// Of the matching people, those who will get a message on each channel:
	// they have consented to it and have an address for it.
	SMS   int `json:"sms"`
	Email int `json:"email"`
	// Of the matching people who said yes to a channel, those who get no
	// message of their own on it because they share the number or the
	// address: somebody else there said no, or somebody else in the
	// audience gets the one message that goes to it.
	Shared Channels `json:"shared"`
}

// Channels is a number for each channel.
type Channels struct {
	SMS   int `json:"sms"`
	Email int `json:"email"`
}

// Step is how many people are left after one rule and the rules before it.
type Step struct {
	Rule int `json:"rule"` // the rule's number, counted from 1
	Left int `json:"left"`
}

// Groups splits people by the channels they may be sent a message on.
type Groups struct {
	Both      int `json:"both"`
	SMSOnly   int `json:"sms_only"`
	EmailOnly int `json:"email_only"`
	Neither   int `json:"neither"`
}

// People is the customers the screen draws as dots.
type People struct {
	// Every customer on record.
	Total int `json:"total"`
	// How many customers one dot stands for: 1 unless there are more than MaxDots.
	PerDot int      `json:"per_dot"`
	People []Person `json:"people"`
}

// Person is one customer as the screen may see them. There is no phone
// number and no e-mail address here, on purpose: they never reach a browser.
type Person struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"` // "" means no name on record
	City      string `json:"city"`
	Age       int    `json:"age"`
	Gender    string `json:"gender"`
	// Days since they last added to the cart; -1 when they never did.
	CartDays int `json:"cart_days"`
	Orders   int `json:"orders"`
	// Days since their last order; -1 when there is none.
	OrderDays int `json:"order_days"`
	// Whether a message may go to them on the channel: they consented to it
	// and have an address for it.
	SMS   bool `json:"sms"`
	Email bool `json:"email"`
	// The month and the day they were born, "05-17". The year is not sent:
	// the age is enough.
	Birthday string `json:"birthday"`
	// What they spent in the last 365 days, in TL.
	SpentYear int `json:"spent_year"`
	// Days since they became a member; -1 when the day is not on record.
	JoinedDays int `json:"joined_days"`
}

// Verdict is what one campaign makes of one person.
type Verdict struct {
	ID int64 `json:"id"`
	// The numbers of the audience rules they do not fit, in order; empty
	// when they fit them all.
	Failed []int `json:"failed"`
	// For each audience rule, in their order, the number the rule looks at
	// in this person's record: how often they did what it counts, or how
	// many TL they spent. 0 for a rule that counts nothing.
	Values []int `json:"values"`
	// The state of their message on each channel; "" when they have none.
	SMS   string `json:"sms"`
	Email string `json:"email"`
	// Why no message of this campaign goes to them on each channel, were
	// they to fit its rules; "" when one does. The reasons are those of
	// ChannelText.Blocked.
	WhySMS   string `json:"why_sms"`
	WhyEmail string `json:"why_email"`
}

type TextView struct {
	ID int64 `json:"id"`
	// What the text is called in a request: its channel, or for the second
	// text of a campaign its channel and "-b" (keyed, second.go).
	Key       string `json:"key"`
	Channel   string `json:"channel"`
	Language  string `json:"language"`
	Variant   string `json:"variant"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
	Status    string `json:"status"` // "writing" or "ready"
	WrittenBy string `json:"written_by"`
	// The body as two recipients get it: one called SampleName, and one with
	// no name on record. Both are filled in by Render, which the worker sends
	// with, so the screen never fills in a name itself.
	BodyNamed    string `json:"body_named"`
	BodyNameless string `json:"body_nameless"`
	// The subject the same way. A name does not belong in a subject, and a
	// text with one is asked for again; if it still has one, it is filled
	// in here as the worker fills it in, never shown as a placeholder.
	SubjectNamed    string `json:"subject_named"`
	SubjectNameless string `json:"subject_nameless"`
	// The way out that code adds to the end of every message of this
	// channel. The model does not write it, and it is not in Body.
	Footer string `json:"footer"`
	// The marketer wrote this text, or changed it.
	Edited bool `json:"edited"`
	// What the check found in the text; empty while it is being written.
	Findings []Finding `json:"findings"`
	// The text as the model first wrote it was refused and is being
	// corrected. It stays on the screen as it is until the correction is whole.
	Checking bool `json:"checking"`
	// What the first text was refused for and this one no longer has, each
	// in a sentence for the marketer; empty when nothing was corrected.
	Corrected []string `json:"corrected"`
}

// PersonTexts is the texts of a campaign as one person would get them.
type PersonTexts struct {
	ID int64 `json:"id"`
	// They get the second text of the campaign (View.Second).
	Second bool        `json:"second"`
	SMS    ChannelText `json:"sms"`
	Email  ChannelText `json:"email"`
}

// ChannelText is one text with the person's name in it, put there by Render.
type ChannelText struct {
	// Why no message goes to them on this channel; "" when one does:
	// "refused", "no_consent" (no record at all), "no_address",
	// "shared_refused" (somebody else with the same number or address said
	// no), "shared" (somebody else in the audience has the same number or
	// address and gets the one message that goes to it) or "off" (the
	// campaign does not send on this channel).
	Blocked string `json:"blocked"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	// Their message of this campaign on this channel, once it is approved:
	// its state ("" when they have none), why (the words of Reason), how
	// many tries were made, and when the next one is due (nil when none is).
	State   string     `json:"state"`
	Why     string     `json:"why"`
	Tries   int        `json:"tries"`
	NextTry *time.Time `json:"next_try"`
}

var lastName = regexp.MustCompile(`, \{\{first_name\}\}($|[.!?])`)

// SampleName is the recipient the screen shows the texts for.
const SampleName = "Ece"

// isName says whether what stands in a customer's name field may go into a
// message. The field is the store's record, and whatever is in it would be
// sent as it is: a link, a phone number, HTML, a sentence, a character
// nobody sees. A name is letters, in words set apart by one space, an
// apostrophe or a hyphen inside a word, and a full stop that ends a word
// ("A. Kadir"; "ali.com" is not one). Anything else is no name.
func isName(name string) bool {
	last := ' '
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.Is(unicode.Mn, r):
		case r == ' ' && last != ' ':
		case (r == '\'' || r == '’' || r == '-') && unicode.IsLetter(last):
		case r == '.' && unicode.IsLetter(last):
		default:
			return false
		}
		// After a full stop only a space may follow, after the other signs only a letter.
		if (last == '.' && r != ' ') || ((last == '\'' || last == '’' || last == '-') && !unicode.IsLetter(r)) {
			return false
		}
		last = r
	}
	return unicode.IsLetter(last) || last == '.'
}

// Render puts the name into a text. Without a name the greeting stands
// alone: "Merhaba {{first_name}}," becomes "Merhaba,". What is no name
// (isName) is left out the same way. This is the only place a name gets
// into a text, so it is the place that looks at it.
func Render(text, firstName string) string {
	if !isName(firstName) {
		firstName = ""
	}
	if firstName == "" {
		// A name at the end of a sentence takes its comma with it.
		text = lastName.ReplaceAllString(text, "$1")
		text = strings.ReplaceAll(text, " {{first_name}}", "")
	}
	return strings.ReplaceAll(text, "{{first_name}}", firstName)
}

type Progress struct {
	SMS   Counts `json:"sms"`
	Email Counts `json:"email"`
	// Why messages ended without being sent, or wait for another try: one
	// line for each channel, state and reason that has messages.
	Reasons []Reason `json:"reasons"`
	// How the sending goes right now; nil once the campaign is done.
	Flow *Flow `json:"flow"`
	// When the marketer stopped the sending; nil when nobody did. A stopped
	// campaign is "sending" until the provider has said what became of the
	// messages that were on their way, then "done". It never starts again.
	StoppedAt *time.Time `json:"stopped_at"`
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
	// The brief asked for people who did not buy, and they bought between
	// the approval and the moment their message was due: not sent.
	Purchased int `json:"purchased"`
	// The marketer stopped the sending before this message went out.
	Stopped int `json:"stopped"`
	Total   int `json:"total"`
}

// Reason is how many messages of a channel are in a state for one reason.
// The reasons are words the screen has a sentence for:
//
//   - retrying: "error" (the sending service answered with an error),
//     "silent" (it did not answer), "unreachable" (no connection: the
//     message never left), "asked" (it asked to wait), "app_refused" (it
//     refuses the app, 401 or 403), "asking" (the tries are spent and it
//     has not said yet whether it took the message);
//   - failed: "refused" (the sending service said no to this message),
//     "tries" (not taken in five tries), "late" (not sent within a day of
//     the approval), "text" (the text did not pass the last check),
//     "address" (the number or address is no longer the approved one);
//   - consent_withdrawn: "refused", "no_consent" or "shared_refused", as in
//     ChannelText.Blocked;
//   - unknown: "no_answer" (it may have gone out; nobody could say);
//   - purchased: "bought";
//   - stopped: "stopped".
//
// A message that is "retrying" in a stopped campaign is not tried again: the
// provider is being asked whether it took it.
type Reason struct {
	Channel string `json:"channel"`
	State   string `json:"state"`
	Why     string `json:"why"`
	N       int    `json:"n"`
}

// Flow is how a sending goes at one moment. Every moment in it is one of
// the database's clock, to be compared with At and never with the clock of
// the screen, which may be another.
type Flow struct {
	// The moment of this view, cut to the second.
	At time.Time `json:"at"`
	// The most the sending service takes of one channel in one second.
	Limit int `json:"limit"`
	// The newest sign of life of a worker; nil when none ever gave one.
	WorkerSeenAt *time.Time `json:"worker_seen_at"`
	SMS          Lane       `json:"sms"`
	Email        Lane       `json:"email"`
}

// Lane is how one channel sends.
type Lane struct {
	// The pace it keeps, in messages a second; below Limit on purpose.
	PerSecond int `json:"per_second"`
	// How many messages of this campaign were sent in each of the 30
	// seconds before At, the oldest first.
	Recent []int `json:"recent"`
	// Why the channel waits: "" (it does not), "asked" (the sending service
	// asked to wait), "down" (it fails or cannot be reached), "refused" (it
	// refuses the app) or "retry_after" (it asked to wait in a way that
	// cannot be followed). Until is when the wait ends; nil when the channel
	// is being tried again right now, one message at a time.
	Waiting string     `json:"waiting"`
	Until   *time.Time `json:"until"`
	// The earliest moment at which a message that waits for another try is
	// due; nil when none waits.
	NextTry *time.Time `json:"next_try"`
}

// SendLimit is the most the sending service takes of one channel in one
// second (the Case's rule).
const SendLimit = 100

// RecentSeconds is how far back Lane.Recent looks.
const RecentSeconds = 30

// Summary is one line of the list of earlier campaigns.
type Summary struct {
	ID        int64     `json:"id"`
	Brief     string    `json:"brief"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	// Messages the sending service has accepted so far.
	Sent int `json:"sent"`
}

// Approval is what the marketer approves: the version they saw and the
// numbers of the list they saw. If any of them is no longer true, nothing
// is sent.
type Approval struct {
	Version int `json:"version"`
	SMS     int `json:"sms"`
	Email   int `json:"email"`
	// What to do about the people of the list who already had the same
	// message from another campaign: "skip" or "send". "" when the screen
	// showed none; if there are some by now, nothing is sent.
	Repeat string `json:"repeat"`
	// Later says the sending starts at At and not now. At is a moment on
	// Istanbul's clock (AtLayout) that has not come yet; "" without Later.
	Later bool   `json:"later"`
	At    string `json:"at"`
}

// Rebrief is the brief of a campaign written anew, for the version on the
// screen of whoever wrote it.
type Rebrief struct {
	Version int    `json:"version"`
	Brief   string `json:"brief"`
}

// Seen is the version of the campaign on the screen of whoever asks for
// something that carries nothing else. If it is another by now, nothing happens.
type Seen struct {
	Version int `json:"version"`
}

// Draft is a text the marketer is writing, not stored yet, and Preview is
// how two customers would get it: the name put in by Render, as the worker
// does it, and what the check would say of it.
type Draft struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

type Preview struct {
	SubjectNamed    string    `json:"subject_named"`
	SubjectNameless string    `json:"subject_nameless"`
	BodyNamed       string    `json:"body_named"`
	BodyNameless    string    `json:"body_nameless"`
	Footer          string    `json:"footer"`
	Findings        []Finding `json:"findings"`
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

// LedgerEntry is one acceptance in the sending service's own ledger, as far as
// the proof needs it. It never leaves the server.
type LedgerEntry struct {
	Key        string    `json:"key"`
	Channel    string    `json:"channel"`
	To         string    `json:"to"`
	AcceptedAt time.Time `json:"accepted_at"`
}

// Proof is what the sending service's own ledger says about a campaign, set
// beside the app's own record: how many people got how many messages. It
// is counted from the ledger and names nobody.
type Proof struct {
	SMS   ProofLane `json:"sms"`
	Email ProofLane `json:"email"`
	// Whether the ledger and the app's record say the same: every message
	// the app calls sent is in the ledger, and nothing else of this campaign
	// is. When false, the two numbers below say how they differ.
	Agrees bool `json:"agrees"`
	// Called sent by the app, missing in the ledger.
	OnlyOurs int `json:"only_ours"`
	// In the ledger, not called sent by the app.
	OnlyTheirs int `json:"only_theirs"`
}

// ProofLane is the proof of one channel. None, One and More add up to
// People, the people the approval wrote a message for.
type ProofLane struct {
	People int `json:"people"`
	// How many of them the ledger has no message for, exactly one, and two
	// or more (a second message to the same number or address).
	None int `json:"none"`
	One  int `json:"one"`
	More int `json:"more"`
	// The most messages of this campaign the service accepted within any
	// one second.
	Busiest int `json:"busiest"`
}
