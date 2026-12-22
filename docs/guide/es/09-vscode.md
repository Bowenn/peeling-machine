# VS Code

<!-- i18n-source: docs/guide/en/09-vscode.md sha256:af50a5b983c3 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/09-vscode.md](../en/09-vscode.md) (versión `af50a5b983c3`, 2026-12-21).

La extensión de Peeling Machine para VS Code inicia una instancia o se conecta a una en ejecución, lista y filtra sus intercambios en una vista propia, los abre y los reproduce, abre la GUI en tu navegador y puede enrutar las sesiones de depuración y las terminales nuevas por el proxy con la CA de confianza. Su propia referencia, con cada configuración y los detalles de seguridad, es [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md).

## Instalación

La extensión no está en el Marketplace; constrúyela desde el repositorio (con Node y pnpm):

```bash
cd vscode && pnpm install && pnpm run package      # peeling-machine.vsix
code --install-extension peeling-machine.vsix
```

Ejecuta el binario `peeling-machine` de tu `PATH`, o el que indique `peelingMachine.binaryPath` ([Compilar](01-install.md#compilar)).

## Iniciar, conectar, detener

**Peeling Machine: Iniciar o conectar** (también el elemento de la barra de estado y la vista Peeling Machine) usa la primera de estas opciones que responda:

1. la instancia cuyo archivo de direcciones indica `peelingMachine.addrFile` (una que iniciaste con `run --addr-file`);
2. una instancia que inició la extensión, en esta u otra ventana de VS Code;
3. una instancia en los valores predeterminados, `127.0.0.1:8080` / `127.0.0.1:9090` (`peelingMachine.attachDefault`, activado por defecto);
4. si no, inicia una: `peeling-machine run` en puertos loopback libres, más `peelingMachine.extraArgs` (p. ej. `["--store=sqlite"]`). Su salida va al canal de salida **Peeling Machine**.

**Detener** envía `SIGTERM` a una instancia que inició la extensión, para que se apague limpiamente: las solicitudes en curso terminan y se escribe un archivo `--har`. De una instancia iniciada fuera de VS Code solo se desconecta, y esa instancia sigue ejecutándose. En Windows, donde no existe `SIGTERM`, la extensión inicia su instancia con `--exit-on-stdin-close` y Detener cierra la entrada de la instancia, lo que la apaga igual de limpiamente. Una instancia que inició otra ventana de VS Code sí se termina en Windows, sin escribir ningún HAR: detenla desde esa ventana, o exporta antes un HAR desde la GUI.

`peelingMachine.autoStart` inicia o se conecta cuando arranca VS Code. La barra de estado muestra el puerto del proxy y el número de intercambios.

## La vista Intercambios

Los intercambios más recientes (`peelingMachine.listLimit`, predeterminado 200), actualizados en vivo.

- Haz clic en uno para abrirlo como documento de solo lectura: solicitud y respuesta con encabezados y cuerpos (cuerpos comprimidos decodificados, JSON formateado, binario como volcado hex), o los mensajes de un flujo. El documento de un intercambio que sigue en curso se actualiza a medida que avanza.
- **Filtrar** (el ícono del embudo, o *Peeling Machine: Filtrar intercambios…*) acepta la sintaxis de consulta de la GUI ([Sintaxis de consulta](04-finding.md#sintaxis-de-consulta)), que verifica el servidor. Los filtros guardados de la GUI viven en el navegador y no se ven aquí.
- **Reproducir** (en una fila) reenvía la solicitud por el proxy; si el cuerpo de una solicitud se cortó en el límite de captura, pregunta primero.
- **Abrir la GUI en el navegador** abre la GUI con el filtro de la vista. La GUI no se incrusta en una pestaña de VS Code: la cookie de sesión de la API no funciona en el marco entre sitios de una pestaña, y la extensión nunca le entrega el token a una página.

## Enrutar sesiones de depuración y terminales

Desactivado por defecto. Actívalo con *Peeling Machine: Alternar el enrutamiento de las sesiones de depuración por el proxy* (`peelingMachine.routeDebugSessions`) y con el comando equivalente para las terminales nuevas (`peelingMachine.routeTerminals`).

Las variables son las de `peeling-machine env --shell json` ([Las variables](08-headless.md#las-variables)): el proxy, `NO_PROXY` y la CA. Nunca el token de la API.

- **Sesiones de depuración:** toda configuración `launch` de cualquier depurador las recibe mientras se ejecuta una instancia, combinadas con su entorno. Una variable que la configuración establece por sí misma conserva su valor; las entradas de `NO_PROXY` se combinan. Las configuraciones `attach` no se tocan, ni tampoco una configuración con `"peelingMachine": false`.
- **Terminales:** las terminales integradas nuevas las reciben mientras se ejecuta una instancia. Las terminales ya abiertas conservan su entorno.
- Ambas cosas se detienen cuando se detiene la instancia. `peelingMachine.proxyLoopback` también enruta `localhost` / `127.0.0.1`.

**Copiar variables de entorno del proxy…** copia las mismas variables con la sintaxis de una shell (sh, fish, PowerShell, dotenv, JSON), para una terminal fuera de VS Code. **Abrir certificado de la CA** abre, muestra o copia la ruta de la CA, para instalarla en un almacén de confianza.

## Seguridad

- La extensión lee el token de la API del archivo de token de la instancia en cada solicitud y solo lo envía a una API loopback, después de que la instancia demuestre que tiene la clave privada de la CA.
- Solo instancias loopback, salvo que se establezca `peelingMachine.allowNonLoopback`.
- Las configuraciones que eligen el binario, sus argumentos o una instancia tienen alcance de máquina, así que el `.vscode/settings.json` de un área de trabajo no puede establecerlas: abrir un repositorio no puede hacer que la extensión ejecute un programa ni que envíe el token a otro lugar.

En una máquina compartida con otros usuarios, lee las notas de [`vscode/README.md`](https://github.com/Bowenn/peeling-machine/blob/master/vscode/README.md#start-attach-stop).

## Idioma

Qué idiomas habla la extensión y cómo elige uno: [Idiomas en VS Code](12-languages.md#vs-code).
