#!/usr/bin/env bash
# Manda a la API LOCAL de este worktree un aviso de DiDi firmado como lo firmaría DiDi (spec 105), para
# probar el conector sin la app de DiDi (que se aprueba aparte).
#
#   make didi-aviso-de-prueba secreto=<el App Secret que capturaste en Plataformas>
#   make didi-aviso-de-prueba secreto=... tipo=orderCancel pedido=5764607801871630001
#   make didi-aviso-de-prueba secreto=... efectivo=1        # pedido pagado en efectivo
#
# La tienda (app_shop_id) y el App ID salen de la base del worktree: la tienda de DiDi más reciente de
# la empresa (gatobobah por omisión, slug=otro para otra). Solo habla con localhost: se niega a correr
# sin .env.worktree.local o contra la base de la carpeta principal.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=worktree-env-load.sh
source "$ROOT/scripts/worktree-env-load.sh"

PROYECTO="${COMPOSE_PROJECT_NAME:-deploy}"
if [ "$PROYECTO" = "deploy" ]; then
  echo "Este checkout no tiene base propia: corre antes make worktree-env n=NN." >&2
  exit 1
fi
SECRETO="${SECRETO:-}"
TIPO="${TIPO:-orderNew}"
SLUG="${SLUG:-gatobobah}"
PEDIDO="${PEDIDO:-}"
EFECTIVO="${EFECTIVO:-0}"
[ -n "$SECRETO" ] || { echo "Falta secreto=<App Secret capturado en Plataformas>" >&2; exit 1; }
case "$TIPO" in ''|*[!A-Za-z]*) echo "tipo inválido: $TIPO" >&2; exit 1 ;; esac
case "$SLUG" in ''|*[!a-z0-9-]*) echo "slug inválido: $SLUG" >&2; exit 1 ;; esac
case "$EFECTIVO" in 0|1) ;; *) echo "efectivo va 0 o 1" >&2; exit 1 ;; esac
if [ -z "$PEDIDO" ]; then
  # 19 dígitos que empiezan como los de DiDi: no caben en float64, que es justo lo que se prueba.
  PEDIDO="57646$(date +%s%N | tail -c 15)"
fi
case "$PEDIDO" in *[!0-9]*) echo "pedido debe ser un entero: $PEDIDO" >&2; exit 1 ;; esac

FILA="$(docker exec -i "${PROYECTO}-postgres-1" psql -U "${POSTGRES_USER:-gatobobah}" -d "${POSTGRES_DB:-gatobobah}" -At -v slug="$SLUG" <<'SQL'
select c.external_store_id || '|' || pc.client_id
  from platform_connections c
  join companies co on co.id = c.company_id and co.slug = :'slug'
  join delivery_platforms p on p.id = c.delivery_platform_id and lower(p.name) = 'didi'
  join platform_credentials pc on pc.company_id = c.company_id and pc.delivery_platform_id = p.id
 order by c.id desc limit 1;
SQL
)"
[ -n "$FILA" ] || { echo "La empresa $SLUG no tiene DiDi conectado con una tienda: hazlo en Plataformas." >&2; exit 1; }
TIENDA="${FILA%%|*}"
APP="${FILA##*|}"

PAGO=1
[ "$EFECTIVO" = 1 ] && PAGO=2
if [ "$TIPO" = orderNew ]; then
  DATA="{\"order_id\":$PEDIDO,\"order_info\":{\"order_id\":$PEDIDO,\"status\":100,\"fulfillment_mode\":0,\"order_index\":$((RANDOM % 90 + 10)),\"pay_type\":$PAGO,\"delivery_type\":1,\"create_time\":$(date +%s),\"price\":{\"order_price\":21000,\"items_discount\":2000,\"shop_paid_money\":0},\"receive_address\":{\"first_name\":\"Cliente de prueba\"},\"order_items\":[{\"app_item_id\":\"prueba-crepa\",\"name\":\"Crepa de prueba\",\"sku_price\":9000,\"total_price\":11000,\"amount\":1,\"sub_item_list\":[{\"app_item_id\":\"prueba-fruta\",\"name\":\"Fruta extra\",\"sku_price\":2000,\"amount\":1}]},{\"app_item_id\":\"prueba-te\",\"name\":\"Té de prueba\",\"sku_price\":5000,\"total_price\":10000,\"amount\":2}],\"promotions\":[{\"promo_type\":2,\"promo_discount\":2000,\"shop_subside_price\":2000}]}}"
else
  DATA="{\"order_id\":$PEDIDO}"
fi
CUERPO="{\"app_id\":$APP,\"app_shop_id\":\"$TIENDA\",\"type\":\"$TIPO\",\"timestamp\":$(date +%s),\"data\":$DATA}"
FIRMA="$(printf '%s%s' "$CUERPO" "$SECRETO" | md5sum | cut -d' ' -f1)"
URL="http://localhost:${BACKEND_PORT:-8080}/api/v1/webhooks/didi"

echo "Aviso $TIPO del pedido $PEDIDO → $URL"
curl -sS -X POST "$URL" -H 'Content-Type: application/json' -H "didi-header-sign: $FIRMA" --data-binary "$CUERPO"
echo
