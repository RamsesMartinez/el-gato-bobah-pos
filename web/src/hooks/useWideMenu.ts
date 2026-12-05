import { useSyncExternalStore } from 'react';

// El riel se ensancha en pantallas grandes. Lo leen el riel y lo que se abre pegado a él (el panel de
// avisos): con un ancho fijo propio, el panel tapaba parte del riel (spec 103).
const WIDE_QUERY = '(min-width: 1920px) and (min-height: 1300px)';
function subscribeWide(cb: () => void) {
  const mq = window.matchMedia(WIDE_QUERY);
  mq.addEventListener('change', cb);
  return () => mq.removeEventListener('change', cb);
}
export function useWideMenu() {
  return useSyncExternalStore(subscribeWide, () => window.matchMedia(WIDE_QUERY).matches);
}
