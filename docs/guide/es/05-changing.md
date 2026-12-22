# Cambiar el tráfico

<!-- i18n-source: docs/guide/en/05-changing.md sha256:28a094b350fd -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/05-changing.md](../en/05-changing.md) (versión `28a094b350fd`, 2026-12-21).

Peeling Machine puede hacer más que observar: enviar de nuevo una solicitud capturada (tal cual o editada), pausar el tráfico en un breakpoint y liberarlo en el orden que elijas, y cambiar el tráfico que coincide a su paso con reglas de reescritura, incluido hacerlo más lento.

Las tres cosas funcionan desde la GUI, desde scripts a través de la API (con el [token de la API](11-security.md#acceso-a-la-api)) y desde agentes de IA con las herramientas de escritura de MCP ([Agentes de IA](10-mcp.md)).

## Reproducir

Selecciona un intercambio en la GUI y luego:

- **↻ Reproducir** envía de nuevo la solicitud capturada, sin cambios.
- **Editar y reproducir** abre un editor para el método, la URL, los encabezados (activar, editar, agregar, quitar) y el cuerpo, y luego envía tu versión. ⌘/Ctrl + Enter envía.

En ambos casos el resultado es un nuevo intercambio marcado con **↻** en la lista; su panel de detalle enlaza con el original ("reproducción de #N"). Las reproducciones usan la configuración upstream actual (directa, `--upstream-*` o `--proxies-config`), el mismo límite de captura que el tráfico en vivo, y pasan por las reglas de reescritura y los breakpoints igual que el tráfico en vivo.

Para tener en cuenta:

- Si el cuerpo de la solicitud original era más grande que `--body-cap`, solo se almacenó su primera parte. Reproducir pregunta antes de enviar ese cuerpo truncado; Editar y reproducir avisa y envía lo que esté en el editor.
- La respuesta se lee solo hasta `--body-cap`, así que reproducir un flujo sin fin (eventos enviados por el servidor) termina al alcanzar el límite y se marca como truncado.
- Las actualizaciones a WebSocket no se reproducen como túneles (el handshake sale como un GET simple), los intercambios TCP y UDP no se pueden reproducir en absoluto, y los cuerpos de solicitud binarios se pueden reenviar pero no editar.

Desde un script:

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"

# Re-send exchange 42 unchanged
curl -X POST -H "$AUTH" http://localhost:9090/api/exchanges/42/replay

# Send an edited request (body is base64) and link it to exchange 42
curl -X POST -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/replay -d '{
  "method": "PUT",
  "url": "https://api.example.com/items/1",
  "headers": [["Content-Type", "application/json"]],
  "body": "'"$(printf '{"n":2}' | base64)"'",
  "replay_of": 42
}'
```

Ambos devuelven el nuevo intercambio como JSON, con `replay_of` definido. Detalles en [`docs/api.md`](../../api.md#post-apiexchangesidreplay).

Para comparar una reproducción con su original, usa **Diff con #n** ([Diff](06-toolbox.md#diff)).

## Breakpoints

Haz clic en **⏸ Breakpoints** en la barra de herramientas. La pestaña Breakpoints del panel lateral contiene las reglas y la cola de intercambios retenidos. Agrega una regla: una fase, más un método, un glob de host (`*.example.com`) y un glob de ruta (`/api/*`, donde `*` también cruza `/`) opcionales:

- La fase **Solicitud** pausa después de capturar la solicitud, antes de enviar nada a upstream.
- La fase **Respuesta** pausa cuando llegan los encabezados de la respuesta de upstream, antes de que nada llegue al cliente. Mientras tanto, el cuerpo se sigue descargando en un búfer (hasta `--body-cap`), así que puedes verlo.

Los intercambios que coinciden se detienen en la cola **Retenidos** (y reciben una insignia ⏸ en la lista); el panel lateral se abre solo cuando llega el primero. Con cada uno puedes:

- **Liberar** sin cambios.
- **Editar…** y luego liberar: método, URL, encabezados y cuerpo para una solicitud; estado, encabezados y cuerpo para una respuesta. Solo se envía lo que cambias: una respuesta liberada con ediciones de encabezados sigue transmitiendo su cuerpo real, mientras que un cuerpo editado lo reemplaza (exactamente como lo escribiste, con un `Content-Length` nuevo).
- **Abortar**: la conexión del cliente se corta sin respuesta, como si fallara la red, y el intercambio se registra con un error.

### Liberar en orden

Para reproducir una condición de carrera, deja que se acumulen varias solicitudes, arrástralas (o usa ↑ / ↓) al orden que quieras, desmarca las que quieras seguir reteniendo y presiona **Liberar en este orden**. Cada una se suelta solo después de que la anterior está en la red: su solicitud escrita hacia upstream o su respuesta escrita hacia el cliente. Dos solicitudes concurrentes A y B, liberadas primero B, llegan a tu servidor como B y luego A.

Para tener en cuenta:

- **Una conexión es serial.** HTTP/1.1 envía una solicitud a la vez por conexión, así que puedes reordenar solicitudes en conexiones distintas (ejecuciones separadas de `curl`, las conexiones paralelas de un navegador), no dos solicitudes en cola en la misma conexión keep-alive.
- **Toda retención tiene un tiempo límite** (`--hold-timeout`, 2 minutos de forma predeterminada, o el tiempo límite propio de la regla) y luego se libera sin cambios, así que un breakpoint olvidado no puede colgar tu app.
- **Un cliente que se va termina su retención.** Si el cliente cierra su conexión mientras está retenida, en claro o dentro de un túnel HTTPS, `CONNECT` o SOCKS5, la retención termina como `client_gone`, una petición retenida nunca se envía upstream y el intercambio registra `client went away`. Un cliente que cierra su lado de envío mientras espera también cuenta como ido.
- Los breakpoints también atrapan las reproducciones; la reproducción termina cuando acaba su retención. Las actualizaciones a WebSocket nunca se retienen en la fase de respuesta.
- Las reglas viven en memoria y desaparecen tras un reinicio.

Desde un script:

```bash
AUTH="Authorization: Bearer $(peeling-machine api token)"
# Hold every response from /api/* for up to 30 s
curl -H "$AUTH" -H 'Content-Type: application/json' http://localhost:9090/api/breakpoints \
     -d '{"enabled": true, "phase": "response", "path": "/api/*", "timeout_ms": 30000}'
curl -H "$AUTH" http://localhost:9090/api/held                    # what is held (hold ids)
curl -H "$AUTH" -X POST http://localhost:9090/api/held/release \
     -H 'Content-Type: application/json' -d '{"order": [7, 3]}'   # 7 goes first, then 3
```

Ediciones, resultados y eventos: [`docs/api.md`](../../api.md#breakpoints-and-the-hold-queue).

## Reglas de reescritura y limitación

Haz clic en **⇄ Reglas** en la barra de herramientas, o inicia con `--rewrites ~/.peeling-machine/rewrites.json` para guardar las reglas en un archivo (se recarga en caliente, y la GUI guarda en él; sin el flag, las reglas viven solo en memoria). Cada regla es una coincidencia (método, glob de host, glob de ruta, encabezados de la solicitud) más acciones:

| Acción | Qué hace |
| --- | --- |
| `set-header` / `remove-header` | cambia un encabezado de la solicitud (antes de que vaya a upstream) o de la respuesta (antes de que lo vea el cliente) |
| `rewrite-url` | envía la solicitud a otro lugar: `"url": "http://127.0.0.1:3000"` conserva la ruta y la consulta, o una expresión regular `from` / `to` |
| `delay` | agrega latencia antes de que la solicitud vaya a upstream, o antes de que la respuesta llegue al cliente |
| `bandwidth` | limita la velocidad de descarga (o de subida) en kbps; los flujos igualmente entregan su primer evento de inmediato |
| `return-status` / `mock-body` | responde localmente, sin contactar al servidor |

- Los **perfiles de limitación** del panel (Slow 3G, Fast 3G, DSL, +1 s latency) se aplican con un clic cada uno; la casilla de activar/desactivar de una fila también guarda de inmediato. Las demás ediciones en la tabla son un borrador hasta que presionas **Guardar**.
- Se aplican en orden todas las reglas activas que coinciden.
- Las reescrituras se ejecutan antes que los breakpoints en cada punto de pausa, así que un breakpoint muestra el intercambio reescrito y tu edición ahí tiene la última palabra.
- Una espera de `delay` o `bandwidth` termina en cuanto el cliente se va, y no se envía nada upstream para un cliente que ya no está.
- Los intercambios cambiados por una regla muestran **⇄ regla: acciones** en el panel de detalle.
- Si alguien más (otra pestaña, un script, un agente, una edición del archivo) cambió las reglas desde que abriste el panel, se rechaza el guardado y el panel ofrece recargar.

```bash
cat > ~/.peeling-machine/rewrites.json <<'JSON'
{"rules": [
  {"name": "API down", "match": {"host": "api.example.com", "path": "/v1/*"},
   "actions": [{"type": "return-status", "status": 503},
               {"type": "mock-body", "body": "{\"error\":\"maintenance\"}", "content_type": "application/json"}]},
  {"name": "Slow downloads", "match": {"path": "*.zip"}, "actions": [{"type": "bandwidth", "kbps": 800}]}
]}
JSON
peeling-machine --rewrites ~/.peeling-machine/rewrites.json
```

El esquema, cómo se combinan las reglas y el orden completo de reescrituras y breakpoints: [`docs/rewrites.md`](../../rewrites.md). La API es `GET` / `PUT /api/rewrites` ([`docs/api.md`](../../api.md#rewrite-rules)).

Un perfil de limitación o una regla también se puede activar o desactivar desde un [botón de atajo](06-toolbox.md#botones-de-atajo).
