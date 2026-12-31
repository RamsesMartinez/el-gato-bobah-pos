import { ApiError } from '../../api/client';
import { integracionUber } from '../../api/integracionUber';

// salir.a lleva el navegador a Uber. Va en un objeto para que las pruebas lo cambien: jsdom no
// navega.
export const salir = { a: (url: string) => window.location.assign(url) };

/** Empieza la conexión con Uber Eats: el servidor da la liga y el navegador va a iniciar sesión. */
export async function empezarConexion(): Promise<void> {
  const { authorizeUrl } = await integracionUber.empezar();
  // Solo a una liga https o a la pantalla de regreso (Uber simulado en local): una respuesta alterada
  // no manda a quien opera a `javascript:` ni a otro sitio sin cifrar.
  if (!authorizeUrl.startsWith('https://') && !authorizeUrl.startsWith('/plataformas/uber/regreso?')) {
    throw new Error('liga de autorización inesperada');
  }
  salir.a(authorizeUrl);
}

/** Qué decirle a quien opera según lo que respondió el servidor. Nunca el texto de Uber. */
export function textoDeFalla(e: unknown): string {
  switch (e instanceof ApiError ? e.code : '') {
    case 'CONNECT_ATTEMPT_INVALID':
      return 'Esta conexión ya se usó o pasaron más de 10 minutos. Vuelve a empezar.';
    case 'PLATFORM_AUTHORIZATION_DENIED':
      return 'No se dio permiso en Uber Eats, así que no se conectó nada.';
    case 'PLATFORM_STORE_TAKEN':
      return 'Esa tienda ya está conectada en otro negocio.';
    case 'PLATFORM_STORE_ROLE_REQUIRED':
      return 'Entra a Uber con un usuario administrador o gerente de esa tienda.';
    case 'PLATFORM_CREDENTIALS_REJECTED':
    case 'PLATFORM_CREDENTIALS_MISSING_SCOPES':
    case 'PLATFORM_NOT_CONFIGURED':
    case 'PLATFORM_CREDENTIALS_UNREADABLE':
      return 'Uber Eats no aceptó el acceso de la app. Revísalo en Conexión.';
    case 'MENU_STILL_MANAGED_HERE':
      return 'El POS maneja el menú de esta tienda. Regrésalo a Uber Eats en «Menú y precios» y vuelve a intentar.';
    default:
      return 'Uber Eats no respondió. Intenta de nuevo.';
  }
}
