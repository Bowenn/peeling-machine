# Uso en CI y sin interfaz (headless)

<!-- i18n-source: docs/guide/en/08-headless.md sha256:413ce59dc707 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/08-headless.md](../en/08-headless.md) (versión `413ce59dc707`, 2026-12-21).

Peeling Machine también funciona sin la GUI: envuelve un comando de pruebas y conserva un archivo HAR de su tráfico, ejecuta una instancia de larga duración en puertos libres dentro de un job de CI, imprime las variables del proxy para cualquier shell, construye una imagen de contenedor o automatiza la API con scripts. La referencia completa (señales, orden de apagado, el archivo de direcciones, cada variable, los runtimes que necesitan más, ejemplos de GitHub Actions) está en [`docs/ci.md`](../../ci.md).

## Grabar un comando

```bash
peeling-machine record --ephemeral-ca --har artifacts/traffic.har -- npm test
```

`record`:

1. inicia el proxy y la API en puertos loopback libres (`127.0.0.1:0`);
2. ejecuta el comando con las [variables del proxy y de la CA](#las-variables) establecidas;
3. le reenvía `SIGTERM`, `SIGHUP`, `SIGINT` y `SIGQUIT` y sigue grabando hasta que termina, así que el tráfico de limpieza de un ejecutor de pruebas también se captura;
4. detiene el proxy (las solicitudes en curso terminan, los flujos abiertos se registran como cortados), escribe el HAR, imprime un resumen en stderr y elimina lo que creó;
5. sale con el código de salida del comando.

El HAR se escribe pase lo que pase con el comando, también cuando falla o no se puede iniciar. Sin `--har` (y sin `--store=sqlite`) no se conserva nada; el resumen igual dice qué pasó:

```text
peeling-machine: 12 exchanges (10 2xx, 1 4xx, 1 failed, 2 tcp); HAR out.har (11 entries)
```

Todo lo que acepta `run` funciona también con `record` (`--store=sqlite --store-path …`, `--rewrites`, `--tls-passthrough`, `--upstream-http`, …). Opciones del propio `record` (`peeling-machine record --help`):

| Opción | Predeterminado | Propósito |
| --- | --- | --- |
| `--har` | *(ninguno)* | escribir los intercambios HTTP y WebSocket en este archivo HAR cuando el comando termina (`0600`, en Windows los permisos de la carpeta; nunca un archivo a medias) |
| `--ephemeral-ca` | desactivado | una CA y un token de API nuevos en un directorio temporal, que se elimina al salir. Con `--store=sqlite`, indica también `--store-path` |
| `--addr-file` | *(ninguno)* | escribir las direcciones enlazadas como JSON en cuanto escucha; se elimina al salir |
| `--no-api` | desactivado | sin API (ni GUI) mientras se ejecuta el comando |
| `--proxy-loopback` | desactivado | enviar también por el proxy el tráfico loopback del comando (por defecto `localhost`, `127.0.0.1` y `::1` van en `NO_PROXY`) |
| `--with-token` | desactivado | pasar el token de la API al comando como `PEELING_MACHINE_API_TOKEN` |
| `--summary` | activado | la línea de resumen en stderr |

`--` termina las opciones de `record`; se puede omitir cuando el comando no empieza con `-`.

| Código de salida | Significado |
| --- | --- |
| el del comando | el comando se ejecutó; un comando terminado por una señal da `128 + señal` |
| `125` | falló el propio `record`: una opción incorrecta, un puerto que no pudo enlazar, o no se pudo escribir el HAR después de que el comando tuvo éxito |
| `126` | el comando se encontró pero no se pudo ejecutar |
| `127` | el comando no se encontró |

Un `Ctrl-C` escrito en una terminal ya llega al comando, así que `record` no se lo envía una segunda vez; en Windows también llega al comando. Cerrar la ventana de la consola en Windows sigue escribiendo el HAR: Windows concede unos 5 segundos, así que `record` le da un momento al comando y luego lo termina ([Detenerse en Windows](#detenerse-en-windows)). Los contenedores que inicia el comando (`docker run`, Testcontainers) no heredan las variables: consulta [`docs/ci.md`](../../ci.md#capturing-what-the-command-does-in-containers-it-starts).

## Una instancia de larga duración

Cuando el tráfico no es de un solo comando (un servicio, varios pasos de un job), ejecuta una instancia hasta que se le indique que se detenga:

```bash
# A long-running instance on free ports: the address file appears once it listens
peeling-machine run --ephemeral-ca --proxy-addr 127.0.0.1:0 --api-addr 127.0.0.1:0 \
  --addr-file pm.json --har traffic.har --summary &
until [ -s pm.json ]; do sleep 0.2; done
eval "$(peeling-machine env --addr-file pm.json)"   # route this shell through it
./integration-tests.sh
kill -TERM %1                                       # finishes in-flight requests, writes traffic.har
```

- El puerto `0` elige un puerto libre. El **archivo de direcciones** (`--addr-file`) indica qué puertos se eligieron, con las URL, las rutas de la CA y el id del proceso; nunca el token. `--addr-file -` lo imprime en su lugar como una línea JSON en stdout. Su formato: [`docs/ci.md`](../../ci.md#the-address-file). Una instancia terminada a la fuerza no puede borrar el archivo, así que puede describir una instancia que ya no existe: antes de fiarte de él, comprueba que su `pid` sigue en ejecución, o deja que `peeling-machine env --addr-file` se conecte al proxy por ti. El siguiente arranque con el mismo `--addr-file` lo reemplaza.
- Con `SIGTERM` / `SIGINT`, las solicitudes en curso terminan (hasta 5 s), los túneles inactivos se cierran, los flujos abiertos se cortan y se registran como cortados (`cut: the proxy shut down`); luego se escribe el HAR, se imprime el resumen y se cierra el almacén. El archivo de direcciones y un directorio de CA efímera se eliminan al final.

### Detenerse en Windows

Windows no tiene un `SIGTERM` que enviar. La detención limpia es `Ctrl+C` en la consola de la instancia, o cerrar esa ventana de consola (Windows concede entonces unos 5 segundos, así que las solicitudes en curso tienen 1 segundo en lugar de 5). `Stop-Process`, `taskkill /F` y el Administrador de tareas terminan el proceso al instante: no se escribe ningún HAR y el archivo de direcciones se queda. Un directorio de CA efímera que quede así (`%TEMP%\peeling-machine-ca-*`, que contiene una clave de CA y el token de la API) se elimina la próxima vez que se inicia cualquier instancia.

Un programa que inicia una instancia puede detenerla limpiamente cerrando su entrada estándar, si la inicia con `--exit-on-stdin-close` y una tubería como stdin. En Node:

```js
const { spawn } = require('node:child_process');
const pm = spawn('peeling-machine', ['run', '--har', 'traffic.har', '--exit-on-stdin-close'],
  { stdio: ['pipe', 'inherit', 'inherit'] });
// ... later: a clean stop, traffic.har is written
pm.stdin.end();
```

Lo que se escriba en la tubería se ignora; la instancia se detiene al llegar a su fin, así que un stdin que ya está en su fin (`NUL`, `/dev/null`) la detiene al instante. El flag funciona en todos los sistemas. La extensión de VS Code detiene así sus instancias en Windows.

## Las variables

`peeling-machine env` imprime las variables que enrutan una shell, o cualquier programa, por una instancia en ejecución; `record` establece las mismas para su comando.

```bash
eval "$(peeling-machine env)"                                 # sh, bash, zsh: the default instance
peeling-machine env --shell fish | source                     # fish
peeling-machine env --shell powershell | Invoke-Expression    # PowerShell
peeling-machine env --addr-file pm.json --shell dotenv >> "$GITHUB_ENV"
peeling-machine env --addr-file pm.json --shell json          # {"HTTP_PROXY": "...", ...}
eval "$(peeling-machine env --unset)"                         # remove them again
```

- **Proxy:** `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, en mayúsculas y minúsculas, todas `http://`; `NODE_USE_ENV_PROXY=1` (Node 22.21+ / 24+).
- **CA:** `NODE_EXTRA_CA_CERTS` y `DENO_CERT` apuntan a `ca.crt` (se agrega a las raíces propias del runtime). `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`, `AWS_CA_BUNDLE` y `CARGO_HTTP_CAINFO` reemplazan un almacén de confianza, así que apuntan a `ca-bundle.pem`: las raíces del sistema más la CA del proxy, de modo que los hosts a los que se llega sin el proxy siguen verificándose. En Windows, las raíces vienen del almacén de certificados (Entidades de certificación raíz de confianza y Entidades de certificación raíz de terceros).
- **`NO_PROXY`:** tus propias entradas, luego `localhost,127.0.0.1,::1`, salvo con `--proxy-loopback`.
- **Peeling Machine:** `PEELING_MACHINE_CA_DIR`, `PEELING_MACHINE_API_URL`; `PEELING_MACHINE_API_TOKEN` solo con `--with-token`.

`env` encuentra la instancia mediante `--addr-file`, o si no, mediante `--proxy-addr`, `--api-addr` y `--ca-dir` (los valores predeterminados de `run`). Falla cuando nada escucha en la dirección del proxy (`--no-check` omite esa comprobación).

Go y .NET en macOS / Windows, Java, y Node antes de 22.21 necesitan más que variables: consulta [`docs/ci.md`](../../ci.md#runtimes-that-need-more). Cada variable y quién la lee: [`docs/ci.md`](../../ci.md#the-variables).

## Imagen de contenedor

```bash
docker build -t peeling-machine .
docker run --rm --name pm -p 127.0.0.1:8080:8080 -p 127.0.0.1:9090:9090 peeling-machine
```

La imagen es distroless y se ejecuta como un usuario sin privilegios de root. Su comando predeterminado escucha en `0.0.0.0:8080` / `:9090` dentro del contenedor, guarda la CA y el token en `/data` y escribe `/data/capture.har` con `docker stop`. No se publica ninguna imagen; constrúyela tú mismo. Cómo sacar la CA y el HAR, y cómo ejecutarla como contenedor de servicio de CI: [`docs/ci.md`](../../ci.md#container-image).

## Automatizar la API con scripts

Todo lo que hace la GUI pasa por la API en el puerto de la API, así que los scripts también pueden hacerlo. Todas las rutas `/api/*` excepto `/api/ca` y `/api/health` necesitan el token:

```bash
TOKEN=$(peeling-machine api token)

# Search: 5xx from *.api.dev in the last hour, ten at a time
curl -H "Authorization: Bearer $TOKEN" \
  'http://127.0.0.1:9090/api/exchanges?host=*.api.dev&status_min=500&status_max=599&last_seconds=3600&limit=10'

# Follow new traffic live (Server-Sent Events):
curl -N -H "Authorization: Bearer $TOKEN" http://127.0.0.1:9090/api/stream

# ...including exchanges still in flight:
curl -N -H "Authorization: Bearer $TOKEN" 'http://127.0.0.1:9090/api/stream?live=1'
```

Los endpoints para buscar, reproducir, breakpoints, reglas de reescritura, decodificadores de protocolos y archivos HAR, con sus parámetros y respuestas, están en [`docs/api.md`](../../api.md).
