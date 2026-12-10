import { useCallback, useEffect, useState } from 'react';
import {
  empresas as pedirEmpresas,
  entrar,
  olvidarAcceso,
  type Empresa,
  type Empresas,
  type FiltroDeAvisos,
  type Operador,
} from './api';
import { Avisos } from './Avisos';
import { filtroInicial } from './avisos-filtro';
import { soloFecha } from './fecha';
import { MapaDeUso } from './MapaDeUso';
import { RejillaDeToques } from './RejillaDeToques';

// LA CONSOLA DE PLATAFORMA (spec 016).
//
// Entrar, y después dos vistas bajo una barra común: las empresas (con el mapa de uso) y los avisos
// de plataformas (spec 106). Sin router y sin librería de estado: con dos vistas, un `useState` dice
// la verdad.
//
// Quien lee esto: esta pantalla NO es del negocio. No lleva nada de lo que un cliente ve, y no
// puede: la conexión que la atiende no tiene permiso para leer pedidos, ventas ni empleados.

type Vista = 'empresas' | 'avisos';

export function Consola() {
  const [operador, setOperador] = useState<Operador | null>(null);
  const [vista, setVista] = useState<Vista>('empresas');
  // El filtro de los avisos vive aquí y no en su pantalla: sobrevive a ir a Empresas y volver.
  const [filtro, setFiltro] = useState<FiltroDeAvisos>(filtroInicial);
  const salir = useCallback(() => {
    olvidarAcceso();
    setOperador(null);
    setVista('empresas');
    setFiltro(filtroInicial());
  }, []);
  if (!operador) return <Entrar alEntrar={setOperador} />;
  return (
    <div className="shell">
      <nav className="barra-consola" aria-label="Consola">
        <span className="marca">Consola</span>
        <div className="nav-consola">
          <button aria-current={vista === 'empresas' ? 'page' : undefined} onClick={() => setVista('empresas')}>
            Empresas
          </button>
          <button aria-current={vista === 'avisos' ? 'page' : undefined} onClick={() => setVista('avisos')}>
            Avisos
          </button>
        </div>
        <span className="tenue operador">{operador.name}</span>
        <button className="salir" onClick={salir}>
          Salir
        </button>
      </nav>
      {vista === 'empresas' ? (
        <Empresas_ alSalir={salir} />
      ) : (
        <Avisos filtro={filtro} alCambiarFiltro={setFiltro} alSalir={salir} />
      )}
    </div>
  );
}

function Entrar({ alEntrar }: { alEntrar: (o: Operador) => void }) {
  const [usuario, setUsuario] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [enviando, setEnviando] = useState(false);

  async function enviar(e: React.FormEvent) {
    e.preventDefault();
    setEnviando(true);
    setError('');
    try {
      alEntrar(await entrar(usuario, password));
    } catch (err) {
      // El servidor responde lo mismo para usuario inexistente, contraseña equivocada y operador
      // desactivado, a propósito. La pantalla no intenta adivinar cuál fue.
      setError(err instanceof Error ? err.message : 'No se pudo entrar.');
      setEnviando(false);
    }
  }

  return (
    <div className="consola">
      <form className="panel entrar" onSubmit={enviar}>
        <h1>Consola de plataforma</h1>
        {/* role="alert" para que un lector de pantalla ANUNCIE el error: sin él solo cambia el
            DOM y quien no ve la pantalla se queda esperando a que pase algo. */}
        {error && <p className="error" role="alert">{error}</p>}
        <label>
          <span>Usuario</span>
          <input
            value={usuario}
            onChange={(e) => setUsuario(e.target.value)}
            autoComplete="username"
            autoFocus
          />
        </label>
        <label>
          <span>Contraseña</span>
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="current-password"
          />
        </label>
        <button type="submit" disabled={enviando || usuario === '' || password === ''}>
          {enviando ? 'Entrando…' : 'Entrar'}
        </button>
      </form>
    </div>
  );
}

function Empresas_({ alSalir }: { alSalir: () => void }) {
  const [datos, setDatos] = useState<Empresas | null>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    // `vigente` corta lo que llegue tarde: si la respuesta aterriza después de salir, escribirla
    // repintaría la lista de clientes encima de la pantalla de entrar.
    let vigente = true;
    pedirEmpresas()
      .then((d) => {
        if (vigente) setDatos(d);
      })
      .catch((err: unknown) => {
        if (!vigente) return;
        // Un 401 aquí significa que el acceso caducó o que alguien desactivó al operador mientras
        // la pantalla estaba abierta: en los dos casos lo correcto es volver a entrar.
        if (err instanceof Error && 'status' in err && (err as { status: number }).status === 401) {
          alSalir();
          return;
        }
        setError(err instanceof Error ? err.message : 'No se pudo cargar la lista.');
      });
    return () => {
      vigente = false;
    };
  }, [alSalir]);

  return (
    <div className="consola">
      <div className="encabezado">
        <div>
          <h1>Empresas</h1>
          <p className="tenue">
            {/* Dice QUÉ es el número: "68" a secas solo lo entiende quien haya abierto
                server/migrations/. Es el dato de la instalación, no de ningún cliente. */}
            {datos ? `Versión de instalación ${datos.schema.version}` : ''}
          </p>
        </div>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="panel">
        {datos === null && !error && <p className="vacio">Cargando…</p>}
        {datos !== null && datos.items.length === 0 && (
          <p className="vacio">Todavía no hay ninguna empresa en esta instalación.</p>
        )}
        {datos !== null && datos.items.length > 0 && <Tabla empresas={datos.items} />}
      </div>

      {/* El mapa de uso (spec 017). Va debajo de la lista y no en otra pantalla: son la misma
          pregunta —quiénes son los clientes y qué usan— y partirla en dos vistas obligaría a
          recordar de cuál se venía. */}
      {datos !== null && datos.items.length > 0 && (
        <>
          <div className="encabezado" style={{ marginTop: 32 }}>
            <div>
              <h1>Uso del sistema</h1>
              <p className="tenue">Cuántas veces se abre cada pantalla y qué se hace adentro.</p>
            </div>
          </div>
          <MapaDeUso empresas={datos.items} />
          <RejillaDeToques empresas={datos.items} />
        </>
      )}
    </div>
  );
}

function Tabla({ empresas }: { empresas: Empresa[] }) {
  return (
    <table>
      <thead>
        <tr>
          <th>Empresa</th>
          <th>Identificador</th>
          <th>Desde</th>
        </tr>
      </thead>
      <tbody>
        {empresas.map((e) => (
          <tr key={e.id} className={e.activa ? undefined : 'apagada'}>
            <td>
              {e.name}
              {!e.activa && ' (inactiva)'}
            </td>
            <td>{e.slug}</td>
            <td>{soloFecha(e.createdAt)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
