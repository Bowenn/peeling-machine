# Agentes de IA (MCP)

<!-- i18n-source: docs/guide/en/10-mcp.md sha256:be9976de6175 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/10-mcp.md](../en/10-mcp.md) (versión `be9976de6175`, 2026-12-21).

`peeling-machine mcp` es un servidor [Model Context Protocol](https://modelcontextprotocol.io). Permite que un agente de IA (Claude Code, Claude Desktop, VS Code, Cursor o cualquier otro cliente MCP) busque y lea lo que ha capturado una instancia de Peeling Machine en ejecución y, solo cuando lo permites, actúe sobre ese tráfico. La referencia completa de las herramientas, las opciones y las notas de seguridad están en [`docs/mcp.md`](../../mcp.md).

## Configuración

El servidor MCP es un cliente de la API de una instancia en ejecución: no inicia un proxy. Inicia Peeling Machine como siempre (una vez, en su propia terminal), con el binario en tu `PATH` ([Compilar](01-install.md#compilar)):

```bash
peeling-machine
```

Luego registra el servidor MCP en tu cliente. En Claude Code:

```bash
claude mcp add peeling-machine -- peeling-machine mcp
```

Eso lo registra solo para el proyecto actual; agrega `--scope user` para tenerlo en todos los proyectos. Los clientes que usan una configuración JSON (Claude Desktop, Cursor, un `.mcp.json` de proyecto) usan la entrada stdio habitual:

```json
{
  "mcpServers": {
    "peeling-machine": {
      "command": "peeling-machine",
      "args": ["mcp"]
    }
  }
}
```

Las apps con GUI a menudo no heredan el `PATH` de tu shell; usa la ruta absoluta del binario como `command` si el cliente no lo encuentra. El `.vscode/mcp.json` de VS Code y otros clientes: [`docs/mcp.md`](../../mcp.md#other-mcp-clients).

El servidor MCP lee el token de la API de `~/.peeling-machine/api-token` en cada solicitud. Para una instancia con otro `--ca-dir` u otro `--api-addr`, pasa `--ca-dir` y `--api-url` (o establece `PEELING_MACHINE_CA_DIR` / `PEELING_MACHINE_API_URL`).

Luego pregunta cosas como *"¿qué falló en los últimos cinco minutos?"* o *"muéstrame la respuesta del último POST a /api/login"*.

## Qué puede hacer el agente

Por defecto, las herramientas solo leen:

| Herramienta | Qué hace |
| --- | --- |
| `list_exchanges` | resúmenes, los más recientes primero, filtrados por tipo (http / ws / tcp / udp), glob de host, método, códigos / clases / rangos de estado, subcadena de ruta, tipo de contenido, estado del intercambio, si tiene cuerpo, solo errores, ventana de tiempo o una cadena de consulta de la GUI; `limit` y `before_id` para paginar. La instancia ejecuta la búsqueda, así que con `--store=sqlite` abarca todo el historial guardado |
| `get_exchange` | un intercambio: encabezados más cuerpos con `gzip` / `br` / `zstd` / `deflate` deshechos, JSON formateado, binario como vista previa hex, cada cuerpo limitado (`max_body_bytes`) con una nota; para un WebSocket, un flujo TCP o un flujo UDP, sus mensajes (y las tramas decodificadas) |
| `get_stats` | conteos por clase de estado, método, tipo y host, errores, en curso, duraciones, sobre todo lo capturado (como máximo los 20 000 más recientes) o un subconjunto filtrado |
| `wait_for_exchange` | esperar hasta que termine (o empiece) un intercambio que coincida, con un tiempo de espera máximo |
| `list_breakpoints`, `list_held`, `get_rewrite_rules` | qué está en pausa y qué reglas dan forma al tráfico |

El filtro es el de la GUI: los mismos nombres de campo, y un `query` que acepta la [sintaxis de consulta](04-finding.md#sintaxis-de-consulta) tal cual.

## Permitirle actuar

Con `--mcp-allow-write` el agente también obtiene `replay_exchange`, `resend_exchange` (editar y reenviar), `create_breakpoint` / `update_breakpoint` / `delete_breakpoint`, `release_held` (opcionalmente editado), `abort_held`, `release_held_in_order` y `put_rewrite_rules`:

```bash
claude mcp add peeling-machine -- peeling-machine mcp --mcp-allow-write
```

**Eso permite que un agente envíe solicitudes con tus credenciales capturadas y cambie el tráfico de tus apps.** Las ediciones de encabezados conservan los valores secretos reales, que el agente nunca ve, pero ocultarlos no es una barrera frente a un agente con acceso de escritura. No hay ninguna herramienta para borrar las capturas. Lee [`docs/mcp.md`](../../mcp.md#security) antes de activarlo.

## Secretos

Los valores de `Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key` y `X-Auth-Token` se ocultan por defecto (`Bearer [redacted]`, `sid=[redacted]`). Agrega más con `--mcp-redact-header`, o desactiva el ocultamiento con `--mcp-show-secrets`.

Los cuerpos y las URL no se ocultan, y el agente ve el tráfico descifrado, así que enruta solo lo que estés dispuesto a compartir con él.
