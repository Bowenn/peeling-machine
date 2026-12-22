# Leer intercambios

<!-- i18n-source: docs/guide/en/03-reading.md sha256:31180ea37db2 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/03-reading.md](../en/03-reading.md) (versión `31180ea37db2`, 2026-12-21).

Este capítulo recorre la GUI en `http://127.0.0.1:9090/`: las tres vistas del tráfico capturado, el panel de detalle, los visores de cuerpo, los flujos WebSocket / TCP / UDP y los protocolos TCP personalizados decodificados en tramas y campos.

## La ventana

De arriba abajo y de izquierda a derecha:

- la **barra de herramientas**: el conteo de intercambios y el estado del flujo en vivo, el selector de vista, **Herramientas**, **⏸ Breakpoints**, **⇄ Reglas**, **⤓ HAR** / **⤒ Importar**, **Vincular teléfono**, **Descargar CA** y **Borrar**;
- la **barra de filtros**, con los botones de atajo a su derecha ([Encontrar lo que buscas](04-finding.md), [Botones de atajo](06-toolbox.md#botones-de-atajo));
- la **vista** de los intercambios filtrados (Lista, Línea de tiempo o Dominios);
- el **panel de detalle** del intercambio seleccionado;
- un **panel lateral** a la derecha con dos pestañas, Breakpoints y Herramientas. Está acoplado a partir de 1200 px de ancho y flota sobre el panel de detalle por debajo de eso.

Los intercambios aparecen en cuanto empiezan y se actualizan mientras se ejecutan: un flujo abierto de eventos enviados por el servidor o una descarga larga muestra su estado, sus encabezados, el cuerpo hasta el momento y el tiempo transcurrido antes de terminar.

## Vistas

El selector de la barra de herramientas (o las teclas `1`, `2`, `3`) elige cómo se muestran los intercambios filtrados. Las tres comparten la barra de filtros, la selección y el panel de detalle: al cambiar se conserva el intercambio seleccionado y se desplaza hasta él. Si el filtro oculta el intercambio seleccionado, el panel de detalle lo conserva y lo indica, con un enlace para quitar el filtro. La vista se guarda en la URL (`?view=timeline`, junto a `?q=`), así que un enlace abre la misma vista.

### Lista

Los más recientes primero, una fila por intercambio. `↑` / `↓` mueven la selección. Marcadores en las filas: **↻** una reproducción, **⏸** retenido en un breakpoint, y el tipo (`WS`, `TCP`, `UDP`) en la columna de método para los flujos.

### Línea de tiempo

Un carril por host (`host:port`), cada intercambio es una barra desde su inicio, tan larga como lo que tardó; las llamadas que se superponen se apilan en subfilas.

- El color es la clase de estado. Los errores de transporte tienen contorno rojo, una solicitud pendiente está hueca, una respuesta en transmisión tiene franjas en movimiento con una marca por fragmento, un intercambio retenido está rayado (amarillo en la solicitud, morado en la respuesta) con una línea punteada hasta su liberación automática, una respuesta simulada tiene un contorno naranja discontinuo, y una reproducción se enlaza con su original al pasar el cursor.
- De forma predeterminada, la línea de tiempo sigue el "ahora" en una ventana de 2 minutos. Arrastrar, desplazarse hacia los lados o hacer zoom la fija; **En vivo** (o `End` / `F`) la reanuda.
- Haz zoom con `Ctrl`/`⌘` + rueda, `+` / `−`, el menú de ventana o la vista general de abajo. `0` ajusta todo, `Z` hace zoom a la selección, `R` cambia el eje entre la hora del reloj y el tiempo relativo a la selección.
- Los silencios de 20 s o más se comprimen en una pausa corta: haz clic en ella para mostrar el intervalo a escala real, y haz clic en la marca discontinua que deja en el eje para volver a comprimirlo.
- `←` / `→` y `↑` / `↓` se mueven entre barras, `[` / `]` por id. Haz clic en el encabezado de un carril para plegarlo (`Alt`-clic pliega los demás).

### Dominios

Un árbol de host → ruta (sin la cadena de consulta) → intercambios. Cada nodo muestra su conteo, insignias 4xx / 5xx / ERR, contadores de en vivo / retenidos / reescritos / reproducciones, la llamada terminada más lenta y la última actividad.

- Las filas nunca se mueven con el tráfico en vivo; los nuevos hosts y rutas se agregan al final.
- **Enfocar errores** (`E`) abre las rutas con errores y pliega el resto.
- **Agrupar IDs** agrupa `/users/1` y `/users/2` como `/users/:id`.
- **Anidar subdominios** pone `api.github.com` bajo `github.com` (las IP y `localhost` quedan aparte, y los puertos nunca se combinan).
- Las teclas de flecha recorren el árbol; `Shift` + `→` / `←` abren o pliegan un subárbol completo.

Arrastra el borde entre la vista y el panel de detalle para cambiar su tamaño (doble clic para restablecerlo). El ancho, el zoom de la línea de tiempo y el plegado del árbol se recuerdan en el navegador.

## El panel de detalle

Para un intercambio HTTP, el panel de detalle tiene las pestañas **Solicitud** y **Respuesta**: la línea de solicitud o el estado, una tabla de encabezados y el cuerpo. Su encabezado contiene las acciones: **↻ Reproducir** y **Editar y reproducir** ([Reproducir](05-changing.md#reproducir)), **Copiar como cURL** ([Copiar como cURL](07-storage.md#copiar-como-curl)) y **Diff…** ([Diff](06-toolbox.md#diff)).

También indica cómo surgió el intercambio: "reproducción de #N" para una reproducción, **⇄ regla: acciones** cuando una regla de reescritura lo cambió, las retenciones por las que pasó, un error cuando falló el viaje de ida y vuelta a upstream, e `imported` para un intercambio de un archivo HAR.

Las listas y las páginas anteriores se cargan sin cuerpos; el panel de detalle obtiene los cuerpos del intercambio seleccionado cuando lo abres ("Cargando cuerpo…"), y Editar y reproducir espera hasta que estén disponibles.

## Visores de cuerpo

Un cuerpo se abre en un visor elegido según su tipo de contenido y sus bytes, con un selector para cambiarlo:

- **JSON**: un árbol plegable con búsqueda, copiar ruta y copiar valor. Las marcas de tiempo que contiene tienen una tarjeta flotante con la fecha.
- **Eventos**: eventos enviados por el servidor y NDJSON como una lista de eventos con la hora de llegada de cada uno.
- **Medios**: imágenes, audio y video integrados, con un aviso cuando la captura se truncó.
- **Texto** y **Hex** como alternativas.

Los cuerpos `gzip`, `deflate`, `br` y `zstd` se muestran decodificados, con un interruptor para volver a los bytes sin procesar. Un cuerpo más largo que `--body-cap` (1 MiB de forma predeterminada) se almacena y se muestra hasta el límite y se marca como truncado; el cliente igualmente lo recibió completo.

## Flujos

Los WebSockets, los flujos TCP sin procesar y los flujos UDP ([Qué se registra](02-capturing.md#qué-se-registra)) son listas de mensajes.

- Un **WebSocket** tiene una pestaña **Mensajes** junto a Solicitud y Respuesta (el handshake), y se abre en ella.
- Un intercambio **TCP** o **UDP** muestra los mensajes directamente, sin pestañas; no se puede reproducir ni comparar con diff.

Cada fila tiene la dirección (↑ cliente → servidor, ↓ servidor → cliente), el número, el tiempo desde el inicio, el tipo de trama WebSocket, el tamaño (`z` cuando se infló, `✂` cuando la captura lo cortó) y una vista previa. **Todos / ↑ Cliente / ↓ Servidor** filtra por dirección, y los ping y pong de WebSocket se pueden ocultar. Al seleccionar un mensaje se abre en el visor de cuerpo. Mientras el flujo está abierto, la lista sigue su final.

El tipo aparece en la columna de método de todas las vistas (`WS`, `TCP`, `UDP`), y la barra de filtros obtiene chips de **Tipo** (`kind:ws,tcp` en la consulta) en cuanto hay tráfico que no es HTTP.

Desde un script, la búsqueda acepta los mismos tipos:

```bash
# Only TCP and UDP exchanges
curl -H "Authorization: Bearer $(peeling-machine api token)" 'http://127.0.0.1:9090/api/exchanges?kind=tcp,udp'
```

Un intercambio tcp de un host en [TLS passthrough](02-capturing.md#tls-passthrough) no tiene mensajes, solo el SNI y los conteos de bytes.

## Tramas decodificadas

Un flujo TCP sin procesar se registra como los fragmentos que entregó la red. Para leer un protocolo personalizado en él, describe el protocolo en un archivo JSON e inicia con `--protocols`:

```bash
cat > ~/.peeling-machine/protocols.json <<'JSON'
{"protocols": [
  {"name": "kv", "match": {"host": "*:7000"},
   "framing": {"type": "length-prefixed", "size": 2},
   "fields": [
     {"name": "len", "type": "uint16"},
     {"name": "op", "type": "uint8"},
     {"name": "key", "type": "string", "size": 6},
     {"name": "value", "type": "json"}]}
]}
JSON
peeling-machine --protocols ~/.peeling-machine/protocols.json
```

Cada entrada selecciona flujos por destino (un glob de host, con o sin puerto, opcionalmente en una sola dirección) e indica:

- el **framing**: longitud `fixed`; `length-prefixed` con desplazamiento, tamaño, orden de bytes, si la longitud incluye el encabezado y un ajuste; o un `delimiter`;
- los **campos**: `uint8`–`uint64`, `bytes`, `string`, `json`, cada uno en un desplazamiento, con el tamaño de su tipo, un número, otro campo o hasta el final de la trama.

El archivo se valida de forma estricta (una entrada incorrecta se rechaza indicando su ruta) y se recarga cuando cambia; una edición rota mantiene los decodificadores anteriores.

Abre un intercambio tcp que coincida y el panel de detalle muestra **Tramas** en lugar de los **Fragmentos** sin procesar (un selector permite volver), e indica qué protocolo lo decodificó: una fila por trama con sus campos, y los campos de la trama seleccionada como una tabla sobre sus bytes. Las tramas repartidas en muchas lecturas se decodifican igual que las completas. Una trama que no se puede decodificar se muestra sin procesar con el error; los bytes después de la última trama completa se marcan como incompletos (aún llegando, cortados o más allá del límite de captura).

La decodificación es de solo lectura y se ejecuta cuando miras, sobre la copia capturada, nunca sobre los bytes reenviados, así que editar el archivo vuelve a decodificar las capturas anteriores (en la siguiente obtención: abre otro intercambio y vuelve). Las mismas tramas están en la API (`GET /api/exchanges/{id}?decode=1`, campo `decoded`) y en la herramienta MCP `get_exchange`; los decodificadores en sí están en `GET` / `PUT /api/protocols`. Esquema, límites y ejemplos completos: [`docs/protocols.md`](../../protocols.md).
