# Caja de herramientas, diff y botones de atajo

<!-- i18n-source: docs/guide/en/06-toolbox.md sha256:f01a2f082d95 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/06-toolbox.md](../en/06-toolbox.md) (versión `f01a2f082d95`, 2026-12-21).

Tres ayudas en la GUI: una caja de herramientas que decodifica lo que encuentras en el tráfico (base64, codificación URL, hex, JWT, marcas de tiempo), un diff de dos intercambios y botones de atajo que ejecutan tus acciones frecuentes con un clic o una tecla. El capítulo termina con las teclas de la GUI.

## Caja de herramientas

Todo lo que hay en la caja de herramientas se ejecuta en la página. Los valores decodificados y los tokens nunca se envían a ninguna parte ni se escriben en el almacenamiento: cada herramienta conserva su entrada en memoria durante la sesión.

**Herramientas** en la barra de herramientas (o `t`) abre la pestaña Herramientas del panel lateral derecho, junto a Breakpoints:

- **Codec**: base64, base64url, URL (componente o formulario) y hex, para decodificar o codificar. Al decodificar, adivina el codec mientras pegas (marcado como **AUTO**; haz clic en otro para cambiarlo) y acepta lo que la gente suele pegar: espacios en blanco, relleno faltante, cualquiera de los dos alfabetos base64, hex con `0x` / `\x` o separado por dos puntos. La salida es texto, un árbol JSON, una tabla de parámetros para una cadena de consulta o un volcado hex para datos binarios. Un carácter no válido se informa con su offset. **Intercambiar** devuelve la salida a la entrada, así que se puede encadenar URL → base64.
- **JWT**: un token, un encabezado `Bearer …` o el valor de una cookie. El encabezado, el payload y la firma conservan un color cada uno; los claims registrados se listan con fechas locales, y una etiqueta indica activo / expirado / aún no válido / sin expiración según tu reloj. Los tokens cifrados (JWE) y `alg: none` se señalan. La firma se muestra, nunca se verifica.
- **Tiempo**: segundos, milisegundos, microsegundos o nanosegundos Unix (elegidos por longitud, se puede cambiar), fechas ISO 8601 y HTTP, mostrados como hora local, UTC, tiempo relativo y valores Unix.
- **Encontrado en #N** lista los valores decodificables del intercambio seleccionado (JWT en `Authorization` / cookies, cadenas base64 y codificadas en URL, marcas de tiempo en encabezados y cuerpos JSON); un clic carga uno en su herramienta.

En el propio panel de detalle:

- un encabezado `Authorization` o de cookie que contiene un JWT recibe una etiqueta **Decodificar JWT** con el estado del token;
- las marcas de tiempo del visor JSON muestran una tarjeta con la fecha al pasar el cursor;
- el texto seleccionado en encabezados o cuerpos recibe una etiqueta **Decodificar… · Copiar**.

## Diff

**Diff** compara dos intercambios en el panel de detalle.

1. Inícialo con **Diff…** en el encabezado del detalle (o `d`). La selección pasa a ser A.
2. Elige B: el menú sugiere uno (el original de una reproducción, la llamada anterior o siguiente al mismo endpoint), o **Elegir en la lista…** (`d` otra vez) te deja hacer clic en cualquier fila de cualquier vista. Una reproducción tiene un **Diff con #n** de un solo clic, y ⌘/Ctrl-clic en una fila la compara con la selección. **Reabrir último diff** recupera el par anterior.

El diff muestra:

- la línea de solicitud y los parámetros de consulta;
- las tablas de encabezados; los encabezados volátiles como `Date` y `X-Request-Id` se ignoran por defecto, pero se listan;
- los cuerpos como un diff por líneas con resaltado de palabras (el JSON se formatea primero, con las claves ordenadas de forma opcional), lado a lado o unificado, con las líneas sin cambios plegadas. Los cuerpos de más de 256 KiB por lado, y los binarios, reciben en su lugar una comprobación de tamaño y de igual / distinto.

A y B se marcan en todas las vistas. Esc o × vuelve al intercambio. Los intercambios TCP y UDP no se pueden comparar.

## Botones de atajo

Los botones de atajo están en la barra de filtros, a la derecha de **★ Guardados**. Cada uno ejecuta una acción:

- reproducir el intercambio seleccionado;
- aplicar un filtro guardado;
- activar o desactivar un perfil de limitación;
- activar o desactivar una regla de breakpoint;
- borrar las capturas.

Agrega uno con **+**, o con el pin de un filtro guardado, de un perfil de limitación en Reglas o de una regla de breakpoint. Elige la acción, su destino y una etiqueta y, si quieres, presiona una tecla.

- Las teclas necesitan un modificador (⌥ tecla, ⇧⌥ tecla, Ctrl ⇧ tecla) o son F2 / F4 / F8 / F9. El editor rechaza las teclas propias de la GUI y las del navegador, y ofrece mover una tecla que ya tiene otro botón.
- Los botones de alternancia se iluminan mientras su filtro, perfil o breakpoint está activo.
- Haz clic derecho en un botón para editarlo, moverlo o quitarlo; **Administrar atajos…** los reordena todos.
- Un Borrar desde el teclado pide una segunda pulsación en menos de 3 s.
- Los botones que no caben se pliegan en **⋯ +N**.

Los botones se guardan en el `localStorage` de este navegador (`pm.shortcuts`).

## Teclas del teclado

`?` lista todas las teclas, incluidas las de tus botones de atajo. Las integradas:

| Tecla | Acción |
| --- | --- |
| `1`, `2`, `3` | Lista, Línea de tiempo, Dominios |
| `/` | ir a la consulta del filtro |
| `Esc` | borrar la consulta (en el campo de consulta); cancelar la elección de un diff o cerrar el diff; cerrar un diálogo |
| `t` | abrir la pestaña Herramientas |
| `d` | Diff…, luego elegir en la lista |
| `?` | la lista de teclas |
| `↑` / `↓` | mover la selección (Lista) |

Las vistas Línea de tiempo y Dominios tienen sus propias teclas ([Vistas](03-reading.md#vistas)). Las teclas no se activan mientras escribes en un campo o mientras hay un diálogo abierto.
