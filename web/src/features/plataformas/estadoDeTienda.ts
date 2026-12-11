import type { ConexionDePlataforma } from '../../api/plataformas';

// storeStatus es lo que Resumen y Conexión dicen de una tienda: una sola regla para que las dos
// pantallas no se contradigan. La autorización de DiDi no viene en la lista de tiendas (se consulta
// aparte, tienda por tienda), así que aquí no cuenta; la fila de Conexión la muestra al lado.
export function storeStatus(c: Pick<ConexionDePlataforma, 'active' | 'credentialsConfigured'>): { label: string; ok: boolean } {
  // Inactiva = desconectada de la plataforma (spec 116): para volver, se conecta otra vez.
  if (!c.active) return { label: 'Desconectada', ok: false };
  const ok = c.credentialsConfigured;
  return { label: ok ? 'Recibe pedidos' : 'Sin conexión', ok };
}
