# Guía del usuario de Peeling Machine

[English](../en/README.md) | [简体中文](../zh-CN/README.md) | [日本語](../ja/README.md) | [한국어](../ko/README.md) | Español

<!-- i18n-source: docs/guide/en/README.md sha256:650613977c45 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/README.md](../en/README.md) (versión `650613977c45`, 2026-12-21).

Peeling Machine es un proxy local de depuración HTTP/HTTPS: dirige hacia él un navegador, una herramienta de línea de comandos, una app o un teléfono, y te muestra cada solicitud y respuesta, descifradas, en una GUI en tu navegador. También registra WebSockets, flujos TCP sin procesar y datagramas UDP, te permite reproducir, pausar y reescribir el tráfico, y funciona sin interfaz (headless) en CI, dentro de VS Code y para agentes de IA.

Esta guía es para los desarrolladores que lo usan. Cada capítulo parte de una tarea; los contratos exactos (endpoints de la API, esquemas de archivos, cada variable) están en la [documentación para desarrolladores](#documentación-para-desarrolladores) a la que enlaza.

## Capítulos

1. [Instalación y primera ejecución](01-install.md): compilar, los dos puertos, confiar en la CA en cada sistema y navegador, quitarla, todos los flags.
2. [Capturar tráfico](02-capturing.md): herramientas de línea de comandos, navegadores, SOCKS5, WebSockets, TCP sin procesar y UDP, apps que fijan sus certificados, teléfonos, encadenar a través de otro proxy.
3. [Leer intercambios](03-reading.md): las vistas Lista, Línea de tiempo y Dominios, el panel de detalle, los visores de cuerpo, los flujos, protocolos personalizados decodificados en tramas.
4. [Encontrar lo que buscas](04-finding.md): la barra de filtros, la sintaxis de consulta, compartir y guardar filtros, paginar por el historial anterior.
5. [Cambiar el tráfico](05-changing.md): reproducir y editar y reproducir, breakpoints y liberar en orden, reglas de reescritura y limitación.
6. [Caja de herramientas, diff y botones de atajo](06-toolbox.md): decodificar base64, JWT y marcas de tiempo, comparar dos intercambios, acciones con un clic, teclas del teclado.
7. [Almacenamiento, HAR y cURL](07-storage.md): conservar el historial en SQLite, exportar e importar HAR, copiar como cURL.
8. [Uso en CI y sin interfaz (headless)](08-headless.md): `record`, una instancia de larga duración, `env`, la imagen de contenedor, usar la API desde scripts.
9. [VS Code](09-vscode.md): la extensión, la vista Intercambios, enrutar sesiones de depuración y terminales.
10. [Agentes de IA (MCP)](10-mcp.md): dar a un agente acceso de lectura o escritura a las capturas.
11. [Seguridad y solución de problemas](11-security.md): lo que permiten la CA y el token, la activación de red local, soluciones a problemas comunes.
12. [Idiomas](12-languages.md): elegir un idioma, agregar o corregir uno.

## Documentación para desarrolladores

Solo en inglés, para contratos y detalles:

- [`docs/api.md`](../../api.md): la API REST y de flujo en vivo.
- [`docs/ci.md`](../../ci.md): uso sin interfaz y en CI, cada variable, la imagen de contenedor.
- [`docs/mcp.md`](../../mcp.md): las herramientas, los flags y las notas de seguridad del servidor MCP.
- [`docs/rewrites.md`](../../rewrites.md): el archivo de reglas de reescritura.
- [`docs/proxies.md`](../../proxies.md): reglas de proxy upstream por host.
- [`docs/protocols.md`](../../protocols.md): decodificadores de protocolo.
- [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md): la extensión de VS Code.
