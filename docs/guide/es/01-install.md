# Instalación y primera ejecución

<!-- i18n-source: docs/guide/en/01-install.md sha256:56b332856a56 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/01-install.md](../en/01-install.md) (versión `56b332856a56`, 2026-12-21).

Este capítulo te ayuda a instalar Peeling Machine (descargando una versión publicada o compilándolo desde el código fuente), ejecutarlo y hacer que tu computadora confíe en él: los dos puertos que abre, el certificado raíz (CA) que usa para descifrar HTTPS, cómo confiar en esa CA en cada sistema y navegador, y cómo volver a quitarla. Termina con todos los flags de línea de comandos.

## Descargar una versión publicada

Cada versión en [GitHub Releases](https://github.com/Bowenn/peeling-machine/releases) tiene un archivo comprimido por plataforma. El binario que contiene es la aplicación completa, GUI incluida: no hay nada más que instalar.

| Sistema | Archivo |
| --- | --- |
| macOS, Apple silicon | `peeling-machine_<version>_darwin_arm64.tar.gz` |
| macOS, Intel | `peeling-machine_<version>_darwin_amd64.tar.gz` |
| Linux, x86-64 | `peeling-machine_<version>_linux_amd64.tar.gz` |
| Linux, ARM64 | `peeling-machine_<version>_linux_arm64.tar.gz` |
| Windows, x64 | `peeling-machine_<version>_windows_amd64.zip` |
| Windows, ARM64 | `peeling-machine_<version>_windows_arm64.zip` |

Cada archivo contiene el binario `peeling-machine` (`peeling-machine.exe` en Windows), un `README.txt` breve, `LICENSE` y `THIRD_PARTY_NOTICES.txt` (las licencias del código Go y JavaScript integrado en el binario). Descarga tu archivo y `checksums.txt` de la misma versión.

### Verificar la descarga

`checksums.txt` contiene la suma de comprobación SHA-256 de cada archivo. En la carpeta donde descargaste:

```bash
# macOS
shasum -a 256 --ignore-missing -c checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
```

Tu archivo debería aparecer como `OK`. En Windows, en PowerShell, imprime la suma de comprobación y compárala con la línea del archivo en `checksums.txt`:

```powershell
Get-FileHash .\peeling-machine_0.1.0_windows_amd64.zip -Algorithm SHA256
```

Si coinciden, la descarga está completa y es el archivo que publicó la versión. Las sumas vienen de la misma página, así que no prueban quién lo compiló: los binarios todavía no están firmados.

### Ponerlo en tu PATH

El archivo no tiene ninguna carpeta dentro, así que extráelo en una. En macOS y Linux (usa el nombre de tu archivo):

```bash
mkdir peeling-machine && tar -xzf peeling-machine_0.1.0_darwin_arm64.tar.gz -C peeling-machine
mkdir -p ~/.local/bin && install -m 0755 peeling-machine/peeling-machine ~/.local/bin/
peeling-machine version
```

Si `~/.local/bin` todavía no está en tu `PATH`, agrega `export PATH="$HOME/.local/bin:$PATH"` al perfil de tu shell (`~/.zshrc`, `~/.bashrc`), o instálalo en `/usr/local/bin` con `sudo`.

En Windows, extrae el zip (clic derecho → **Extraer todo**) y luego, en PowerShell, dentro de la carpeta extraída:

```powershell
$dir = "$env:LOCALAPPDATA\Programs\peeling-machine"
New-Item -ItemType Directory -Force $dir | Out-Null
Copy-Item .\peeling-machine.exe $dir
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
```

Abre una terminal nueva, para que lea el nuevo `Path`, y ejecuta `peeling-machine version`. Imprime la versión, el commit y la fecha de compilación.

### Permitir el binario sin firmar en macOS

Los binarios publicados todavía no están firmados ni notarizados por Apple. macOS marca como en cuarentena los archivos descargados con un navegador y se niega a ejecutar un binario en cuarentena que no puede verificar («Apple no pudo verificar que “peeling-machine” esté libre de malware»). Quita la marca una vez:

```bash
xattr -d com.apple.quarantine ~/.local/bin/peeling-machine
```

(`No such xattr` significa que no había marca: un archivo descargado con `curl`, por ejemplo, no queda en cuarentena.) O ejecútalo una vez, cierra el diálogo, abre Configuración del Sistema → **Privacidad y seguridad** y haz clic en **Abrir de todos modos** junto al mensaje sobre `peeling-machine`; macOS vuelve a preguntar en la siguiente ejecución. En macOS 14 y anteriores, Control-clic en el binario en el Finder → **Abrir** → **Abrir** hace lo mismo.

### SmartScreen en Windows

Windows puede detener un programa sin firmar descargado de internet con «Windows protegió su PC». Haz clic en **Más información** y luego en **Ejecutar de todas formas**. Para evitar el aviso, desbloquea el zip antes de extraerlo: clic derecho → **Propiedades** → marca **Desbloquear** → **Aceptar**, o en PowerShell:

```powershell
Unblock-File .\peeling-machine_0.1.0_windows_amd64.zip
```

## Requisitos

Para compilar desde el código fuente en lugar de descargar una versión publicada:

- Go 1.26.2 o posterior (la versión de `go.mod`).
- Para la GUI, que se compila una vez: Node 20.19+ o 22.12+ con [pnpm](https://pnpm.io).

## Compilar

Desde un clon del repositorio:

```bash
# Build the React GUI once (produces web/dist, which the Go binary embeds).
cd web && pnpm install && pnpm run build && cd ..

# Build the single self-contained Go binary.
go build ./...
```

La GUI se integra en el binario, así que una compilación es un solo archivo, sin nada más que instalar. Sin compilar la GUI, el binario sigue funcionando, pero el navegador muestra una página que dice que la GUI no está compilada; vuelve a compilar el binario de Go después de cada compilación de la GUI para incluir el nuevo paquete.

Para tener `peeling-machine` en tu `PATH` (la extensión de VS Code, los clientes MCP y los comandos de esta guía lo esperan ahí):

```bash
go build -o ~/.local/bin/peeling-machine ./cmd/peeling-machine
```

Desde el repositorio, `go run ./cmd/peeling-machine` funciona en cualquier lugar donde esta guía escribe `peeling-machine`.

## Primera ejecución

```bash
peeling-machine
```

Abre dos puertos, ambos en loopback (solo esta computadora):

| Puerto | Qué es |
| --- | --- |
| `127.0.0.1:8080` | el **proxy**: dirige aquí tu navegador, tus herramientas y tus apps. Habla proxy HTTP y SOCKS5 en el mismo puerto |
| `127.0.0.1:9090` | la **API y la GUI**: abre `http://127.0.0.1:9090/` en un navegador |

El puerto del proxy nunca sirve la GUI, y el puerto de la API nunca hace de proxy.

En la primera ejecución crea `~/.peeling-machine` (o la carpeta que indiques con `--ca-dir`), que contiene:

- `ca.crt` y `ca.key`: la CA raíz, generada una vez y conservada;
- `api-token`: el token que usan los scripts y otros dispositivos para la API (consulta [Acceso a la API](11-security.md#acceso-a-la-api)).

Abre la GUI:

```bash
open http://127.0.0.1:9090/        # macOS; xdg-open on Linux, start on Windows
```

No hay ningún token que pegar: un navegador en la misma computadora recibe una cookie de sesión al abrir la página.

Luego confía en la CA (siguiente sección) y envía tráfico a través del proxy ([Capturar tráfico](02-capturing.md)).

## Confiar en la CA

Para mostrar el tráfico HTTPS, Peeling Machine lo descifra con certificados firmados por su propia CA raíz, `Peeling Machine Root CA`. Un cliente los acepta solo si confía en esa CA. **Lee primero [La CA raíz](11-security.md#la-ca-raíz):** un dispositivo que confía en esta CA acepta los certificados que este proceso falsifica para cualquier sitio.

Dos formas de obtener el archivo de la CA:

- En la GUI, **Descargar CA** en la barra de herramientas. Dos casillas te piden confirmar que entiendes lo que permite la CA antes de que empiece la descarga.
- En la línea de comandos, `peeling-machine ca export` imprime la ruta de `ca.crt` (con un aviso `WARN:` en stderr):

  ```bash
  peeling-machine ca export
  ```

`http://127.0.0.1:9090/api/ca` sirve el mismo archivo sin token, para scripts y teléfonos.

También puedes confiar en ella para un solo comando, sin instalarla en ningún lado:

```bash
curl --cacert "$(peeling-machine ca export)" -x http://127.0.0.1:8080 https://example.com/
```

Los teléfonos y las tabletas se tratan en [Teléfonos y otros dispositivos](02-capturing.md#teléfonos-y-otros-dispositivos).

### macOS

Usa la línea de comandos. Al hacer doble clic en el `.crt`, se importa en el llavero que esté seleccionado en la barra lateral de Acceso a Llaveros; si es **iCloud** o **Ítems locales**, la importación falla con `Error: -25294` ("The specified keychain could not be found").

```bash
# All users (System keychain, asks for your admin password):
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ~/.peeling-machine/ca.crt

# Or only your user (login keychain, macOS shows a password prompt):
security add-trusted-cert -r trustRoot -k ~/Library/Keychains/login.keychain-db ~/.peeling-machine/ca.crt

# Verify: should report success, not CSSMERR_TP_NOT_TRUSTED
security verify-cert -c ~/.peeling-machine/ca.crt
```

Si prefieres la GUI: abre Acceso a Llaveros y selecciona primero **Inicio de sesión** en la barra lateral. Luego usa Archivo → Importar ítems, haz doble clic en el certificado importado y configura Confiar en **Confiar siempre**.

Safari, Chrome, Edge y la mayoría de las herramientas de línea de comandos usan este almacén de confianza. Firefox no (consulta [Firefox](#firefox)).

### Windows

En un Símbolo del sistema:

```bat
rem All users (run as Administrator):
certutil -addstore -f Root %USERPROFILE%\.peeling-machine\ca.crt

rem Or only your user:
certutil -user -addstore Root %USERPROFILE%\.peeling-machine\ca.crt
```

O haz doble clic en `ca.crt` → **Instalar certificado** → elige tú mismo el almacén → **Entidades de certificación raíz de confianza**. Edge y Chrome usan este almacén; Firefox no.

Para comprobarlo desde PowerShell, usa el `curl.exe` propio de Windows con `--ssl-no-revoke`:

```powershell
curl.exe --ssl-no-revoke -x http://127.0.0.1:8080 https://example.com/
```

`curl.exe` verifica los certificados con Schannel de Windows, que además pide información de revocación que los certificados del proxy no incluyen, así que sin `--ssl-no-revoke` falla con el código de salida 60 aunque la CA sea de confianza. Escribe `curl.exe`, no `curl`: en Windows PowerShell 5, `curl` es un alias de `Invoke-WebRequest`.

### Linux

El almacén del sistema, que usan la mayoría de las herramientas de línea de comandos:

```bash
# Debian, Ubuntu
sudo cp ~/.peeling-machine/ca.crt /usr/local/share/ca-certificates/peeling-machine.crt
sudo update-ca-certificates

# RHEL, Fedora
sudo cp ~/.peeling-machine/ca.crt /etc/pki/ca-trust/source/anchors/peeling-machine.crt
sudo update-ca-trust
```

Chrome y Chromium en Linux tienen su propio almacén (NSS). Impórtala ahí con `certutil` del paquete `libnss3-tools` / `nss-tools`, o en Configuración de Chrome → Privacidad y seguridad → Seguridad → Administrar certificados:

```bash
certutil -d sql:$HOME/.pki/nssdb -A -t C,, -n "Peeling Machine Root CA" -i ~/.peeling-machine/ca.crt
```

### Firefox

Firefox tiene su propio almacén de certificados en todos los sistemas: Configuración → Privacidad y seguridad → Certificados → Ver certificados → Autoridades → Importar, y luego marca "Confiar en esta CA para identificar sitios web". En macOS y Windows, Firefox puede usar en su lugar el almacén del sistema cuando su opción de raíces empresariales (`security.enterprise_roots.enabled`) está activada.

### Programas con su propio almacén de confianza

Algunos entornos de ejecución ignoran el almacén del sistema o necesitan una variable: Node (`NODE_EXTRA_CA_CERTS`), Python (`SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`), Java (un almacén de confianza propio), Go y .NET en macOS / Windows (solo el almacén del sistema). `peeling-machine env` imprime todas estas variables para una instancia en ejecución; consulta [Las variables](08-headless.md#las-variables) y [HTTPS falla en un programa](11-security.md#https-falla-en-un-programa).

## Quitar la CA

Cuando termines, quita la CA de cada lugar donde la instalaste.

| Plataforma | Cómo |
| --- | --- |
| macOS | `security delete-certificate -c "Peeling Machine Root CA"` (antepón `sudo` si se instaló en el llavero Sistema), o Acceso a Llaveros → Sistema/Inicio de sesión → elimina el certificado `Peeling Machine`. [Documentación de Apple](https://support.apple.com/guide/keychain-access/remove-a-certificate-kyca3004/mac) |
| Windows | `certmgr.msc` → Entidades de certificación raíz de confianza → Certificados → eliminar. [Documentación de Microsoft](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/trusted-root-certification-authorities-certificate-store) |
| Linux | Quita el PEM de `/usr/local/share/ca-certificates/` (Debian/Ubuntu) o de `/etc/pki/ca-trust/source/anchors/` (RHEL/Fedora), y luego `update-ca-certificates` / `update-ca-trust`. [Documentación de Ubuntu](https://ubuntu.com/server/docs/security-trust-store) |
| iOS | Configuración → General → VPN y administración de dispositivos → elimina el perfil; desactiva también la confianza total en Configuración → General → Información → Configuración de confianza de certificados. [Documentación de Apple](https://support.apple.com/guide/iphone/install-or-remove-configuration-profiles-iph6c493b19/ios) |
| Android | Configuración → Seguridad → Encriptación y credenciales → Credenciales de usuario → quitar. [Documentación de Google](https://support.google.com/pixelphone/answer/2844832) |
| Firefox | Configuración → Privacidad y seguridad → Certificados → Ver certificados → Autoridades → selecciona `Peeling Machine` → Eliminar o dejar de confiar |

Para empezar de cero con una CA nueva, detén Peeling Machine, elimina `ca.crt` y `ca.key` de la carpeta de la CA, vuelve a iniciarlo e instala el nuevo `ca.crt`.

## Flags y subcomandos

`peeling-machine --help` lista los flags de `run`; `peeling-machine record --help`, `env --help`, `ca export --help`, `api token --help` y `mcp --help`, los de los demás comandos.

| Flag | Valor predeterminado | Propósito |
| --- | --- | --- |
| `--proxy-addr` | `127.0.0.1:8080` | dirección de escucha del proxy, proxy HTTP y SOCKS5 en el mismo puerto (puerto `0`: un puerto libre). Cualquier cosa más allá de loopback es una activación explícita e imprime un `WARN:` |
| `--api-addr` | `127.0.0.1:9090` | dirección de escucha de la API, el flujo en vivo y la GUI. Misma regla de activación |
| `--ca-dir` | `~/.peeling-machine` | dónde están la CA raíz y el token de la API (`api-token`) |
| `--buffer-size` | `1000` | tamaño del búfer circular de capturas, con `--store=ring` |
| `--store` | `ring` | dónde se guardan las capturas: `ring` (en memoria, se pierden al salir) o `sqlite` (se conservan entre reinicios); consulta [Almacenamiento](07-storage.md#conservar-el-historial-en-sqlite) |
| `--store-path` | `<ca-dir>/captures.db` | la base de datos SQLite para `--store=sqlite`. Contiene tráfico descifrado |
| `--store-max-rows` | `100000` | `--store=sqlite`: conserva como máximo esta cantidad de intercambios y descarta los más antiguos (`0`: sin límite) |
| `--store-max-age` | `168h` | `--store=sqlite`: descarta los intercambios más antiguos que esto (`0`: conservar para siempre) |
| `--body-cap` | `1048576` | límite de bytes por cuerpo en las capturas; también el límite de bytes de los mensajes de un flujo |
| `--message-cap` | `10000` | mensajes conservados por intercambio WebSocket / TCP / UDP (el resto se cuenta) |
| `--tls-passthrough` | *(ninguno)* | globs de host separados por comas cuyo TLS se tuneliza sin descifrar (apps que fijan sus certificados), p. ej. `*.apple.com,pinned.example.com` |
| `--tls-passthrough-file` | *(ninguno)* | un archivo con esos globs, uno por línea (comentarios con `#`), que se recarga cuando cambia; se suma a `--tls-passthrough` |
| `--upstream-http` | *(ninguno)* | encadenar a través de un proxy upstream HTTP (p. ej. `http://user:pass@host:8080`) |
| `--upstream-socks5` | *(ninguno)* | encadenar a través de un proxy SOCKS5 (p. ej. `host:1080` o `socks5://user:pass@host:1080`) |
| `--proxies-config` | *(ninguno)* | archivo JSON de reglas para elegir el upstream por host ([`docs/proxies.md`](../../proxies.md)); tiene prioridad sobre los dos flags anteriores |
| `--hold-timeout` | `2m` | cuánto espera una retención de breakpoint antes de liberarse sin cambios (las reglas pueden definir la suya) |
| `--keepalive-timeout` | `5m` | cierra una conexión HTTP (normal, o un túnel interceptado / de HTTP en claro) tras este tiempo sin una petición nueva (`0`: nunca); consulta [Conexiones inactivas y límites](02-capturing.md#conexiones-inactivas-y-límites) |
| `--stream-idle-timeout` | `1h` | cierra una conexión TCP cruda, de TLS passthrough o WebSocket / actualizada tras este tiempo sin bytes en ninguna dirección (`0`: nunca) |
| `--max-udp-associations` | `32` | asociaciones UDP de SOCKS5 simultáneas; las demás se rechazan (`0`: sin límite) |
| `--rewrites` | *(ninguno)* | archivo JSON de reglas de reescritura ([`docs/rewrites.md`](../../rewrites.md)): se recarga en caliente, las ediciones de la GUI y la API se guardan en él, y se crea al guardar por primera vez. Sin él, las reglas viven solo en memoria |
| `--protocols` | *(ninguno)* | archivo JSON de decodificadores de protocolo para flujos TCP sin procesar ([`docs/protocols.md`](../../protocols.md)): se recarga en caliente, `PUT /api/protocols` guarda en él, y se crea al guardar por primera vez. Sin él, los decodificadores viven solo en memoria |
| `--har` | *(ninguno)* | al salir (`SIGTERM` / `SIGINT`; en Windows, `Ctrl+C` o cerrar la consola), escribe en este archivo HAR los intercambios HTTP y WebSocket capturados; `0600` (en Windows hereda los permisos de la carpeta). Consulta [Uso en CI y sin interfaz (headless)](08-headless.md) |
| `--addr-file` | *(ninguno)* | una vez escuchando, escribe las direcciones vinculadas y las rutas de la CA como JSON (`-`: una línea en stdout); se elimina al salir. Útil con el puerto `0` |
| `--ephemeral-ca` | desactivado | una CA y un token de API nuevos en un directorio temporal, que se elimina al salir (o, tras una terminación forzada, cuando se inicia la siguiente instancia), en lugar de `--ca-dir` |
| `--summary` | desactivado | al salir, imprime en stderr los conteos por estado |
| `--exit-on-stdin-close` | desactivado | solo `run`: se detiene limpiamente, como con `SIGTERM`, cuando la entrada estándar llega a su fin, para que un programa que inició la instancia pueda detenerla en Windows cerrando la tubería ([Detenerse en Windows](08-headless.md#detenerse-en-windows)) |

| Comando | Propósito |
| --- | --- |
| `peeling-machine [run] [flags]` | ejecuta el proxy y la API (`run` es opcional) |
| `peeling-machine record [flags] -- command [args…]` | ejecuta un comando a través del proxy en puertos libres y escribe un HAR cuando termina; sale con el código del comando ([Grabar un comando](08-headless.md#grabar-un-comando)) |
| `peeling-machine env [--shell sh\|fish\|powershell\|dotenv\|json]` | imprime las variables del proxy y de la CA para una instancia en ejecución (`eval "$(peeling-machine env)"`) |
| `peeling-machine ca export` | imprime la ruta de la CA raíz, con un aviso `WARN:` en stderr |
| `peeling-machine api token` | imprime el token de la API, y lo crea si hace falta (para curl, scripts, el servidor MCP) |
| `peeling-machine api url` | imprime el enlace de la GUI con el token, para un navegador en otro dispositivo |
| `peeling-machine version` | imprime la versión, el commit y la fecha de compilación (también `--version`) |
| `peeling-machine mcp` | servidor MCP en stdio para agentes de IA contra una instancia en ejecución; solo lectura salvo con `--mcp-allow-write` ([Agentes de IA](10-mcp.md)) |

`ca` y `api` aceptan `--ca-dir`; `api url` también acepta `--api-addr`.
