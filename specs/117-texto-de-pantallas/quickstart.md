# Quickstart: validar el texto de las pantallas

## Requisitos

- `make start` del worktree arriba (web en `http://localhost:3017`) y datos restaurados
  (`make db-restaurar`).
- Sin hablar con Uber: la hoja «En Uber Eats» y el estado de tienda se prueban con la respuesta
  simulada en el navegador.

## Pruebas automáticas

```bash
cd web && bun run vitest run src/components/LabelWithInfo.test.tsx src/features/plataformas \
  src/shared/tienda-plataforma src/features/admin src/shared
bun run lint && bun run build
```

Esperado: verde. Los tests nuevos fallan sobre el código de antes por la razón que nombran
(subtítulo presente, dos avisos, ayuda visible sin abrir el (i)).

## Recorrido a 1024×600

Abrir, con `hasTouch`, y capturar en `web/test-results/`:

1. Plataformas › Conexión › «En Uber Eats» de una tienda: dos interruptores de un renglón; a lo más
   un aviso; el (i) de «Avisos de entrega» abre una línea debajo.
2. Plataformas › Resumen con una tienda de Uber: el recuadro dice el estado sin «Actualizado».
3. Pedidos › hoja de tienda: «Abierta» y los botones de pausa.
4. Impresión: cada tarjeta muestra título, (i) y su control; ninguna frase gris bajo el título.
5. Negocio: cada sección igual.

Esperado: ningún control con subtítulo; cada aviso visible en una línea.
