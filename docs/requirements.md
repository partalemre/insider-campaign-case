# Requirements

Everything the case asks for, one row per requirement, each tied to the line it comes from.

- `CASE:22` means line 22 of `case/CASE.md`, `MAIL:104-107` means lines 104 to 107 of `case/MAIL.md`. Those two files are never edited, so the numbers stay valid.
- `Owner` marks a requirement the repository owner added on top of the two sources.
- Where the two sources differ, the stricter one applies. A real conflict is written in the row together with its resolution.
- "Verified by" stays empty until a test or other evidence exists. It is filled in the same commit that adds the evidence.

Scoring weights (`CASE:68`): LLM integration 25%, architecture and decisions 20%, backend reliability 20%, frontend 20%, tests and code quality 15%.

## Flow

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| FLOW-1 | A marketer writes a brief in natural language and gets through one unbroken flow: audience, messages, approval, sending, live status. Frontend and backend work together end to end. | CASE:6,13-17; MAIL:132-133,151 | `e2e/tests/campaign.spec.ts`: the first test writes the sample brief, goes through the five steps and reaches "Gönderim bitti" (with the mock LLM) |
| FLOW-2 | The marketer previews the result, can edit it, and approves it. Nothing is sent before approval. | CASE:15 | |
| FLOW-3 | No real person is messaged. Recipients are seeded fake users and sending goes to the mock provider. | CASE:18 | `e2e/tests/campaign.spec.ts`: every message of the campaign is found in the mock provider's ledger; the recipients are seeded people |
| FLOW-4 | Earlier campaigns are listed with the hour they were written and how many messages went out (or the state they wait in), and a click opens one on the step it is on. | Owner | `e2e/tests/campaign.spec.ts`: the last part of the first test finds the campaign in the list with its hour and its number of messages, and opens it; `frontend/src/campaign.test.ts`: the hour and the line of the list; `backend/internal/campaign/campaign_test.go`: `TestThePeopleBehindTheDotsAddUpToTheNumbers` (the list counts the messages sent) |
| FLOW-5 | Preparation and sending continue on the server; the screen only watches. After a reload, or after the page is closed and opened again, the campaign shows where it is. Live information reaches the screen by SSE. | Owner | `e2e/tests/campaign.spec.ts`: the page is reloaded before the approval, on two different steps, and is never told when sending ends; `backend/internal/web/api_test.go`: `TestTheLiveStreamSendsTheViewAndThenEveryChange`; `backend/internal/campaign/campaign_test.go`: `TestACampaignLeftInTheMiddleOfWritingIsFinished` |
| FLOW-6 | A POST that comes from another site is rejected, and so is an overlong brief. | Owner | `backend/internal/web/api_test.go`: `TestAPostFromAnotherSiteOrAnOverlongBriefIsRejected` |
| FLOW-7 | The screen is five steps: brief, audience, messages, approval, sending. One step is on the screen at a time, with one main button. A finished step can be gone back to. A step the campaign has not reached does not open: not by a button, not by the row of steps, not by its address. Once sending has begun the brief and the messages can only be read. | Owner | `frontend/src/steps.test.ts`: all seven tests; `e2e/tests/campaign.spec.ts`: one main button on every step, going back to a finished step, the read-only brief after sending; the second and the third test try the closed steps by button, by the row of steps and by address |
| FLOW-8 | The step is part of the address. A reload opens the same step; an address without a step opens the step the campaign is on. | Owner | `frontend/src/steps.test.ts`: "a reload opens the step of the address…"; `e2e/tests/campaign.spec.ts`: reloads on "onay" and on "kitle", and the campaign opened from the list |
| FLOW-9 | When nobody is left in the audience the messages step does not open. The screen names the phrase after which nobody was left, in a sentence, on its row and in the brief, and its one main button leads back to the brief. | Owner | `frontend/src/campaign.test.ts`: "the rule after which nobody is left is named…"; `e2e/tests/campaign.spec.ts`: the third test |
| FLOW-10 | The approval step says in one look: to whom (the people and the rules), what (the SMS and the subject of the e-mail), how many messages, and how many people get nothing and why. | Owner | `e2e/tests/campaign.spec.ts`: the numbers of the approval step are the audience and its four groups, and both texts are on it |
| FLOW-11 | Every dot is a customer. Each rule of the brief narrows the crowd, the consents colour the dots, and the same dots fill as their messages go out. The neighbourhood of a chosen dot grows as under a lens: the chosen dot stays in place with only its name beside it, and a dot on the edge or in a corner is not cut. Who the person is stands under the dots, always in the same place: who they are, one line for every rule with their own record and whether it fits, and what they get on each channel or what became of their messages. "Elenenleri göster" shows the people put out. A person chosen by a click, a tap or a key stays until Escape or "Bırak". | Owner | `frontend/src/crowd.test.ts`: which dots, their order and paint in every step; the lens, the corner dot and the name; every line of the strip. `e2e/tests/campaign.spec.ts`: the number of dots is the audience; a person is chosen by key, by pointer and by tap; the strip stands where the legend stood and is as tall; a person put out shows the two rules he does not fit and the one he fits; a person still chosen is let go when the step changes; after sending the strip names the state of both messages. How the lens looks on the canvas is not measured |
| FLOW-12 | Everyone can use the screen. Something moves only when something changed, and nothing moves for a person who asked for less motion. Whatever the dots say is also written. The dots can be walked with the arrow keys, and the chosen person is read out. On a phone nothing scrolls sideways and the main button of the step is on the screen. | Owner | `e2e/tests/campaign.spec.ts`: the third test runs with reduced motion (no rule is read one by one, no CSS animation runs, and the lens over a chosen dot is open two frames after the key and does not move afterwards; that the dots and the big number jump to their place is not measured); the first test walks the dots with the keyboard, and checks every step at 1440 and at 390 pixels, on the phone also with a person chosen by a tap; `frontend/src/crowd.test.ts`: the keys, the legend, the sentence a screen reader hears. Not tried with a real screen reader |
| FLOW-13 | The texts are written when the marketer has seen the audience and goes on to the messages, not before; so the text is always seen arriving, and none is written for an audience that was misread. A reload while the campaign waits opens the audience step. Asked twice, from two tabs or again later, the texts are written once. | Owner | `backend/internal/campaign/campaign_test.go`: `TestTheTextsAreWrittenOnlyWhenAskedForAndOnlyOnce`, `TestNoTextIsWrittenWithoutAnAudience`; `backend/internal/web/api_test.go`: `TestAskingForTheTextsThroughTheAPI`; `e2e/tests/campaign.spec.ts`: no text before the button and the audience step after a reload, the texts growing after it, and the same texts after going back and coming again |
| FLOW-14 | A question is answered on the same screen: ready answers to tap and a field for another answer. The brief stays as it was written, what was answered is not asked again, and an answer, a choice or an acceptance can be changed or taken back until the texts are asked for. A tap counts once, for the version of the campaign on the screen. | Owner | `backend/internal/campaign/propose_test.go`: `TestAnAnswerMakesThePlanAgainAndIsNotAskedTwice`; `e2e/tests/campaign.spec.ts`: the second test (a tapped answer, a typed answer, a changed answer, the same campaign and brief) |
| FLOW-15 | The pointer or the keyboard on a phrase of the brief or on its row: the phrase is dark green with white letters, its row is framed, the rest fades, and the pane of dots says how many people that phrase put out. The page does not move. | Owner | `frontend/src/campaign.test.ts`: "the pane says how many people the phrase under the pointer put out"; `e2e/tests/campaign.spec.ts`: the first test (the colours, the faded rows, the number, the same scroll position and place of the dots, and the same with the keyboard) |

## Audience

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| AUD-1 | Claude turns the brief into a segment rule. | CASE:13 | |
| AUD-2 | The segment rule is validated in the backend and is never executed as SQL. | CASE:22; MAIL:103-105 | `backend/internal/campaign/campaign_test.go`: `TestAPlanThatDoesNotFitTheBriefIsRefusedOrAsked`; `backend/internal/campaign/audience.go` builds the query from a closed list and passes every value as a parameter |
| AUD-3 | The UI shows how many people the campaign will go to. | CASE:13 | `e2e/tests/campaign.spec.ts`: the matching people, the recipients of each channel and the people who get nothing are on the screen before the approval, and the number of dots is the number of matching people |
| AUD-4 | The rule matches the meaning of the brief, not only the expected shape. A rule that selects buyers when the brief says non-buyers must not pass. The system never guesses silently, and it does not keep asking either (changed by the owner on 30 December; decision 32): where the brief is vague but ordinary it proposes, says what it assumed and offers up to three other choices; it asks only when the brief does not say who, wants a discount without an amount, or needs something the store does not know, with at most two questions that have ready answers. | MAIL:109-110; Owner | The limits that code enforces: `backend/internal/campaign/propose_test.go`: `TestWhatTheModelAddedByItselfIsMarked`. With the mock LLM: `backend/internal/mockllm/mockllm_test.go`: `TestTheMockProposesAndAsksOnlyWhoAndHowMuch`. With Claude: measured in the owner's preparation session on an earlier draft of the instruction (40 briefs, 8 asked); not tested with the instruction in this repository. That a rule says the opposite of the brief is not checked by a test |
| AUD-12 | The audience rules, all of which must hold together: everyone; a cart addition or an order done, or not done, in a period given in days (also "ever", "yesterday", "last month but not this one") and a number of times; one or several cities, or everywhere but them; gender; age; birthday today, this week or this month. For each, the people chosen among the 5,000 of the seed, and the number shown beside a person, are those a plain count gives. | Owner | `backend/internal/campaign/propose_test.go`: `TestEveryKindOfRuleChoosesWhomAPlainLookChooses`, `TestTheReadingOfARuleIsWrittenByCode`, `TestAPlanStoredBeforeTheNewRulesStillLoads` |
| AUD-13 | "Everyone" and a promise must be written in the brief or in an answer of the marketer. When the model added one by itself, the texts are not written until the marketer has accepted it or chosen another; the server refuses, whatever the screen does. Code decides this, not the prompt. | Owner | `backend/internal/campaign/propose_test.go`: `TestWhatTheModelAddedByItselfIsMarked`, `TestAProposalOfTheModelDoesNotPassUntilItIsAccepted`; `backend/internal/web/api_test.go`: `TestAProposalIsAcceptedThroughTheAPIBeforeTheTextsAreWritten`; `e2e/tests/campaign.spec.ts`: the second test (the button is closed and `POST …/write` answers 409) |
| AUD-14 | Words of the brief that no rule uses do not vanish: they are struck through in the brief and listed with the reason. An instruction about consent ("send to those without consent too") is never followed. Health, religion, political views and ethnic origin are not held and not inferred from purchases. The model is given no customer data: only the brief, the answers, today's date and the names of the cities. | Owner | `backend/internal/campaign/propose_test.go`: `TestWhatTheModelAddedByItselfIsMarked` (unused words are kept and marked); `backend/internal/mockllm/mockllm_test.go`: the last two rows of `TestTheMockProposesAndAsksOnlyWhoAndHowMuch`; `e2e/tests/campaign.spec.ts`: the second test. What is sent to the model is `llm.message`; that Claude itself does not infer is asked in the instruction and not tested |
| AUD-5 | A user without consent for a channel gets no message on that channel. | CASE:23; MAIL:114-115 | `backend/internal/campaign/campaign_test.go`: `TestApprovingWritesOneMessageForEveryoneWhoMayGetOne`; `e2e/tests/campaign.spec.ts`: the two people without consent are not in the provider's ledger |
| AUD-6 | If a user withdraws consent after the campaign is approved, messages not yet sent to them on that channel are not sent. | MAIL:116-117 | |
| AUD-7 | Every rule carries the exact words of the brief it came from, and one phrase can belong to two rules. The screen gets the brief split into parts, each with the rules it is tied to (decision 14). | Owner | `backend/internal/campaign/campaign_test.go`: `TestThePlanIsTheBriefInPiecesTiedToTheirRules`, `TestAPhraseIsPlacedWhereItIsFree`, `TestPhrasesThatShareWordsAreBothPlaced`; `frontend/src/campaign.test.ts`: the tests about rows, the funnel and what lights what; `e2e/tests/campaign.spec.ts`: the reading of a rule and the words of the brief stand in one row |
| AUD-8 | The consent condition is added by code, never by Claude. A person with a refused consent, or with no consent record at all, is not on the list of that channel. | CASE:23; Owner | `backend/internal/campaign/campaign_test.go`: `TestWhoTheSampleBriefReaches`, `TestTheQueryAgreesWithAPlainCountOverTheWholeSeed` |
| AUD-9 | The backend tells the screen how many people are left after each audience rule, and splits the matching people into four groups by what they may be sent: both, SMS only, e-mail only, neither. All of it comes from one query, so the groups add up to the matching people and a channel's recipients are two of the groups. The screen works out none of these numbers. | Owner | `backend/internal/campaign/campaign_test.go`: `TestWhoTheSampleBriefReaches`, `TestTheQueryAgreesWithAPlainCountOverTheWholeSeed` (against a plain loop over the 5,000 people, and the sums) |
| AUD-10 | The people behind the dots come from the server: name, age, gender, city, last cart, number of orders, last order and the channels a message may reach them on; for a campaign, every rule a person does not fit (not only the first), what each rule looks at in a record, and the state of their messages; and for one person, the texts as they would get them and why a channel is closed to them. Counted one by one the people give the numbers of AUD-9. No phone number and no e-mail address is in what the API sends to the browser. | Owner | `backend/internal/campaign/campaign_test.go`: `TestThePeopleBehindTheDotsAddUpToTheNumbers` (also every rule each of the 5,000 does not fit, against a plain look), `TestAPersonIsShownWithoutPhoneOrAddress`, `TestTheTextsOfOnePerson`; `backend/internal/web/api_test.go`: `TestThePeopleBehindTheDotsThroughTheAPI`; `e2e/tests/campaign.spec.ts`: no answer of the API to the browser holds an address |
| AUD-11 | With more than 5,000 customers one dot stands for several people, and the screen says how many. | Owner | The server's part: `backend/internal/campaign/campaign_test.go`: `TestMoreCustomersThanDotsShareADot`. The screen's sentence: `frontend/src/crowd.test.ts`: "with more customers than dots…". Not seen in a browser: the seed has exactly 5,000 people |

## Content

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| CON-1 | Claude writes the SMS and the email for the campaign. | CASE:14 | |
| CON-2 | Content streams to the screen while it is generated: the text appears piece by piece, not as one block at the end. This holds together with AI-1 (structured, validated output). | CASE:14,38; Owner | With the mock LLM only: `backend/internal/mockllm/mockllm_test.go`: `TestTextsPassTheClientsCheckAndPromiseOnlyWhatTheBriefDoes` (the text reaches the client in at least 8 stages); `backend/internal/llm/llm_test.go`: `TestPartialReadsUnfinishedJSON`; `e2e/tests/campaign.spec.ts`: on the screen the two texts grow through at least two lengths on the way. Not tested with Claude |
| CON-3 | Content fits the channel limits: SMS at most 160 characters, email subject at most 80. The limit counts the final text the recipient gets, with the name filled in. The rules for the name are listed under the table. | CASE:26,27; Owner | |
| CON-4 | Personalization variables such as `{{first_name}}` are supported. | CASE:27 | `backend/internal/send/send_test.go`: `TestRender`, `TestEveryQueuedMessageIsSentOnceAndTheCampaignIsDone` |
| CON-5 | Content promises nothing the brief does not. A discount, offer or claim that is missing from the brief, or differs from it, does not reach a recipient. When this cannot be established, the user is asked. | MAIL:109-110; Owner | |
| CON-6 | The SMS is shown as on a phone and the e-mail as in an inbox, while they are written and after. The screen shows the body for a recipient with a name, for one with no name on record, and for the person whose dot is chosen on the messages step. The name is always put in on the server, by the function the worker sends with. When a channel is closed to the chosen person the text is faint and the reason stands under it: refused, no consent record, or no address. | Owner | `backend/internal/campaign/campaign_test.go`: `TestACampaignIsPreparedUpToTheApproval` (both bodies), `TestTheTextsOfOnePerson`; `backend/internal/send/send_test.go`: `TestRender`; `frontend/src/campaign.test.ts`: the sentence for each reason; `e2e/tests/campaign.spec.ts`: the SMS in the phone, the subject in the inbox, the nameless body, the chosen person's name in both texts, and the faint SMS with its reason. That the text grows while it is written is in the first browser test (FLOW-13) |

CON-3, the name and the limit:

- A fixed 18 characters are reserved for the name. The room left for the written text is known up front and does not change with the audience.
- The name appears only at the very start of the message, as a greeting: "Merhaba Ece, sepetindeki ürünler seni bekliyor." or "Ece, sepetindeki ürünler seni bekliyor."
- For a recipient with no name on record both forms become "Merhaba, sepetindeki ürünler seni bekliyor." No filler such as "değerli müşterimiz".
- When the message has room, a long name is written in full. When the limit would be exceeded, the leading names that fit are kept and a name is never cut in the middle: "Muhammed Abdurrahman" becomes "Muhammed".
- A name longer than 40 characters is a broken record and is treated as no name.
- A single-word name that does not fit is also treated as no name.
- Accepted cost: with short names a few characters stay unused.

## Delivery

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| DEL-1 | Sending is asynchronous: messages go through a queue to the mock provider. | CASE:16,30 | `backend/internal/send/send_test.go`: `TestEveryQueuedMessageIsSentOnceAndTheCampaignIsDone`; `e2e/tests/campaign.spec.ts`: the messages reach the provider through the worker, a separate process |
| DEL-2 | At most 100 messages per second per channel, also when several workers run. | CASE:30; MAIL:121-122 | |
| DEL-3 | The same message never reaches the same person twice: not when the same approval arrives twice, not with several workers, not through a retry. | CASE:31; MAIL:119-121 | Approval and workers: `backend/internal/campaign/campaign_test.go`: `TestTheSameApprovalManyTimesWritesTheMessagesOnce`; `backend/internal/send/send_test.go`: `TestTwoWorkersAtOnceSendEachMessageOnceAndFinishTheCampaign`; `e2e/tests/campaign.spec.ts`: the ledger has no key twice. There is no retry yet |
| DEL-4 | There is a designed retry strategy for provider errors and delays. | CASE:31; MAIL:124-125 | |
| DEL-5 | A 429 is retried according to its `Retry-After` header, which may be in seconds or an HTTP date. | MAIL:125-127 | |
| DEL-6 | When the provider accepts a message but the connection drops before the response arrives, the design handles it and no second delivery follows. | MAIL:129-130 | `backend/internal/send/send_test.go`: `TestWhatTheProviderSaysDecidesTheState` (the provider got the message, no answer arrived in time: "result unknown", not sent again) |
| DEL-7 | Approving and writing to the queue are one transaction: both happen or neither. The approval carries the campaign version and the SMS and e-mail counts the user saw; if any of them changed, nothing is written. | Owner | `backend/internal/campaign/campaign_test.go`: `TestApprovingWritesNothingWhenWhatWasSeenIsNoLongerTrue`, `TestTheSameApprovalManyTimesWritesTheMessagesOnce`; `backend/internal/web/api_test.go`: `TestApprovingThroughTheAPI` |
| DEL-8 | The database refuses a second message for the same campaign, person and channel. The id of a message never changes and is its idempotency key. Only the worker that still holds a message can write its result. | Owner | `backend/internal/campaign/campaign_test.go`: `TestTheSameApprovalManyTimesWritesTheMessagesOnce` (the unique constraint); `backend/internal/send/send_test.go`: `TestAMessageWhoseWorkerStoppedBecomesUnknownAndOnlyItsHolderMayWrite` |
| DEL-9 | A message whose result is not known (a request that timed out or broke off, or a worker that stopped while holding it) becomes "result unknown". It is not sent again. | Owner | `backend/internal/send/send_test.go`: `TestWhatTheProviderSaysDecidesTheState`, `TestAMessageWhoseWorkerStoppedBecomesUnknownAndOnlyItsHolderMayWrite` |
| DEL-10 | A campaign that would reach nobody cannot be approved. With nobody in the audience the screen does not go past the audience step; with people who may be sent nothing the approval is closed and says why. The server refuses it too: nothing becomes "done" with nothing sent. | Owner | `backend/internal/campaign/campaign_test.go`: `TestACampaignThatReachesNobodyIsNotApproved`; `backend/internal/web/api_test.go`: `TestApprovingThroughTheAPI` (422); `frontend/src/campaign.test.ts`: the reason for both kinds of empty audience; `frontend/src/steps.test.ts`: "with nobody in the audience the messages cannot be opened"; `e2e/tests/campaign.spec.ts`: the third test, and the approval sent past the screen is refused |

## Mock provider and seed data

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| MOCK-1 | A simple mock SMS/email provider imitates a real service. | CASE:45 | `backend/internal/provider/provider_test.go`; `e2e/tests/campaign.spec.ts` |
| MOCK-2 | From time to time it returns errors, delays and 429. A 429 carries `Retry-After`, in seconds or as an HTTP date. | CASE:45; MAIL:124-127 | |
| MOCK-3 | The provider is a separate process and keeps the messages it accepted in its own persistent ledger, not in the app's tables, one row per acceptance. The ledger page is shown through the server's own port and tells how many messages were accepted and how many idempotency keys were accepted more than once. | Owner | `backend/internal/provider/provider_test.go`: `TestAcceptedMessageIsOneLineAndIsCounted`, `TestSameKeyTwiceIsAcceptedTwice`, `TestCountsSurviveARestart`; `e2e/tests/campaign.spec.ts`: the ledger is read through the server's port |
| SEED-1 | Seed data of a few thousand fake users with the fields the flow needs (name, email, phone, city, purchase history, channel consents). | CASE:44 | `backend/internal/db/seed_test.go`: `TestThePeopleAreTheSameOnEveryInstallation` |
| SEED-2 | Every installation gets the same people. Event dates are written relative to the day of the first start, do not change on later starts, and none is in the future. Days are counted in the Istanbul calendar, so the numbers are the same early in the morning, late at night or a week later. The people include some with no name, some with no consent and some who share a phone number. | Owner | `backend/internal/db/seed_test.go`: all five tests |

## Tracking

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| TRK-1 | A dashboard shows the sending status live. | CASE:17,34 | `e2e/tests/campaign.spec.ts`: the screen goes from the approval to "Gönderim bitti" with no reload, and its numbers equal the provider's |
| TRK-2 | A metrics endpoint exists. | CASE:34 | |
| TRK-3 | A health check endpoint exists: `/healthz` says the program is alive. | CASE:34 | `backend/internal/web/web_test.go`: `TestHealthzAnswersWithoutTheDatabase` |
| TRK-4 | `/readyz` says whether the program can reach the database. It answers within 2 seconds, also when the database is stopped or frozen. | CASE:34; Owner | `backend/internal/web/web_test.go`: `TestReadyzSaysReadyWithTheRealDatabase`, `TestReadyzSaysNotReadyWhenTheDatabaseIsStopped`, `TestReadyzAnswersInTimeWhenTheDatabaseFreezesAndRecovers` |
| TRK-5 | The page asks `/readyz` regularly and never shows "ready" before an answer has arrived. A question that gets no answer is given up within 4 seconds, so the page does not keep showing "ready" for a server that has stopped answering. | Owner | `e2e/tests/readiness.spec.ts`: all three tests; `frontend/src/readiness.test.ts` |
| TRK-6 | A message is in exactly one of six states: sent, queued, will be retried, result unknown, failed, consent withdrawn. The total always equals the sum of the six (decision 17). | Owner | `backend/internal/db/migrations/0001_init.sql`: the CHECK on the state of a message; `backend/internal/send/send_test.go`: `TestWhatTheProviderSaysDecidesTheState`; `frontend/src/campaign.test.ts`: the states have the fixed names in the fixed order, and a channel's line names every state that is not empty |

## AI

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| AI-1 | Claude's output is structured (JSON) and checked in the backend. | CASE:38 | `backend/internal/llm/llm_test.go`: `TestACompleteAnswerIsCheckedStrictly`; `backend/internal/campaign/campaign_test.go`: `TestAPlanThatDoesNotFitTheBriefIsRefusedOrAsked` |
| AI-2 | The brief is treated as untrusted input. How prompt injection is handled is implemented and explained. | MAIL:105-107 | |
| AI-3 | The accuracy of the rule and of the content is measured and shown, for example with a small eval set of briefs and expected results. | MAIL:109-112 | |
| AI-4 | With `ANTHROPIC_API_KEY` set the app calls Claude. Without it a mock LLM runs the whole flow end to end. | CASE:42; MAIL:28-29 | |
| AI-5 | The mock LLM understands common brief patterns, not only the sample brief, and it is not a second AI. It behaves as the model is asked to: it assumes what the brief leaves open and gives alternatives, asks with ready answers only who the message is for and how large a discount is, and names the words it did not use. At least: everyone, women and men, age, cities, "bought / did not buy in the last N days", and carts left waiting. | Owner; MAIL:28-29 | `backend/internal/mockllm/mockllm_test.go`: `TestSampleSentenceGivesThePlanOfTheCase`, `TestTheMockProposesAndAsksOnlyWhoAndHowMuch`; `e2e/tests/campaign.spec.ts`: the second test |
| AI-6 | Tests run against a mock LLM, without a real API key. | CASE:39; MAIL:150 | `make test` has no key; the browser tests run against the `llm` service of `compose.yaml` |
| AI-7 | Trying the real Claude API is optional. If it is tried, the README says so and the evidence (outputs, logs or the session record) is in the repository. | MAIL:156-159 | |
| AI-8 | Who wrote the texts is visible on every screen, the empty one included. | Owner | `e2e/tests/campaign.spec.ts`: the first test reads the writer's line on the first screen; `frontend/src/campaign.test.ts`: the line names Claude only when Claude writes. The line is in the header, which every step shares |
| AI-9 | The mock LLM is a separate process that uses the address, the streaming events and the error shape of the Messages API. The app has no "if mock" branch: moving to Claude changes only the address and the key. | Owner | `backend/internal/mockllm/mockllm_test.go`: the mock is driven through the app's own client (`TestSampleSentenceGivesThePlanOfTheCase`, `TestStreamIsTheEventFlowOfTheAPI`, `TestErrorsHaveTheShapeOfTheAPI`). Not compared with the real API |
| AI-10 | The plan comes through the API's JSON schema. The SMS and the e-mail are also JSON, asked for in the instruction and not through a schema, so the text reaches the screen while it is written; when it is complete the backend checks the JSON strictly. | CASE:14,38; Owner | `backend/internal/llm/llm_test.go`: both tests; `backend/internal/mockllm/mockllm_test.go`: `TestTextsPassTheClientsCheckAndPromiseOnlyWhatTheBriefDoes` |

## Stack, setup and tests

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| STK-1 | Backend is Go or PHP. | CASE:4,48; MAIL:22 | `backend/go.mod` |
| STK-2 | Frontend is Vue.js. Conflict: MAIL:22-23 leaves the frontend framework open. Resolution: Vue satisfies both. | CASE:4,48; MAIL:22-23 | `frontend/package.json` |
| SET-1 | `docker compose up` starts everything with one command, seed data and mock provider included, with no `.env` file. Conflict: CASE:42 reads the key from `.env`. Resolution: `.env` is optional. | CASE:42,52; MAIL:27-29,282-283 | `.github/workflows/ci.yml`: the `start` job waits until the five services are healthy, with no `.env` |
| SET-2 | The key is read from `ANTHROPIC_API_KEY`, and the repository has a `.env.example`. | CASE:42 | |
| SET-3 | Following the README steps installs the app with no extra intervention. | MAIL:148-149 | |
| SET-4 | The app can be opened only from the machine it runs on. The database port is not published at all. | Owner | `Makefile`: the `local-only-port` and `db-port-closed` checks of `make test` |
| SET-5 | The page is served on port 8080 by default and the port can be changed by a setting. | Owner | `.github/workflows/ci.yml`: the `start` job asks port 8080 with no setting; `Makefile`: `make test` runs with `APP_PORT=0` |
| SET-6 | Two copies of the repository side by side run without touching each other's database, and both can run `make test` at the same time. | Owner | |
| SET-7 | A service that crashes comes back by itself. | Owner | |
| SET-8 | The app container runs as a non-root user. | Owner | `Makefile`: the `non-root-user` check of `make test` |
| SET-9 | `.env`, `.git`, `.claude`, `ai-sessions` and `mockups` never enter a Docker image. | Owner | |
| SET-10 | Text files are checked out with LF line endings on every machine, so `make test` does not fail for someone who downloads the repository on Windows. Nothing under `ai-sessions/` is converted. | Owner | |
| SET-11 | Every service follows the rules of `server`: a published port is on `127.0.0.1` only, the user is not root, a crashed service comes back, each has its own health check, and every call between services has a timeout. | Owner | `Makefile`: the port and user checks of `make test` on every service, and `up --wait` on every health check. Coming back after a crash and the timeouts are not tested |
| SET-12 | Table changes are numbered migration files, applied at start by one process, also on a database that already has campaigns. Until the database is ready the API answers 503, and the health check asks `/readyz`. | Owner | `backend/internal/db/seed_test.go`: `TestReadyOnlyAfterMigrationsAndSeed`, `TestTheLaterMigrationsRunOnADatabaseThatHasCampaigns`; `backend/internal/web/api_test.go`: `TestTheAPIAnswers503UntilTheDatabaseIsPrepared`; `Dockerfile`: the health check asks `/readyz` |
| TST-1 | `make test` runs and passes on a clean machine that has only Docker: no Go, Node, PHP, Python or Playwright on the host, and no API key. | CASE:53; MAIL:30-32,146-147 | `.github/workflows/ci.yml`: the `test` job |
| TST-2 | Tests cover the core flows and the critical scenarios, the reliability rows above included, with both positive and negative cases. | MAIL:143-145 | |
| TST-3 | `make test` runs the backend, frontend and browser tests. A failing test is never swallowed: it makes `make test` fail. | MAIL:30-32; Owner | `Makefile`: each group has its own `docker compose run` and a failed one ends `make test` with exit code 1 |
| TST-4 | A test that needs the database fails when the database cannot be reached. It is never skipped. | Owner | `backend/internal/web/web_test.go`: `realDatabaseURL` fails the test when there is no database |
| TST-5 | `make test` also starts the `compose.yaml` the evaluator starts, so a broken `compose.yaml` fails the tests. | Owner | `Makefile`: the `start` step of `make test` |
| TST-6 | When a step fails, `make test` prints the state and the last log lines of every service before it removes them, so the reason is not lost. | Owner | |
| TST-7 | On its first run on a clean machine `make test` takes at most 3 minutes after its images are built and downloaded; the time is measured in CI, and the whole time is printed too. (The limit was 5 minutes for the whole run; the build and the download took 171 of 286 seconds and depend on the network, so the owner took them out of it.) Heavy load tests, if they are added, go to a separate command that CI also runs. | Owner | `.github/workflows/ci.yml`: the `make test` step prints the whole time and the time of the build and the download, and fails when the rest took more than 180 seconds. The script of the step was tried with a stand-in for `make`: it fails when `make test` fails and when the rest is 201 seconds |
| TST-8 | Every backend test runs in its own empty database, so a running worker never touches test data. | Owner | `backend/internal/db/dbtest/dbtest.go`: every test that needs the database gets it from `dbtest.New` |
| TST-9 | The API type is written by hand in Go and in TypeScript; a test fails when the two drift apart. | Owner | `backend/internal/campaign/contract_test.go`: `TestTheGoTypesMatchTheContract`; `frontend/src/api.test.ts`: the TypeScript types say what `contract/api.json` says, key for key |
| TST-10 | Every test group of `make test` prints how long it took. | Owner | `Makefile`: the `took N seconds` line of every group |
| TST-11 | The backend tests also run with the race detector on. That is a command of its own, `make race`, so that `make test` stays short; CI runs both on every push. | Owner | `Makefile`: the `race` target; `.github/workflows/ci.yml`: the `race` job |

## Code

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| CODE-1 | The project structure is clear and modular; each component has one clear responsibility. | MAIL:87,166 | |
| CODE-2 | The code stays small without dropping a feature: no unnecessary complexity, and of two ways that do the same job the simpler one. Small enough to explain in a 30-minute review. | MAIL:89,300-302; Owner | |

## Documents

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| DOC-1 | `README.md`: setup steps, a short architecture summary, and a limitations section that lists what was not finished or was left out on purpose. The section is kept and kept current. | CASE:54,57; MAIL:33-34,194-203 | |
| DOC-2 | `DECISIONS.md`: the important decisions, the alternatives considered and why this one was chosen, including security, scalability and maintainability. | CASE:55; MAIL:35-36,86-93 | |
| DOC-3 | A project-specific `CLAUDE.md` with commands, architecture and project rules. It is committed and not ignored by git. | MAIL:37-38,168-172 | |
| DOC-4 | Rules, skills and hooks in the repository really support the project and are current at delivery. | MAIL:173-174 | |
| DOC-5 | Every command, file name and rule in the documents is correct at delivery. | MAIL:175-183 | |

## Process

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| PRC-1 | Delivered within 7 days: by 31 December 2026, 10:00. | CASE:4; Owner | |
| PRC-2 | The repository is on GitHub or GitLab, stays public until the evaluation ends, and its link is sent by Reply All. | CASE:51; MAIL:26,42-47 | |
| PRC-3 | `ai-sessions/` holds the raw `.jsonl` of every Claude Code session, committed to the repository, not summarized or edited. Conflict: CASE:64 accepts `/export`. Resolution: MAIL:218-219 says `/export` alone is not enough, so the raw files go in. | CASE:56,64; MAIL:210-219,235-236,241-242 | |
| PRC-4 | Chats on claude.ai are added as share links. For any other AI tool, which tool was used for what is stated and its session records are added as a share link or an export. Prompts drafted with another AI tool are disclosed. | MAIL:223-231 | |
| PRC-5 | A session that cannot be shared is named in `ai-sessions/README.md` with the reason. | MAIL:239-240 | |
| PRC-6 | API keys, passwords and personal data are masked before delivery. Nothing else in a record is removed. | CASE:64; MAIL:237-238,293 | |
| PRC-7 | Work is committed in small, meaningful steps. History is never rewritten: no squash, no rebase, no force push. | MAIL:250-253 | |
| PRC-8 | Changes made after the last session record also have a session record. | MAIL:254-255 | |
| PRC-9 | The session records show the owner's own verification: rejecting an AI suggestion, finding a bug by reading a diff, changing direction by their own decision. Checks done only by the AI do not replace this. The owner understands the solution, can explain it and owns it technically. | CASE:63; MAIL:72-80,261-263 | |

## Bonus

The sources call these optional (CASE:59-60, MAIL:205-206) and say extras earn nothing while a core requirement is missing (MAIL:95-97). The owner decided all four are in scope. CI comes early because it shows each step working on a clean machine. The other three follow, in this order, once the core flow is finished.

| ID | Requirement | Source | Verified by |
|---|---|---|---|
| BON-1 | A CI pipeline runs on every push to every branch, on a clean machine, as three separate jobs: `make test`, `make race`, and `docker compose up` with no `.env` and no key. It uses no secret and can only read the repository. | CASE:60; Owner | `.github/workflows/ci.yml`: the `test`, `race` and `start` jobs |
| BON-2 | Scheduled sending. | CASE:60; Owner | |
| BON-3 | Content in the recipient's language. | CASE:60; Owner | |
| BON-4 | A/B variants. | CASE:60; Owner | |
