import type { ConexionDePlataforma } from '../../api/plataformas';

// storeStatus es lo que Resumen y Conexión dicen de una tienda: una sola regla para que las dos
// pantallas no se contradigan. La autorización de DiDi no viene en la lista de tiendas (se consulta
// aparte, tienda por tienda), así que aquí no cuenta; la fila de Conexión la muestra al lado.
export function storeStatus(c: Pick<ConexionDePlataforma, 'active' | 'credentialsConfigured'>): { label: string; ok: boolean } {
  const ok = c.active && c.credentialsConfigured;
  return { label: ok ? 'Recibe pedidos' : 'Sin conexión', ok };
}
