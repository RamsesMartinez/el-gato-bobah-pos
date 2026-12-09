# El Gato Bobah POS — monorepo (web/ = frontend Vite, server/ = backend Go)
.PHONY: help deploy-journald install start stop check check-env deps-up deps-down \
        web-dev web-build web-test api-dev api-run api-build api-test \
        sqlc sqlc-diff sqlc-vet db-migrate migrate-new fudo-import fudo-composiciones reset-admin reset-password build deploy didi-aviso-de-prueba \
        prod-db-tunnel prod-reset-password deploy-image respaldo-anonimo db-restaurar worktree-env test-integration \
        nuevo-worktree cerrar-worktree
.DEFAULT_GOAL := help

# Puertos de la infra dev. Son env con default (y no un número fijo) porque el 5433/6380 de
# antes chocaba con el postgres/redis de otros compose locales. Overridea con
# `PG_PORT=… make db-migrate` si start.sh tuvo que mover el puerto.
# Un worktree con infraestructura propia (make worktree-env n=NN) trae aquí sus puertos y su proyecto
# de compose; en la carpeta principal no hay archivo y todo sigue igual.
ifneq ($(wildcard .env.worktree.local),)
include .env.worktree.local
# Un worktree creado antes de la spec 091 no trae MEDIA_PORT: sale de su número (9300+NN), como lo
# escribiría worktree-env.sh, para que su almacenamiento de fotos no choque con el de otro.
MEDIA_PORT ?= $(shell echo $$((9300 + $(patsubst egb%,%,$(COMPOSE_PROJECT_NAME)))))
export COMPOSE_PROJECT_NAME PG_TEST_PORT CI_PG_PORT MAILPIT_HTTP_PORT MAILPIT_SMTP_PORT MEDIA_PORT BACKEND_PORT FRONTEND_PORT PORT TEST_DATABASE_URL
endif
PG_PORT    ?= 5490
REDIS_PORT ?= 6390
export PG_PORT
export REDIS_PORT
DEV_DATABASE_URL ?= postgres://gatobobah:gatobobah@localhost:$(PG_PORT)/gatobobah?sslmode=disable
DEV_REDIS_URL    ?= redis://localhost:$(REDIS_PORT)
DEV_JWT_SECRET   ?= dev-secret-no-usar-en-prod
# sqlc pinado (no @latest): el código generado y `sqlc vet` deben ser reproducibles entre local
# y CI. Súbelo a mano aquí y en .github/workflows/ci.yml a la vez.
SQLC_VERSION     ?= v1.31.1
# En Windows `go env GOPATH` regresa la ruta con backslashes y el sh de make se los come
# (C:\Users\… queda C:Users…), rompiendo lint/vuln/sqlc/goose. Normalizar a "/" es no-op fuera de ahí.
GOBIN := $(subst \,/,$(shell go env GOPATH))/bin
export DEV_DATABASE_URL DEV_REDIS_URL DEV_JWT_SECRET

help: ## Lista los targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

check: ## Verifica prerequisitos (docker, bun, go, node) y dice qué falta
	@bash scripts/check.sh

check-env: ## Valida que deploy/.env tenga las variables requeridas configuradas
	@bash scripts/check-env.sh

install: ## Prepara TODO: valida entorno + variables, instala deps y herramientas, baja imágenes
	@bash scripts/check.sh || (echo "Instala lo que falta arriba y vuelve a correr 'make install'"; exit 1)
	@bash scripts/check-env.sh || (echo "Configura deploy/.env y vuelve a correr 'make install'"; exit 1)
	@echo "▶ Instalando dependencias del frontend (bun)…"
	cd web && bun install
	@echo "▶ Descargando dependencias del backend (go)…"
	cd server && go mod download
	@echo "▶ Instalando herramientas Go (sqlc, goose, air, linters de seguridad)…"
	@GOBIN="$(GOBIN)" go install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)
	@GOBIN="$(GOBIN)" go install github.com/pressly/goose/v3/cmd/goose@latest
	@GOBIN="$(GOBIN)" go install github.com/air-verse/air@latest
	@GOBIN="$(GOBIN)" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	@GOBIN="$(GOBIN)" go install golang.org/x/vuln/cmd/govulncheck@latest
	@GOBIN="$(GOBIN)" go install github.com/evilmartians/lefthook/v2@latest
	@echo "▶ Instalando git hooks (lefthook)…"
	@$(GOBIN)/lefthook install
	@echo "▶ Bajando imágenes docker (postgres, redis)…"
	docker compose -f deploy/docker-compose.dev.yml pull
	@echo "\n✅ Listo. Corre 'make start' para levantar todo."

start: ## Levanta todo (postgres+redis+API+web); avisa si falta algo
	@bash scripts/start.sh

stop: ## Detiene todo lo que 'make start' dejó vivo (docker + API/web huérfanos)
	@bash scripts/stop.sh

# --- Infra dev (postgres + redis) ---
deps-up: ## Levanta postgres + redis (dev)
	docker compose -f deploy/docker-compose.dev.yml up -d
deps-down: ## Detiene postgres + redis (dev)
	@bash scripts/guard-shared-compose.sh
	docker compose -f deploy/docker-compose.dev.yml --profile test down

# --- Frontend ---
web-dev: ## Frontend en dev (Vite, http://localhost:3000)
	cd web && bun run dev
web-build: ## Build de producción del frontend
	cd web && bun run build
web-test: ## Tests del frontend (vitest)
	cd web && bun run test

# --- Backend ---
api-dev: deps-up ## API con hot reload (air); secretos desde deploy/.env
	@bash scripts/dev-api.sh air
api-run: deps-up ## API sin air (go run); secretos desde deploy/.env
	@bash scripts/dev-api.sh
api-build: ## Compila el backend
	cd server && go build ./...
api-test: ## Tests del backend
	cd server && go test ./...

# --- Seguridad / calidad ---
lint: ## Lint backend (golangci-lint + gosec)
	cd server && $(GOBIN)/golangci-lint run ./...
vuln: ## Vulnerabilidades backend (govulncheck)
	cd server && $(GOBIN)/govulncheck ./...
web-lint: ## Lint frontend (eslint + tsc)
	cd web && bun run lint && bun run typecheck
web-audit: ## Auditoría de deps del frontend
	cd web && bun audit || true
nuevo-worktree: ## Worktree de una feature nueva, de cero a la API respondiendo: make nuevo-worktree n=041 slug=subidas-sin-corte
	@bash scripts/nuevo-worktree.sh "$(n)" "$(slug)"

cerrar-worktree: ## Apaga y quita el worktree: desde dentro, make cerrar-worktree [datos=1]; desde otro, dir=../egb-041-x
	@bash scripts/cerrar-worktree.sh "$(dir)" $(if $(datos),--datos,)

worktree-env: ## Infra propia para este worktree (Postgres, pruebas, Redis, puertos): make worktree-env n=35
	@bash scripts/worktree-env.sh "$(n)"

test-integration: ## Pruebas de integración contra el Postgres de pruebas de este worktree (no el de la API)
	@test -n "$(TEST_DATABASE_URL)" || { echo "Sin TEST_DATABASE_URL: corre antes make worktree-env n=NN."; exit 1; }
	docker compose -f deploy/docker-compose.dev.yml --profile test up -d --wait postgres-test
	cd server && go test -count=1 -timeout 10m -tags=integration ./internal/integration/... ./internal/httpapi/...

ci-local: ## Lo mismo que CI (backend, integración, frontend) en paralelo y en local, antes de empujar
	bash scripts/ci-local.sh

sec: lint vuln web-lint web-audit ## Todos los chequeos de seguridad/calidad
	@echo "\n✅ Chequeos de seguridad completados"

reset-admin: deps-up ## Crea el admin o le cambia contraseña/PIN, pidiéndolos al momento (sin borrar datos)
	@bash scripts/dev-api.sh reset-admin
reset-password: deps-up ## Resetea password de un usuario (prompt oculto): make reset-password user=admin@gatobobah
	@bash scripts/dev-api.sh reset-password "$(user)"

parse-doc: ## Extrae un ticket/factura de compra y lo imprime: make parse-doc f=docs/tickets/ticket.pdf
	@cd server && ENV_FILE=../deploy/.env go run ./cmd/parse-doc "../$(f)"
parse-docs: ## Corre la extracción sobre todos los documentos de docs/tickets/ (verificación)
	@cd server && ENV_FILE=../deploy/.env go run ./cmd/parse-doc ../docs/tickets/*.pdf

sqlc: ## Regenera el código sqlc
	cd server && $(GOBIN)/sqlc generate
sqlc-diff: ## Falla si el código sqlc generado no está al día (olvidaste `make sqlc`)
	cd server && $(GOBIN)/sqlc diff
db-migrate: deps-up ## Aplica las migraciones embebidas a la DB de dev (:$(PG_PORT))
	cd server && DATABASE_URL="$(DEV_DATABASE_URL)" go run ./cmd/migrate
sqlc-vet: db-migrate ## Prepara TODA query contra el esquema real (db-prepare) — atrapa drift esquema↔query
	cd server && SQLC_DB_URI="$(DEV_DATABASE_URL)" $(GOBIN)/sqlc vet
# El respaldo anonimizado que exige el principio IV para probar una migración. Va SEPARADO de
# TEST_DATABASE_URL porque el harness de integración borra el esquema al empezar cada test.
respaldo-anonimo: ## Baja producción, borra los datos personales y restaura en TEST_RESTORED_DATABASE_URL
	bash scripts/respaldo-anonimo.sh

didi-aviso-de-prueba: ## Manda a la API local un aviso de DiDi firmado: make didi-aviso-de-prueba secreto=… [tipo=orderCancel pedido=…] [efectivo=1]
	@SECRETO="$(secreto)" TIPO="$(or $(tipo),orderNew)" PEDIDO="$(pedido)" EFECTIVO="$(or $(efectivo),0)" SLUG="$(or $(slug),gatobobah)" bash scripts/didi-aviso-de-prueba.sh

entrantes-de-prueba: ## Siembra pedidos de plataforma pendientes en la base de ESTE worktree: make entrantes-de-prueba [n=3] [slug=gatobobah]
	@bash scripts/entrantes-de-prueba.sh $(or $(n),1) $(or $(slug),gatobobah)

db-restaurar: deps-up ## Restaura en dev un respaldo de prod CON sus permisos: make db-restaurar [dump=backups/prod/x.dump]
	@bash scripts/restaurar-respaldo.sh $(dump)

migrate-new: ## Crea migración goose: make migrate-new name=xxx
	cd server && $(GOBIN)/goose -dir migrations create $(name) sql
# FUDO_DIR: los exports viven FUERA del repositorio, a propósito. Traen el costo de compra de cada
# insumo, el nombre de cada proveedor y las ventas del negocio — y este repo es público. Ver §1 de
# AGENTS.md. Se puede apuntar a otro lado con `FUDO_DIR=... make fudo-import`.
FUDO_DIR ?= $(HOME)/gatobobah-datos/references

fudo-import: deps-up ## Importa el catálogo FUDO desde $FUDO_DIR (y limpia la cache del menú)
	@test -d "$(FUDO_DIR)" || { echo "No existe $(FUDO_DIR). Los exports de FUDO viven fuera del repositorio; ver AGENTS.md §1."; exit 1; }
	cd server && DATABASE_URL="$(DEV_DATABASE_URL)" go run ./cmd/fudo-import --dir "$(FUDO_DIR)"
	@# Por patrón y no `DEL pos:menu`: desde 0022 la clave lleva el tenant (pos:menu:1, pos:popular:1,
	@# ver internal/cache/menu.go). Borrar la clave vieja no invalidaba nada y el POS seguía
	@# sirviendo el menú anterior — o vacío, si se importó con la base recién migrada.
	@docker compose -f deploy/docker-compose.dev.yml exec -T redis sh -c "redis-cli --scan --pattern 'pos:*' | xargs -r redis-cli DEL" >/dev/null 2>&1 || true

# No borra nada: solo llena lo que no tiene composición, marcado como estimado (spec 028). La empresa
# es obligatoria porque corre como owner, que salta RLS.
fudo-composiciones: deps-up ## Carga desde FUDO lo que lleva cada producto, extra e insumo: make fudo-composiciones empresa=slug [prueba=1]
	@test -d "$(FUDO_DIR)" || { echo "No existe $(FUDO_DIR). Los exports de FUDO viven fuera del repositorio; ver AGENTS.md §1."; exit 1; }
	@test -n "$(empresa)" || { echo "Falta empresa=slug (la de El Gato Bobah es gatobobah)."; exit 1; }
	cd server && DATABASE_URL="$(DEV_DATABASE_URL)" go run ./cmd/fudo-import --dir "$(FUDO_DIR)" -company "$(empresa)" -compositions $(if $(prueba),-dry-run,)
	@echo "cache del menú limpiada"

# --- Producción ---
build: ## Build de imágenes de producción (API + web, self-contained, sin bun en host)
	GIT_SHA="$$(git rev-parse --short HEAD)" BUILT_AT="$$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
		docker compose -f deploy/docker-compose.yml build
deploy: deploy-journald ## Deploy compilando en la máquina local (fallback; en el VPS usa deploy-image)
	@bash scripts/check-env.sh || (echo "Configura deploy/.env antes de desplegar"; exit 1)
	$(MAKE) build
	@# Por el mismo azul/verde (spec 041); la imagen se compiló aquí y no hay que bajarla.
	SKIP_PULL=1 bash scripts/deploy-azul-verde.sh
deploy-image: deploy-journald ## Deploy bajando la imagen ya compilada por CI (API_IMAGE=ghcr.io/...:sha-xxxx)
	@bash scripts/check-env.sh || (echo "Configura deploy/.env antes de desplegar"; exit 1)
	@# Azul/verde (spec 041): la nueva arranca junto a la vieja y Caddy cambia sin cortar.
	bash scripts/deploy-azul-verde.sh

# Solo reinicia journald si la config cambió. Falla ruidoso sin sudo: un deploy que deja la
# bitácora en memoria sin decirlo es justo lo que esto viene a quitar.
deploy-journald: ## Instala la retención de 30 días del journal (bitácora de la API)
	@cmp -s deploy/journald.conf /etc/systemd/journald.conf.d/pos.conf || { \
		sudo -n install -D -m 0644 deploy/journald.conf /etc/systemd/journald.conf.d/pos.conf && \
		sudo -n systemctl restart systemd-journald && echo "journald: retención de 30 días instalada"; }

# Túnel SSH a Postgres de la VPS, para inspeccionar con DataGrip/psql sin exponer el puerto a
# internet. Resuelve la IP interna del contenedor en cada corrida (puede cambiar si se recrea).
# Corre en primer plano a propósito — Ctrl+C lo cierra, nada queda vivo en segundo plano.
prod-db-tunnel: ## Túnel local :5434 -> Postgres de producción (Ctrl+C para cerrar)
	@echo "Túnel localhost:5434 -> Postgres (VPS). Ctrl+C para cerrar."
	@PG_IP=$$(gcloud compute ssh ramses_mtz96@pos-vps --zone=us-central1-a --quiet \
		--command="docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' deploy-postgres-1"); \
	gcloud compute ssh ramses_mtz96@pos-vps --zone=us-central1-a -- -N -L 5434:$$PG_IP:5432

# Corre el binario YA compilado dentro del contenedor api en producción (sin `go` en la VPS,
# solo Docker). --ssh-flag=-t + `exec -it` fuerzan una pty de punta a punta, si no el prompt
# oculto del password (term.ReadPassword) no tiene terminal real donde leer.
prod-reset-password: ## Resetea password en la VPS (prompt oculto): make prod-reset-password user=admin@gatobobah
	gcloud compute ssh ramses_mtz96@pos-vps --zone=us-central1-a --ssh-flag="-t" --command="cd el-gato-bobah-pos && \
		docker compose -f deploy/docker-compose.yml exec -it api /api -reset-password='$(user)'"
