import { useCallback } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { menuUploadsKey, publishedMenuKey } from '../../api/platformMenu';

// useRefreshStore: lo que cambia al terminar una subida, aquí y en los precios que se cobran.
export function useRefreshStore(id: number) {
  const qc = useQueryClient();
  return useCallback(() => {
    for (const queryKey of [publishedMenuKey(id), menuUploadsKey(id), ['platform-store-prices', id], ['menu']]) {
      void qc.invalidateQueries({ queryKey });
    }
  }, [qc, id]);
}
