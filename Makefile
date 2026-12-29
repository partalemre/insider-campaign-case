# `make test` needs make, Docker and the standard sh, grep, cut and cksum.
#
# The tests run in their own Compose project. Its name comes from the full
# path of this folder, so a test run never touches the running app or another
# copy of the repository.
TEST_ID := $(shell printf '%s' "$(CURDIR)" | cksum | cut -d ' ' -f 1)
ifeq ($(strip $(TEST_ID)),)
$(error Could not name the test project. Refusing to run: with an empty name Compose would use the project of the running app and delete its database)
endif

# APP_PORT=0: Docker picks a free port, so the tests run next to a running app.
COMPOSE_TEST := APP_PORT=0 docker compose -p cc-test-$(TEST_ID) -f compose.yaml -f compose.test.yaml

# db-port-closed asks Docker itself which host ports each container has: the
# database must have none. The server must have one, or the question did not work.
#
# Each group runs with its own `docker compose run`, so each has its own exit code.
GROUPS := backend-test frontend-test e2e

.PHONY: test
test:
	@failed=""; \
	$(COMPOSE_TEST) build || failed="build"; \
	if [ -z "$$failed" ]; then \
		$(COMPOSE_TEST) up --detach --wait db server || failed="$$failed start"; \
		$(COMPOSE_TEST) port server 8080 | grep -q "^127\.0\.0\.1:" || failed="$$failed local-only-port"; \
		db=$$($(COMPOSE_TEST) ps --quiet db); server=$$($(COMPOSE_TEST) ps --quiet server); \
		[ -n "$$db" ] && [ -n "$$(docker port $$server)" ] && [ -z "$$(docker port $$db)" ] || failed="$$failed db-port-closed"; \
		$(COMPOSE_TEST) exec -T server id -u | grep -qx 10001 || failed="$$failed non-root-user"; \
		for group in $(GROUPS); do \
			echo "== $$group =="; \
			$(COMPOSE_TEST) run --rm $$group || failed="$$failed $$group"; \
		done; \
	fi; \
	if [ -n "$$failed" ]; then \
		echo "== failed:$$failed. State and last log lines of each service, before they are removed =="; \
		$(COMPOSE_TEST) ps --all; \
		$(COMPOSE_TEST) logs --tail 20; \
	fi; \
	$(COMPOSE_TEST) down --volumes --remove-orphans --rmi local; \
	if [ -n "$$failed" ]; then echo "FAILED:$$failed"; exit 1; fi; \
	echo "PASSED: start local-only-port db-port-closed non-root-user $(GROUPS)"
