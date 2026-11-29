.PHONY: install backend frontend build test demo recache

install:
	cd frontend && pnpm install

backend:
	cd backend && go run .

frontend:
	cd frontend && pnpm dev --host 127.0.0.1

build:
	cd backend && go build ./...
	cd frontend && pnpm build

test:
	cd backend && go test ./...
	cd frontend && pnpm type-check

demo:
	@echo "Start backend + frontend, open http://127.0.0.1:5173, click Artemis demo."

recache:
	python3 scripts/recache-demos.py
