import { useState } from 'react';
import { useNavigate } from 'react-router';
import { Box, Text, Input, Button, VStack, HStack, Center, Spinner, InputGroup, Table } from '@chakra-ui/react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { posApi } from '../../api/pos';
import { backofficeApi } from '../../api/backoffice';
import { toaster } from '../../components/ui/toaster';
import { mensajeDeError } from '../../api/mensajes';
import { Picker } from '../../components/Picker';
import { Interruptor } from '../../components/Interruptor';
import { LabelWithInfo } from '../../components/LabelWithInfo';
import { CobrarSinAbrirCaja } from '../../shared/CobrarSinAbrirCaja';
import { InstallAppSection } from '../../shared/pwa/InstallAppSection';
import { AttendanceSettingsSection } from './AttendanceSettingsSection';
import { InventorySettingsSection } from './InventorySettingsSection';
import { CostSettingsSection } from './CostSettingsSection';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';
import { ZONAS_MEXICO } from './zonas';
import { montoTecleado } from '../../domain/numeros';
import { LuGlobe, LuPackage, LuShoppingCart, LuStore, LuUsers, LuWallet, LuCalculator, LuMapPin, LuBell } from 'react-icons/lu';
import { SettingsLayout, type SeccionDeAjustes } from './settings/SettingsLayout';
import { VentaEnWebSection } from './settings/VentaEnWebSection';
import { BranchCodesSection } from './settings/BranchCodesSection';
import { IncomingAlertSection } from './settings/IncomingAlertSection';

// Los tres momentos en los que se puede limpiar la lista de entregados. El texto dice QUÉ pasa, no
// por qué: el porqué de cada uno es una decisión del dueño, no algo que el operador tenga que leer
// cada vez que abre los ajustes.
const CORTES = [
  { value: 'medianoche', label: 'A medianoche' },
  { value: 'turno', label: 'Al abrir el siguiente turno' },
  { value: 'cierre_de_caja', label: 'Al cerrar la caja' },
];

// Con qué se nombra cada pedido. Las etiquetas dicen cuántos son porque es lo que decide: con una
// lista más corta, el mismo nombre vuelve antes.
const ESQUEMAS = [
  { value: 'razas', label: 'Razas de gato (88 nombres)' },
  { value: 'animales', label: 'Animales (100 nombres)' },
];

// Ajustes de negocio (admin/gerente). Hoy solo el costo de envío por defecto; el backend es
// la autoridad (el PUT exige rol) — esta pantalla es la UX para editarlo.
export function BusinessSettingsPage() {
  const user = useSessionStore((s) => s.user);
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { data, isLoading } = useQuery({ queryKey: ['business-settings'], queryFn: posApi.businessSettings });
  // La lista COMPLETA, con los apagados: es la pantalla desde la que se vuelven a encender.
  const { data: methods } = useQuery({ queryKey: ['payment-methods', 'all'], queryFn: posApi.allPaymentMethods });
  // null = sin edición local todavía: refleja el valor cargado. Evita el useEffect+setState
  // (cascading renders) para sincronizar el input con la query.
  const [fee, setFee] = useState<string | null>(null);
  const feeValue = fee ?? data?.deliveryFee ?? '';
  const [tz, setTz] = useState<string | null>(null);
  const tzValue = tz ?? data?.timezone ?? 'America/Mexico_City';
  const [corte, setCorte] = useState<string | null>(null);
  const [esquema, setEsquema] = useState<string | null>(null);

  const { data: company } = useQuery({ queryKey: ['company'], queryFn: posApi.company });
  const [coName, setCoName] = useState<string | null>(null);
  const [coSlug, setCoSlug] = useState<string | null>(null);
  const nameValue = coName ?? company?.name ?? '';
  const slugValue = coSlug ?? company?.slug ?? '';

  const saveCompany = useMutation({
    mutationFn: () => posApi.updateCompany(nameValue.trim(), slugValue.trim()),
    onSuccess: (c) => {
      qc.setQueryData(['company'], c);
      toaster.create({ title: 'Empresa actualizada', description: `Ahora todo el equipo entra como usuario@${c.slug}.`, type: 'success' });
    },
    onError: (e) => toaster.create({ title: 'No se pudo actualizar', description: String(e), type: 'error' }),
  });

  const guardarCiego = useMutation({
    mutationFn: (blindCashCount: boolean) => posApi.updateArqueoCiego(blindCashCount),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['business-settings'] });
      qc.invalidateQueries({ queryKey: ['cash'] });
    },
    onError: (e) => toaster.create({ title: 'No se pudo cambiar', description: mensajeDeError(e), type: 'error' }),
  });

  // Un solo mutador para los tres interruptores, y manda SOLO el que cambió: el servidor deja lo
  // demás como está. Mandar los tres cada vez haría que apagar uno pisara los otros dos.
  const cambiarMetodo = useMutation({
    mutationFn: (v: { id: number; flags: { autoDeclare?: boolean; isActive?: boolean; affectsCashDrawer?: boolean } }) =>
      backofficeApi.updatePaymentMethod(v.id, v.flags),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['payment-methods'] }),
    onError: (e) => toaster.create({ title: 'No se pudo cambiar el método', description: mensajeDeError(e), type: 'error' }),
  });

  const saveTz = useMutation({
    mutationFn: () => posApi.updateTimezone(tzValue),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['business-settings'] });
      toaster.create({ title: 'Zona horaria guardada', type: 'success' });
    },
    onError: (e: unknown) => toaster.create({
      title: 'No se pudo guardar la zona',
      description: e instanceof Error ? e.message : String(e),
      type: 'error',
    }),
  });

  const saveCorte = useMutation({
    mutationFn: () => posApi.updateCorteDeVista(corte ?? data?.corteDeVista ?? 'medianoche'),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['business-settings'] });
      // Y la lista de entregados, que es lo que el ajuste acaba de cambiar: sin esto el operador
      // guarda y no ve nada distinto hasta el siguiente refresco.
      qc.invalidateQueries({ queryKey: ['orders', 'delivered'] });
      toaster.create({ title: 'Guardado', type: 'success' });
    },
    onError: (e: unknown) => toaster.create({
      title: 'No se pudo guardar',
      description: e instanceof Error ? e.message : String(e),
      type: 'error',
    }),
  });

  const saveEsquema = useMutation({
    mutationFn: () => posApi.updateFolioScheme(esquema ?? data?.folioScheme ?? 'razas'),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['business-settings'] });
      // Y la lista de nombres que el punto de venta propone: sin esto las cuentas nuevas seguirían
      // bautizándose con la lista anterior hasta recargar la aplicación.
      qc.invalidateQueries({ queryKey: ['pos', 'folio-names'] });
      toaster.create({ title: 'Guardado', type: 'success' });
    },
    onError: (e: unknown) => toaster.create({
      title: 'No se pudo guardar',
      description: e instanceof Error ? e.message : String(e),
      type: 'error',
    }),
  });

  const save = useMutation({
    mutationFn: () => posApi.updateBusinessSettings(Math.max(0, montoTecleado(feeValue) ?? 0)),
    onSuccess: (bs) => {
      qc.setQueryData(['business-settings'], bs);
      qc.invalidateQueries({ queryKey: ['business-settings'] });
      toaster.create({ title: 'Ajustes guardados', type: 'success' });
    },
    onError: (e) => toaster.create({ title: 'Error', description: String(e), type: 'error' }),
  });

  if (isLoading) return <Center h="60vh"><Spinner size="xl" /></Center>;

  // Spec 092: secciones con menú lateral (maqueta «Ajustes del negocio»). Cada ajuste vive en una sola
  // sección y se comporta igual que antes; Inventario y Personal aparecen solo con su permiso.
  const secciones: SeccionDeAjustes[] = [
    { id: 'negocio', label: 'Negocio', icon: LuStore, resumen: 'Nombre, zona horaria, instalar en esta tablet', contenido: (
      <VStack align="stretch" gap={6}>
      <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
        <Box mb={3}>
          <LabelWithInfo label="Qué es el código de la empresa" info={<>Lo que va después de la @ al iniciar sesión: usuario@<b>{slugValue || 'tu-negocio'}</b>. Cambiarlo cambia cómo entra todo el equipo (2 a 40 letras minúsculas, números o guiones).</>}>
            <Text fontWeight="700">Identidad de la empresa</Text>
          </LabelWithInfo>
        </Box>
        <VStack align="stretch" gap={3} maxW="360px">
          <Input minH="44px" placeholder="Nombre del negocio" value={nameValue} onChange={(e) => setCoName(e.target.value)} />
          <InputGroup startElement="@">
            <Input minH="44px" placeholder="tu-negocio" value={slugValue} autoCapitalize="none"
              onChange={(e) => setCoSlug(e.target.value.toLowerCase())} />
          </InputGroup>
          {/* Guardar no pide confirmación y cambia cómo entra todo el equipo: con la explicación
              detrás del (i), esto se dice en cuanto el código cambia. */}
          {company && slugValue.trim() && slugValue.trim() !== company.slug && (
            <Text fontSize="sm" color="orange.600">Al guardar, todo el equipo entra como usuario@{slugValue.trim()}.</Text>
          )}
          <Button alignSelf="start" loading={saveCompany.isPending}
            disabled={!nameValue.trim() || slugValue.trim().length < 2}
            onClick={() => saveCompany.mutate()}>Guardar empresa</Button>
        </VStack>
      </Box>
      <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
        <Box mb={3}>
          <LabelWithInfo label="Qué define la zona horaria" info="Define a qué día pertenece cada venta, corte y gasto. Cámbiala solo si el negocio opera en otro huso.">
            <Text fontWeight="700">Zona horaria</Text>
          </LabelWithInfo>
        </Box>
        <HStack gap={2} align="end" flexWrap="wrap">
          <Box flex="1" minW="260px">
            {/* Picker táctil, no <select> nativo: en una tablet de 7" el desplegable del
                sistema tapa la pantalla con renglones de 20px. Ver la constitución. */}
            <Picker
              size="lg"
              value={tzValue}
              onChange={setTz}
              options={ZONAS_MEXICO.map((z) => ({ value: z.value, label: z.label }))}
              title="Zona horaria del negocio"
            />
          </Box>
          <Button size="lg" loading={saveTz.isPending} onClick={() => saveTz.mutate()}>
            Guardar zona
          </Button>
        </HStack>
        {/* El aviso solo aparece cuando de verdad se está cambiando. Todas las horas de todas las
            pantallas se mueven de golpe, y sin decirlo antes se lee como que los datos se
            corrompieron. Las dos frases importan: la primera explica lo que se va a ver, la segunda
            desactiva el miedo de que se haya movido dinero. */}
        {tz && tz !== data?.timezone && (
          <Text mt={3} fontSize="sm" color="orange.600">
            Al guardar, las horas que muestran las pantallas y los tickets cambian a la nueva zona.
            Las ventas ya registradas no cambian de día ni de corte.
          </Text>
        )}
      </Box>
      <InstallAppSection />
      </VStack>
    ) },
    { id: 'mostrador', label: 'Venta en mostrador', icon: LuShoppingCart, resumen: 'Nombres de los pedidos, entregados, costo de envío', contenido: (
      <VStack align="stretch" gap={6}>
      <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
        <Box mb={3}>
          <LabelWithInfo label="Qué son los nombres de los pedidos" info="Con qué se nombra cada pedido para cantarlo en cocina. Se usan todos los nombres de la lista antes de repetir alguno. Los pedidos ya vendidos conservan el nombre con el que salieron.">
            <Text fontWeight="700">Nombres de los pedidos</Text>
          </LabelWithInfo>
        </Box>
        <HStack gap={2} align="end" flexWrap="wrap">
          <Box flex="1" minW="260px">
            <Picker
              size="lg"
              value={esquema ?? data?.folioScheme ?? 'razas'}
              onChange={setEsquema}
              options={ESQUEMAS}
              title="¿Con qué se nombran los pedidos?"
            />
          </Box>
          <Button size="lg" loading={saveEsquema.isPending} onClick={() => saveEsquema.mutate()}>
            Guardar
          </Button>
        </HStack>
      </Box>
      <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
        <Box mb={3}>
          <LabelWithInfo label="Qué son los pedidos entregados en pantalla" info="Hasta cuándo se siguen viendo los pedidos que ya entregaste. No cambia de qué día es una venta.">
            <Text fontWeight="700">Pedidos entregados en pantalla</Text>
          </LabelWithInfo>
        </Box>
        <HStack gap={2} align="end" flexWrap="wrap">
          <Box flex="1" minW="260px">
            {/* size="lg": el default del componente es `md`, que en Chakra mide 40px — por debajo
                del piso de 44 con el que un dedo acierta a la primera. Y el botón de guardar que va
                a su lado ya mide 44, así que la fila se veía disparejа. */}
            <Picker
              size="lg"
              value={corte ?? data?.corteDeVista ?? 'medianoche'}
              onChange={setCorte}
              options={CORTES}
              title="¿Cuándo se limpian los entregados?"
            />
          </Box>
          <Button size="lg" loading={saveCorte.isPending} onClick={() => saveCorte.mutate()}>
            Guardar
          </Button>
        </HStack>
      </Box>
      <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
        <Box mb={3}>
          <LabelWithInfo label="Qué es el costo de envío" info="Se agrega automáticamente al cobrar un pedido a domicilio (el operador puede ajustarlo o ponerlo en 0 en cada pedido).">
            <Text fontWeight="700">Costo de envío</Text>
          </LabelWithInfo>
        </Box>
        <HStack gap={3} align="end">
          <Box flex="1" maxW="220px">
            <InputGroup startElement="$">
              <Input size="lg" type="number" inputMode="decimal" min={0} value={feeValue}
                onChange={(e) => setFee(e.target.value)} />
            </InputGroup>
          </Box>
          <Button size="lg" loading={save.isPending} onClick={() => save.mutate()}>
            Guardar
          </Button>
        </HStack>
      </Box>
      </VStack>
    ) },
    { id: 'sucursales', label: 'Sucursales', icon: LuMapPin, resumen: 'Código con el que empieza la referencia de cada pedido', contenido: <BranchCodesSection /> },
    { id: 'web', label: 'Venta en web', icon: LuGlobe, resumen: 'Menú en línea: enlace, código QR, nombre y color', contenido: <VentaEnWebSection /> },
    { id: 'caja', label: 'Caja', icon: LuWallet, resumen: 'Cobrar sin abrir caja, métodos de cobro, contar sin ver lo esperado', contenido: (
      <VStack align="stretch" gap={6}>
      <CobrarSinAbrirCaja />
      <Box borderWidth="1px" borderColor="border" borderRadius="lg" p={5}>
        {/* EL ARQUEO CIEGO, arriba de los métodos: es política del negocio y cambia cómo se ve el
            cierre entero, no la configuración de un método. */}
        <HStack justify="space-between" align="center" mb={4} gap={4}>
          <Box>
            <LabelWithInfo label="Qué hace contar sin ver lo esperado" info="Quien cuenta el cajón no ve cuánto debería haber. La diferencia aparece al confirmar el cierre.">
              <Text fontWeight="700">Contar sin ver lo esperado</Text>
            </LabelWithInfo>
            {data?.chargeWithoutRegister && (
              <Text fontSize="sm" color="fg.warning">No aplica mientras se cobre sin abrir caja.</Text>
            )}
          </Box>
          <Interruptor checked={data?.blindCashCount ?? false} aria-label="Contar sin ver lo esperado"
            onCheckedChange={(e) => guardarCiego.mutate(e.checked)} />
        </HStack>

        <Text fontWeight="700" mb={1}>Métodos de cobro</Text>
        <Text fontSize="sm" color="fg.muted" mb={3}>
          <b>Activo</b>: se ofrece al cobrar. <b>Va al cajón</b>: su efectivo entra al cajón y se
          cuenta con él — apágalo si el repartidor de la app se lleva el dinero.
          <b> Automático</b>: se declara solo al cerrar, sin capturarlo.
        </Text>
        {/* UNA TABLA Y NO UNA LISTA DE INTERRUPTORES SUELTOS: el ancho útil de esta página es ~520
            px (`<Page maxW="560px">` con su padding), donde no caben tres pares de etiqueta +
            control por renglón. En la tabla la etiqueta vive una vez, en el encabezado. */}
        <Box borderWidth="1px" borderColor="border" borderRadius="lg" overflowX="auto">
          <Table.Root size="sm">
            <Table.Header><Table.Row>
              <Table.ColumnHeader>Método</Table.ColumnHeader>
              <Table.ColumnHeader textAlign="center">Activo</Table.ColumnHeader>
              <Table.ColumnHeader textAlign="center">Va al cajón</Table.ColumnHeader>
              <Table.ColumnHeader textAlign="center">Automático</Table.ColumnHeader>
            </Table.Row></Table.Header>
            <Table.Body>
              {(methods?.items ?? []).map((m) => (
                <Table.Row key={m.id}>
                  <Table.Cell color={m.isActive ? undefined : 'fg.muted'}>{m.name}</Table.Cell>
                  {/* «Activo» primero y en su propia columna: es el único de los tres con efecto
                      inmediato en el mostrador —apagarlo saca el método del cobro— y pegado a los
                      otros dos, un dedo que falla por milímetros deja de cobrar a media jornada. */}
                  <Table.Cell textAlign="center">
                    <Interruptor checked={m.isActive} aria-label={`${m.name} activo`}
                      onCheckedChange={(e) => cambiarMetodo.mutate({ id: m.id, flags: { isActive: e.checked } })} />
                  </Table.Cell>
                  {/* Solo lo que se cobra en billetes puede entrar al cajón. Un interruptor que
                      el servidor va a rechazar es un toque que el operador paga para nada. */}
                  <Table.Cell textAlign="center">
                    {m.isCash ? (
                      <Interruptor checked={m.affectsCashDrawer} aria-label={`${m.name} va al cajón`}
                        onCheckedChange={(e) => cambiarMetodo.mutate({ id: m.id, flags: { affectsCashDrawer: e.checked } })} />
                    ) : (
                      <Text fontSize="sm" color="fg.muted">—</Text>
                    )}
                  </Table.Cell>
                  {/* Y el efectivo no se auto-declara, caiga en nuestro cajón o se lo lleve el
                      repartidor: declararlo solo haría que un faltante nunca aparezca. */}
                  <Table.Cell textAlign="center">
                    {m.isCash ? (
                      <Text fontSize="sm" color="fg.muted">—</Text>
                    ) : (
                      <Interruptor checked={m.autoDeclare} aria-label={`${m.name} automático`}
                        onCheckedChange={(e) => cambiarMetodo.mutate({ id: m.id, flags: { autoDeclare: e.checked } })} />
                    )}
                  </Table.Cell>
                </Table.Row>
              ))}
            </Table.Body>
          </Table.Root>
        </Box>
      </Box>

      <Box borderWidth="1px" borderRadius="lg" p={4}>
        <Text fontWeight="700">Caja</Text>
        <Text fontSize="sm" color="fg.muted" mb={2}>Fondo fijo, arqueo, terminales y cierre: en Caja → Administrar.</Text>
        <Button minH="44px" variant="outline" onClick={() => navigate('/caja/administrar')}>Ir a Caja → Administrar</Button>
      </Box>
      </VStack>
    ) },
    // El sonido del aviso de pedido entrante (spec 112, maqueta C): de toda la empresa, con el permiso de la página.
    { id: 'aviso', label: 'Aviso de pedidos', icon: LuBell, resumen: 'Sonido de cada plataforma, cada cuánto se repite y volumen', contenido: <IncomingAlertSection /> },
    // La merma general es del menú, no del almacén (spec 096): sección propia con menu.configure.
    ...(can('menu.configure', user) ? [{ id: 'costos', label: 'Costos', icon: LuCalculator, resumen: 'Merma al preparar', contenido: <CostSettingsSection /> }] : []),
    ...(can('inventory.configure', user) ? [{ id: 'inventario', label: 'Inventario', icon: LuPackage, resumen: 'Costeo, lugares de conteo, merma', contenido: <InventorySettingsSection /> }] : []),
    ...(can('attendance.configure', user) ? [{ id: 'personal', label: 'Personal', icon: LuUsers, resumen: 'Asistencia', contenido: <AttendanceSettingsSection /> }] : []),
  ];

  return <SettingsLayout secciones={secciones} />;
}
