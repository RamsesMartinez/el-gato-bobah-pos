import { useCallback, useEffect, useRef, useState } from 'react';
import { Box, Button, HStack, IconButton, Input, Text, VStack } from '@chakra-ui/react';
import { LuCircleHelp, LuExternalLink, LuKeyRound, LuLink2, LuPlug, LuPlus, LuRefreshCw } from 'react-icons/lu';
import { Picker } from '../../components/Picker';
import { LabelWithInfo } from '../../components/LabelWithInfo';
import {
  crearConexion,
  createAuthorizationLink,
  isDiDi,
  getAuthorizationState,
  getCredentialsState,
  estadoDeLlave,
  saveCredentials,
  guardarLlave,
  retirarLlaveAnterior,
  tiendasDisponibles,
  type CredentialsState,
  type AuthorizationState,
  type EstadoDeLlave,
  type TiendaDePlataforma,
} from '../../api/plataformas';
import { DialogRoot, DialogBackdrop, DialogContent, DialogBody, DialogHeader, DialogTitle, DialogFooter } from '../../components/ui/dialog';
import { ApiError } from '../../api/client';
import { useSessionStore } from '../../stores/session';
import { can } from '../../app/permissions';
import { formatExpiryDay } from '../../utils/horaDelNegocio';

/**
 * Las piezas de «Conexión» (spec 107): el acceso a la app, la llave de los pedidos, la autorización
 * de DiDi y el alta de una tienda. Ninguna trae `Page`: las pinta `ConexionPage`, que ya está en uno,
 * y cada una recibe la plataforma de la pestaña elegida.
 */

// `platformName` es el nombre guardado (decide si es DiDi); `label`, el que se muestra (marca.ts).
export function Alta({ platformId, platformName, label: brandLabel, onListo }: { platformId: number; platformName: string; label?: string; onListo: () => void }) {
  const shown = brandLabel ?? platformName;
  // LA TIENDA SE ELIGE, NO SE TECLEA.
  //
  // El identificador es un UUID —`3806dacf-965d-4b09-91b6-6d40ad5e15db`— y es el único dato del
  // alta que una persona no puede producir de memoria ni deducir. Pedirlo escrito es lo que deja
  // fuera a quien nunca ha usado el sistema: no sabe qué es, ni de dónde sacarlo, ni si lo copió
  // bien. Se piden a la plataforma y se muestran por nombre y ciudad.
  const [tiendas, setTiendas] = useState<TiendaDePlataforma[] | null>(null);
  const [fallaTiendas, setFallaTiendas] = useState(false);
  // Sin acceso a la app no hay a quién pedirle la lista. Ofrecer «escribe el id a mano» en ese caso
  // manda a buscar un UUID que nadie sabe de dónde sacar, cuando lo que falta es conectar la app.
  const [noAccess, setNoAccess] = useState(false);
  // La plataforma es la de la pestaña: su id es el de ESTA empresa (`delivery_platforms.id` es por
  // empresa; una lista fija mandaría el de otra y la FK compuesta lo rechazaría sin decir por qué).
  const [storeId, setStoreId] = useState('');
  const [label, setLabel] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [manual, setManual] = useState(false);
  const [guardando, setGuardando] = useState(false);
  // DiDi no se elige de una lista: el sistema le pone su identificador y la tienda se autoriza en
  // DiDi después, desde «Tus tiendas».
  const didi = isDiDi(platformName);

  // Se piden al abrir el alta. `active` descarta la respuesta tardía: cambiar de pestaña con el alta
  // abierta desmonta este formulario, y sin la bandera la respuesta de la plataforma anterior
  // llegaría al final y dejaría en pantalla sus tiendas, listas para conectarse a la equivocada.
  useEffect(() => {
    if (didi) return;
    let active = true;
    tiendasDisponibles(platformId)
      .then((s) => { if (active) setTiendas(s); })
      .catch((e: unknown) => {
        if (!active) return;
        const codigo = e instanceof ApiError ? e.code : '';
        if (codigo === 'PLATFORM_NOT_CONFIGURED' || codigo === 'PLATFORM_CREDENTIALS_UNREADABLE') setNoAccess(true);
        else setFallaTiendas(true);
      });
    return () => { active = false; };
  }, [platformId, didi]);

  const yaConectada = !!tiendas?.find((s) => s.externalStoreId === storeId)?.alreadyAdded;

  const guardar = async () => {
    setGuardando(true);
    setError(null);
    try {
      await crearConexion({ platformId, externalStoreId: didi ? '' : storeId.trim(), label: label.trim() });
      setStoreId('');
      setLabel('');
      onListo();
    } catch {
      setError(didi ? 'No se pudo dar de alta. Intenta de nuevo en un momento.' : 'No se pudo dar de alta. Revisa que la tienda no esté registrada ya.');
    } finally {
      setGuardando(false);
    }
  };

  return (
    <Box borderWidth="1px" borderRadius="md" p={4}>
      <Text fontWeight="semibold" mb={3}>
        Conectar una tienda de {shown}
      </Text>
      <VStack align="stretch" gap={3}>
        {!didi && (
          <VStack align="stretch" gap={1}>
            <Text fontSize="sm" color="fg.muted">
              ¿Cuál de tus tiendas?
            </Text>
            {tiendas === null && !fallaTiendas && !noAccess && (
              <Text fontSize="sm" color="fg.muted">
                Buscando tus tiendas en la app…
              </Text>
            )}
            {noAccess && (
              <Text color="fg.warning">
                Primero conecta con {shown} arriba, en el acceso a la app.
              </Text>
            )}
            {tiendas !== null && tiendas.length > 0 && (
              <Picker
                value={storeId}
                options={tiendas.map((s) => ({
                  value: s.externalStoreId,
                  label: s.city ? `${s.name} — ${s.city}` : s.name,
                  // Marcada, NO escondida: quien la busca y no la encuentra cree que se equivocó
                  // de tienda en vez de entender que ya estaba.
                  hint: s.alreadyAdded ? 'Ya conectada' : undefined,
                }))}
                onChange={setStoreId}
                placeholder="Elige tu tienda…"
                title="Tus tiendas"
                size="lg"
              />
            )}
            {/* Se DEJA elegir y se dice por qué no se puede conectar. Ignorar el toque en silencio
                deja al operador tocando la misma fila sin entender qué pasa. */}
            {yaConectada && <Text color="fg.muted">Esa tienda ya está conectada.</Text>}
            {tiendas !== null && tiendas.length === 0 && (
              <Text fontSize="sm" color="fg.muted">
                Esa app no reporta ninguna tienda para este negocio.
              </Text>
            )}
            {/* La escritura a mano queda como salida, no como el camino: si la lista no carga, el
                alta no puede quedar bloqueada. */}
            {(fallaTiendas || manual) && (
              <>
                <Text fontSize="sm" color="fg.muted">
                  {fallaTiendas
                    ? 'No se pudo traer la lista. Escribe el ID de la tienda:'
                    : 'ID de la tienda:'}
                </Text>
                <Input value={storeId} onChange={(e) => setStoreId(e.target.value)} minH="44px" />
              </>
            )}
            {!fallaTiendas && !manual && !noAccess && (
              <Button variant="ghost" minH="44px" alignSelf="flex-start" onClick={() => setManual(true)}>
                <LuCircleHelp /> No veo mi tienda
              </Button>
            )}
          </VStack>
        )}
        {/* Sin conexión con la plataforma el alta no se puede terminar: el nombre y el botón esperan,
            y no le quitan a la tableta el alto que el formulario de arriba necesita. */}
        {!noAccess && (
        <>
        <VStack align="stretch" gap={1}>
          <Text fontSize="sm" color="fg.muted">
            Cómo la vas a llamar
          </Text>
          <Input
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            placeholder="Sucursal Centro"
            minH="44px"
          />
        </VStack>
        {error && <Text color="fg.error">{error}</Text>}
        <Button
          minH="44px"
          onClick={guardar}
          loading={guardando}
          disabled={(!didi && !storeId.trim()) || !label.trim() || yaConectada}
          alignSelf="flex-start"
        >
          <LuPlus /> Conectar
        </Button>
        </>
        )}
      </VStack>
    </Box>
  );
}

/**
 * El acceso a la app que el negocio registró en la plataforma: su Client ID y su Client Secret.
 *
 * Va por APP y antes que cualquier tienda: sin él no se puede ni pedir la lista de tiendas. Se
 * comprueba con la plataforma al guardar, y si no lo acepta no se guarda nada — un dedazo guardado
 * se descubriría con un pedido real esperando.
 *
 * EL SECRETO NO VUELVE A LA PANTALLA: el servidor solo dice cuál app (el Client ID no es secreto) y
 * si se puede usar. Con él se aceptan pedidos a nombre del negocio.
 */
export function PlatformConnection({ platformId, platformName: rawName, label, onSaved }: { platformId: number; platformName: string; label?: string; onSaved?: () => void }) {
  // Lo visible con el nombre de la marca; DiDi se reconoce por el nombre guardado.
  const platformName = label ?? rawName;
  const [estado, setEstado] = useState<CredentialsState | null>(null);
  const [editando, setEditando] = useState(false);
  const [clientId, setClientId] = useState('');
  const [secreto, setSecreto] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [guardando, setGuardando] = useState(false);
  const [ayuda, setAyuda] = useState(false);
  // El servidor solo deja escribir a quien tiene el acceso a las apps; el botón no se le ofrece a quien lo vería fallar.
  const canEdit = can('platforms.credentials', useSessionStore((s) => s.user));

  const cargar = useCallback(() => {
    getCredentialsState(platformId).then(setEstado).catch(() => setEstado(null));
  }, [platformId]);
  useEffect(cargar, [cargar]);

  // Cada plataforma nombra sus credenciales a su manera; se muestran como las escribe su portal.
  const didi = isDiDi(rawName);
  const idLabel = didi ? 'App ID' : 'Client ID';
  const secretLabel = didi ? 'App Secret' : 'Client Secret';
  // El tipo de app de Uber, con el nombre que se lee en su portal (en inglés). El cliente nunca ve
  // «Pruebas» (spec 107, R9); en DiDi basta con «tu app».
  const appHint = didi ? 'tu app' : `tu app de tipo ${estado?.environment === 'sandbox' ? 'Testing' : 'Production'}`;
  const steps = didi
    ? [
        'Entra a developer.didi-food.com con la cuenta de desarrollador del negocio.',
        'Abre «Administración de aplicaciones» y elige tu app.',
        'Copia el App ID y pégalo en su campo.',
        'Copia el App Secret y pégalo en su campo.',
        'Después conecta tu tienda abajo y autorízala en DiDi.',
      ]
    : [
        'Entra a developer.uber.com con la cuenta del negocio.',
        `Abre ${appHint} de la suite Eats Marketplace.`,
        'Revisa que tenga activados los permisos eats.store y eats.order.',
        'Copia el Client ID y pégalo en su campo.',
        'Copia el Client Secret. Solo se muestra al generarlo: si no lo guardaste, genera uno nuevo.',
      ];

  const cerrar = () => {
    setClientId('');
    setSecreto('');
    setEditando(false);
    setError(null);
  };

  const guardar = async () => {
    setGuardando(true);
    setError(null);
    try {
      await saveCredentials(platformId, { clientId, clientSecret: secreto });
      cerrar();
      cargar();
      // Las tiendas dependen de la conexión: la de DiDi esconde sus pasos mientras falte.
      onSaved?.();
    } catch (e) {
      // Lo tecleado SE QUEDA: corregir un campo no debe obligar a volver a copiar los dos.
      setError(rejectionMessage(e, platformName, appHint, idLabel, secretLabel));
    } finally {
      setGuardando(false);
    }
  };

  if (!estado?.available) return null;

  const missing = !estado.configured || estado.needsRecapture;
  const summary = !estado.configured
    ? 'Falta conectar'
    : estado.needsRecapture
      ? 'Las credenciales guardadas no sirven en este sistema · vuelve a capturarlas'
      : `Conectada · ${idLabel} termina en ${(estado.clientId ?? '').slice(-4)}`;
  const action = !estado.configured ? `Conectar con ${platformName}` : estado.needsRecapture ? 'Volver a capturar' : 'Cambiar credenciales';

  return (
    <Box borderBottomWidth="1px" py={3}>
      <HStack justify="space-between" wrap="wrap" gap={2}>
        <HStack gap={1}>
          <Text fontWeight="semibold">{platformName}</Text>
          <Text color={missing ? 'fg.warning' : 'fg.muted'}>· {summary}</Text>
          <IconButton aria-label={`Dónde encontrar las credenciales de ${platformName}`} size="sm" minH="44px" minW="44px" variant="ghost"
            onClick={() => setAyuda(true)}>
            <LuCircleHelp />
          </IconButton>
        </HStack>
        {!editando && canEdit && (
          <Button minH="44px" variant={missing ? 'solid' : 'outline'} onClick={() => setEditando(true)}>
            <LuPlug /> {action}
          </Button>
        )}
        {missing && !canEdit && (
          <Text fontSize="sm" color="fg.muted">Pídele a quien tenga el acceso a las apps que lo conecte.</Text>
        )}
      </HStack>

      {editando && (
        <VStack align="stretch" gap={2} mt={2}>
          {/* Etiqueta a la vista y no solo placeholder: al pegar, el placeholder desaparece y ya no
              se sabe cuál campo es cuál. Los nombres van en inglés porque así los muestra el tablero. */}
          <Text fontSize="sm" color="fg.muted">{idLabel}</Text>
          <Input
            autoComplete="off"
            spellCheck={false}
            aria-label={`${idLabel} de ${platformName}`}
            placeholder={idLabel}
            // El App ID de DiDi es un número de 19 dígitos: teclado numérico en la tableta.
            inputMode={didi ? 'numeric' : undefined}
            value={clientId}
            onChange={(e) => setClientId(e.target.value)}
            minH="44px"
          />
          <Text fontSize="sm" color="fg.muted">{secretLabel}</Text>
          <Input
            type="password"
            autoComplete="off"
            aria-label={`${secretLabel} de ${platformName}`}
            placeholder={secretLabel}
            value={secreto}
            onChange={(e) => setSecreto(e.target.value)}
            minH="44px"
          />
          {error && <Text color="fg.error">{error}</Text>}
          <HStack gap={2}>
            <Button minH="44px" variant="outline" onClick={cerrar}>
              Cancelar
            </Button>
            <Button minH="44px" onClick={guardar} loading={guardando} loadingText={`Comprobando con ${platformName}…`}
              disabled={!clientId.trim() || !secreto.trim()}>
              Comprobar y guardar
            </Button>
          </HStack>
        </VStack>
      )}

      <DialogRoot open={ayuda} onOpenChange={(e) => setAyuda(e.open)}>
        <DialogBackdrop />
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Dónde encontrar tus credenciales</DialogTitle>
          </DialogHeader>
          <DialogBody>
            <VStack align="stretch" gap={2}>
              <Text color="fg.muted">
                Necesitas una app de desarrollador de {platformName} registrada para tu negocio. Si no la
                tienes, pídesela a quien te instaló el sistema.
              </Text>
              {steps.map((step, i) => (
                <Text key={step}>
                  {i + 1}. {step}
                </Text>
              ))}
            </VStack>
          </DialogBody>
          <DialogFooter>
            <Button minH="44px" onClick={() => setAyuda(false)}>
              Entendido
            </Button>
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
    </Box>
  );
}

/** Qué corregir, en palabras de quien opera. Cada rechazo de la plataforma pide algo distinto. */
function rejectionMessage(e: unknown, platform: string, appHint: string, idLabel: string, secretLabel: string): string {
  switch (e instanceof ApiError ? e.code : '') {
    case 'PLATFORM_CREDENTIALS_REJECTED':
      return `${platform} no reconoce ese ${idLabel} y ${secretLabel}. Revisa que estén completos y que sean de ${appHint}.`;
    case 'PLATFORM_CREDENTIALS_MISSING_SCOPES':
      return `La app de ${platform} no tiene permiso para leer el menú y recibir pedidos. Pide ese acceso en el tablero de ${platform}.`;
    case 'PLATFORM_UNAVAILABLE':
      return `${platform} no respondió. No se guardó nada; intenta de nuevo en unos minutos.`;
    case 'KEY_SERVICE_UNAVAILABLE':
      return 'El servicio de seguridad no respondió. No se guardó nada; intenta de nuevo en unos minutos.';
    case 'VALIDATION':
      return `Revisa que pegaste el ${idLabel} y el ${secretLabel} completos, cada uno en su campo.`;
    case 'TOO_MANY_REQUESTS':
      return 'Demasiados intentos seguidos. Espera un minuto y vuelve a intentar.';
    default:
      return 'No se pudo guardar. Intenta de nuevo en un momento.';
  }
}

/**
 * La llave con la que se comprueba que un pedido lo mandó de verdad la app (spec 021).
 *
 * Una fila por APP, no por tienda: la llave es de la aplicación registrada en la plataforma y todas
 * las sucursales la comparten. Sin ella no entra ningún pedido, y nada más lo dice — la tienda sale
 * «Conectada» porque para leer el menú sí lo está.
 *
 * LA LLAVE NO VUELVE A LA PANTALLA. El servidor solo dice si hay; el campo se vacía al guardar y
 * nace vacío al cambiarla. Con esa llave se meten pedidos a la cocina, y lo que se relee desde la
 * tableta se filtra por una foto.
 */
export function LlaveDePedidos({ platformId, platformName, rotationOnly = false }: { platformId: number; platformName: string; rotationOnly?: boolean }) {
  const [estado, setEstado] = useState<EstadoDeLlave | null>(null);
  const [editando, setEditando] = useState(false);
  const [llave, setLlave] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [guardando, setGuardando] = useState(false);
  const [ayuda, setAyuda] = useState(false);
  // Cambiarla y retirar la anterior es solo del administrador; el servidor responde 403 al resto.
  const canEdit = can('platforms.credentials', useSessionStore((s) => s.user));

  const cargar = useCallback(() => {
    estadoDeLlave(platformId).then(setEstado).catch(() => setEstado(null));
  }, [platformId]);
  useEffect(cargar, [cargar]);

  const cerrar = () => {
    setLlave('');
    setEditando(false);
    setError(null);
  };

  const guardar = async () => {
    setGuardando(true);
    setError(null);
    try {
      await guardarLlave(platformId, llave);
      cerrar();
      cargar();
    } catch {
      setError('No se pudo guardar. Vuelve a copiar la llave completa del tablero de la app.');
    } finally {
      setGuardando(false);
    }
  };

  const retirar = async () => {
    await retirarLlaveAnterior(platformId).catch(() => undefined);
    cargar();
  };

  if (estado === null) return null;
  // En DiDi la llave ES el secreto de la app y se guarda con él: esta fila solo aparece a media
  // rotación, para retirar el secreto anterior.
  if (rotationOnly && !estado.rotating) return null;

  return (
    <Box borderBottomWidth="1px" py={3}>
      <HStack justify="space-between" wrap="wrap" gap={2}>
        <HStack gap={1}>
          <Text fontWeight="semibold">{rotationOnly ? `App Secret anterior de ${platformName}` : `Pedidos de ${platformName}`}</Text>
          <Text color={estado.configured && !estado.needsRecapture ? 'fg.muted' : 'fg.warning'}>
            ·{' '}
            {rotationOnly
              ? 'sigue activo'
              : !estado.configured
                ? 'Falta la llave para recibir pedidos'
                : estado.needsRecapture
                  ? 'Hay que volver a poner la llave'
                  : 'Recibe pedidos'}
          </Text>
          {!rotationOnly && (
            <IconButton aria-label="Dónde encontrar la llave" size="sm" minH="44px" minW="44px" variant="ghost"
              onClick={() => setAyuda(true)}>
              <LuCircleHelp />
            </IconButton>
          )}
        </HStack>
        {!editando && canEdit && !rotationOnly && (
          <Button minH="44px" variant="outline" onClick={() => setEditando(true)}>
            <LuKeyRound /> {estado.configured ? 'Cambiar la llave' : 'Poner la llave'}
          </Button>
        )}
      </HStack>

      {!canEdit && !rotationOnly && (!estado.configured || estado.needsRecapture) && (
        <Text fontSize="sm" color="fg.muted" mt={1}>Pídele a quien tenga el acceso a las apps que la ponga.</Text>
      )}

      {estado.rotating && !editando && canEdit && (
        <HStack justify="space-between" wrap="wrap" gap={2} mt={2}>
          <Text fontSize="sm" color="fg.muted">
            {rotationOnly
              ? 'DiDi todavía puede mandar pedidos con el App Secret anterior. Retíralo cuando ya hayas cambiado el secreto en el portal de DiDi.'
              : 'La llave anterior sigue sirviendo. Retírala cuando la app ya use la nueva.'}
          </Text>
          <Button minH="44px" variant="ghost" onClick={retirar}>
            {rotationOnly ? 'Retirar el anterior' : 'Retirar la anterior'}
          </Button>
        </HStack>
      )}

      {editando && (
        <VStack align="stretch" gap={2} mt={2}>
          {(() => {
            const campo = (
              <Input
                type="password"
                autoComplete="off"
                aria-label={`Llave de firma de ${platformName}`}
                placeholder="Pega aquí la llave"
                value={llave}
                onChange={(e) => setLlave(e.target.value)}
                minH="44px"
                flex="1"
              />
            );
            return estado.configured ? (
              <LabelWithInfo label="Qué pasa con la llave actual" info="La llave actual sigue sirviendo hasta que retires la anterior.">
                {campo}
              </LabelWithInfo>
            ) : campo;
          })()}
          {error && <Text color="fg.error">{error}</Text>}
          <HStack gap={2}>
            <Button minH="44px" variant="outline" onClick={cerrar}>
              Cancelar
            </Button>
            <Button minH="44px" onClick={guardar} loading={guardando} disabled={!llave.trim()}>
              Guardar la llave
            </Button>
          </HStack>
        </VStack>
      )}

      <DialogRoot open={ayuda} onOpenChange={(e) => setAyuda(e.open)}>
        <DialogBackdrop />
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Dónde encontrar la llave</DialogTitle>
          </DialogHeader>
          <DialogBody>
            <VStack align="stretch" gap={2}>
              <Text>1. Entra al tablero de desarrolladores de {platformName} con la cuenta del negocio.</Text>
              <Text>2. Abre tu aplicación y ve a la sección de webhooks.</Text>
              <Text>3. Copia la llave de firma (Signing Key) y pégala aquí.</Text>
            </VStack>
          </DialogBody>
          <DialogFooter>
            <Button minH="44px" onClick={() => setAyuda(false)}>
              Entendido
            </Button>
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
    </Box>
  );
}

/**
 * La tienda de DiDi se liga con un enlace de DiDi que abre su gerente (spec 105). Mientras no esté
 * ligada, la fila ofrece solo los dos pasos —autorizar y comprobar—; ligada, dice hasta cuándo
 * dura el acceso y ofrece emparejar como cualquier tienda.
 *
 * El enlace se pide al saber que falta autorizar, no al tocar: abrir una pestaña después de esperar
 * una respuesta lo bloquea el navegador como ventana emergente.
 */
export function DiDiAuthorization({ connectionId, conectada, onMatch }: { connectionId: number; conectada: boolean; onMatch: () => void }) {
  const [estado, setEstado] = useState<AuthorizationState | 'error' | null>(null);
  const [link, setLink] = useState<string | null>(null);
  const [checking, setChecking] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  const expired = estado !== null && estado !== 'error' && estado.linked && !!estado.expiresAt && new Date(estado.expiresAt) <= new Date();
  const linked = estado !== null && estado !== 'error' && estado.linked && !expired;

  // La consulta más reciente es la que manda: una respuesta tardía de la consulta inicial no regresa
  // a «Falta autorizar» una tienda que «Ya autoricé» acaba de ver ligada.
  const requestSeq = useRef(0);
  useEffect(() => {
    if (!conectada) return;
    const requestId = ++requestSeq.current;
    getAuthorizationState(connectionId)
      .then((e) => { if (requestSeq.current === requestId) setEstado(e); })
      .catch(() => { if (requestSeq.current === requestId) setEstado('error'); });
  }, [connectionId, conectada]);

  // El enlace se pide UNA vez por tienda sin autorizar (cuenta contra un límite por hora); si falla,
  // «Ya autoricé» lo vuelve a intentar.
  const [linkAttempt, setLinkAttempt] = useState(0);
  const needsAuthorization = conectada && estado !== null && !linked;
  useEffect(() => {
    if (!needsAuthorization) return;
    let active = true;
    createAuthorizationLink(connectionId)
      .then((u) => { if (active) setLink(u); })
      .catch(() => { if (active) setNotice('No se pudo preparar el enlace de DiDi. Toca «Ya autoricé» para reintentar.'); });
    return () => { active = false; };
  }, [connectionId, needsAuthorization, linkAttempt]);

  const check = async () => {
    setChecking(true);
    setNotice(null);
    if (!link) setLinkAttempt((n) => n + 1);
    const requestId = ++requestSeq.current;
    try {
      const e = await getAuthorizationState(connectionId);
      if (requestSeq.current !== requestId) return;
      setEstado(e);
      if (!e.linked) setNotice('DiDi todavía no confirma la autorización. Termina el paso en DiDi y vuelve a intentar en medio minuto.');
    } catch {
      setEstado('error');
      setNotice('No se pudo consultar a DiDi. Intenta de nuevo en un momento.');
    } finally {
      setChecking(false);
    }
  };

  if (!conectada) {
    return <Text fontSize="sm" color="fg.warning">Falta conectar con DiDi</Text>;
  }
  if (estado === null) {
    return <Text fontSize="sm" color="fg.muted">Consultando DiDi…</Text>;
  }
  if (linked) {
    return (
      <HStack gap={2} wrap="wrap">
        <Text fontSize="sm" color="fg.muted">
          Ligada{estado.expiresAt ? ` · el acceso vence el ${formatExpiryDay(estado.expiresAt)}` : ''}
        </Text>
        <Button minH="44px" variant="outline" onClick={onMatch}>
          <LuLink2 /> Emparejar
        </Button>
      </HStack>
    );
  }
  return (
    <VStack align="end" gap={1}>
      <Text fontSize="sm" color="fg.warning">
        {expired ? 'El acceso venció · autoriza de nuevo' : estado === 'error' ? 'No se pudo consultar a DiDi' : 'Falta autorizar en DiDi'}
      </Text>
      <HStack gap={2} wrap="wrap" justify="end">
        <Button asChild minH="44px" disabled={!link}>
          <a href={link ?? undefined} target="_blank" rel="noopener noreferrer" aria-disabled={!link}>
            <LuExternalLink /> Autorizar en DiDi
          </a>
        </Button>
        <Button minH="44px" variant="outline" onClick={check} loading={checking} loadingText="Comprobando…">
          <LuRefreshCw /> Ya autoricé
        </Button>
      </HStack>
      {notice && <Text fontSize="sm" color="fg.muted" textAlign="end">{notice}</Text>}
    </VStack>
  );
}
