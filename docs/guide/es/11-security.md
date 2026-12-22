# Seguridad y solución de problemas

<!-- i18n-source: docs/guide/en/11-security.md sha256:3aa88b07e3a7 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/11-security.md](../en/11-security.md) (versión `3aa88b07e3a7`, 2026-12-21).

Peeling Machine descifra tráfico, así que lo que crea (la CA raíz, el token de la API, una base de datos de capturas) es sensible. Este capítulo explica qué permite cada cosa, cómo se protege la API, qué expone abrirla a tu red y cómo resolver los problemas más frecuentes.

## La CA raíz

La CA raíz de Peeling Machine es una **primitiva de ataque**. Cualquier dispositivo que confíe en ella acepta certificados falsificados por este proceso para **cualquier** nombre de host, lo que permite a Peeling Machine descifrar todas las conexiones TLS de ese dispositivo, no solo el tráfico que enrutas por el proxy a propósito.

- **Instálala solo en dispositivos que sean tuyos.** Instalar esta CA en una máquina que no es tuya es indistinguible de que un atacante plante un certificado MITM.
- **Desinstálala cuando termines** ([Quitar la CA](01-install.md#quitar-la-ca)). Trátala como un pase de acceso solo para depuración, no como un ancla de confianza permanente.
- **Protege la clave privada.** Está en `~/.peeling-machine/ca.key`; cualquiera que tenga ese archivo y acceso a la red de un dispositivo puede descifrar el TLS de cualquier dispositivo que confíe en la CA. Al iniciar, un `ca.key` o `api-token` legible por otros se restringe a `0600` y la carpeta de la CA a `0700`. Un `ca.key` que no corresponde a `ca.crt` se rechaza: elimina ambos para generar una CA raíz nueva y luego instala el nuevo `ca.crt`.
- **La GUI pregunta primero.** **Descargar CA** muestra dos casillas que hay que confirmar antes de la descarga, y `peeling-machine ca export` imprime un aviso `WARN:` en stderr. `/api/ca` en sí sigue siendo una descarga sin autenticación, para que los flujos con scripts como `curl --cacert "$(peeling-machine ca export)" …` y los teléfonos sigan funcionando: la fricción está en la interfaz, no en el endpoint.

## Archivos que contienen tráfico

- **La base de datos de capturas es tráfico descifrado.** Con `--store=sqlite`, cada solicitud y respuesta capturada (cuerpos hasta `--body-cap`, incluidas cookies y encabezados `Authorization`) se escribe en texto plano en `~/.peeling-machine/captures.db` y se conserva hasta que la retención la elimina (una semana por defecto). El archivo (y sus acompañantes `-wal` / `-shm`) se crea con `0600`, y una carpeta que él crea, con `0700`; una carpeta existente como `/tmp` se deja como está, así que pon `--store-path` en una privada. Elimina el archivo (o presiona **Borrar**) cuando termines, y no lo pongas en carpetas sincronizadas o respaldadas que no controles. No está cifrado.
- **Los archivos HAR** (`--har`, **⤓ HAR**) contienen el mismo tráfico descifrado. `--har` los escribe con `0600`; en Windows, donde ese modo no existe, el archivo hereda los permisos de la carpeta en la que se escribe, así que guárdalo en una carpeta que solo tú puedas leer (tu perfil de usuario lo es).
- **Un directorio de CA efímera** (`--ephemeral-ca`: `peeling-machine-ca-*` en la carpeta temporal del sistema, `0700`) contiene la clave de CA y el token de la API de esa instancia. Se elimina al salir; cuando el proceso se terminó de golpe (`kill -9`; en Windows `Stop-Process`, `taskkill /F` o el Administrador de tareas), lo elimina la siguiente instancia que se inicie. Un directorio sin un archivo `owner.lock` se deja como está, con una línea de log que lo nombra.

## Acceso a la API

La API sirve tráfico descifrado, así que está protegida:

- **Loopback por defecto.** `--proxy-addr` / `--api-addr` usan `127.0.0.1` por defecto. Otras interfaces son una opción explícita que imprime un `WARN:` ([En una red compartida](#en-una-red-compartida)).
- **Token de la API.** Se genera en la primera ejecución en `~/.peeling-machine/api-token` (modo `0600`) y es obligatorio en `/api/*`, excepto `/api/ca` y `/api/health` (fuera de `/api`, la página para el teléfono `/setup` también es pública). Los scripts envían `Authorization: Bearer $(peeling-machine api token)`. Elimina el archivo para rotar el token.
- **La GUI nunca ve el token.** Cuando un navegador en la misma máquina abre una página, recibe una cookie de sesión `HttpOnly`, `SameSite=Strict` que contiene un secreto aleatorio distinto, válido solo mientras dura el proceso del servidor. Otros dispositivos cambian el token por esa cookie abriendo una vez el enlace con el token (`peeling-machine api url`), y otra vez después de cada reinicio.
- **Protección contra DNS rebinding.** El puerto de la API solo responde a encabezados `Host` que sean `localhost`, una dirección IP o el host de `--api-addr`.
- **CORS.** Solo orígenes exactos `localhost` / `127.0.0.1` / `[::1]`, sin credenciales. `http://localhost.evil.com` no coincide.
- **CSRF.** La cookie solo cuenta en solicitudes del mismo origen, así que una página en otro puerto de `localhost` no puede actuar a través de ella.
- **Sin proxy hacia sí mismo.** El proxy rechaza las solicitudes a su propio puerto de API o de proxy en esta máquina (`502`), así que un dispositivo que usa el proxy no puede obtener la cookie de la GUI a través de él. Los clientes de otras máquinas no pueden llegar en absoluto al loopback de esta máquina a través del proxy, tampoco mediante nombres que resuelven a loopback ni mediante una cadena upstream, lo que mantiene fuera de la red los servicios solo locales.

Lo que el token *no* cubre: los programas que se ejecutan con tu usuario en la misma máquina pueden leer el archivo del token. Cualquier programa local (incluidos los de otros usuarios en una máquina compartida) puede cargar la GUI desde loopback y recibir una cookie de sesión, que funciona en la API hasta que el servidor termina; no revela el token. El token deja fuera a las páginas web y a otros dispositivos, no al software local.

Detalles completos: [`docs/api.md`](../../api.md#authentication).

## En una red compartida

Enlazar los puertos más allá de loopback (para un teléfono, [Teléfonos y otros dispositivos](02-capturing.md#teléfonos-y-otros-dispositivos)) los expone a todos en esa red. Hazlo solo en una red de confianza, y detén el proceso o vuelve a los valores predeterminados cuando termines:

- El puerto del proxy no tiene autenticación: cualquiera que pueda llegar a él puede usarlo como proxy HTTP y SOCKS5 abierto, y su tráfico se captura.
- Las conexiones inactivas se cierran y las asociaciones UDP de SOCKS5 tienen un límite (`--keepalive-timeout`, `--stream-idle-timeout`, `--max-udp-associations`; consulta [Conexiones inactivas y límites](02-capturing.md#conexiones-inactivas-y-límites)). Sin embargo, nada limita el número de conexiones TCP: cualquiera que llegue al puerto puede abrir tantas como permita tu sistema.

La API sigue necesitando el token desde otros dispositivos, y las páginas de vinculación nunca lo muestran.

## Solución de problemas

### HTTPS falla con un error de certificado

El cliente no confía en la CA. Revisa, en este orden:

- la CA está instalada en el almacén que usa este cliente ([Confiar en la CA](01-install.md#confiar-en-la-ca)): Firefox y Chrome en Linux tienen el suyo propio;
- en iOS, la confianza total está activada (Configuración → General → Información → Configuración de confianza de certificados);
- la CA que instalaste es la actual: después de eliminar `ca.crt` / `ca.key` o de usar `--ephemeral-ca` u otro `--ca-dir`, hay una CA nueva que instalar;
- en macOS, `security verify-cert -c ~/.peeling-machine/ca.crt` informa éxito.

### HTTPS falla en un programa

Muchos runtimes no usan el almacén del sistema o no leen las variables del proxy:

- **Node** necesita `NODE_EXTRA_CA_CERTS`, y antes de 22.21 / 24 ignora las variables del proxy para `fetch` y `http` (`NODE_USE_ENV_PROXY=1` las activa en las versiones más recientes).
- **Python** (`requests`, `httpx`, `pip`) lee `REQUESTS_CA_BUNDLE` / `SSL_CERT_FILE`.
- **Go y .NET en macOS y Windows** solo usan el almacén del sistema; Go nunca enruta `localhost` por el proxy.
- **Java** no lee ni las variables del proxy ni los archivos PEM; necesita `-Dhttps.proxyHost` y un almacén de confianza.
- **`curl.exe` en Windows** necesita `--ssl-no-revoke` ([más abajo](#windows-curlexe-falla-con-el-código-de-salida-60)).

`peeling-machine env` (o `record`) establece todo lo que se puede con variables; el resto está en [`docs/ci.md`](../../ci.md#runtimes-that-need-more).

### Windows: `curl.exe` falla con el código de salida 60

El `curl.exe` integrado en Windows usa Schannel, que además comprueba la revocación y falla (`CRYPT_E_NO_REVOCATION_CHECK`, código de salida 60) porque los certificados del proxy no incluyen información de revocación. Pasa `--ssl-no-revoke`:

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

Un curl compilado con OpenSSL (Git for Windows, MSYS2) no comprueba la revocación y lee `CURL_CA_BUNDLE`, que `peeling-machine env` establece.

### macOS: `Error: -25294` al importar la CA

Acceso a Llaveros importó el certificado en **iCloud** o en **Local Items** (Ítems locales). Usa los comandos `security add-trusted-cert` de [macOS](01-install.md#macos), o selecciona **login** (inicio de sesión) en la barra lateral antes de importar.

### Una app de Android ignora la CA

Desde Android 7, las apps confían en las CA instaladas por el usuario solo si su configuración de seguridad de red lo permite: Chrome y las compilaciones de depuración que lo habilitan (`<debug-overrides>` con `<certificates src="user"/>`) funcionan, la mayoría de las demás apps no. Pon los hosts que necesita esa app en la lista de [TLS passthrough](02-capturing.md#tls-passthrough) para que siga funcionando.

### Una app deja de funcionar en cuanto pasa por el proxy

Probablemente fija sus certificados (pinning). Agrega sus hosts a `--tls-passthrough` ([TLS passthrough](02-capturing.md#tls-passthrough)): se tunelizan sin descifrar y aparecen solo con conteos de bytes.

### `502` para `localhost:9090` a través del proxy

El proxy rechaza las solicitudes a sus propios puertos ([Acceso a la API](#acceso-a-la-api)). Llega a la API directamente, no a través del proxy: por esta razón `peeling-machine env` pone `localhost` y `127.0.0.1` en `NO_PROXY`, y con `--proxy-loopback` usa `curl --noproxy '*'`.

### No aparece nada de `localhost`

Los clientes omiten el proxy para loopback cuando `NO_PROXY` lo incluye, y Go nunca enruta `localhost` por el proxy. Usa `--proxy-loopback` con `record` o `env`, o un nombre que resuelva a esta máquina.

### "Se requiere un token" en otro dispositivo

Ese dispositivo aún no tiene una cookie de sesión. Ejecuta `peeling-machine api url --api-addr <your-ip>:9090` en la computadora y abre el enlace una vez en el dispositivo; otra vez después de cada reinicio de Peeling Machine.

### El navegador dice "the GUI isn't built"

La página dice "Peeling Machine is running, but the GUI isn't built": el binario se compiló sin la GUI. Ejecuta `cd web && pnpm install && pnpm run build` y luego vuelve a compilar el binario de Go ([Compilar](01-install.md#compilar)).

### "address already in use" al iniciar

Otro programa, u otro Peeling Machine, tiene el puerto `8080` o `9090`. Detenlo o elige otros puertos: `--proxy-addr 127.0.0.1:18080 --api-addr 127.0.0.1:19090`, o el puerto `0` para uno libre (el archivo de direcciones dice cuál, [Una instancia de larga duración](08-headless.md#una-instancia-de-larga-duración)).

### La reproducción de un flujo termina antes, marcada como truncada

Una reproducción lee la respuesta solo hasta `--body-cap`, así que un flujo sin fin (server-sent events) termina ahí ([Reproducir](05-changing.md#reproducir)).

### Una solicitud se queda colgada

Revisa la pestaña Breakpoints: puede que una regla de breakpoint la esté reteniendo. Toda retención se libera sin cambios después de `--hold-timeout` (2 minutos por defecto). Una regla de reescritura `delay` o `bandwidth` también puede ralentizarla (**⇄ Reglas**).
