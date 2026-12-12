import type { ConexionDePlataforma } from '../../api/plataformas';

// storeStatus es lo que Resumen y Conexión dicen de una tienda: una sola regla para que las dos
// pantallas no se contradigan. La autorización de DiDi no viene en la lista de tiendas (se consulta
// aparte, tienda por tienda), así que aquí no cuenta; la fila de Conexión la muestra al lado.
export function storeStatus(c: Pick<ConexionDePlataforma, 'active' | 'credentialsConfigured'>): { label: string; ok: boolean } {
  // Inactiva = desconectada de la plataforma (spec 116): para volver, se conecta otra vez.
  if (!c.active) return { label: 'Desconectada', ok: false };
  const ok = c.credentialsConfigured;
  // «Conectada» y no «Recibe pedidos»: con Uber, una tienda conectada puede tener los pedidos apagados
  // (spec 116), y eso se ve en su hoja «Pedidos y avisos».
  return { label: ok ? 'Conectada' : 'Sin conexión', ok };
}
