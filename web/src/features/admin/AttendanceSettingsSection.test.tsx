import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Provider } from '../../components/ui/provider';
import { attendanceAdminApi } from '../../api/attendance';
import { AttendanceSettingsSection } from './AttendanceSettingsSection';

afterEach(() => vi.restoreAllMocks());

function pinta(enabled: boolean) {
  vi.spyOn(attendanceAdminApi, 'settings').mockResolvedValue({ enabled, measureSchedule: false, graceInMin: 0, graceOutMin: 0 } as never);
  render(<QueryClientProvider client={new QueryClient()}><Provider><AttendanceSettingsSection /></Provider></QueryClientProvider>);
}

// Spec 101, prueba con usuario nuevo: buscó «qué hace el cierre si quien abrió no marcó su salida»
// primero aquí, donde se habla de marcar la salida, y no había nada que le dijera dónde está.
test('con la asistencia encendida, dice dónde se elige qué hace el cierre de caja', async () => {
  pinta(true);
  expect(await screen.findByText(/Si quien abrió la caja no marcó su salida, .* se elige en Caja → Administrar\./)).toBeInTheDocument();
});

test('con la asistencia apagada no lo dice: el cierre no la toma en cuenta', async () => {
  pinta(false);
  expect(await screen.findByText('Registrar entradas y salidas del personal')).toBeInTheDocument();
  expect(screen.queryByText(/Caja → Administrar/)).toBeNull();
});
