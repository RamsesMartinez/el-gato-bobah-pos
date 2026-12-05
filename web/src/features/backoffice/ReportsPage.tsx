import {
  Box, Heading, SimpleGrid, Table, Center, Spinner, Text, Stat, HStack, Tabs,
} from '@chakra-ui/react';
import { useQuery } from '@tanstack/react-query';
import { backofficeApi, type ReportPreset } from '../../api/backoffice';
import { money } from '../../utils/format';
import { round2 } from '../../domain/cobro';
import { Page } from '../../components/Page';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';
import { AuditLogTab } from './AuditLogTab';
import { RangoDeFechas } from '../../components/RangoDeFechas';
import { textoDelPeriodo, validarRango } from '../../domain/rangoDeFechas';
import { usePeriodo } from '../../hooks/usePeriodo';
import { useHoraDelNegocio } from '../../hooks/useHoraDelNegocio';
import { diaCorto } from '../../utils/horaDelNegocio';

const PRESETS = [
  { id: '30d', label: '30 días' },
  { id: 'semana', label: 'Semana' },
];

// ReportsPage es /reportes. Con permiso de bitácora gana una pestaña «Bitácora» (spec 033); sin él
// se ve como siempre, sin una fila de pestañas que le quite alto.
export function ReportsPage() {
  const user = useSessionStore((s) => s.user);
  if (!can('audit.view', user)) {
    return <Page maxW="1150px"><ReportesDeVentas /></Page>;
  }
  return (
    <Page maxW="1150px" fill>
      <Tabs.Root defaultValue="ventas" display="flex" flexDirection="column" flex="1" minH={0}>
        <Tabs.List>
          <Tabs.Trigger value="ventas" minH="44px">Ventas</Tabs.Trigger>
          <Tabs.Trigger value="bitacora" minH="44px">Bitácora</Tabs.Trigger>
        </Tabs.List>
        <Tabs.Content value="ventas" flex="1" minH={0} overflowY="auto" px={0}><ReportesDeVentas /></Tabs.Content>
        <Tabs.Content value="bitacora" flex="1" minH={0} display="flex" flexDirection="column" px={0}><AuditLogTab /></Tabs.Content>
      </Tabs.Root>
    </Page>
  );
}

function ReportesDeVentas() {
  const horaNegocio = useHoraDelNegocio();
  const hoyDelNegocio = horaNegocio.diaDelNegocio(new Date());
  const elegido = usePeriodo(hoyDelNegocio);
  const { desde, hasta } = elegido;

  // Las fechas viajan SOLO con el rango libre: el servidor rechaza un `from` que el preset no va a
  // usar, porque aceptarlo en silencio es contestar un periodo que nadie pidió. El mes viaja como
  // rango: el preset 'mes' del servidor solo conoce el mes en curso.
  const esRango = elegido.preset === 'rango' || elegido.preset === 'mes';
  const preset = (esRango ? 'rango' : elegido.preset) as ReportPreset;
  const rangoInvalido = esRango ? validarRango(desde, hasta, hoyDelNegocio) : null;
  const periodo = { preset, ...(esRango ? { from: desde, to: hasta } : {}) };
  const puedeConsultar = rangoInvalido === null;

  // Las tres consultas comparten la MISMA llave de periodo. Es lo que impide que la pantalla acabe
  // mezclando dos rangos: si una se quedara con el suyo, sus cifras seguirían pintadas junto a las
  // de la otra sin nada que lo delate.
  // `placeholderData` conserva lo del periodo ANTERIOR mientras el rango está a medias. Sin él, la
  // pantalla caía a `Ventas $0.00 · Pedidos 0 · Propinas $0.00`, con las tablas vacías y sin el
  // renglón del periodo — y sin spinner, porque con la consulta deshabilitada `isLoading` es falso.
  // Tres ceros con aspecto de cifra son peor que un error: se leen como un día sin ventas.
  const sales = useQuery({
    queryKey: ['report', 'sales', periodo],
    queryFn: () => backofficeApi.reportSales(periodo),
    placeholderData: (previa) => previa,
    enabled: puedeConsultar,
  });
  const margins = useQuery({
    queryKey: ['report', 'margins', periodo],
    queryFn: () => backofficeApi.reportMargins(periodo),
    placeholderData: (previa) => previa,
    enabled: puedeConsultar,
  });
  const sold = useQuery({
    queryKey: ['report', 'products-sold', periodo],
    queryFn: () => backofficeApi.reportProductsSold(periodo),
    placeholderData: (previa) => previa,
    enabled: puedeConsultar,
  });
  const tips = useQuery({
    queryKey: ['report', 'tips', periodo],
    queryFn: () => backofficeApi.reportTips(periodo),
    placeholderData: (previa) => previa,
    enabled: puedeConsultar,
  });

  const rango = sales.data?.range;

  const totalRevenue = sales.data?.byDay.reduce((s, d) => s + Number(d.revenue), 0) ?? 0;
  const totalCobrado = round2(sales.data?.byMethod.reduce((s, m) => s + Number(m.total), 0) ?? 0);
  const totalOrders = sales.data?.byDay.reduce((s, d) => s + d.orders, 0) ?? 0;
  const totalTips = tips.data?.byEmployee.reduce((s, e) => s + Number(e.tips), 0) ?? 0;

  return (
    <Box>
      <HStack justify="space-between" align="baseline" mb={2} flexWrap="wrap">
        <Heading size="lg">Reportes</Heading>
        {/* El periodo que el SERVIDOR consultó, no el que la pantalla cree haber pedido. El
            encabezado decía "últimos 30 días" fijo, y lo seguía diciendo con cualquier rango. */}
        {rango && (
          <Text fontSize="sm" color="fg.muted">
            {textoDelPeriodo(rango.from, rango.to)}
          </Text>
        )}
      </HStack>

      <Box mb={3}>
        <RangoDeFechas
          presets={PRESETS}
          preset={elegido.preset}
          onPreset={elegido.setPreset}
          desde={desde}
          hasta={hasta}
          onRango={elegido.setRango}
          hoy={hoyDelNegocio}
        />
      </Box>

      {sales.isLoading && <Center py={10}><Spinner size="xl" /></Center>}

      <HStack mb={4} flexWrap="wrap">
        {/* Dos cifras distintas y rotuladas (spec 029): lo cobrado neto es lo que se factura y sale de
            los medios del servidor; lo vendido es el importe de los pedidos, con lo por cobrar. Una
            sola tarjeta «Ventas» con lo vendido contradecía a los medios de abajo sin explicarlo. */}
        <Stat.Root bg="bg.panel" p={4} borderRadius="lg" borderWidth="1px"><Stat.Label>Cobrado neto</Stat.Label><Stat.ValueText>{money(totalCobrado)}</Stat.ValueText><Stat.HelpText>cobrado − devuelto</Stat.HelpText></Stat.Root>
        <Stat.Root bg="bg.panel" p={4} borderRadius="lg" borderWidth="1px"><Stat.Label>Vendido</Stat.Label><Stat.ValueText>{money(totalRevenue)}</Stat.ValueText><Stat.HelpText>incluye lo que falta por cobrar</Stat.HelpText></Stat.Root>
        <Stat.Root bg="bg.panel" p={4} borderRadius="lg" borderWidth="1px"><Stat.Label>Pedidos</Stat.Label><Stat.ValueText>{totalOrders}</Stat.ValueText></Stat.Root>
        <Stat.Root bg="bg.panel" p={4} borderRadius="lg" borderWidth="1px"><Stat.Label>Propinas</Stat.Label><Stat.ValueText>{money(totalTips)}</Stat.ValueText></Stat.Root>
      </HStack>

      <SimpleGrid columns={{ base: 1, lg: 2 }} gap={4}>
        <Box bg="bg.panel" borderRadius="lg" borderWidth="1px" p={4}>
          <Text fontWeight="700">Por medio de pago</Text>
          {/* Cada cobro en su día y cada devolución en el suyo (spec 031): sin decirlo, el total de
              un medio no cuadra con lo cobrado y parece un error. */}
          <Text fontSize="xs" color="fg.muted" mb={2}>Lo cobrado, con ya restadas las devoluciones</Text>
          <Table.Root size="sm">
            <Table.Header><Table.Row><Table.ColumnHeader>Método</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Pagos</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Total</Table.ColumnHeader></Table.Row></Table.Header>
            <Table.Body>
              {sales.data?.byMethod.map((m) => (
                <Table.Row key={m.method}><Table.Cell>{m.method}</Table.Cell><Table.Cell textAlign="end">{m.payments}</Table.Cell><Table.Cell textAlign="end">{money(m.total)}</Table.Cell></Table.Row>
              ))}
            </Table.Body>
          </Table.Root>
        </Box>

        <Box bg="bg.panel" borderRadius="lg" borderWidth="1px" p={4} overflowX="auto">
          <Text fontWeight="700" mb={2}>Utilidad por producto</Text>
          <Table.Root size="sm">
            <Table.Header><Table.Row><Table.ColumnHeader>Producto</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Cant.</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Venta</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Margen</Table.ColumnHeader></Table.Row></Table.Header>
            <Table.Body>
              {margins.data?.items.slice(0, 20).map((m) => (
                <Table.Row key={m.product_name}>
                  <Table.Cell>{m.product_name}</Table.Cell>
                  <Table.Cell textAlign="end">{m.qty}</Table.Cell>
                  <Table.Cell textAlign="end">{money(m.revenue)}</Table.Cell>
                  {/* Sin costo capturado no hay margen que mostrar: restarle cero presentaba la venta
                      entera como ganancia (spec 029). */}
                  <Table.Cell textAlign="end" color={Number(m.margin) < 0 ? 'fg.error' : 'fg.success'}>
                    {Number(m.uncosted_revenue ?? 0) >= Number(m.revenue) && Number(m.revenue) > 0
                      ? <Text as="span" color="fg.muted" fontSize="xs">sin costo capturado</Text>
                      : money(m.margin)}
                    {Number(m.uncosted_revenue ?? 0) > 0 && Number(m.uncosted_revenue ?? 0) < Number(m.revenue) && (
                      <Text fontSize="2xs" color="fg.muted">{money(m.uncosted_revenue ?? 0)} sin costo</Text>
                    )}
                  </Table.Cell>
                </Table.Row>
              ))}
            </Table.Body>
          </Table.Root>
        </Box>

        {/* Lo que salió dentro de un paquete cuenta aparte: la utilidad de arriba lo trae dentro
            del renglón del paquete, y sin esta tabla «cuántas crepas salieron» contesta solo las
            sueltas. */}
        <Box bg="bg.panel" borderRadius="lg" borderWidth="1px" p={4} overflowX="auto">
          <Text fontWeight="700" mb={2}>Unidades por producto</Text>
          {(sold.data?.items.length ?? 0) === 0 ? (
            <Text fontSize="sm" color="fg.muted">Sin ventas en el periodo.</Text>
          ) : (
            <Table.Root size="sm">
              <Table.Header><Table.Row><Table.ColumnHeader>Producto</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Sueltas</Table.ColumnHeader><Table.ColumnHeader textAlign="end">En paquetes</Table.ColumnHeader></Table.Row></Table.Header>
              <Table.Body>
                {sold.data?.items.slice(0, 20).map((p) => (
                  <Table.Row key={p.product_name}>
                    <Table.Cell>{p.product_name}</Table.Cell>
                    <Table.Cell textAlign="end">{Number(p.alone)}</Table.Cell>
                    <Table.Cell textAlign="end">{Number(p.in_packages)}</Table.Cell>
                  </Table.Row>
                ))}
              </Table.Body>
            </Table.Root>
          )}
        </Box>

        {/* Propinas (pass-through): para repartir entre el personal. */}
        <Box bg="bg.panel" borderRadius="lg" borderWidth="1px" p={4} overflowX="auto">
          <Text fontWeight="700" mb={2}>Propinas por empleado</Text>
          {(tips.data?.byEmployee.length ?? 0) === 0 ? (
            <Text fontSize="sm" color="fg.muted">Sin propinas en el periodo.</Text>
          ) : (
            <Table.Root size="sm">
              <Table.Header><Table.Row><Table.ColumnHeader>Empleado</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Cobros</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Propina</Table.ColumnHeader></Table.Row></Table.Header>
              <Table.Body>
                {tips.data?.byEmployee.map((e) => (
                  <Table.Row key={e.employee}>
                    <Table.Cell>{e.employee}</Table.Cell>
                    <Table.Cell textAlign="end">{e.payments}</Table.Cell>
                    <Table.Cell textAlign="end" fontWeight="600">{money(e.tips)}</Table.Cell>
                  </Table.Row>
                ))}
                <Table.Row fontWeight="700">
                  <Table.Cell colSpan={2}>Total</Table.Cell>
                  <Table.Cell textAlign="end">{money(totalTips)}</Table.Cell>
                </Table.Row>
              </Table.Body>
            </Table.Root>
          )}
        </Box>

        <Box bg="bg.panel" borderRadius="lg" borderWidth="1px" p={4} overflowX="auto">
          <Text fontWeight="700" mb={2}>Propinas por día</Text>
          {(tips.data?.byDay.length ?? 0) === 0 ? (
            <Text fontSize="sm" color="fg.muted">Sin propinas en el periodo.</Text>
          ) : (
            <Table.Root size="sm">
              <Table.Header><Table.Row><Table.ColumnHeader>Día</Table.ColumnHeader><Table.ColumnHeader textAlign="end">Propina</Table.ColumnHeader></Table.Row></Table.Header>
              <Table.Body>
                {tips.data?.byDay.map((d) => (
                  <Table.Row key={d.business_date}>
                    <Table.Cell>{diaCorto(d.business_date)}</Table.Cell>
                    <Table.Cell textAlign="end">{money(d.tips)}</Table.Cell>
                  </Table.Row>
                ))}
              </Table.Body>
            </Table.Root>
          )}
        </Box>
      </SimpleGrid>
    </Box>
  );
}
