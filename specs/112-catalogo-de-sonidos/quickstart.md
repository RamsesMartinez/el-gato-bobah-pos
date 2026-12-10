# Quickstart: Catálogo de sonidos

Contra el `make start` del worktree (web :3012, API :8012), con datos restaurados (`make db-restaurar`).

1. **Sin configurar suena igual**: `bun run vitest run src/shared/entrantes` — la prueba de
   equivalencia compara el búfer por omisión con el timbre de la spec 093, muestra por muestra.
2. **Configurar**: entrar con el admin, Ajustes → Negocio → sección de sonidos; tocar «Escuchar» en
   dos sonidos; elegir uno base, uno para Uber Eats, «cada 5 s» y 50 %. Recargar: queda guardado.
3. **Rechazo**: `PUT /orders/incoming/sound` con `volume: 0` → 400; con `everySeconds: 1` → 400.
4. **Suena el de la plataforma**: con un pedido entrante de prueba pendiente de una plataforma con
   sonido propio, la alarma usa ese sonido (`alarma.test.ts` + `AlertaDeEntrantes.test.tsx` cubren la
   elección; en vivo, se escucha). Aceptar o rechazar el pedido de prueba al terminar.
5. **Aislamiento**: `make test-integration` — la prueba de ajustes de sonido con `inTheThreeCases`.
