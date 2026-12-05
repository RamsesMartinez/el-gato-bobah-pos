import { api } from './client';

// Reenviar un reporte por correo (spec 103). `to` es 'configured' (los de siempre) o un correo.
export type ReporteReenviable = 'daily_close' | 'morning' | 'stock_alerts';

export interface ResultadoDeReenvio {
  sentTo: string[];
  failed: number;
}

export const reportesApi = {
  reenviar: (report: ReporteReenviable, date: string, to: string) =>
    api.post<ResultadoDeReenvio>('/reports/resend', { report, date, to }),
};
