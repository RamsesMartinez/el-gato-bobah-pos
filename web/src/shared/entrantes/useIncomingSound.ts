import { useQuery } from '@tanstack/react-query';
import { INCOMING_SOUND_KEY, getIncomingSound } from '../../api/incomingSound';
import { can } from '../../app/permissions';
import { useSessionStore } from '../../stores/session';
import { DEFAULT_ALERT_SOUND, type AlertSound } from './sounds';
import { INTERVALO_DE_SONDEO } from './useEntrantes';

/**
 * useIncomingSound es cómo suena el aviso de la empresa (spec 112). Se vuelve a pedir con el mismo
 * sondeo que los pendientes, así un ajuste nuevo llega a una tableta que ya suena (FR-012). Sin
 * respuesta —sin red, o antes de la primera— suena el aviso de siempre: nunca queda mudo.
 */
export function useIncomingSound(): AlertSound {
  const token = useSessionStore((s) => s.token);
  const user = useSessionStore((s) => s.user);
  const { data } = useQuery({
    queryKey: INCOMING_SOUND_KEY,
    queryFn: getIncomingSound,
    enabled: !!token && can('orders.accept_incoming', user),
    refetchInterval: INTERVALO_DE_SONDEO,
    refetchIntervalInBackground: true,
    retry: false,
  });
  return data ? { sound: data.sound, everySeconds: data.everySeconds, volume: data.volume } : DEFAULT_ALERT_SOUND;
}
