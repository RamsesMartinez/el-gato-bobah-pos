import { useEffect, useState, type ReactNode } from 'react';
import { FECHAS, PLATAFORMAS, RAZONES, RESULTADOS, horaDeNegocio, nombreDeFechas, presetDeFechas } from './avisos-filtro';
import { formatJson, marcarInvisibles } from './formato-json';
import {
  aviso as pedirAviso,
  avisos as pedirAvisos,
  empresas as pedirEmpresas,
  sucursalesDeAvisos,
  type Aviso,
  type DetalleDeAviso,
  type FiltroDeAvisos,
  type PaginaDeAvisos,
  type PlataformaDeAviso,
  type Referencia,
  type ResultadoDeAviso,
} from './api';

// LOS AVISOS DE PLATAFORMAS (spec 106): todo lo que Uber y DiDi mandaron a la puerta pública,
// aceptado o rechazado. Es auditoría para quien desarrolla el producto; el restaurante no ve nada de
// esto. Maquetas elegidas: «Lista de avisos» A y «Detalle de un aviso» A del plan.
//
// El cuerpo y los encabezados los escribió un tercero —a veces cualquiera—: se pintan SIEMPRE como
// texto de React, nunca como HTML.


function tamano(bytes: number): string {
  return bytes < 1024 ? `${bytes} B` : `${(bytes / 1024).toFixed(1)} KB`;
}

function esNoAutorizado(err: unknown): boolean {
  return err instanceof Error && 'status' in err && (err as { status: number }).status === 401;
}

type Hoja = 'plataforma' | 'resultado' | 'empresa' | 'sucursal' | 'fechas' | null;

export function Avisos({
  filtro,
  alCambiarFiltro,
  alSalir,
}: {
  filtro: FiltroDeAvisos;
  alCambiarFiltro: (f: FiltroDeAvisos) => void;
  alSalir: () => void;
}) {
  const [abierto, setAbierto] = useState<number | null>(null);
  const [hoja, setHoja] = useState<Hoja>(null);
  const [empresas, setEmpresas] = useState<{ items: Referencia[]; error: string }>({ items: [], error: '' });
  // Las sucursales llevan la empresa a la que pertenecen: al cambiar de empresa, la lista vieja no
  // puede ofrecerse mientras llega la nueva (ofrecería sucursales de otra empresa).
  const [sucursales, setSucursales] = useState<{ company: number; items: Referencia[]; error: string } | null>(null);
  const [intento, setIntento] = useState(0);
  const clave = JSON.stringify(filtro) + '#' + intento;
  const [resultado, setResultado] = useState<{ clave: string; pagina: PaginaDeAvisos | null; error: string }>({
    clave: '',
    pagina: null,
    error: '',
  });
  const cargando = resultado.clave !== clave;

  useEffect(() => {
    let vigente = true;
    pedirAvisos(filtro)
      .then((p) => vigente && setResultado({ clave, pagina: p, error: '' }))
      .catch((err: unknown) => {
        if (!vigente) return;
        if (esNoAutorizado(err)) return alSalir();
        setResultado({ clave, pagina: null, error: err instanceof Error ? err.message : 'No se pudo cargar la lista.' });
      });
    return () => {
      vigente = false;
    };
  }, [clave, filtro, alSalir]);

  useEffect(() => {
    let vigente = true;
    pedirEmpresas()
      .then((e) => vigente && setEmpresas({ items: (e.items ?? []).map((x) => ({ id: x.id, name: x.name })), error: '' }))
      .catch((err: unknown) => {
        if (!vigente) return;
        if (esNoAutorizado(err)) return alSalir();
        setEmpresas({ items: [], error: 'No se pudieron cargar las empresas.' });
      });
    return () => {
      vigente = false;
    };
  }, [alSalir]);

  useEffect(() => {
    const company = filtro.company;
    if (typeof company !== 'number') return;
    let vigente = true;
    sucursalesDeAvisos(company)
      .then((s) => vigente && setSucursales({ company, items: s.items ?? [], error: '' }))
      .catch((err: unknown) => {
        if (!vigente) return;
        if (esNoAutorizado(err)) return alSalir();
        setSucursales({ company, items: [], error: 'No se pudieron cargar las sucursales.' });
      });
    return () => {
      vigente = false;
    };
  }, [filtro.company, alSalir]);

  const sucursalesDeEmpresa = sucursales && sucursales.company === filtro.company ? sucursales : null;

  function cambiar(parcial: Partial<FiltroDeAvisos>) {
    alCambiarFiltro({ ...filtro, ...parcial, page: parcial.page ?? 1 });
    setHoja(null);
  }

  if (abierto !== null) {
    return <Detalle id={abierto} alVolver={() => setAbierto(null)} alSalir={alSalir} />;
  }

  const pagina = cargando ? null : resultado.pagina;
  const items = pagina?.items ?? [];
  const total = pagina?.total ?? 0;
  const empresaNombre =
    filtro.company === 'none'
      ? 'Sin empresa'
      : filtro.company !== undefined
        ? (empresas.items.find((e) => e.id === filtro.company)?.name ?? 'Empresa elegida')
        : 'Todas';
  const sucursalNombre =
    filtro.branch !== undefined
      ? (sucursalesDeEmpresa?.items.find((s) => s.id === filtro.branch)?.name ?? 'Sucursal elegida')
      : 'Todas';
  const primero = (filtro.page - 1) * (pagina?.pageSize ?? 50) + 1;
  // Una página que quedó fuera del total (el filtro y la página sobreviven a ir y volver).
  const paginaVacia = !cargando && !resultado.error && items.length === 0 && filtro.page > 1;

  return (
    <div className="avisos">
      <div className="avisos-filtros">
        <Filtro etiqueta="Plataforma" valor={filtro.platform ? PLATAFORMAS[filtro.platform] : 'Todas'} onClick={() => setHoja('plataforma')} />
        <Filtro etiqueta="Resultado" valor={filtro.outcome ? RESULTADOS[filtro.outcome].varios : 'Todos'} onClick={() => setHoja('resultado')} />
        <Filtro etiqueta="Empresa" valor={empresaNombre} onClick={() => setHoja('empresa')} />
        <Filtro
          etiqueta="Sucursal"
          valor={typeof filtro.company === 'number' ? sucursalNombre : 'elige una empresa'}
          disabled={typeof filtro.company !== 'number'}
          onClick={() => setHoja('sucursal')}
        />
        <Filtro etiqueta="Fechas" valor={nombreDeFechas(filtro)} onClick={() => setHoja('fechas')} />
      </div>

      {resultado.error && !cargando && (
        <div className="error avisos-error" role="alert">
          <span>{resultado.error}</span>
          <button className="avisos-boton" onClick={() => setIntento(intento + 1)}>
            Reintentar
          </button>
        </div>
      )}

      <div className="avisos-lista">
        {cargando && <p className="vacio">Cargando…</p>}
        {paginaVacia && (
          <div className="vacio">
            <p>Esta página ya no tiene avisos.</p>
            <button className="avisos-boton" onClick={() => cambiar({ page: 1 })}>
              Ir a la primera página
            </button>
          </div>
        )}
        {!cargando && !resultado.error && items.length === 0 && filtro.page === 1 && (
          <p className="vacio">No hay avisos con este filtro.</p>
        )}
        {!cargando && items.length > 0 && (
          <table className="avisos-tabla">
            <thead>
              <tr>
                <th>Hora (CDMX)</th>
                <th>Plataforma · evento</th>
                <th>Empresa · sucursal</th>
                <th>Resultado</th>
                <th>Ambiente</th>
                <th>Tienda · tamaño</th>
              </tr>
            </thead>
            <tbody>
              {items.map((a) => (
                <Renglon key={a.id} aviso={a} alAbrir={() => setAbierto(a.id)} />
              ))}
            </tbody>
          </table>
        )}
      </div>

      <div className="avisos-pie">
        <span className="num">
          {items.length > 0 && primero <= total ? `${primero}–${primero + items.length - 1} de ${total} avisos` : ''}
        </span>
        <div className="avisos-paginas">
          <button className="avisos-boton" disabled={filtro.page <= 1} onClick={() => cambiar({ page: filtro.page - 1 })}>
            Anterior
          </button>
          <button
            className="avisos-boton"
            disabled={primero + items.length - 1 >= total}
            onClick={() => cambiar({ page: filtro.page + 1 })}
          >
            Siguiente
          </button>
        </div>
      </div>

      {hoja === 'plataforma' && (
        <HojaDeOpciones titulo="Plataforma" alCerrar={() => setHoja(null)}>
          <Opcion activa={!filtro.platform} onClick={() => cambiar({ platform: undefined })}>
            Todas
          </Opcion>
          {(Object.keys(PLATAFORMAS) as PlataformaDeAviso[]).map((p) => (
            <Opcion key={p} activa={filtro.platform === p} onClick={() => cambiar({ platform: p })}>
              {PLATAFORMAS[p]}
            </Opcion>
          ))}
        </HojaDeOpciones>
      )}
      {hoja === 'resultado' && (
        <HojaDeOpciones titulo="Resultado" alCerrar={() => setHoja(null)}>
          <Opcion activa={!filtro.outcome} onClick={() => cambiar({ outcome: undefined })}>
            Todos
          </Opcion>
          {(Object.keys(RESULTADOS) as ResultadoDeAviso[]).map((r) => (
            <Opcion key={r} activa={filtro.outcome === r} onClick={() => cambiar({ outcome: r })}>
              {RESULTADOS[r].varios}
            </Opcion>
          ))}
        </HojaDeOpciones>
      )}
      {hoja === 'empresa' && (
        <HojaDeEmpresas
          empresas={empresas.items}
          error={empresas.error}
          actual={filtro.company}
          alElegir={(c) => cambiar({ company: c, branch: undefined })}
          alCerrar={() => setHoja(null)}
        />
      )}
      {hoja === 'sucursal' && (
        <HojaDeOpciones titulo="Sucursal" alCerrar={() => setHoja(null)}>
          {!sucursalesDeEmpresa && <p className="vacio">Cargando…</p>}
          {sucursalesDeEmpresa?.error && <p className="error">{sucursalesDeEmpresa.error}</p>}
          <Opcion activa={filtro.branch === undefined} onClick={() => cambiar({ branch: undefined })}>
            Todas
          </Opcion>
          {(sucursalesDeEmpresa?.items ?? []).map((s) => (
            <Opcion key={s.id} activa={filtro.branch === s.id} onClick={() => cambiar({ branch: s.id })}>
              {s.name}
            </Opcion>
          ))}
        </HojaDeOpciones>
      )}
      {hoja === 'fechas' && (
        <HojaDeOpciones titulo="Fechas" alCerrar={() => setHoja(null)}>
          {FECHAS.map((p) => (
            <Opcion
              key={p.nombre}
              activa={filtro.preset === p.nombre}
              onClick={() => cambiar(presetDeFechas(p.nombre))}
            >
              {p.nombre}
            </Opcion>
          ))}
        </HojaDeOpciones>
      )}
    </div>
  );
}

function Filtro({ etiqueta, valor, disabled, onClick }: { etiqueta: string; valor: string; disabled?: boolean; onClick: () => void }) {
  return (
    <button className="avisos-filtro" disabled={disabled} onClick={onClick} aria-label={`${etiqueta}: ${valor}`}>
      <span className="tenue">{etiqueta}</span> <span className="valor">{valor}</span> <span aria-hidden="true">▾</span>
    </button>
  );
}

function Pastilla({ outcome }: { outcome: ResultadoDeAviso }) {
  return <span className={`avisos-pastilla ${outcome}`}>{RESULTADOS[outcome]?.uno ?? outcome}</span>;
}

function Ambiente({ valor, desconocido }: { valor: string | null; desconocido: boolean }) {
  // Entre comillas: un espacio al final ("Sandbox ") es justo el tipo de cosa que se busca aquí.
  if (valor === null) return <span className="tenue">—</span>;
  return <span className={desconocido ? 'mono raro' : 'mono'}>{`"${valor}"`}</span>;
}

function Renglon({ aviso: a, alAbrir }: { aviso: Aviso; alAbrir: () => void }) {
  // Todo el renglón abre el detalle (el dedo cae en lo que se está leyendo); el botón de la hora es
  // la entrada para teclado y lector de pantalla.
  return (
    <tr className="avisos-renglon" onClick={alAbrir}>
      <td>
        <button
          className="avisos-abrir num"
          onClick={(e) => {
            e.stopPropagation();
            alAbrir();
          }} aria-label={`Abrir el aviso de las ${horaDeNegocio(a.receivedAt)}`}>
          {horaDeNegocio(a.receivedAt)}
        </button>
      </td>
      <td>
        {PLATAFORMAS[a.platform] ?? a.platform}
        {a.eventType && <div className="avisos-razon mono">{a.eventType}</div>}
      </td>
      <td>
        {a.company ? a.company.name : <span className="tenue">Sin empresa</span>}
        {a.branch && <span className="tenue"> · {a.branch.name}</span>}
      </td>
      <td>
        <Pastilla outcome={a.outcome} />
        {a.reason && <div className="avisos-razon">{RAZONES[a.reason] ?? a.reason}</div>}
      </td>
      <td>
        <Ambiente valor={a.environmentHeader} desconocido={a.environmentUnknown} />
      </td>
      <td className="tenue">
        <span className="mono">{a.externalStoreId ?? '—'}</span> · {tamano(a.bodyBytes)}
      </td>
    </tr>
  );
}

function HojaDeOpciones({ titulo, alCerrar, children }: { titulo: string; alCerrar: () => void; children: ReactNode }) {
  useEffect(() => {
    const alTeclear = (e: KeyboardEvent) => e.key === 'Escape' && alCerrar();
    window.addEventListener('keydown', alTeclear);
    return () => window.removeEventListener('keydown', alTeclear);
  }, [alCerrar]);
  return (
    <div className="avisos-velo" onClick={alCerrar}>
      <div className="avisos-hoja" role="dialog" aria-modal="true" aria-label={titulo} onClick={(e) => e.stopPropagation()}>
        <h3>{titulo}</h3>
        <div className="avisos-opciones">{children}</div>
      </div>
    </div>
  );
}

function Opcion({ activa, onClick, children }: { activa: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button className={activa ? 'avisos-opcion activa' : 'avisos-opcion'} onClick={onClick} aria-pressed={activa}>
      {children}
    </button>
  );
}

function HojaDeEmpresas({
  empresas,
  error,
  actual,
  alElegir,
  alCerrar,
}: {
  empresas: Referencia[];
  error: string;
  actual: FiltroDeAvisos['company'];
  alElegir: (c: FiltroDeAvisos['company']) => void;
  alCerrar: () => void;
}) {
  const [busca, setBusca] = useState('');
  const visibles = empresas.filter((e) => e.name.toLowerCase().includes(busca.trim().toLowerCase()));
  return (
    <HojaDeOpciones titulo="Empresa" alCerrar={alCerrar}>
      {/* Sin autoFocus: en una tableta el teclado se comería media pantalla sin que nadie lo pidiera. */}
      <input
        className="avisos-buscar"
        placeholder="Buscar empresa"
        aria-label="Buscar empresa"
        value={busca}
        onChange={(e) => setBusca(e.target.value)}
      />
      <Opcion activa={actual === undefined} onClick={() => alElegir(undefined)}>
        Todas
      </Opcion>
      <Opcion activa={actual === 'none'} onClick={() => alElegir('none')}>
        Sin empresa
      </Opcion>
      {error && <p className="error">{error}</p>}
      {visibles.map((e) => (
        <Opcion key={e.id} activa={actual === e.id} onClick={() => alElegir(e.id)}>
          {e.name}
        </Opcion>
      ))}
      {!error && busca.trim() !== '' && visibles.length === 0 && <p className="vacio">Ninguna empresa coincide.</p>}
    </HojaDeOpciones>
  );
}

function Detalle({ id, alVolver, alSalir }: { id: number; alVolver: () => void; alSalir: () => void }) {
  const [d, setD] = useState<DetalleDeAviso | null>(null);
  const [error, setError] = useState('');
  const [crudo, setCrudo] = useState(false);

  useEffect(() => {
    let vigente = true;
    pedirAviso(id)
      .then((x) => vigente && setD(x))
      .catch((err: unknown) => {
        if (!vigente) return;
        if (esNoAutorizado(err)) return alSalir();
        setError(err instanceof Error ? err.message : 'No se pudo cargar el aviso.');
      });
    return () => {
      vigente = false;
    };
  }, [id, alSalir]);

  let cuerpo = d?.body ?? null;
  if (cuerpo !== null && d?.bodyIsJson && !crudo) cuerpo = formatJson(cuerpo);
  if (cuerpo !== null) cuerpo = marcarInvisibles(cuerpo);

  return (
    <div className="avisos">
      <div className="avisos-titulo">
        <button className="avisos-boton" onClick={alVolver}>
          ← Avisos
        </button>
        {d && (
          <>
            <b>{PLATAFORMAS[d.platform] ?? d.platform}</b>
            <Pastilla outcome={d.outcome} />
            <span className="tenue">
              {d.reason ? `${RAZONES[d.reason] ?? d.reason} · ` : ''}respondió {d.statusCode}
            </span>
            <span className="tenue num avisos-hora">{horaDeNegocio(d.receivedAt)}</span>
          </>
        )}
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!d && !error && <p className="vacio">Cargando…</p>}
      {d && (
        <div className="avisos-columnas">
          <div className="avisos-izq">
            <section>
              <h4>Resolución</h4>
              <dl className="avisos-kv">
                <dt>Empresa</dt>
                <dd>{d.company?.name ?? 'Sin empresa'}</dd>
                <dt>Sucursal</dt>
                <dd>{d.branch?.name ?? '—'}</dd>
                <dt>Tienda</dt>
                <dd className="mono">{d.externalStoreId ?? '—'}</dd>
                <dt>Evento</dt>
                <dd className="mono">{d.eventType ?? '—'}</dd>
                <dt>Clase de fallo</dt>
                <dd className="mono">{d.failureKind ?? '—'}</dd>
              </dl>
            </section>
            <section>
              <h4>Encabezados guardados</h4>
              <dl className="avisos-kv">
                <dt>Ambiente</dt>
                <dd>
                  <Ambiente valor={d.headers.environment} desconocido={d.environmentUnknown} />
                </dd>
                <dt>Tipo de contenido</dt>
                <dd className="mono">{d.headers.contentType ?? '—'}</dd>
                <dt>Agente</dt>
                <dd className="mono">{d.headers.userAgent ?? '—'}</dd>
                <dt>Firma</dt>
                <dd>{d.headers.hasSignature ? 'venía (no se guarda)' : 'no venía'}</dd>
                <dt>Tamaño</dt>
                <dd className="num">{tamano(d.bodyBytes)}</dd>
                <dt>Cuerpo</dt>
                <dd>{d.bodyOmitted ? 'no se guardó' : d.bodyTruncated ? 'recortado' : 'completo'}</dd>
              </dl>
            </section>
          </div>
          <div className="avisos-der">
            <div className="avisos-herr">
              <h4>Cuerpo</h4>
              {d.bodyIsJson && (
                <button className="avisos-boton" onClick={() => setCrudo(!crudo)}>
                  {crudo ? 'Ver con formato' : 'Ver crudo'}
                </button>
              )}
            </div>
            {cuerpo === null ? <p className="vacio">Sin cuerpo guardado.</p> : <pre className="avisos-cuerpo">{cuerpo}</pre>}
          </div>
        </div>
      )}
    </div>
  );
}
