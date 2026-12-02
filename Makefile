.PHONY: up up-local down test logs

up:
	docker compose up --build -d

# Use when public MQTT brokers are unreachable (firewalled networks).
up-local:
	MQTT_BROKER_URL=tcp://mosquitto:1883 docker compose --profile local-broker up --build -d

down:
	docker compose --profile local-broker down

logs:
	docker compose logs -f --tail=50

test:
	cd backend && go vet ./... && go test -race ./...
	cd simulator && go vet ./... && go test -race ./...
	cd frontend && npm ci --no-audit --no-fund && npx tsc -b --noEmit && npx vitest run
