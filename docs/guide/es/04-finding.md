# Encontrar lo que buscas

<!-- i18n-source: docs/guide/en/04-finding.md sha256:21fdea2d862b -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/04-finding.md](../en/04-finding.md) (versión `21fdea2d862b`, 2026-12-21).

La barra de filtros debajo de la barra de herramientas reduce cada vista a los intercambios que te interesan. Este capítulo trata los chips, la sintaxis de consulta escrita, cómo compartir y guardar un filtro, y cómo paginar hacia atrás por el historial anterior con el mismo filtro.

## La barra de filtros

Haz clic en los chips (método, `2xx` … `5xx`, En curso / Retenidos / Terminados, Con cuerpo, Solo errores, y Tipo en cuanto hay tráfico que no es HTTP), escribe un glob de host o una ruta, elige una ventana de tiempo o escribe una consulta. Los chips y la consulta se mantienen sincronizados: hacer clic en un chip reescribe la consulta, y editar la consulta mueve los chips. Presiona `/` para ir a la consulta y `Esc` para borrarla.

## Sintaxis de consulta

| Consulta | Coincide con |
| --- | --- |
| `host:*.api.dev,localhost:3000` | glob de host, sin distinguir mayúsculas: `*.api.dev` es solo subdominios, `*api.dev` incluye `api.dev`; un patrón con puerto coincide con `host:port`; las clases `[...]` siguen `path.Match` de Go (solo `^` niega) |
| `method:POST,PUT` | cualquiera de estos métodos |
| `status:5xx,404,400-403` | una clase, un código exacto o un rango; un intercambio que aún no tiene respuesta nunca coincide |
| `path:/users` | la ruta y la cadena de consulta contienen esto (sin distinguir mayúsculas) |
| `type:json` | el `Content-Type` de la respuesta contiene esto |
| `state:live,held,done` (o `is:held`) | `live` es todo lo que aún no terminó: pendiente, recibiendo o retenido en un breakpoint |
| `is:error` | falló el viaje de ida y vuelta a upstream |
| `has:body` | se capturó un cuerpo de respuesta |
| `kind:ws,tcp` | tipo de intercambio: `http`, `ws`, `tcp`, `udp` |
| `last:5m`, `since:2026-12-12T21:00:00Z`, `until:…` | ventana de tiempo (`s`, `m`, `h`, `d`, como máximo `36500d`; RFC 3339, `until` excluido) |
| cualquier otra palabra | el host, la ruta o el estado la contienen |

- Las comas dentro de un término significan O; los términos separados significan Y: `host:*.api.dev status:5xx method:POST`.
- Pon entre comillas los valores con espacios: `path:"a b"`.
- Un término que no se puede analizar se subraya en rojo y se ignora.
- Los nombres de campo y sus significados son los del servidor MCP (`path_contains:`, `content_type:`, `errored_only:true`, `last_seconds:300` también funcionan), así que un filtro que armas aquí describe los mismos intercambios a un agente.

El servidor entiende la misma sintaxis: el parámetro `query` de la API, el campo `query` de las herramientas MCP y el filtro de la extensión de VS Code la aceptan tal cual. Una búsqueda escrita aquí se puede pasar a un agente o a `curl` sin cambios:

```bash
curl -G -H "Authorization: Bearer $(peeling-machine api token)" \
     --data-urlencode 'query=host:*.api.dev status:5xx' \
     http://127.0.0.1:9090/api/exchanges
```

Las palabras clave de la consulta (`host:`, `status:`, …) son parte de la sintaxis y se quedan en inglés sea cual sea el idioma de la GUI.

## Compartir y guardar un filtro

La consulta se guarda en la URL de la página (`/?q=status%3A5xx`): copia la barra de direcciones, o usa **★ Guardados → Copiar enlace**, para compartir una vista. **★ Guardados** también lista las búsquedas recientes y te permite guardar el filtro actual con un nombre. Ambos viven en el `localStorage` de este navegador, así que otro navegador (o la extensión de VS Code) no los ve. Un filtro guardado también puede convertirse en un [botón de atajo](06-toolbox.md#botones-de-atajo).

## Intercambios anteriores

La GUI empieza con los 500 intercambios más recientes más el tráfico en vivo, y conserva los 1000 más recientes de ellos. La fila al pie de cada vista dice cuántos intercambios anteriores coinciden con el filtro actual (`500 de 1,500 mostrados · 1,000 anteriores coinciden en el historial`); **Cargar 200 anteriores** obtiene la siguiente página de la búsqueda del servidor, con el filtro.

- Con `--store=sqlite` puedes paginar hacia atrás por todo el historial guardado ([Conservar el historial en SQLite](07-storage.md#conservar-el-historial-en-sqlite)). Con el almacenamiento en memoria predeterminado, la fila indica cuándo no hay nada anterior al búfer circular.
- Las páginas anteriores se mantienen separadas de la lista en vivo: el tráfico en vivo nunca las desplaza, y no se pierde nada entre las dos.
- Cambiar el filtro o presionar **Borrar** las descarta.

La lista y las páginas anteriores llegan sin cuerpos; el panel de detalle obtiene los cuerpos del intercambio seleccionado cuando lo abres.
