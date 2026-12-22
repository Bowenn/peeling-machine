# Idiomas

<!-- i18n-source: docs/guide/en/12-languages.md sha256:917eba5d8def -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/12-languages.md](../en/12-languages.md) (versión `917eba5d8def`, 2026-12-21).

La GUI, las páginas de vinculación del teléfono y la extensión de VS Code hablan cinco idiomas: inglés, chino simplificado (`zh-CN`), japonés (`ja`), coreano (`ko`) y español (`es`, latinoamericano neutro). Este capítulo muestra cómo se elige un idioma, qué se queda en inglés a propósito y cómo agregar un idioma propio, o corregir uno integrado, colocando un archivo en una carpeta.

## Quién traduce

Claude traduce desde el inglés, y **el inglés es la versión de referencia**: cuando una traducción y el texto en inglés no coinciden, el inglés es el correcto. El menú de idioma lo dice ("Traducciones de Claude; el inglés es la versión de referencia"), y cada página traducida de la documentación empieza con una nota que indica la página en inglés y la versión desde la que se tradujo. Las correcciones son bienvenidas como pull requests.

## Elegir un idioma

### En la GUI

La GUI usa, en este orden:

1. el idioma que elegiste en el menú de idioma de la barra de herramientas (guardado en el `localStorage` de este navegador como `pm.lang`);
2. el primero de los idiomas preferidos de tu navegador que esté disponible (`zh-TW`, `zh-HK` y otras variantes del chino reciben chino simplificado, salvo que haya un archivo para esa variante, como `zh-TW.json`, [instalado](#agregar-o-corregir-un-idioma));
3. inglés.

El menú lista los idiomas integrados y los que [agregaste tú](#agregar-o-corregir-un-idioma), estos últimos marcados como "proporcionado por el usuario", con cuánto de cada uno está traducido; un idioma integrado que corregiste se marca "con cambios locales". Las fechas y los números siguen el idioma elegido. Si un idioma que elegiste ya no está disponible (se eliminó su archivo), se usa la elección del navegador.

### En las páginas de vinculación

`/pair` y `/setup` ([Teléfonos y otros dispositivos](02-capturing.md#teléfonos-y-otros-dispositivos)) siguen el idioma del teléfono o del navegador (`Accept-Language`), y los enlaces para cambiar de idioma al pie de cada página establecen `?lang=<code>`, p. ej. `http://192.168.1.5:9090/setup?lang=ja`. **Vincular teléfono** en la barra de herramientas de la GUI abre `/pair` en el idioma de la GUI.

### VS Code

La extensión sigue el idioma de visualización de VS Code (Paleta de comandos → *Configurar idioma de pantalla*); no hay nada que configurar. Solo habla los cinco idiomas integrados: los archivos de idioma agregados a una instancia de Peeling Machine no le llegan, porque VS Code carga los nombres de los comandos y de las configuraciones de una extensión solo desde archivos que están dentro de la extensión.

## Qué se queda en inglés

Para que los scripts, la CI y los agentes puedan depender de ello, y para que se puedan buscar los mensajes de error:

- la salida de la línea de comandos, los registros, los mensajes de error de la API y la salida del servidor MCP;
- la sintaxis de consulta del filtro y sus palabras clave (`host:`, `status:`, …), y las teclas;
- los métodos HTTP, los textos de estado y términos técnicos como header, proxy, TLS, CA, JWT, HAR, WebSocket;
- lo que la GUI escribe en configuraciones compartidas, como el nombre de regla de limitación `Throttle: Slow 3G` en el archivo de reescrituras;
- tu tráfico: los encabezados, cuerpos y hosts se muestran tal como son;
- la documentación para desarrolladores (`docs/api.md`, `docs/ci.md`, …).

## Agregar o corregir un idioma

Una instancia de Peeling Machine lee archivos de idioma adicionales desde una carpeta, `--locales <dir>`, por defecto `locales` dentro de la carpeta de la CA (`~/.peeling-machine/locales/`). No pasa nada si falta la carpeta predeterminada.

```bash
peeling-machine --locales ~/.peeling-machine/locales
```

- Cada `<code>.json` de la carpeta es un idioma: `vi.json` agrega vietnamita, `zh-TW.json` chino tradicional, `es-ES.json` español de España.
- Un archivo para un idioma integrado (`ja.json`) lo corrige clave por clave: lo que tiene el archivo gana, el resto sigue siendo el integrado.
- Una clave que el archivo no tiene, o una que se descartó por no ser válida, recurre a la traducción integrada de ese idioma, si existe, y luego al inglés. Un archivo a medio terminar funciona.
- `en.json` se ignora con una advertencia: el inglés es la fuente.
- La carpeta se vigila: un archivo modificado se aplica sin reiniciar (una pestaña abierta de la GUI lo ve en su próxima recarga o cuando vuelves a elegir el idioma). Una edición rota conserva la versión anterior y advierte una vez; un archivo eliminado quita el idioma.
- Una sola carpeta sirve a todos los dispositivos que abren esta instancia, teléfonos incluidos.

### Empezar desde una plantilla

```bash
peeling-machine locales template vi > ~/.peeling-machine/locales/vi.json
```

`template <code>` imprime un archivo para completar: cada clave con el texto en inglés como valor. `--from <builtin>` empieza en su lugar desde una traducción integrada (`peeling-machine locales template es-ES --from es`).

El archivo tiene cuatro partes: `meta` (el `code` del idioma, su `name` en el propio idioma, su `english_name` y `translator`: tu nombre o `community`), `gui` (los textos de la GUI), `pages` (los textos de las páginas de vinculación) y `source` (de qué texto en inglés se hizo cada traducción, que completa `template`). Mantén los marcadores `{name}` exactamente como los tiene el texto en inglés; un valor puede ser un conjunto de formas plurales (`one`, `few`, `many`, `other`, …; `other` es obligatorio).

### Comprobarlo

```bash
peeling-machine locales check ~/.peeling-machine/locales/vi.json
peeling-machine locales list
```

`check <file>` informa las claves que faltan, las claves cuyo texto en inglés cambió desde que se tradujeron (obsoletas) y las claves que se descartarán, con el motivo, además de cuánto del idioma está traducido; sale con `1` si el archivo tiene un error o si se descartaría alguna clave (las claves que faltan y las obsoletas no son errores). `list` muestra lo que una instancia cargaría desde la carpeta (`--locales <dir>` para otra), con qué tan completo está cada idioma. La completitud cuenta las claves traducidas: un valor que sigue igual al texto en inglés cuenta como no traducido, así que una plantilla recién creada está en 0 %, y las palabras que en tu idioma se escriben igual (como "JSON") también cuentan como no traducidas.

Las reglas que debe seguir un archivo:

- el nombre del archivo (sin `.json`) es el código de idioma de `meta.code`, una etiqueta de idioma válida (`vi`, `pt-BR`, `zh-TW`);
- como máximo 1 MiB, JSON válido, sin campos distintos de las cuatro partes anteriores;
- los valores son texto plano, de 2 KiB como máximo cada uno, sin caracteres de control excepto el salto de línea. El HTML o el markdown se muestran tal como se escribieron, nunca se interpretan;
- los `{placeholders}` de un valor son los mismos que en inglés.

Los problemas se informan en el stderr de la instancia, nunca en la GUI.

### Enviarlo al proyecto

Un idioma que te funciona puede convertirse en uno integrado: envía el archivo como pull request al proyecto. El formato del archivo y los pasos se describen en [`docs/i18n.md`](../../i18n.md).
