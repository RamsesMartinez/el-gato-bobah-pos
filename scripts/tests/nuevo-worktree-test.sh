#!/usr/bin/env bash
# Prueba de scripts/nuevo-worktree.sh: no hereda el entorno del worktree desde el que se corre.
#
# POR QUÉ. Al crear la 044 (2026-10-21) desde el worktree de la 042, `make nuevo-worktree` dejó
# en el entorno lo que el Makefile de la 042 exporta (DEV_DATABASE_URL con el puerto 5542, entre
# otras). El Makefile de la 044 las toma con `?=`, así que su API migró y le cambió la contraseña
# al rol de la app en la base de la 042, y después no pudo conectarse a la suya. Toda variable que
# el Makefile exporta tiene que limpiarse en el script antes de levantar el worktree nuevo; una
# que se agregue al Makefile y no al script hace fallar esta prueba.
#
#   bash scripts/tests/nuevo-worktree-test.sh
set -euo pipefail
SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
exportadas=$(grep -E '^export ' "$SRC/Makefile" | sed 's/^export //' | tr ' ' '\n' | sed '/^$/d' | sort -u)
limpiadas=$( (grep -E '^unset ' "$SRC/scripts/nuevo-worktree.sh" || true) | sed 's/^unset //' | tr ' ' '\n' | sed '/^$/d' | sort -u)
faltan=$(comm -23 <(echo "$exportadas") <(echo "$limpiadas"))
if [[ -n "$faltan" ]]; then
  echo "FALLA: nuevo-worktree.sh no limpia lo que el Makefile exporta y heredaría del worktree de origen:" >&2
  echo "$faltan" | sed 's/^/  /' >&2
  exit 1
fi
echo "ok: nuevo-worktree.sh limpia las $(echo "$exportadas" | wc -l) variables que exporta el Makefile"

# SEGUNDA PRUEBA: features de tres dígitos. La 106 (2026-12-09) no arrancaba: worktree-env.sh solo
# aceptaba n de 1 a 99, y nuevo-worktree.sh esperaba /readyz en 8000+106 aunque la API escuchara en
# otro puerto. Corre worktree-env.sh de verdad, con `ss` y `docker` de mentira para que el chequeo de
# puertos no dependa de lo que esté vivo en la máquina.
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/bin"
printf '#!/bin/sh\nexit 0\n' > "$tmp/bin/ss"; printf '#!/bin/sh\nexit 0\n' > "$tmp/bin/docker"
chmod +x "$tmp/bin/ss" "$tmp/bin/docker"
envde() { PATH="$tmp/bin:$PATH" WORKTREE_ENV_FORCE=1 WORKTREE_ENV_OUT="$tmp/env-$1" \
  bash "$SRC/scripts/worktree-env.sh" "$1" >/dev/null 2>"$tmp/err-$1"; }
valor() { sed -n "s/^$2=//p" "$tmp/env-$1"; }
espera() { # n clave valor
  local v; v=$(valor "$1" "$2")
  [[ "$v" == "$3" ]] || { echo "FALLA: con n=$1, $2=$v y debía ser $3" >&2; exit 1; }
}
envde 106 || { echo "FALLA: worktree-env.sh rechazó n=106: $(cat "$tmp/err-106")" >&2; exit 1; }
espera 106 PG_PORT 5506; espera 106 PG_TEST_PORT 5606; espera 106 BACKEND_PORT 8006
espera 106 FRONTEND_PORT 3006; espera 106 COMPOSE_PROJECT_NAME egb106
envde 35 && espera 35 PG_PORT 5535 && espera 35 COMPOSE_PROJECT_NAME egb35
envde 200 && espera 200 PG_PORT 5600 && espera 200 COMPOSE_PROJECT_NAME egb200
if envde 1000; then echo "FALLA: worktree-env.sh aceptó n=1000" >&2; exit 1; fi
if grep -qE 'API_PORT=\$\(\(8000' "$SRC/scripts/nuevo-worktree.sh"; then
  echo "FALLA: nuevo-worktree.sh calcula el puerto de la API en vez de leer el BACKEND_PORT de worktree-env" >&2
  exit 1
fi
echo "ok: n=106 → puertos de 06 y proyecto egb106; nuevo-worktree espera la API en el BACKEND_PORT escrito"

# TERCERA PRUEBA: el resumen final. La 108 (2026-12-10) imprimió «Web http://localhost:3108» con la
# web escuchando en 3008: el mensaje sumaba 3000 + n y worktree-env usa n % 100. Se lee el
# FRONTEND_PORT escrito, igual que la API.
if grep -qE '\$\(\(3000 \+' "$SRC/scripts/nuevo-worktree.sh"; then
  echo "FALLA: nuevo-worktree.sh calcula el puerto de la web en vez de leer el FRONTEND_PORT de worktree-env" >&2
  exit 1
fi
echo "ok: nuevo-worktree imprime la web en el FRONTEND_PORT escrito"
