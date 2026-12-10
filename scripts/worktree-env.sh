#!/usr/bin/env bash
# Le da a un worktree su propia infraestructura de desarrollo: Postgres, Postgres de pruebas, Redis,
# mailpit, API y web, cada uno en un puerto que sale de su número. Escribe .env.worktree.local
# (ignorado por git), que leen el Makefile, start.sh, dev-api.sh y ci-local.sh.
#
#   make worktree-env n=35      # worktree de la feature 035
#   make worktree-env n=106     # la 106: puertos de 06 (5506, 8006…), proyecto egb106
#
# POR QUÉ. docker compose toma el nombre del proyecto de la carpeta del compose (`deploy/`), que es
# la misma en todos los worktrees: cada `make start` caía en los MISMOS contenedores
# (deploy-postgres-1, deploy-redis-1). Una rama migraba la base de otra —dos ramas con la misma
# migración 0089 dejaban a la otra API sin arrancar—, el caché del menú y los bloqueos de login se
# compartían en Redis, y las pruebas de integración, que fijan las contraseñas de los roles de todo
# el servidor de Postgres, tiraban la API local que usaba ese mismo servidor.
#
# La carpeta principal no se toca: sin este archivo todo sigue con los puertos de siempre.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
N="${1:-}"
OUT="${WORKTREE_ENV_OUT:-$ROOT/.env.worktree.local}"

if ! [[ "$N" =~ ^[0-9]{1,3}$ ]] || [ "$((10#$N))" -lt 1 ]; then
  echo "Uso: make worktree-env n=NNN (1 a 999, el número de la feature: 035 → n=35, 106 → n=106)." >&2
  exit 1
fi
N=$((10#$N))
# Los puertos salen de los DOS últimos dígitos: cada servicio tiene un bloque de 100 (5500+, 5600+…)
# y el número entero de la 106 caería en el bloque del servicio vecino (5500+106 = 5606, el Postgres
# de pruebas de la 6). La 106 comparte puertos con la 6, que lleva meses cerrada; si los dos
# estuvieran vivos, el chequeo de puerto ocupado de abajo lo dice antes de escribir nada. Las
# centenas exactas (100, 200) toman el renglón 100, que ningún número de dos dígitos usa.
P=$((N % 100))
[ "$P" -eq 0 ] && P=100

# La carpeta principal comparte .git con todos los worktrees; en ella, --git-dir y --git-common-dir
# son el mismo. Ahí se queda la base de siempre.
if [ "$(git -C "$ROOT" rev-parse --git-dir)" = "$(git -C "$ROOT" rev-parse --git-common-dir)" ] \
   && [ -z "${WORKTREE_ENV_FORCE:-}" ]; then
  echo "Esta es la carpeta principal: se queda con la base y los puertos de siempre." >&2
  exit 1
fi

pg=$((5500 + P)) pgtest=$((5600 + P)) ci=$((5700 + P)) redis=$((6400 + P))
mail_http=$((8200 + P)) mail_smtp=$((1100 + P)) api=$((8000 + P)) web=$((3000 + P))
media=$((9300 + P)) menu=$((8700 + P))

# Un puerto ocupado por OTRA cosa se dice antes de escribir nada; uno ocupado por los contenedores
# de este mismo proyecto es el caso normal de volver a correrlo.
busy() { ss -ltn 2>/dev/null | awk '{print $4}' | grep -qE "[:.]$1\$"; }
mine="$(docker ps --filter "label=com.docker.compose.project=egb$N" --format '{{.Ports}}' 2>/dev/null || true)"
for p in $pg $pgtest $redis $mail_http $mail_smtp $media; do
  if busy "$p" && ! grep -q ":$p->" <<<"$mine"; then
    echo "El puerto $p ya lo usa otro proceso; elige otro número o libéralo." >&2
    exit 1
  fi
done

cat > "$OUT" <<EOF
# Generado por scripts/worktree-env.sh $N — infraestructura propia de este worktree. No se versiona.
COMPOSE_PROJECT_NAME=egb$N
PG_PORT=$pg
PG_TEST_PORT=$pgtest
CI_PG_PORT=$ci
REDIS_PORT=$redis
MAILPIT_HTTP_PORT=$mail_http
MAILPIT_SMTP_PORT=$mail_smtp
# Almacenamiento de fotos compatible con S3 (versitygw, spec 091).
MEDIA_PORT=$media
BACKEND_PORT=$api
# El binario de la API lee PORT; start.sh lo deriva de BACKEND_PORT, dev-api.sh no.
PORT=$api
FRONTEND_PORT=$web
# El menú público en local (spec 097): wrangler pages dev.
MENU_PORT=$menu
TEST_DATABASE_URL=postgres://gatobobah:gatobobah@localhost:$pgtest/gatobobah_test?sslmode=disable
EOF

echo "Listo: $OUT"
echo "  Postgres :$pg  ·  pruebas :$pgtest  ·  Redis :$redis  ·  fotos :$media  ·  API :$api  ·  web :$web  ·  menú :$menu  (proyecto egb$N)"
echo "Siguiente: make start (levanta todo con estos puertos). Las credenciales salen de deploy/.env"
echo "de ESTE worktree; si no existe, make check-env lo crea con contraseñas nuevas."
