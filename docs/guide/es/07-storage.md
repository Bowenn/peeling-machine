# Almacenamiento, HAR y cURL

<!-- i18n-source: docs/guide/en/07-storage.md sha256:79ce11d2b0e7 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/07-storage.md](../en/07-storage.md) (versión `79ce11d2b0e7`, 2026-12-21).

Dónde viven las capturas (en memoria o en un archivo SQLite que sobrevive a los reinicios), cómo sacarlas y volver a traerlas como archivos HAR, y cómo copiar una solicitud como comando `curl`.

## En memoria (la opción predeterminada)

Por defecto, las capturas viven en un búfer circular con los `--buffer-size` intercambios más recientes (1000) y desaparecen cuando el proceso termina. **Borrar** en la barra de herramientas lo vacía.

## Conservar el historial en SQLite

Con `--store=sqlite`, las capturas se escriben en una base de datos SQLite (`~/.peeling-machine/captures.db`, o `--store-path`) y siguen ahí después de un reinicio:

```bash
peeling-machine --store=sqlite                                   # keep a week, at most 100 000 exchanges
peeling-machine --store=sqlite --store-max-age 24h --store-max-rows 0
```

- **La retención** se ejecuta después de cada lote y una vez por minuto: `--store-max-rows` conserva los N más recientes (predeterminado 100 000, `0`: sin límite), `--store-max-age` elimina lo que empezó hace más tiempo (predeterminado `168h`, una semana; `0`: conservar para siempre).
- **Borrar** (`DELETE /api/exchanges`) también elimina todo lo que hay en la base de datos.
- **El disco nunca ralentiza el tráfico.** Los intercambios permanecen en memoria mientras están en curso (así que los intercambios en vivo y retenidos se muestran como siempre) y se escriben por lotes cuando terminan. Si el disco no da abasto, hasta 10 000 intercambios terminados (256 MiB) esperan en cola en memoria; pasado eso, los más antiguos de la cola se descartan con una advertencia. Los intercambios que siguen en curso cuando el proceso se detiene no se guardan.
- Sigue siendo un solo binario: el motor SQLite es Go puro, no hace falta un compilador de C.
- La GUI, la API, las herramientas MCP y la extensión de VS Code funcionan igual con cualquiera de los dos almacenes. Las búsquedas se ejecutan en el servidor, así que la fila **Cargar anteriores** de la GUI ([Intercambios anteriores](04-finding.md#intercambios-anteriores)) y un agente pueden llegar a todo el historial.
- No hay migración del búfer en memoria a SQLite.

**La base de datos es tráfico descifrado**, no cifrado, incluidas las cookies y los encabezados `Authorization`: consulta [Archivos que contienen tráfico](11-security.md#archivos-que-contienen-tráfico).

## HAR

HAR ([1.2](http://www.softwareishard.com/blog/har-12-spec/)) es el formato de archivo que leen y escriben las herramientas para desarrolladores de los navegadores.

- **⤓ HAR** en la barra de herramientas descarga los intercambios que coinciden con el filtro actual. El servidor aplica el filtro completo, incluida la sintaxis de consulta, así que el archivo contiene lo que muestra la lista (más las coincidencias anteriores que la lista no ha cargado). Los historiales SQLite grandes se transmiten en flujo, no se cargan de una vez.
- **⤒ Importar** agrega las entradas de un archivo HAR como intercambios nuevos, marcados como `imported`, con ids nuevos. Aparecen en vivo, y con `--store=sqlite` se guardan como las capturas (y la retención se aplica según sus fechas originales). Límites: 256 MiB, 100 000 entradas; las entradas que no son HTTP (`data:`, una entrada `ws:` sin tramas) se omiten y se informan.
- Los WebSockets se escriben (y se vuelven a leer) como los escriben las devtools de Chrome: una entrada `wss://` con sus tramas en `_webSocketMessages`. Los intercambios TCP y UDP sin procesar no tienen HTTP que describir y quedan fuera del archivo; el encabezado `X-Skipped-Count` de la descarga y el comentario del archivo dicen cuántos.
- Los cuerpos se decodifican en el archivo (gzip y similares deshechos), los binarios van en base64 y las capturas truncadas se marcan (`_truncated` más un comentario).

Desde un script:

```bash
TOKEN=$(peeling-machine api token)
curl -H "Authorization: Bearer $TOKEN" -o errors.har 'http://127.0.0.1:9090/api/export.har?status_min=500'
curl -H "Authorization: Bearer $TOKEN" --data-binary @errors.har http://127.0.0.1:9090/api/import.har
```

La exportación acepta los mismos parámetros de filtro que la búsqueda; detalles en [`docs/api.md`](../../api.md#har). Para obtener un archivo HAR sin la GUI cuando termina una ejecución, usa `--har` ([Uso en CI y sin interfaz (headless)](08-headless.md)).

## Copiar como cURL

**Copiar como cURL** en el panel de detalle copia la solicitud como un comando de bash / zsh: método, URL, encabezados (sin los hop-by-hop, `Content-Length` ni `Host`) y el cuerpo, entrecomillado para que las comillas y los saltos de línea se conserven.

- Un cuerpo binario se pasa por tubería con `printf`.
- Un cuerpo de más de 64 KiB se lee en su lugar de `body.bin`, y la información sobre herramientas del botón lo indica, igual que para un cuerpo truncado.

Para enviarlo de nuevo por el proxy, agrega:

```bash
-x http://127.0.0.1:8080 --cacert "$(peeling-machine ca export)"
```
