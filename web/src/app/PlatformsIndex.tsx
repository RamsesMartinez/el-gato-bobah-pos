import { Navigate } from 'react-router';
import { useSessionStore } from '../stores/session';
import { firstPlatformsSection } from './routes';

// PlatformsIndex atiende `/plataformas` a secas: lleva a la primera sección del módulo que la sesión
// puede abrir (spec 107), o al POS si no puede abrir ninguna.
export function PlatformsIndex() {
  const user = useSessionStore((s) => s.user);
  return <Navigate to={firstPlatformsSection(user) ?? '/pos'} replace />;
}
