# `make test`, `make race` and `make screen` need make, Docker and the
# standard sh, grep, cut, cksum and date.
#
# The tests run in their own Compose project. Its name comes from the full
# path of this folder, so a test run never touches the running app or another
# copy of the repository.
TEST_ID := $(shell printf '%s' "$(CURDIR)" | cksum | cut -d ' ' -f 1)
ifeq ($(strip $(TEST_ID)),)
$(error Could not name the test project. Refusing to run: with an empty name Compose would use the project of the running app and delete its database)
endif

# No test spends money. A .env file with a key of the Claude API may lie in
# this folder, and Compose reads it for every project started here; what the
# shell sets comes first, so the key is emptied and the mock LLM is asked for
# by name in every command below. `make test` then asks the server who writes.
MOCK := ANTHROPIC_API_KEY= LLM_MOCK=1

# The provider of compose.yaml fails now and then by itself, as a real one
# does. The tests that walk through the screen count requests and compare
# them with the ledger, so they ask for a provider that fails only when a
# test tells it to. `make test-load` is the one that runs with the faults on.
CALM := PROVIDER_FAULTS=off

# The browser tests ask for http://server:8080. The app answers to that name
# only because these commands allow it.
BROWSER := ALLOWED_HOSTS=server

# APP_PORT=0: Docker picks a free port, so the tests run next to a running app.
COMPOSE_TEST := $(MOCK) $(CALM) $(BROWSER) APP_PORT=0 docker compose -p cc-test-$(TEST_ID) -f compose.yaml -f compose.test.yaml

# The services of compose.yaml besides the database. All follow the same
# rules, and `make test` checks them on each one: the user is not root, and no
# port is open to the host. The one exception is the server's port, which
# must be there and on 127.0.0.1 only. No service has a key of the Claude API
# in a test, the server answers that the mock writes, and in compose.yaml
# only the server is given the key at all.
#
# The port checks ask Docker itself which host ports a container has, and do
# not read Compose's text. The server must have one, or the question did not
# work and "no ports" on the others would mean nothing.
SERVICES := server worker provider llm

# The first step downloads the images that are used as they are and builds the
# others, and says how long both took: CI takes that time out of its limit,
# because it is the network's and the machine's, not the tests'.
#
# Each group runs with its own `docker compose run`, so each has its own exit
# code, and each says how long it took.
GROUPS := backend-test frontend-test e2e

.PHONY: test
test:
	@failed=""; began=$$(date +%s); \
	{ $(COMPOSE_TEST) pull --quiet --ignore-buildable && $(COMPOSE_TEST) build; } || failed="build"; \
	echo "== build and download took $$(( $$(date +%s) - began )) seconds =="; \
	if [ -z "$$failed" ]; then \
		began=$$(date +%s); \
		$(COMPOSE_TEST) up --detach --wait db $(SERVICES) || failed="$$failed start"; \
		echo "== start took $$(( $$(date +%s) - began )) seconds =="; \
		$(COMPOSE_TEST) port server 8080 | grep -q "^127\.0\.0\.1:" || failed="$$failed local-only-port"; \
		[ -n "$$(docker port $$($(COMPOSE_TEST) ps --quiet server))" ] || failed="$$failed local-only-port"; \
		for service in db worker provider llm; do \
			id=$$($(COMPOSE_TEST) ps --quiet $$service); \
			[ -n "$$id" ] && [ -z "$$(docker port $$id)" ] || failed="$$failed $$service-port-closed"; \
		done; \
		for service in $(SERVICES); do \
			$(COMPOSE_TEST) exec -T $$service id -u | grep -qx 10001 || failed="$$failed $$service-non-root-user"; \
			$(COMPOSE_TEST) exec -T $$service sh -c 'test -z "$$ANTHROPIC_API_KEY"' || failed="$$failed $$service-has-a-key"; \
		done; \
		$(COMPOSE_TEST) exec -T server wget -q -O - http://127.0.0.1:8080/api/app | grep -q '"writer":"mock-llm"' || failed="$$failed the-mock-writes"; \
		[ "$$(grep -e '^  [a-z-]*:$$' -e '^ *ANTHROPIC_API_KEY:' compose.yaml | grep -B 1 'ANTHROPIC_API_KEY:' | grep -v -e 'ANTHROPIC_API_KEY:' -e '^--')" = "  server:" ] || failed="$$failed key-only-for-server"; \
		for group in $(GROUPS); do \
			echo "== $$group =="; began=$$(date +%s); \
			$(COMPOSE_TEST) run --rm $$group || failed="$$failed $$group"; \
			echo "== $$group took $$(( $$(date +%s) - began )) seconds =="; \
		done; \
	fi; \
	if [ -n "$$failed" ]; then \
		echo "== failed:$$failed. State and last log lines of each service, before they are removed =="; \
		$(COMPOSE_TEST) ps --all; \
		$(COMPOSE_TEST) logs --tail 20; \
	fi; \
	$(COMPOSE_TEST) down --volumes --remove-orphans --rmi local; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; \
	echo "PASSED: start, ports, users and no key of db $(SERVICES), the mock writes, $(GROUPS)"

# The backend tests once more, with the race detector on. It is a command of
# its own because compiling with the detector takes several times longer than
# the tests, and `make test` must stay short. CI runs both. It has a Compose
# project of its own, so it can run next to `make test` and the running app.
# Its service is in the profile `race` of compose.test.yaml, so only this
# command builds its image, and removes it afterwards.
COMPOSE_RACE := $(MOCK) $(CALM) APP_PORT=0 COMPOSE_PROFILES=race docker compose -p cc-race-$(TEST_ID) -f compose.yaml -f compose.test.yaml

.PHONY: race
race:
	@failed=""; began=$$(date +%s); \
	$(COMPOSE_RACE) build backend-race || failed=" build"; \
	if [ -z "$$failed" ]; then \
		$(COMPOSE_RACE) run --rm backend-race || failed=" backend-race"; \
	fi; \
	echo "== backend-race took $$(( $$(date +%s) - began )) seconds =="; \
	if [ -n "$$failed" ]; then \
		echo "== failed:$$failed. State and last log lines, before they are removed =="; \
		$(COMPOSE_RACE) ps --all; \
		$(COMPOSE_RACE) logs --tail 20; \
	fi; \
	$(COMPOSE_RACE) down --volumes --remove-orphans --rmi local; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; \
	echo "PASSED: backend-race"

# The browser tests of e2e/screen: how a plan and a text come onto the screen
# (a row at a time, a letter at a time, nothing at once, nothing jumping) and
# what the check does to a text; and the tests that send whole campaigns (the
# approval, the unused words, the policy of the page). They take their time,
# and `make test` must stay short, so they are a command of
# their own, as the race detector is. CI runs it too. It has a Compose
# project of its own.
#
# The tests of e2e/alone run after them, on the same stack and with nothing
# beside them: they switch a fault of the provider on, and a fault closes a
# channel for every campaign, so a test running beside them would wait.
COMPOSE_SCREEN := $(MOCK) $(CALM) $(BROWSER) APP_PORT=0 COMPOSE_PROFILES=screen docker compose -p cc-screen-$(TEST_ID) -f compose.yaml -f compose.test.yaml

.PHONY: screen
screen:
	@failed=""; began=$$(date +%s); \
	{ $(COMPOSE_SCREEN) pull --quiet --ignore-buildable && $(COMPOSE_SCREEN) build db $(SERVICES) e2e-screen; } || failed=" build"; \
	echo "== build and download took $$(( $$(date +%s) - began )) seconds =="; \
	if [ -z "$$failed" ]; then \
		began=$$(date +%s); \
		$(COMPOSE_SCREEN) run --rm e2e-screen || failed=" e2e-screen"; \
		echo "== e2e-screen took $$(( $$(date +%s) - began )) seconds =="; \
		began=$$(date +%s); \
		$(COMPOSE_SCREEN) run --rm -e E2E_DIR=./alone e2e-screen || failed="$$failed e2e-alone"; \
		echo "== e2e-alone took $$(( $$(date +%s) - began )) seconds =="; \
	fi; \
	if [ -n "$$failed" ]; then \
		echo "== failed:$$failed. State and last log lines of each service, before they are removed =="; \
		$(COMPOSE_SCREEN) ps --all; \
		$(COMPOSE_SCREEN) logs --tail 20; \
	fi; \
	$(COMPOSE_SCREEN) down --volumes --remove-orphans --rmi local; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; \
	echo "PASSED: e2e-screen, e2e-alone"

# The measurement of backend/internal/eval: 20 example briefs through the
# real flow, each with what is expected of it. Every run is written to
# backend/internal/eval/results, with the raw answers of the model, so that
# `go test ./internal/eval` (in `make race`) can play them again without a
# key. Both commands have a Compose project of their own.
#
# `make eval-mock` asks the mock LLM and costs nothing.
COMPOSE_EVAL_MOCK := $(MOCK) $(CALM) APP_PORT=0 COMPOSE_PROFILES=eval docker compose -p cc-eval-$(TEST_ID) -f compose.yaml -f compose.test.yaml

.PHONY: eval-mock
eval-mock:
	@failed=""; \
	$(COMPOSE_EVAL_MOCK) run --rm --build eval-mock || failed=" eval-mock"; \
	$(COMPOSE_EVAL_MOCK) down --volumes --remove-orphans --rmi local; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; \
	echo "PASSED: eval-mock. The results are in backend/internal/eval/results/mock"

# `make eval` asks real Claude with the key of .env or of the shell, and
# COSTS MONEY: about 6 cents a brief, 25 briefs, at most EVAL_BUDGET_USD
# (3 dollars unless set). First the Case's own sample five times, then all
# twenty once. This is the one command of this file that is given the key.
COMPOSE_EVAL := $(CALM) APP_PORT=0 COMPOSE_PROFILES=eval docker compose -p cc-eval-$(TEST_ID) -f compose.yaml -f compose.test.yaml

.PHONY: eval
eval:
	@failed=""; \
	EVAL_ONLY=01 EVAL_RUNS=5 $(COMPOSE_EVAL) run --rm --build eval || failed=" sample"; \
	EVAL_ONLY= EVAL_RUNS= $(COMPOSE_EVAL) run --rm eval || failed="$$failed all"; \
	$(COMPOSE_EVAL) down --volumes --remove-orphans --rmi local; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; \
	echo "PASSED: eval. The results are in backend/internal/eval/results/claude"

# Large campaigns through the real workers, with a provider that has faults:
# one worker, three workers, then a worker killed, a worker frozen, the
# database, the provider and the server restarted in the middle of sending,
# and 30 seconds without a provider. After each the database and the
# provider's ledger must agree, nothing may be accepted twice, and no channel
# may go above 100 in any second. It takes minutes, so it is a command of its
# own, which CI runs too. It has a Compose project of its own.
#
# LOAD_PEOPLE is the size of the campaigns with one and with three workers,
# LOAD_CHAOS_PEOPLE of those that are disturbed; each person gets an SMS and
# an e-mail. A disturbed campaign that is over too soon fails, so do not make
# that one small.
LOAD_PEOPLE ?= 3000
LOAD_CHAOS_PEOPLE ?= 1500
LOAD_PROJECT := docker compose -p cc-load-$(TEST_ID) -f compose.yaml -f compose.load.yaml
COMPOSE_LOAD := $(MOCK) APP_PORT=0 $(LOAD_PROJECT)

.PHONY: test-load
test-load:
	@failed=""; began=$$(date +%s); \
	{ $(COMPOSE_LOAD) pull --quiet --ignore-buildable && $(COMPOSE_LOAD) build $(SERVICES) load; } || failed=" build"; \
	echo "== build and download took $$(( $$(date +%s) - began )) seconds =="; \
	if [ -z "$$failed" ]; then \
		$(COMPOSE_LOAD) up --detach --wait db $(SERVICES) || failed=" start"; \
	fi; \
	if [ -z "$$failed" ]; then \
		$(MOCK) APP_PORT=0 sh backend/cmd/load/test-load.sh $(LOAD_PEOPLE) $(LOAD_CHAOS_PEOPLE) $(LOAD_PROJECT) || failed=" test-load"; \
	fi; \
	if [ -n "$$failed" ]; then \
		echo "== failed:$$failed. State and last log lines of each service, before they are removed =="; \
		$(COMPOSE_LOAD) ps --all; \
		$(COMPOSE_LOAD) logs --tail 20; \
	fi; \
	$(COMPOSE_LOAD) down --volumes --remove-orphans --rmi local; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; \
	echo "PASSED: test-load, with $(LOAD_PEOPLE) and $(LOAD_CHAOS_PEOPLE) people"

# One campaign whose only worker is killed in the middle and started again,
# with the provider's own faults on, in the Compose project of the load test.
# It ends with the numbers of the proof card, counted from the provider's own
# ledger: how many people got no message, one, and two or more.
.PHONY: demo-ariza
demo-ariza:
	@failed=""; \
	{ $(COMPOSE_LOAD) pull --quiet --ignore-buildable && $(COMPOSE_LOAD) build $(SERVICES) load; } || failed=" build"; \
	if [ -z "$$failed" ]; then \
		$(COMPOSE_LOAD) up --detach --wait db $(SERVICES) || failed=" start"; \
	fi; \
	if [ -z "$$failed" ]; then \
		$(MOCK) APP_PORT=0 sh backend/cmd/load/demo-ariza.sh $(LOAD_CHAOS_PEOPLE) $(LOAD_PROJECT) || failed=" demo-ariza"; \
	fi; \
	if [ -n "$$failed" ]; then \
		echo "== failed:$$failed. State and last log lines of each service, before they are removed =="; \
		$(COMPOSE_LOAD) ps --all; \
		$(COMPOSE_LOAD) logs --tail 20; \
	fi; \
	$(COMPOSE_LOAD) down --volumes --remove-orphans --rmi local; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; \
	echo "PASSED: demo-ariza, with $(LOAD_CHAOS_PEOPLE) people"
