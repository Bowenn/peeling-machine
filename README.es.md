# peeling-machine

[English](README.md) | [简体中文](README.zh-CN.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | Español

<!-- i18n-source: README.md sha256:5447324c53f6 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [README.md](README.md) (versión `5447324c53f6`, 2026-12-21).

Peeling Machine es una herramienta para desarrolladores que captura e inspecciona el tráfico de red HTTP/HTTPS local. Funciona como un proxy MITM local con su propia autoridad de certificación (CA), que intercepta, descifra y registra las solicitudes de navegadores y dispositivos móviles para depurar APIs y analizar la red con facilidad.

Es un único binario de Go autocontenido con una GUI de React integrada, que se sirve en tu navegador. Además de HTTP, registra WebSockets, flujos TCP sin procesar y datagramas UDP; reproduce, pausa y reescribe el tráfico; y funciona sin interfaz (headless) en CI, desde VS Code y para agentes de IA mediante MCP.

**La [guía del usuario](docs/guide/es/README.md) tiene los detalles**; esta página es el panorama general.

## Instalación

Descarga el archivo para tu sistema desde [GitHub Releases](https://github.com/Bowenn/peeling-machine/releases), compruébalo con `checksums.txt` y pon el binario en tu `PATH`:

```bash
# macOS on Apple silicon; the guide lists the other archives
shasum -a 256 --ignore-missing -c checksums.txt
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

Los binarios todavía no están firmados, así que macOS y Windows preguntan antes de la primera ejecución: consulta [macOS](docs/guide/es/01-install.md#permitir-el-binario-sin-firmar-en-macos) y [Windows](docs/guide/es/01-install.md#smartscreen-en-windows).

Para compilar desde el código fuente en su lugar, necesitas Go 1.26.2+ (la versión de `go.mod`) y, para compilar la GUI, Node 20.19+ o 22.12+ con [pnpm](https://pnpm.io).

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the binary and put it on your PATH.
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

Desde el repositorio, `go run ./cmd/peeling-machine` funciona en cualquier lugar donde esta página escribe `peeling-machine`. Más en [Instalación y primera ejecución](docs/guide/es/01-install.md).

## Inicio rápido

```bash
# Run (proxy on 127.0.0.1:8080, API + GUI on 127.0.0.1:9090, CA and API token stored in ~/.peeling-machine)
peeling-machine

# Open the GUI (no token to paste: the page gives this machine's browser a session cookie)
open http://127.0.0.1:9090/

# Print the root CA path so you can install it into your OS / browser trust store
peeling-machine ca export

# Send a request through the proxy
curl --cacert "$(peeling-machine ca export)" -x http://127.0.0.1:8080 https://example.com/
```

Confiar en la CA en macOS, Windows, Linux, Firefox y teléfonos, y volver a quitarla: [Confiar en la CA](docs/guide/es/01-install.md#confiar-en-la-ca). Lee primero [Seguridad](#seguridad). Para un navegador, configura su proxy HTTP/HTTPS en `127.0.0.1:8080`; para una shell, `eval "$(peeling-machine env)"` ([Capturar tráfico](docs/guide/es/02-capturing.md)).

## Funciones

- **HTTP y HTTPS**, capturados con encabezados y cuerpos completos mientras se transmiten; los cuerpos reenviados nunca se cortan, y la copia almacenada se limita a 1 MiB ([Capturar tráfico](docs/guide/es/02-capturing.md)).
- **SOCKS5** en el mismo puerto, **WebSockets** trama por trama, flujos **TCP sin procesar**, datagramas **UDP** y **TLS passthrough** para apps que fijan sus certificados ([Qué se registra](docs/guide/es/02-capturing.md#qué-se-registra)).
- **Vinculación de teléfonos**: una página con un código QR, la huella digital de la CA y los pasos para cada plataforma ([Teléfonos y otros dispositivos](docs/guide/es/02-capturing.md#teléfonos-y-otros-dispositivos)).
- **Proxies upstream**: encadena a través de un proxy HTTP o SOCKS5, o por host desde un archivo de reglas ([Pasar por otro proxy](docs/guide/es/02-capturing.md#pasar-por-otro-proxy)).
- **Tres vistas**, Lista, Línea de tiempo y Dominios, en vivo a medida que llega el tráfico ([Vistas](docs/guide/es/03-reading.md#vistas)).
- **Visores de cuerpo**: árbol JSON, eventos enviados por el servidor, medios, texto, hex; los cuerpos comprimidos se decodifican ([Visores de cuerpo](docs/guide/es/03-reading.md#visores-de-cuerpo)).
- **Decodificadores de protocolo**: protocolos TCP personalizados divididos en tramas y campos a partir de un archivo JSON ([Tramas decodificadas](docs/guide/es/03-reading.md#tramas-decodificadas)).
- **Filtros**: chips o una consulta escrita (`host:*.api.dev status:5xx method:POST`), que se pueden compartir como enlace, guardar con un nombre y usar para paginar por el historial anterior ([Encontrar lo que buscas](docs/guide/es/04-finding.md)).
- **Reproducir** cualquier solicitud, sin cambios o editada ([Reproducir](docs/guide/es/05-changing.md#reproducir)).
- **Breakpoints**: pausa solicitudes o respuestas, edítalas y libéralas en el orden que elijas para reproducir condiciones de carrera ([Breakpoints](docs/guide/es/05-changing.md#breakpoints)).
- **Reglas de reescritura y limitación**: cambia encabezados, redirige, simula respuestas, agrega latencia, limita el ancho de banda ([Reglas de reescritura y limitación](docs/guide/es/05-changing.md#reglas-de-reescritura-y-limitación)).
- **Caja de herramientas**: decodificación de base64 / URL / hex, JWT y marcas de tiempo en la página; un **diff** de dos intercambios; **botones de atajo** ([Caja de herramientas, diff y botones de atajo](docs/guide/es/06-toolbox.md)).
- **Historial en SQLite** entre reinicios, con retención ([Conservar el historial en SQLite](docs/guide/es/07-storage.md#conservar-el-historial-en-sqlite)).
- Exportación e importación **HAR**, **copiar como cURL** ([HAR](docs/guide/es/07-storage.md#har), [Copiar como cURL](docs/guide/es/07-storage.md#copiar-como-curl)).
- **Sin interfaz y CI**: `peeling-machine record --har traffic.har -- npm test`, `env`, una imagen de contenedor ([Uso en CI y sin interfaz (headless)](docs/guide/es/08-headless.md)).
- **Extensión de VS Code**: inicia o conéctate, explora y reproduce intercambios, enruta sesiones de depuración y terminales ([VS Code](docs/guide/es/09-vscode.md)).
- **Agentes de IA (MCP)**: solo lectura de forma predeterminada, herramientas de escritura detrás de un flag, secretos ocultos ([Agentes de IA](docs/guide/es/10-mcp.md)).
- **Idiomas**: la GUI, las páginas de vinculación y la extensión en inglés, chino simplificado, japonés, coreano y español, y los tuyos desde una carpeta ([Idiomas](docs/guide/es/12-languages.md)).

Lo que aún está planeado: consulta la hoja de ruta, [`docs/plan.md`](docs/plan.md).

## Seguridad

La CA raíz de Peeling Machine es una **primitiva de ataque**: un dispositivo que confía en ella acepta los certificados que este proceso falsifica para **cualquier** nombre de host. Lo esencial (detalles en [Seguridad y solución de problemas](docs/guide/es/11-security.md)):

- **Instala la CA solo en dispositivos que sean tuyos, y quítala cuando termines** ([Quitar la CA](docs/guide/es/01-install.md#quitar-la-ca)). Su clave privada es `~/.peeling-machine/ca.key`.
- **Loopback de forma predeterminada.** Ambos puertos escuchan en `127.0.0.1`. Vincularlos a tu red (`--proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090`, para un teléfono) es una activación explícita que imprime un `WARN:` y convierte el puerto del proxy en un proxy abierto para esa red ([En una red compartida](docs/guide/es/11-security.md#en-una-red-compartida)).
- **La API necesita un token** (`~/.peeling-machine/api-token`, `peeling-machine api token`), salvo `/api/ca` y `/api/health`. Un navegador en esta computadora recibe en su lugar una cookie de sesión; otros dispositivos abren una vez el enlace de `peeling-machine api url` ([Acceso a la API](docs/guide/es/11-security.md#acceso-a-la-api)).
- **Las capturas son tráfico descifrado.** Una base de datos de `--store=sqlite` y los archivos HAR guardan cookies y encabezados `Authorization` en texto plano ([Archivos que contienen tráfico](docs/guide/es/11-security.md#archivos-que-contienen-tráfico)).

## Documentación

- [Guía del usuario](docs/guide/es/README.md): instalar, capturar, leer, encontrar y cambiar el tráfico, CI, VS Code, MCP, seguridad, idiomas.
- Documentación para desarrolladores (en inglés): [`docs/api.md`](docs/api.md) (el contrato de la API), [`docs/ci.md`](docs/ci.md) (sin interfaz y CI), [`docs/mcp.md`](docs/mcp.md) (herramientas MCP), [`docs/rewrites.md`](docs/rewrites.md) (reglas de reescritura), [`docs/proxies.md`](docs/proxies.md) (reglas upstream), [`docs/protocols.md`](docs/protocols.md) (decodificadores de protocolo), [`vscode/README.md`](vscode/README.md) (la extensión).
- [`docs/plan.md`](docs/plan.md) (hoja de ruta) y [`CLAUDE.md`](CLAUDE.md) (notas de arquitectura e invariantes).

## Desarrollo

```bash
go build ./...
go test -race ./...                                    # full Go suite (keep it race-clean)
go test ./internal/proxy -run TestHTTPSConnectIntercept  # one test
go vet ./...

cd web && pnpm run dev       # GUI dev loop: Vite on :5173, /api proxied to the Go server on 127.0.0.1:9090
cd web && pnpm test          # GUI unit tests (Vitest)

cd vscode && pnpm install && pnpm test    # VS Code extension: type-check + unit tests (Vitest)
cd vscode && pnpm run test:integration    # ...in VS Code against a freshly built binary (opens a window)
cd vscode && pnpm run package             # peeling-machine.vsix
```

- El repositorio incluye un marcador de posición `web/dist/index.html` para que `go build ./...` funcione antes del primer `pnpm run build`. La compilación lo sobrescribe: ejecuta `git checkout web/dist/index.html` antes de hacer commit, y vuelve a compilar el binario de Go después de cada compilación de la GUI para integrar el nuevo paquete.
- El servidor de desarrollo de Vite reenvía `/api/*` a `127.0.0.1:9090` y agrega el token de la API de `~/.peeling-machine/api-token` como encabezado bearer, así que el binario de Go y `pnpm run dev` funcionan lado a lado sin nada que pegar. Con un `--ca-dir` o `--api-addr` no predeterminado, configura `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL` (p. ej. `http://127.0.0.1:19090`) para Vite. Solo Vite y `peeling-machine mcp` leen estas variables.

Dos listeners, un proceso: `127.0.0.1:8080` es el proxy (HTTP y SOCKS5, que se distinguen por el primer byte; los túneles `CONNECT` se enrutan según sus primeros bytes a la intercepción TLS, a HTTP sin cifrar o a un flujo sin procesar), y `127.0.0.1:9090` sirve la API y la GUI, de modo que el puerto del proxy solo habla el protocolo de proxy.

```
cmd/peeling-machine   CLI entrypoint and wiring; record, env, the instance lifecycle (free ports, HAR on exit)
internal/ca           root CA generate-or-load + on-demand leaf certs
internal/proxy        HTTP + HTTPS MITM proxy, SOCKS5, tunnels, raw TCP / UDP / WebSocket capture, TLS passthrough, pause points
internal/breakpoint   breakpoint rules and the hold queue
internal/rewrite      rewrite rules, the bandwidth throttle, the rules file
internal/decode       protocol decoders for raw TCP streams
internal/filewatch    poll-based hot reload of the rules, passthrough and protocols files
internal/transport    pluggable upstream (direct, HTTP / SOCKS5 chains, per-host rules)
internal/capture      Store interface: in-memory ring or SQLite, search, fan-out of exchanges
internal/api          REST + SSE API, HAR export / import, pairing pages; serves the embedded GUI
internal/har          HAR 1.2 conversion, streaming writer, structure check
internal/mcp          MCP server, a client of the API
internal/proxyenv     the address file, the proxy / CA variables, the CA bundle
internal/config       flag defaults
web/                  Vite + React + TypeScript GUI; web/dist is //go:embed-ed
vscode/               VS Code extension (its own pnpm project)
docs/guide/           the user guide
Dockerfile            multi-stage build of a minimal, non-root image
```

## Licencia

Consulta [`LICENSE`](LICENSE).
