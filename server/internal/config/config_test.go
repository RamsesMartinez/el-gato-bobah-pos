package config

import "testing"

func base() Config {
	return Config{
		DatabaseURL: "postgres://x",
		JWTSecret:   "0123456789abcdef0123456789abcdef", // 32 chars
		// El de la consola es OTRO, y el default de este helper lo refleja: un base() con los dos
		// iguales haría pasar en verde al test que existe para prohibirlo.
		PlatformJWTSecret: "fedcba9876543210fedcba9876543210",
		// KMS y no la llave local: es lo único válido en los dos ambientes, así que los tests de
		// producción que parten de aquí no fallan por la razón equivocada.
		CredentialsKMSKey: "projects/p/locations/us-central1/keyRings/pos-dev/cryptoKeys/credenciales",
		// El secreto del menú público: obligatorio en producción, así que los tests de producción que
		// parten de aquí no fallan por la razón equivocada.
		MenuEdgeKey: "0123456789abcdef0123456789abcdef",
		Env:         "development",
	}
}

func TestValidate_RejectsWeakJWTSecret(t *testing.T) {
	for _, s := range []string{"", "cambia-esto-por-un-secreto", "short", "0123456789abcdef"} { // last is 16 chars
		c := base()
		c.JWTSecret = s
		if err := Validate(c); err == nil {
			t.Errorf("JWT_SECRET %q should be rejected", s)
		}
	}
}

func TestValidate_AcceptsStrongSecret(t *testing.T) {
	if err := Validate(base()); err != nil {
		t.Fatalf("strong config should pass, got %v", err)
	}
}

func TestValidate_RejectsWildcardCORSInProd(t *testing.T) {
	c := base()
	c.Env = "production"
	c.AppDatabaseURL = "postgres://gatobobah_app:pw@x"           // requerido en prod (ver test de abajo)
	c.PlatformDatabaseURL = "postgres://gatobobah_platform:pw@x" // idem, por sus grants
	c.PlatformDBPassword = "pw"                                  // idem: el compose la mete en esa URL
	c.CORSOrigin = "*"
	if err := Validate(c); err == nil {
		t.Fatal("CORS_ORIGIN=* must be rejected in production")
	}
	c.CORSOrigin = "https://app.elgatobobah.com"
	if err := Validate(c); err != nil {
		t.Fatalf("exact origin should pass in prod, got %v", err)
	}
}

// En producción el API debe servir como el rol no-superusuario (APP_DATABASE_URL) para que RLS
// aísle los tenants; sin él caería al owner y anularía el aislamiento. Fail-fast al arranque.
func TestValidate_RequiresAppDatabaseURLInProd(t *testing.T) {
	c := base()
	c.Env = "production"
	c.CORSOrigin = "https://app.elgatobobah.com"
	c.PlatformDatabaseURL = "postgres://gatobobah_platform:pw@x"
	c.PlatformDBPassword = "pw"
	c.AppDatabaseURL = ""
	if err := Validate(c); err == nil {
		t.Fatal("APP_DATABASE_URL vacío debe rechazarse en producción")
	}
	c.AppDatabaseURL = "postgres://gatobobah_app:pw@db/gatobobah"
	if err := Validate(c); err != nil {
		t.Fatalf("con APP_DATABASE_URL debe pasar en prod, got %v", err)
	}
	// En desarrollo es opcional (se sirve como owner single-tenant).
	dev := base()
	dev.AppDatabaseURL = ""
	if err := Validate(dev); err != nil {
		t.Fatalf("APP_DATABASE_URL opcional en dev, got %v", err)
	}
}

func TestIsPlaceholder(t *testing.T) {
	for _, s := range []string{"", "cambia-esto", "cambia-esto-por-un-secreto", "your_secret_here"} {
		if !IsPlaceholder(s) {
			t.Errorf("%q should be a placeholder", s)
		}
	}
	if IsPlaceholder("un-secreto-real-aleatorio") {
		t.Error("real secret must not be a placeholder")
	}
}

// El secreto de la consola es OTRO secreto, y el arranque lo exige.
//
// Tres rechazos, y el tercero es el que de verdad importa: con `PLATFORM_JWT_SECRET` igual a
// `JWT_SECRET`, un token del negocio valida en la consola y uno de la consola en el negocio. Toda
// la separación de esta feature se apoya en que las dos firmas no coincidan, y ese fallo es
// silencioso: nada se rompe, solo deja de separar.
func TestValidate_ExigeUnSecretoPropioParaLaConsola(t *testing.T) {
	casos := []struct {
		nombre  string
		secreto string
	}{
		{"ausente", ""},
		{"de ejemplo", "cambia-esto-por-un-secreto-de-plataforma"},
		{"corto", "0123456789abcdef"},
		{"igual al del negocio", base().JWTSecret},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			cfg := base()
			cfg.PlatformJWTSecret = c.secreto
			if err := Validate(cfg); err == nil {
				t.Fatalf("PLATFORM_JWT_SECRET %q debe rechazarse: %s", c.secreto, c.nombre)
			}
		})
	}

	ok := base()
	ok.PlatformJWTSecret = "fedcba9876543210fedcba9876543210" // 32, distinto del de negocio
	if err := Validate(ok); err != nil {
		t.Fatalf("un secreto propio y fuerte debe pasar, y falló: %v", err)
	}
}

// En producción la consola tiene que servir con SU rol, por la misma razón que el negocio sirve
// con el suyo: el owner salta grants y RLS, así que un PLATFORM_DATABASE_URL ausente convertiría
// las tres barreras en cero sin decir nada.
func TestValidate_ExigePlatformDatabaseURLEnProduccion(t *testing.T) {
	c := base()
	c.Env = "production"
	c.CORSOrigin = "https://app.elgatobobah.com"
	c.AppDatabaseURL = "postgres://gatobobah_app:pw@db/gatobobah"
	c.PlatformJWTSecret = "fedcba9876543210fedcba9876543210"
	c.PlatformDBPassword = "pw"
	c.PlatformDatabaseURL = ""
	if err := Validate(c); err == nil {
		t.Fatal("PLATFORM_DATABASE_URL vacío debe rechazarse en producción")
	}
	c.PlatformDatabaseURL = "postgres://gatobobah_platform:pw@db/gatobobah"
	if err := Validate(c); err != nil {
		t.Fatalf("con PLATFORM_DATABASE_URL debe pasar en prod, y falló: %v", err)
	}

	// En desarrollo es opcional: se cae al mismo rol con el que ya se sirve, y por eso el
	// aislamiento se prueba en integración y no aquí.
	dev := base()
	dev.PlatformJWTSecret = "fedcba9876543210fedcba9876543210"
	dev.PlatformDatabaseURL = ""
	if err := Validate(dev); err != nil {
		t.Fatalf("en desarrollo debe pasar sin PLATFORM_DATABASE_URL, y falló: %v", err)
	}
	if got := dev.PlatformDatabaseURLOrDefault(); got != dev.DatabaseURL {
		t.Fatalf("sin PLATFORM_DATABASE_URL la consola debe caer a la conexión con la que ya se sirve; usó %q", got)
	}
}

// CORS_ORIGIN admite una lista, y el "*" se busca EN CADA entrada.
//
// El caso que cierra: "https://app.elgatobobah.com,*" se lee como configurado —tiene el dominio
// bueno a la vista— y deja entrar a cualquier origen. Nació al agregar el segundo frente (la
// consola de plataforma, en otro subdominio).
func TestValidate_RechazaElAsteriscoEnCualquierEntradaDeLaLista(t *testing.T) {
	prod := func(origen string) Config {
		c := base()
		c.Env = "production"
		c.AppDatabaseURL = "postgres://gatobobah_app:pw@x"
		c.PlatformDatabaseURL = "postgres://gatobobah_platform:pw@x"
		c.PlatformDBPassword = "pw"
		c.CORSOrigin = origen
		return c
	}
	for _, malo := range []string{"*", "https://app.elgatobobah.com,*", "*,https://app.elgatobobah.com", "https://app.elgatobobah.com, *"} {
		if err := Validate(prod(malo)); err == nil {
			t.Errorf("CORS_ORIGIN %q debe rechazarse en producción", malo)
		}
	}
	bueno := "https://app.elgatobobah.com,https://staff.elgatobobah.com"
	if err := Validate(prod(bueno)); err != nil {
		t.Fatalf("dos orígenes exactos deben pasar en producción, y falló: %v", err)
	}
}

// UN `APP_ENV` DESCONOCIDO NO ARRANCA, porque apaga dos protecciones a la vez y en silencio.
//
// El valor decide dos cosas en direcciones opuestas: `Validate` solo prohíbe `CORS_ORIGIN=*` cuando
// dice exactamente "production", y el router activa el reflejo de cualquier Origin cuando dice
// cualquier cosa DISTINTA de "production". Un `APP_ENV=prod` —o `Production`, o un espacio de más—
// cae en el peor cuadrante de los dos: arranca con `*` y refleja el origen que le manden. Un typo
// que abre CORS de par en par no puede pasar por configuración válida.
func TestValidate_RechazaUnAmbienteDesconocido(t *testing.T) {
	for _, malo := range []string{"prod", "Production", "PRODUCTION", "staging", "dev", ""} {
		c := base()
		c.Env = malo
		if err := Validate(c); err == nil {
			t.Errorf("APP_ENV %q debe rechazarse: decide CORS en dos lugares y un typo los apaga los dos", malo)
		}
	}
	for _, bueno := range []string{"development", "production"} {
		c := base()
		c.Env = bueno
		if bueno == "production" {
			c.CORSOrigin = "https://app.elgatobobah.com"
			c.AppDatabaseURL = "postgres://gatobobah_app:pw@x"
			c.PlatformDatabaseURL = "postgres://gatobobah_platform:pw@x"
			c.PlatformDBPassword = "pw"
		}
		if err := Validate(c); err != nil {
			t.Errorf("APP_ENV %q debe pasar, y falló: %v", bueno, err)
		}
	}
}

// En producción, la contraseña del rol de la consola es obligatoria — y su ausencia era invisible.
//
// La cadena completa: el compose arma `PLATFORM_DATABASE_URL` interpolando `${PLATFORM_DB_PASSWORD}`,
// así que sin ella la URL queda NO vacía (`postgres://gatobobah_platform:@postgres:…`) y pasa la
// comprobación de arriba; el bootstrap no le fija contraseña al rol porque no hay ninguna que
// fijar; y el arranque muere al conectar, con un error de autenticación que no menciona la variable
// que falta.
func TestValidate_ExigeLaContrasenaDelRolDeLaConsolaEnProduccion(t *testing.T) {
	c := base()
	c.Env = "production"
	c.CORSOrigin = "https://app.elgatobobah.com"
	c.AppDatabaseURL = "postgres://gatobobah_app:pw@x"
	c.PlatformDatabaseURL = "postgres://gatobobah_platform:@db/gatobobah"
	c.PlatformDBPassword = ""
	if err := Validate(c); err == nil {
		t.Fatal("sin PLATFORM_DB_PASSWORD el arranque debe rechazarse en producción, no morir después al conectar")
	}
	c.PlatformDBPassword = "una-contrasena-de-rol"
	if err := Validate(c); err != nil {
		t.Fatalf("con la contraseña debe pasar, y falló: %v", err)
	}
}

// La integración con Uber Eats es OPCIONAL: sin credenciales el POS arranca igual y la feature de
// menús de plataforma queda apagada. Ese es el caso normal de una instalación que no vende por
// plataformas, y romper el arranque por eso dejaría sin cobrar a un negocio que no la usa.
// Sin UBER_EATS_ENV la integración está apagada y el POS arranca igual: un negocio que no vende
// por plataformas no tiene por qué configurar nada para poder cobrar.
func TestValidate_WithoutUberEnvStartsAnyway(t *testing.T) {
	if err := Validate(base()); err != nil {
		t.Fatalf("sin UBER_EATS_ENV debe pasar, got %v", err)
	}
}

// Un ambiente mal escrito es peor que un error: hablaría con la tienda equivocada sin decirlo.
func TestValidate_UberEnv(t *testing.T) {
	for env, ok := range map[string]bool{"sandbox": true, "production": true, "staging": false, "prod": false} {
		cfg := base()
		cfg.UberEatsEnv = env
		if err := Validate(cfg); (err == nil) != ok {
			t.Errorf("UBER_EATS_ENV=%q: aceptado=%v, se esperaba %v", env, err == nil, ok)
		}
	}
}

// LAS CREDENCIALES DE TERCEROS SE CIFRAN, Y EN PRODUCCIÓN SOLO CON KMS. La llave local vive en el
// mismo .env que todo lo demás: en producción no protegería el respaldo, que es lo único que el
// cifrado viene a proteger. Y sin ninguna de las dos no hay dónde guardar lo que se captura.
func TestValidate_CredentialsCipher(t *testing.T) {
	const goodLocalKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=" // 32 bytes en base64
	cases := []struct {
		name       string
		env        string
		kms, local string
		ok         bool
	}{
		{"producción con KMS", "production", base().CredentialsKMSKey, "", true},
		{"producción con la llave local", "production", "", goodLocalKey, false},
		{"producción sin ninguna", "production", "", "", false},
		{"desarrollo con la llave local", "development", "", goodLocalKey, true},
		{"desarrollo sin ninguna", "development", "", "", false},
		{"las dos a la vez", "development", base().CredentialsKMSKey, goodLocalKey, false},
		{"llave local que no es base64", "development", "", "no-es-base64!!", false},
		{"llave local de 16 bytes", "development", "", "AAECAwQFBgcICQoLDA0ODw==", false},
		{"llave local de ejemplo", "development", "", "cambia-esto-por-una-llave", false},
		{"KMS mal escrita", "development", "credenciales", "", false},
		{"KMS sin la llave", "development", "projects/p/locations/us-central1/keyRings/pos-dev", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := base()
			cfg.Env, cfg.CredentialsKMSKey, cfg.CredentialsLocalKey = c.env, c.kms, c.local
			if c.env == "production" {
				cfg.AppDatabaseURL = "postgres://gatobobah_app:pw@x"
				cfg.PlatformDatabaseURL = "postgres://gatobobah_platform:pw@x"
				cfg.PlatformDBPassword = "pw"
			}
			if err := Validate(cfg); (err == nil) != c.ok {
				t.Fatalf("aceptado=%v, se esperaba %v (%v)", err == nil, c.ok, err)
			}
		})
	}
}

// Los avisos de error salen solo con destinatario Y correo configurados: sin SMTP no hay por dónde
// mandarlos, y sin destinatario la máquina de quien programa no le escribe a nadie.
func TestServerAlertsEnabled(t *testing.T) {
	cases := []struct {
		name string
		to   string
		host string
		want bool
	}{
		{"sin destinatario", "", "smtp.zoho.com", false},
		{"sin smtp", "a@b.c", "", false},
		{"destinatario en blanco", "   ", "smtp.zoho.com", false},
		{"los dos", "a@b.c", "smtp.zoho.com", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := Config{AlertEmailTo: c.to, SMTPHost: c.host}
			if got := cfg.ServerAlertsEnabled(); got != c.want {
				t.Fatalf("ServerAlertsEnabled() = %v, quería %v", got, c.want)
			}
		})
	}
}

// APP_ENV vale «production» también en la VM de pruebas: el correo se rotula con el host público
// para que un aviso de pruebas no se lea como uno de producción.
func TestAlertEnvironmentIsTheAppHost(t *testing.T) {
	cases := map[string]string{
		"https://app.elgatobobah.com":      "app.elgatobobah.com",
		"https://app-dev.elgatobobah.com/": "app-dev.elgatobobah.com",
		"http://localhost:3070":            "localhost:3070",
		"":                                 "desconocido",
		"::no es url":                      "desconocido",
	}
	for in, want := range cases {
		if got := (Config{AppBaseURL: in}).AlertEnvironment(); got != want {
			t.Errorf("AlertEnvironment(%q) = %q, quería %q", in, got, want)
		}
	}
}

// Un destinatario mal escrito dejaría los avisos fallando en silencio; con CRLF inyectaría
// encabezados. Se rechaza al arrancar.
func TestValidate_RejectsAMalformedAlertRecipient(t *testing.T) {
	for _, bad := range []string{"no-es-correo", "a@b.c\r\nBcc: x@y.z"} {
		c := base()
		c.AlertEmailTo = bad
		if err := Validate(c); err == nil {
			t.Errorf("ALERT_EMAIL_TO=%q pasó la validación", bad)
		}
	}
	c := base()
	c.AlertEmailTo = "ramses@example.com"
	if err := Validate(c); err != nil {
		t.Fatalf("un destinatario válido se rechazó: %v", err)
	}
}

// La simulación de la plataforma confirma aceptar y rechazar SIN avisarle a la plataforma. En
// producción, eso es aceptar aquí un pedido que la plataforma va a cancelar sola: la cocina lo
// prepara y el dinero nunca llega. La API no arranca.
func TestValidate_RechazaLaSimulacionDePedidosFueraDeDesarrollo(t *testing.T) {
	c := base()
	c.PlatformOrdersSimulated = true
	if err := Validate(c); err != nil {
		t.Fatalf("en desarrollo la simulación debía pasar: %v", err)
	}
	// Sin APP_ENV vale «development»: un contenedor arrancado a mano contra la Uber de producción.
	c.UberEatsEnv = "production"
	if err := Validate(c); err == nil {
		t.Fatal("PLATFORM_ORDERS_SIMULATED arrancó hablando con la Uber de producción")
	}
	c.UberEatsEnv = ""
	c.Env = "production"
	c.CORSOrigin = "https://app.elgatobobah.com"
	c.AppDatabaseURL = "postgres://gatobobah_app:pw@x"
	c.PlatformDatabaseURL = "postgres://gatobobah_platform:pw@x"
	c.PlatformDBPassword = "pw"
	if err := Validate(c); err == nil {
		t.Fatal("PLATFORM_ORDERS_SIMULATED=true arrancó en producción")
	}
	c.PlatformOrdersSimulated = false
	if err := Validate(c); err != nil {
		t.Fatalf("producción sin simulación debía pasar: %v", err)
	}
}

// Las fotos del catálogo (spec 091) se encienden con TODAS las MEDIA_* o con ninguna. Una a medias
// arranca «encendida» y truena en la primera foto que alguien sube.
func TestValidate_MediaTodasONinguna(t *testing.T) {
	full := func(c *Config) {
		c.MediaS3Endpoint = "https://acct.r2.cloudflarestorage.com"
		c.MediaS3Bucket = "gatobobah-media"
		c.MediaS3AccessKeyID = "ak"
		c.MediaS3SecretAccessKey = "secreto-largo-de-r2"
		c.MediaPublicBaseURL = "https://media.example.com"
	}
	c := base()
	if err := Validate(c); err != nil || c.MediaEnabled() {
		t.Fatalf("sin MEDIA_* debe arrancar con las fotos apagadas: err=%v enabled=%v", err, c.MediaEnabled())
	}
	full(&c)
	if err := Validate(c); err != nil || !c.MediaEnabled() {
		t.Fatalf("con todas debe arrancar encendida: err=%v", err)
	}
	for _, quitar := range []func(*Config){
		func(c *Config) { c.MediaS3Endpoint = "" },
		func(c *Config) { c.MediaS3Bucket = "" },
		func(c *Config) { c.MediaS3AccessKeyID = "" },
		func(c *Config) { c.MediaS3SecretAccessKey = "" },
		func(c *Config) { c.MediaPublicBaseURL = "" },
	} {
		c := base()
		full(&c)
		quitar(&c)
		if err := Validate(c); err == nil {
			t.Errorf("con una MEDIA_* vacía arrancó: %+v", c)
		}
	}
	for _, mal := range []func(*Config){
		func(c *Config) { c.MediaPublicBaseURL = "https://media.example.com/" }, // la / final duplica la de la llave
		func(c *Config) { c.MediaPublicBaseURL = "media.example.com" },
		func(c *Config) { c.MediaS3SecretAccessKey = "cambia-esto" },
	} {
		c := base()
		full(&c)
		mal(&c)
		if err := Validate(c); err == nil {
			t.Errorf("config de medios mal formada aceptada: %+v", c)
		}
	}
}

func TestValidate_MediaEnProduccionSoloHTTPS(t *testing.T) {
	c := base()
	c.Env = "production"
	c.AppDatabaseURL = "postgres://app"
	c.PlatformDatabaseURL = "postgres://plat"
	c.PlatformDBPassword = "x"
	c.MediaS3Endpoint = "http://acct.r2.cloudflarestorage.com"
	c.MediaS3Bucket = "b"
	c.MediaS3AccessKeyID = "ak"
	c.MediaS3SecretAccessKey = "secreto-largo-de-r2"
	c.MediaPublicBaseURL = "https://media.example.com"
	if err := Validate(c); err == nil {
		t.Error("endpoint http aceptado en producción: el token viajaría en claro")
	}
	c.MediaS3Endpoint = "https://acct.r2.cloudflarestorage.com"
	c.MediaPublicBaseURL = "http://media.example.com"
	if err := Validate(c); err == nil {
		t.Error("base pública http aceptada en producción: la página https no cargaría las fotos")
	}
	c.MediaPublicBaseURL = "https://media.example.com"
	if err := Validate(c); err != nil {
		t.Errorf("config de producción correcta rechazada: %v", err)
	}
}

// El menú público (spec 097): la base del enlace y del QR es una sola variable, y el secreto con el
// que la Function del borde pasa la IP del cliente no se acepta débil.
func TestValidate_MenuPublico(t *testing.T) {
	prod := func() Config {
		c := base()
		c.Env = "production"
		c.CORSOrigin = "https://app.elgatobobah.com"
		c.AppDatabaseURL = "postgres://gatobobah_app:pw@x"
		c.PlatformDatabaseURL = "postgres://gatobobah_platform:pw@x"
		c.PlatformDBPassword = "pw"
		return c
	}
	cases := []struct {
		name string
		mod  func(*Config)
		prod bool
		ok   bool
	}{
		{"sin nada arranca", func(c *Config) {}, false, true},
		{"en producción sin el secreto no arranca", func(c *Config) { c.MenuEdgeKey = "" }, true, false},
		{"en desarrollo sin el secreto arranca", func(c *Config) { c.MenuEdgeKey = "" }, false, true},
		{"base http en desarrollo", func(c *Config) { c.MenuBaseURL = "http://localhost:8797" }, false, true},
		{"base http en producción", func(c *Config) {
			c.MenuBaseURL = "http://menu.elgatobobah.com"
			c.MenuEdgeKey = "0123456789abcdef0123456789abcdef"
		}, true, false},
		{"base con / final", func(c *Config) {
			c.MenuBaseURL = "https://menu.elgatobobah.com/"
			c.MenuEdgeKey = "0123456789abcdef0123456789abcdef"
		}, true, false},
		{"base que no es URL", func(c *Config) { c.MenuBaseURL = "menu.elgatobobah.com" }, false, false},
		{"secreto corto", func(c *Config) { c.MenuEdgeKey = "corto" }, false, false},
		{"secreto de ejemplo", func(c *Config) { c.MenuEdgeKey = "cambia-esto-por-un-secreto-de-32-caracteres" }, true, false},
		{"secreto bueno", func(c *Config) { c.MenuEdgeKey = "0123456789abcdef0123456789abcdef" }, true, true},
	}
	for _, tc := range cases {
		c := base()
		if tc.prod {
			c = prod()
		}
		tc.mod(&c)
		err := Validate(c)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err=%v, esperaba ok=%v", tc.name, err, tc.ok)
		}
	}
}

func TestMenuBaseURLOrDefault(t *testing.T) {
	if got := (Config{}).MenuBaseURLOrDefault(); got != "https://menu.elgatobobah.com" {
		t.Fatalf("sin MENU_BASE_URL el enlace debe ser el de producción, fue %q", got)
	}
	if got := (Config{MenuBaseURL: "http://localhost:8797"}).MenuBaseURLOrDefault(); got != "http://localhost:8797" {
		t.Fatalf("fue %q", got)
	}
}

// DiDi separa su app de prueba de la «en directo» y solo liga una tienda a una app de su mismo
// entorno: un ambiente mal escrito hablaría con la app equivocada sin decirlo.
func TestValidate_DiDiEnv(t *testing.T) {
	for env, ok := range map[string]bool{"": true, "sandbox": true, "production": true, "test": false, "live": false} {
		cfg := base()
		cfg.DiDiEnv = env
		if err := Validate(cfg); (err == nil) != ok {
			t.Errorf("DIDI_ENV=%q: aceptado=%v, se esperaba %v", env, err == nil, ok)
		}
	}
	if (Config{}).DiDiEnabled() || !(Config{DiDiEnv: "sandbox"}).DiDiEnabled() {
		t.Fatal("DiDiEnabled no sigue a DIDI_ENV")
	}
}

// Simular ante la DiDi de producción es confirmar aquí lo que DiDi va a cancelar sola.
func TestValidate_SimulationDoesNotStartWithProductionDiDi(t *testing.T) {
	c := base()
	c.PlatformOrdersSimulated = true
	c.DiDiEnv = "production"
	if err := Validate(c); err == nil {
		t.Fatal("PLATFORM_ORDERS_SIMULATED arrancó hablando con la DiDi de producción")
	}
}
