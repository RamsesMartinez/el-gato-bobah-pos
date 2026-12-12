# Quickstart

1. `cd server && go test -tags integration ./internal/integration -run TestElDesgloseDelCierre` (con `make test-integration`).
2. Local: `make db-restaurar`, API con `SMTP_HOST=localhost SMTP_PORT=11NN`, cerrar caja o reenviar el cierre
   (`POST /reports/resend`) y abrir mailpit en `:82NN`: la sección «Cobrado por forma de pago» suma el «Cobrado».
