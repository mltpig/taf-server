.PHONY: init db run test integration stop

init: .env
	@if ! grep -q '^TAF_REDIS_PASSWORD=' .env; then \
		password=$$(openssl rand -hex 24) && printf '\nTAF_REDIS_PASSWORD=%s\n' "$$password" >> .env; \
	fi

.env:
	@umask 077 && password=$$(openssl rand -hex 24) && printf 'TAF_DB_PASSWORD=%s\n' "$$password" > .env

db: init
	docker compose up -d --wait mysql redis

run: db
	go build -o bin/taf ./web
	@set -a && . ./.env && exec "$(CURDIR)/bin/taf"

test:
	DUE_ETC="$(CURDIR)/etc" go test ./...

integration:
	@DUE_ETC="$(CURDIR)/etc" sh scripts/integration.sh

stop:
	@if test -f run/taf.pid; then \
		pid=$$(cat run/taf.pid); \
		if test "$$(ps -p "$$pid" -o command=)" = "$(CURDIR)/bin/taf"; then kill -TERM "$$pid"; fi; \
	fi
	docker compose stop mysql redis

.PHONY: jade-preview
jade-preview:
	@DUE_ETC="$(CURDIR)/etc" sh scripts/integration.sh preview

# Destructive. Only run explicitly at a development data reset, with the API stopped.
.PHONY: reset-local-accounts
reset-local-accounts:
	python3 scripts/reset-local-accounts.py --apply
