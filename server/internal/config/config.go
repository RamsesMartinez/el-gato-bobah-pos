package config

import (
	"encoding/base64"
	"errors"
	"net/mail"
	"net/url"
	"regexp"
	"strings"

	"github.com/caarlos0/env/v11"
)

// minSecretLen is the floor for JWT_SECRET. With HS256 and a PUBLIC source tree, a
// short/guessable key means an attacker can forge admin tokens offline.
const minSecretLen = 32

// DefaultAnthropicModel es el modelo de extracción cuando ANTHROPIC_MODEL no está definido.
// Debe coincidir con el envDefault del campo AnthropicModel (un tag de struct no acepta
// constantes); las herramientas que no cargan Config completa lo usan desde aquí.
const DefaultAnthropicModel = "claude-opus-5"

// Config holds all runtime knobs, env-only (12-factor / Compose-friendly).
type Config struct {
	Port        string `env:"PORT" envDefault:"8080"`
	DatabaseURL string `env:"DATABASE_URL,required"`
	// AppDatabaseURL: conexión de SERVICIO del API, como el rol no-superusuario gatobobah_app,
	// para que RLS aplique (un superusuario la saltaría). DATABASE_URL queda para migrar/bootstrap
	// (owner, salta RLS). Vacío = usa DATABASE_URL (modo sin aislamiento; Validate lo prohíbe en prod).
	AppDatabaseURL string `env:"APP_DATABASE_URL" envDefault:""`
	// AppDBPassword: password que el bootstrap le fija al rol gatobobah_app (creado sin password
	// en la migración para no versionar secretos).
	AppDBPassword string `env:"APP_DB_PASSWORD" envDefault:""`
	RedisURL      string `env:"REDIS_URL" envDefault:""`
	JWTSecret     string `env:"JWT_SECRET,required"`
	// PlatformJWTSecret: firma de la consola de plataforma, y tiene que ser OTRA. Con un solo
	// secreto, «usar el token de allá acá» se rechaza con un `if`; con dos, no se puede construir.
	// Es obligatorio a propósito: una consola que no arranca se nota, y una que comparte firma con
	// el negocio no se nota nunca.
	PlatformJWTSecret string `env:"PLATFORM_JWT_SECRET,required"`
	// PlatformDatabaseURL: conexión de la consola, como el rol gatobobah_platform, que solo tiene
	// `select` sobre `companies` y las tablas de plataforma. Vacío = cae a la conexión con la que
	// ya se sirve (dev). Validate lo exige en producción, donde caer al owner anularía los grants.
	PlatformDatabaseURL string `env:"PLATFORM_DATABASE_URL" envDefault:""`
	// PlatformDBPassword: password que el bootstrap le fija al rol gatobobah_platform, igual que
	// AppDBPassword con el de la aplicación — la migración crea el rol sin password para no
	// versionar secretos.
	PlatformDBPassword string `env:"PLATFORM_DB_PASSWORD" envDefault:""`
	// PinPepper: secreto que vuelve inútil la huella determinista del PIN para quien se lleve la
	// base. OPCIONAL a propósito — sin él el sistema funciona igual, solo que el modo de solo-PIN no
	// se puede encender (fail-closed). Hacerlo obligatorio rompería todos los despliegues actuales
	// por una funcionalidad que nadie ha pedido todavía.
	PinPepper string `env:"PIN_PEPPER"`
	LogLevel  string `env:"LOG_LEVEL" envDefault:"info"`
	LogDir    string `env:"LOG_DIR" envDefault:"logs"`
	// CORSOrigin: exact allowed origin (scheme+host), e.g. https://app.elgatobobah.com.
	// Empty = same-origin only (no CORS headers). "*" is only honored in development.
	CORSOrigin string `env:"CORS_ORIGIN" envDefault:""`
	Env        string `env:"APP_ENV" envDefault:"development"`

	// --- Email (recuperación de contraseña). Local: Mailpit. Prod: Zoho Mail SMTP. ---
	SMTPHost string `env:"SMTP_HOST" envDefault:""` // vacío = email deshabilitado (recuperación no disponible)
	SMTPPort int    `env:"SMTP_PORT" envDefault:"1025"`
	SMTPUser string `env:"SMTP_USER" envDefault:""`
	SMTPPass string `env:"SMTP_PASS" envDefault:""`
	MailFrom string `env:"MAIL_FROM" envDefault:"no-reply@elgatobobah.com"`
	// AlertEmailTo recibe un correo por cada error interno de la API (spec 070). Vacío = avisos
	// apagados: el producto se vende y cada despliegue avisa a su propia persona.
	AlertEmailTo string `env:"ALERT_EMAIL_TO" envDefault:""`
	// AppBaseURL: origen público del frontend, para armar el link de reset en el email.
	AppBaseURL string `env:"APP_BASE_URL" envDefault:"http://localhost:3000"`

	// HIBPEnabled: verifica la contraseña contra Have I Been Pwned (k-anonymity) al fijarla.
	// Fail-open: si HIBP no responde, se permite (con evento de seguridad) para no bloquear el
	// alta de usuarios cuando el POS está sin internet.
	HIBPEnabled bool `env:"HIBP_ENABLED" envDefault:"true"`

	// --- Extracción de tickets/facturas de compra (Anthropic API) ---
	// Vacío = feature apagada: las líneas del gasto se capturan a mano. Es opcional a propósito
	// para que el POS no dependa de un servicio externo (ni de internet) para operar.
	AnthropicAPIKey string `env:"ANTHROPIC_API_KEY" envDefault:""`
	// AnthropicModel es configurable porque el costo/calidad de la extracción se ajusta sin
	// recompilar. No se manda thinking ni effort en la llamada justamente para que cualquier
	// modelo del catálogo sea válido aquí (Haiku rechaza esos parámetros).
	AnthropicModel string `env:"ANTHROPIC_MODEL" envDefault:"claude-opus-5"`

	// --- Plataformas de reparto (spec 020 y 021) ---
	// Las credenciales de la app de cada plataforma NO van aquí: se capturan en pantalla, por
	// empresa, y se guardan cifradas (0075). Una pareja en el entorno era una sola aplicación para
	// todas las empresas.
	//
	// UberEatsEnv elige contra qué ambiente de Uber se habla: "sandbox" o "production". Vacío = la
	// integración está apagada y el POS arranca igual. No tiene default porque adivinarlo es elegir
	// por el operador entre la tienda de pruebas y la que factura.
	UberEatsEnv string `env:"UBER_EATS_ENV" envDefault:""`
	// DiDiEnv elige con cuál app de DiDi Food habla este despliegue: "sandbox" (la app de prueba, que
	// solo se liga a tiendas de prueba) o "production" (la app «en directo», la de la tienda real).
	// DiDi no deja ligar una tienda a una app de otro entorno, así que cada despliegue habla con una
	// sola. Vacío = DiDi apagado: subir el conector a producción no conecta nada (spec 105).
	DiDiEnv string `env:"DIDI_ENV" envDefault:""`
	// PlatformOrdersSimulated: SOLO DESARROLLO (spec 093). Aceptar y rechazar un pedido de plataforma
	// se confirman sin hablar con la plataforma, para poder probar la alerta de punta a punta en
	// local, donde no hay credenciales ni pedidos de prueba. Validate se niega a arrancar con él
	// fuera de desarrollo.
	PlatformOrdersSimulated bool `env:"PLATFORM_ORDERS_SIMULATED" envDefault:"false"`

	// --- Cifrado de secretos de terceros (0075) ---
	// Exactamente una. CredentialsKMSKey es el nombre de la llave de Cloud KMS
	// (projects/…/cryptoKeys/…), obligatoria en producción. CredentialsLocalKey es AES-256 en
	// base64, solo para desarrollo: vive en el mismo .env que todo lo demás, así que en producción
	// no protegería el respaldo, que es lo único que el cifrado viene a proteger.
	CredentialsKMSKey   string `env:"CREDENTIALS_KMS_KEY" envDefault:""`
	CredentialsLocalKey string `env:"CREDENTIALS_LOCAL_KEY" envDefault:""`

	// --- Fotos del catálogo (spec 091): Cloudflare R2 por su API S3; versitygw en local ---
	// Todas o ninguna; vacías = fotos apagadas y el POS opera igual. El token es del DESPLIEGUE, no
	// de una empresa: vive aquí como SMTP_PASS, no cifrado por KMS en la base (eso es para los
	// secretos de terceros que captura cada empresa).
	MediaS3Endpoint        string `env:"MEDIA_S3_ENDPOINT" envDefault:""`
	MediaS3Bucket          string `env:"MEDIA_S3_BUCKET" envDefault:""`
	MediaS3Region          string `env:"MEDIA_S3_REGION" envDefault:"auto"`
	MediaS3AccessKeyID     string `env:"MEDIA_S3_ACCESS_KEY_ID" envDefault:""`
	MediaS3SecretAccessKey string `env:"MEDIA_S3_SECRET_ACCESS_KEY" envDefault:""`
	// MediaPublicBaseURL es el dominio de medios por el que se sirven las fotos, sin / final.
	MediaPublicBaseURL string `env:"MEDIA_PUBLIC_BASE_URL" envDefault:""`

	// --- Menú público (spec 097) ---
	// MenuBaseURL es la base de la dirección de cada menú y de su QR, sin / final. Es UNA variable
	// para que mudarse a otro dominio (#331) sea configuración. Vacía = la de producción.
	MenuBaseURL string `env:"MENU_BASE_URL" envDefault:""`
	// MenuEdgeKey lo comparte la Function del borde con la API: con él, la API cree la IP del
	// visitante que la Function le reenvía y limita por ella. Obligatorio en producción; en
	// desarrollo, sin él se limita por la IP de quien llama.
	MenuEdgeKey string `env:"MENU_EDGE_KEY" envDefault:""`
}

// defaultMenuBaseURL es la base del menú de producción. Un QR impreso con ella tiene que seguir
// llevando al menú aunque el producto se mude de dominio (ver docs/menu-publico.md).
const defaultMenuBaseURL = "https://menu.elgatobobah.com"

// MenuBaseURLOrDefault devuelve la base del menú público.
func (c Config) MenuBaseURLOrDefault() string {
	if c.MenuBaseURL != "" {
		return c.MenuBaseURL
	}
	return defaultMenuBaseURL
}

// MediaEnabled reports whether catalog photos have somewhere to go.
func (c Config) MediaEnabled() bool { return c.MediaS3Endpoint != "" }

// UberEatsEnabled reports whether this deployment talks to Uber Eats at all.
func (c Config) UberEatsEnabled() bool { return c.UberEatsEnv != "" }

// DiDiEnabled reports whether this deployment talks to DiDi Food at all.
func (c Config) DiDiEnabled() bool { return c.DiDiEnv != "" }

// DocExtractEnabled reports whether purchase-document extraction is configured.
func (c Config) DocExtractEnabled() bool { return c.AnthropicAPIKey != "" }

// AppDatabaseURLOrDefault devuelve la conexión de servicio (rol app) o, si no se configuró,
// DATABASE_URL. En producción Validate exige APP_DATABASE_URL para que RLS no quede desactivado.
func (c Config) AppDatabaseURLOrDefault() string {
	if c.AppDatabaseURL != "" {
		return c.AppDatabaseURL
	}
	return c.DatabaseURL
}

// PlatformDatabaseURLOrDefault devuelve la conexión de la consola o, si no se configuró, la misma
// con la que se sirve el negocio. En producción Validate exige la propia: servir la consola como
// owner convertiría los grants —que son su única barrera— en decoración.
func (c Config) PlatformDatabaseURLOrDefault() string {
	if c.PlatformDatabaseURL != "" {
		return c.PlatformDatabaseURL
	}
	return c.AppDatabaseURLOrDefault()
}

// EmailEnabled reports whether SMTP is configured (host set).
func (c Config) EmailEnabled() bool { return c.SMTPHost != "" }

// ServerAlertsEnabled reports whether 500s are mailed: needs a recipient and SMTP.
func (c Config) ServerAlertsEnabled() bool {
	return strings.TrimSpace(c.AlertEmailTo) != "" && c.EmailEnabled()
}

// AlertEnvironment is the label of this deployment in an alert: the public host of the app.
// APP_ENV no sirve: vale «production» también en la VM de pruebas.
func (c Config) AlertEnvironment() string {
	u, err := url.Parse(strings.TrimSpace(c.AppBaseURL))
	if err != nil || u.Host == "" {
		return "desconocido"
	}
	return u.Host
}

func Load() (Config, error) {
	c, err := env.ParseAs[Config]()
	if err != nil {
		return c, err
	}
	if err := Validate(c); err != nil {
		return c, err
	}
	return c, nil
}

// Validate rejects configurations that are unsafe to run, so misconfiguration
// fails fast at startup instead of silently shipping a weak secret to prod.
func Validate(c Config) error {
	// El ambiente se compara contra una lista cerrada porque decide cosas en DOS direcciones
	// opuestas: aquí abajo solo se prohíbe `CORS_ORIGIN=*` cuando el valor es exactamente
	// "production", y el router refleja cualquier Origin cuando es cualquier cosa DISTINTA de
	// "production". Un `APP_ENV=prod` cae en el peor cuadrante de los dos —arranca con `*` y
	// refleja— sin que nada lo diga.
	if to := strings.TrimSpace(c.AlertEmailTo); to != "" {
		// Un destinatario que no parsea dejaría los avisos de error fallando en silencio, y uno con
		// salto de línea inyectaría encabezados en el correo.
		if a, err := mail.ParseAddress(to); err != nil || a.Address != to {
			return errors.New("ALERT_EMAIL_TO inválido: una sola dirección de correo, sin nombre")
		}
	}
	if c.Env != "development" && c.Env != "production" {
		return errors.New("APP_ENV inválido: solo 'development' o 'production' (un valor desconocido apaga las dos mitades del control de CORS)")
	}
	if IsPlaceholder(c.JWTSecret) || len(c.JWTSecret) < minSecretLen {
		return errors.New("JWT_SECRET débil o de ejemplo: usa 32+ caracteres aleatorios (openssl rand -base64 48)")
	}
	// La consola firma con OTRO secreto, y las dos mitades de esta comprobación importan: uno débil
	// se rompe offline (el código es público), y uno IGUAL al del negocio hace que un token de
	// cualquiera de las dos superficies valide en la otra — sin romper nada, solo dejando de
	// separar. Por eso es al arranque y no un chequeo que alguien recuerde hacer.
	if IsPlaceholder(c.PlatformJWTSecret) || len(c.PlatformJWTSecret) < minSecretLen {
		return errors.New("PLATFORM_JWT_SECRET débil o de ejemplo: usa 32+ caracteres aleatorios (openssl rand -base64 48)")
	}
	if c.PlatformJWTSecret == c.JWTSecret {
		return errors.New("PLATFORM_JWT_SECRET igual a JWT_SECRET: dos secretos iguales son uno solo, y un token de la consola valdría en el negocio (y al revés)")
	}
	// PIN_PEPPER es OPCIONAL: sin él el sistema arranca igual y solo el modo de solo-PIN queda
	// bloqueado. Lo que no se acepta es que esté PUESTO y sea basura: la huella del PIN cubre un
	// espacio de un millón, así que con una llave adivinable quien tenga la base lo recorre en
	// segundos — y peor, con la falsa sensación de que hay protección.
	if c.PinPepper != "" && (IsPlaceholder(c.PinPepper) || len(c.PinPepper) < minSecretLen ||
		strings.Contains(strings.ToLower(c.PinPepper), "prueba")) {
		return errors.New("PIN_PEPPER débil o de ejemplo: usa 32+ caracteres aleatorios (openssl rand -base64 48), o déjalo vacío")
	}
	// CORS_ORIGIN admite varios orígenes separados por coma (el POS y la consola viven en dominios
	// distintos). Se revisa CADA uno: "https://app.ejemplo.com,*" dejaría entrar a cualquiera y a
	// simple vista parece configurado.
	if c.Env == "production" {
		for _, o := range strings.Split(c.CORSOrigin, ",") {
			if strings.TrimSpace(o) == "*" {
				return errors.New("CORS_ORIGIN con * no está permitido en producción: define los orígenes exactos separados por coma (https://app…,https://staff…)")
			}
		}
	}
	// Multi-tenant fail-fast: en producción el API DEBE servir como el rol no-superusuario
	// (APP_DATABASE_URL) para que RLS aísle las empresas. Sin él caería al owner (que salta RLS)
	// y anularía el aislamiento en silencio. main.go además lo verifica en runtime (assertRLSEnforced).
	if c.Env == "production" && c.AppDatabaseURL == "" {
		return errors.New("APP_DATABASE_URL requerido en producción: el API debe conectarse como el rol de app (no-superusuario) para que RLS aísle los tenants")
	}
	// La consola se sirve con su propio rol de base por la misma razón: sus grants son la barrera,
	// y el owner los salta. Sin esta variable en producción caería al rol del negocio o al owner y
	// leería tablas de operación sin que nada fallara.
	if c.Env == "production" && c.PlatformDatabaseURL == "" {
		return errors.New("PLATFORM_DATABASE_URL requerido en producción: la consola debe conectarse como gatobobah_platform, cuyos grants son su única barrera")
	}
	// Y su contraseña, que sin este check falla tarde y mal: el compose interpola
	// ${PLATFORM_DB_PASSWORD} dentro de la URL, así que sin ella la URL no queda vacía —pasa el
	// check de arriba—, el bootstrap no le fija contraseña al rol porque no hay ninguna, y el
	// arranque muere al conectar con un error de autenticación que no nombra la variable que falta.
	if c.Env == "production" && c.PlatformDBPassword == "" {
		return errors.New("PLATFORM_DB_PASSWORD requerido en producción: sin él el rol de la consola se queda sin contraseña y la API no puede conectarse")
	}
	// Una llave de Anthropic copiada del ejemplo, o con el prefijo equivocado, falla en la
	// primera extracción y con un 401 opaco. Mejor no arrancar: es config, no un error de uso.
	if c.AnthropicAPIKey != "" {
		if IsPlaceholder(c.AnthropicAPIKey) || !strings.HasPrefix(c.AnthropicAPIKey, "sk-ant-") {
			return errors.New("ANTHROPIC_API_KEY inválida: debe empezar con sk-ant- (o déjala vacía para desactivar la extracción de tickets)")
		}
		if c.AnthropicModel == "" {
			return errors.New("ANTHROPIC_MODEL vacío: define el modelo (p. ej. claude-opus-5) o quita ANTHROPIC_API_KEY")
		}
	}
	// Un ambiente mal escrito es peor que un error: habla con la tienda equivocada sin decirlo.
	if c.UberEatsEnv != "" && c.UberEatsEnv != "sandbox" && c.UberEatsEnv != "production" {
		return errors.New(`UBER_EATS_ENV debe ser "sandbox" o "production" (o vacío para apagar la integración)`)
	}
	// Simular en producción es aceptar aquí lo que la plataforma va a cancelar: la cocina prepara y
	// el dinero nunca llega.
	// Y también si habla con la Uber de producción: APP_ENV vale «development» cuando falta, y un
	// contenedor arrancado a mano sin él no debe poder fingir decisiones ante la tienda que factura.
	if c.DiDiEnv != "" && c.DiDiEnv != "sandbox" && c.DiDiEnv != "production" {
		return errors.New(`DIDI_ENV debe ser "sandbox" o "production" (o vacío para apagar la integración)`)
	}
	if c.PlatformOrdersSimulated && (c.Env != "development" || c.UberEatsEnv == "production" || c.DiDiEnv == "production") {
		return errors.New("PLATFORM_ORDERS_SIMULATED solo se permite con APP_ENV=development y sin UBER_EATS_ENV ni DIDI_ENV de producción")
	}
	if err := validateCredentialsCipher(c); err != nil {
		return err
	}
	if err := validateMenu(c); err != nil {
		return err
	}
	return validateMedia(c)
}

// validateMenu revisa la base del menú público y su secreto. Un secreto débil dejaría a cualquiera
// elegir con qué IP lo cuenta el límite, que es lo mismo que no tener límite.
func validateMenu(c Config) error {
	if c.MenuBaseURL != "" {
		u, err := url.Parse(c.MenuBaseURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("MENU_BASE_URL debe ser una dirección http(s)://host")
		}
		if strings.HasSuffix(c.MenuBaseURL, "/") {
			return errors.New("MENU_BASE_URL sin / final")
		}
		if c.Env == "production" && u.Scheme != "https" {
			return errors.New("MENU_BASE_URL debe ser https en producción")
		}
	}
	// En producción es obligatorio: sin él, el límite cuenta la IP de Cloudflare, y una sola persona
	// pidiendo nombres al azar agota el cupo de todo un centro de datos (revisión de seguridad 097).
	if c.Env == "production" && c.MenuEdgeKey == "" {
		return errors.New("MENU_EDGE_KEY requerido en producción: el mismo secreto que el proyecto de Pages del menú (openssl rand -hex 32)")
	}
	if c.MenuEdgeKey != "" && (IsPlaceholder(c.MenuEdgeKey) || len(c.MenuEdgeKey) < minSecretLen) {
		return errors.New("MENU_EDGE_KEY débil o de ejemplo: usa 32+ caracteres aleatorios (openssl rand -hex 32), o déjalo vacío")
	}
	return nil
}

// validateMedia exige las MEDIA_* completas o ninguna: a medias, la API arranca «con fotos» y
// truena en la primera que alguien sube.
func validateMedia(c Config) error {
	vals := []string{c.MediaS3Endpoint, c.MediaS3Bucket, c.MediaS3AccessKeyID, c.MediaS3SecretAccessKey, c.MediaPublicBaseURL}
	set := 0
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			set++
		}
	}
	if set == 0 {
		return nil
	}
	if set != len(vals) {
		return errors.New("MEDIA_* a medias: define MEDIA_S3_ENDPOINT, MEDIA_S3_BUCKET, MEDIA_S3_ACCESS_KEY_ID, MEDIA_S3_SECRET_ACCESS_KEY y MEDIA_PUBLIC_BASE_URL, o ninguna para apagar las fotos")
	}
	if IsPlaceholder(c.MediaS3SecretAccessKey) {
		return errors.New("MEDIA_S3_SECRET_ACCESS_KEY de ejemplo: usa el secreto del token de R2")
	}
	scheme := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return ""
		}
		return u.Scheme
	}
	ep, pub := scheme(c.MediaS3Endpoint), scheme(c.MediaPublicBaseURL)
	if (ep != "http" && ep != "https") || (pub != "http" && pub != "https") {
		return errors.New("MEDIA_S3_ENDPOINT y MEDIA_PUBLIC_BASE_URL deben ser direcciones http(s)://host")
	}
	if strings.HasSuffix(c.MediaPublicBaseURL, "/") {
		return errors.New("MEDIA_PUBLIC_BASE_URL sin / final (la llave del objeto ya empieza con una)")
	}
	if c.Env == "production" && (ep != "https" || pub != "https") {
		return errors.New("MEDIA_S3_ENDPOINT y MEDIA_PUBLIC_BASE_URL deben ser https en producción")
	}
	return nil
}

// IsPlaceholder reports whether s is empty or one of the shipped example values,
// so we can refuse to start when secrets were copy-pasted from .env.example.
func IsPlaceholder(s string) bool {
	if s == "" {
		return true
	}
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "cambia-esto") || strings.HasPrefix(l, "your_")
}

// kmsKeyNamePattern es la forma del nombre de una llave de Cloud KMS. Un nombre mal escrito falla en la
// primera captura con un 404 de Google que nadie relaciona con la configuración.
var kmsKeyNamePattern = regexp.MustCompile(`^projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/[^/]+$`)

// validateCredentialsCipher exige exactamente una forma de cifrar, y solo KMS en producción.
func validateCredentialsCipher(c Config) error {
	switch {
	case c.CredentialsKMSKey != "" && c.CredentialsLocalKey != "":
		return errors.New("CREDENTIALS_KMS_KEY y CREDENTIALS_LOCAL_KEY a la vez: define solo una (KMS en producción y en pruebas, la local en tu máquina)")
	case c.Env == "production" && c.CredentialsLocalKey != "":
		return errors.New("CREDENTIALS_LOCAL_KEY no se permite en producción: la llave viviría junto a la base que protege. Usa CREDENTIALS_KMS_KEY")
	case c.CredentialsKMSKey == "" && c.CredentialsLocalKey == "":
		if c.Env == "production" {
			return errors.New("CREDENTIALS_KMS_KEY requerida en producción: sin ella no hay dónde guardar las credenciales de las plataformas")
		}
		return errors.New("CREDENTIALS_LOCAL_KEY requerida en desarrollo (make check-env la genera): sin ella no hay dónde guardar las credenciales de las plataformas")
	case c.CredentialsKMSKey != "":
		if !kmsKeyNamePattern.MatchString(c.CredentialsKMSKey) {
			return errors.New("CREDENTIALS_KMS_KEY mal escrita: debe ser projects/…/locations/…/keyRings/…/cryptoKeys/…")
		}
	default:
		if b, err := base64.StdEncoding.DecodeString(c.CredentialsLocalKey); err != nil || len(b) != 32 {
			return errors.New("CREDENTIALS_LOCAL_KEY debe ser 32 bytes en base64 (openssl rand -base64 32)")
		}
	}
	return nil
}

// LocalKey devuelve los 32 bytes de CREDENTIALS_LOCAL_KEY. Validate ya comprobó la forma.
func (c Config) LocalKey() []byte {
	b, _ := base64.StdEncoding.DecodeString(c.CredentialsLocalKey)
	return b
}
