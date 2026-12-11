import { useQuery } from '@tanstack/react-query';
import { estadoDeLlave, getCredentialsState } from '../../api/plataformas';

// Las consultas del acceso se comparten: el panel «Acceso a …» y cada renglón leen la misma, y
// guardar un dato refresca el estado de conjunto sin pedirlo dos veces.
export const credentialsKey = (platformId: number) => ['platform-credentials', platformId];
export const signingKeyKey = (platformId: number) => ['platform-signing-key', platformId];
export const useCredentials = (platformId: number) =>
  useQuery({ queryKey: credentialsKey(platformId), queryFn: () => getCredentialsState(platformId), retry: false }).data;
export const useSigningKey = (platformId: number, enabled = true) =>
  useQuery({ queryKey: signingKeyKey(platformId), queryFn: () => estadoDeLlave(platformId), retry: false, enabled }).data;

