import { useEffect, useRef } from 'react';

// useAlive: falso cuando la hoja ya se cerró. Una respuesta que llega después de cerrar ESTA hoja (y
// abrir la de otro producto) no debe cerrar la otra.
export function useAlive() {
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => { alive.current = false; };
  }, []);
  return alive;
}
