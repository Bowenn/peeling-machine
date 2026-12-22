# Capturar tráfico

<!-- i18n-source: docs/guide/en/02-capturing.md sha256:014b79fde244 -->
> [!NOTE]
> Traducido del inglés por Claude. La versión en inglés es la de referencia: [docs/guide/en/02-capturing.md](../en/02-capturing.md) (versión `014b79fde244`, 2026-12-21).

Peeling Machine ve lo que envías a través de su puerto de proxy, `127.0.0.1:8080`. Este capítulo muestra cómo dirigir hacia él herramientas de línea de comandos, navegadores, apps y teléfonos, qué tipos de tráfico registra además de HTTP, cómo dejar en paz a las apps que fijan sus certificados y cómo encadenarlo detrás de otro proxy.

El tráfico HTTPS necesita primero que confíes en la CA: consulta [Confiar en la CA](01-install.md#confiar-en-la-ca).

## Herramientas de línea de comandos

```bash
# Plain HTTP
curl -x http://127.0.0.1:8080 http://example.com/

# HTTPS (after trusting the CA, or pass --cacert)
curl --cacert "$(peeling-machine ca export)" \
     -x http://127.0.0.1:8080 https://example.com/
```

La mayoría de las herramientas leen el proxy de variables de entorno. `peeling-machine env` las imprime para una instancia en ejecución, junto con las variables de la CA (`NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, …) para que las herramientas también confíen en la CA:

```bash
eval "$(peeling-machine env)"          # this shell now goes through the proxy
curl https://example.com/
eval "$(peeling-machine env --unset)"  # and back
```

`--shell fish`, `powershell`, `dotenv` y `json` imprimen otras sintaxis. Para ejecutar un comando a través de una instancia nueva y conservar un archivo HAR de lo que hizo, usa `peeling-machine record`: consulta [Uso en CI y sin interfaz (headless)](08-headless.md).

## Navegadores

Configura el proxy HTTP y HTTPS del navegador (o del sistema) en `127.0.0.1`, puerto `8080`, y confía en la CA ([Confiar en la CA](01-install.md#confiar-en-la-ca)). Firefox tiene su propia configuración de proxy (Configuración → Configuración de red) y su propio almacén de certificados. Chrome y Edge usan la configuración de proxy del sistema, o aceptan `--proxy-server=127.0.0.1:8080` en su línea de comandos.

Las solicitudes del navegador ahora aparecen en la GUI en el momento en que ocurren ([Leer intercambios](03-reading.md)).

## SOCKS5

El mismo puerto también es un proxy SOCKS5: una conexión cuyo primer byte es `0x05` (la versión de SOCKS) es SOCKS5, y cualquier otra es HTTP. Así, las apps y herramientas que solo conocen SOCKS usan el mismo `127.0.0.1:8080`, con el mismo valor predeterminado de loopback:

```bash
curl --cacert ~/.peeling-machine/ca.crt --socks5-hostname 127.0.0.1:8080 https://example.com/
```

Otros ejemplos: `ssh -o ProxyCommand='nc -X 5 -x 127.0.0.1:8080 %h %p'`, `ALL_PROXY=socks5h://127.0.0.1:8080` y la configuración SOCKS de muchas apps móviles. Solo se ofrece "sin autenticación", igual que en el lado HTTP.

## Qué se registra

Cada solicitud, respuesta, flujo o datagrama que pasa por el puerto se convierte en un **intercambio** en la GUI. Hay cuatro tipos:

- **http**: una solicitud HTTP y su respuesta, con encabezados y cuerpos. HTTP sin cifrar, HTTPS (descifrado con la CA) y HTTP sin cifrar dentro de un túnel.
- **ws**: un WebSocket (`ws://`, `wss://`, por cualquiera de las rutas de abajo): el handshake más cada trama, con los fragmentos reensamblados, sin máscara e inflados cuando `permessage-deflate` está activado. El intercambio sigue en vivo hasta que se cierra el socket.
- **tcp**: un flujo TCP sin procesar. Un `CONNECT` de SOCKS5 o un túnel `CONNECT` de HTTP se enruta según lo que el cliente envía primero: un ClientHello de TLS se descifra como HTTPS, una solicitud HTTP sin cifrar pasa por la ruta HTTP (reglas de reescritura y breakpoints incluidos), y cualquier otra cosa, o nada en medio segundo (un protocolo en el que el servidor habla primero, como SMTP o MySQL), se convierte en un intercambio tcp: se reenvía tal cual y cada lectura se registra como un mensaje.
- **udp**: `UDP ASSOCIATE` de SOCKS5 retransmite datagramas. Cada destino es un intercambio udp cuyos mensajes son los datagramas en ambas direcciones; termina tras un minuto sin tráfico o cuando el cliente abandona la asociación. UDP solo va directo, no a través de un proxy upstream, y como mucho hay `--max-udp-associations` asociaciones abiertas a la vez ([Conexiones inactivas y límites](#conexiones-inactivas-y-límites)).

```bash
# A raw TCP stream (here an echo server) and a server-first protocol through SOCKS5
printf 'hello\n' | nc -X 5 -x 127.0.0.1:8080 echo.example 7
nc -X 5 -x 127.0.0.1:8080 smtp.example 25
```

Lo que se reenvía nunca se corta ni se cambia. Solo se limita la copia capturada: un cuerpo a `--body-cap` bytes (1 MiB de forma predeterminada, marcado `truncated` cuando es más largo), un flujo a `--message-cap` mensajes y `--body-cap` bytes; los conteos siempre lo cubren todo. Los eventos enviados por el servidor, los long polls y las descargas grandes llegan al cliente a medida que llegan, sea cual sea el límite.

Cómo leer los flujos en la GUI se explica en [Flujos](03-reading.md#flujos).

## Conexiones inactivas y límites

Las conexiones que nadie usa se cierran, para que un dispositivo que olvidó una no la mantenga abierta para siempre. Esto importa sobre todo cuando el proxy está [abierto a tu red](#teléfonos-y-otros-dispositivos).

- `--keepalive-timeout` (5 minutos por defecto): una conexión HTTP que espera su siguiente petición, ya sea una conexión de proxy normal mantenida viva o un túnel que lleva HTTPS o HTTP en claro. Una petición en curso nunca está inactiva, dure lo que dure: los long polls, los server-sent events y las descargas lentas no se ven afectados. Los clientes simplemente se reconectan.
- `--stream-idle-timeout` (1 hora por defecto): un flujo TCP crudo, un túnel de TLS passthrough, o un WebSocket u otra conexión actualizada, tras ese tiempo sin bytes en ninguna dirección. El tráfico en cualquier sentido la mantiene abierta, así que un flujo que todavía se mueve nunca se corta. El intercambio termina con el error `closed: idle timeout: no bytes either way for 1h0m0s`.
- `--max-udp-associations` (32 por defecto): los `UDP ASSOCIATE` de SOCKS5 abiertos a la vez, contando todos los clientes. Los que sobran se rechazan con la respuesta de fallo de SOCKS5 hasta que termine alguno.

`0` desactiva cualquiera de ellos.

```bash
# Quiet WebSockets that must survive a lunch break; keep-alive connections never closed
peeling-machine --stream-idle-timeout 3h --keepalive-timeout 0
```

## TLS passthrough

Algunas apps fijan sus certificados y rechazan los del proxy. Pon sus hosts en la lista de passthrough y se tunelizan sin descifrar:

```bash
peeling-machine --tls-passthrough '*.apple.com,pinned.example.com'

# or a file, one glob per line ('#' comments), reloaded when it changes; adds to --tls-passthrough
peeling-machine --tls-passthrough-file ~/.peeling-machine/passthrough.txt
```

Los globs se comparan con el host del túnel y con el SNI de TLS. Esas conexiones aparecen como intercambios tcp con solo el SNI y los conteos de bytes.

## Teléfonos y otros dispositivos

Ambos puertos escuchan solo en loopback, así que de forma predeterminada otros dispositivos no pueden alcanzarlos. Para capturar el tráfico de un teléfono, vincúlalos explícitamente a tu red local:

```bash
peeling-machine --proxy-addr 0.0.0.0:8080 --api-addr 0.0.0.0:9090
```

Al iniciar se imprime un `WARN:` por cada puerto, la dirección de la página de vinculación y, en una terminal, un enlace de la GUI por cada dirección de la red local, como `http://192.168.1.5:9090/?token=…` (cuando stderr no es una terminal, un log conservaría el token, así que en su lugar remite a `peeling-machine api url`).

Lee [En una red compartida](11-security.md#en-una-red-compartida) antes de hacerlo: el puerto del proxy pasa a ser un proxy abierto para todos en la red.

### La página de vinculación

Haz clic en **Vincular teléfono** en la barra de herramientas de la GUI, o abre `http://127.0.0.1:9090/pair` en esta computadora. Funciona sin el paquete de la GUI, necesita el mismo acceso que la GUI (libre en esta computadora, el token desde otros dispositivos) y no cambia ninguna configuración. Mientras un puerto siga en loopback, muestra en su lugar el comando de arriba. Si no, muestra:

- un código QR para la cámara del teléfono, que abre `http://<your-ip>:9090/setup` en el teléfono. Con varias interfaces de red, elige la dirección de la red del teléfono;
- el servidor proxy y el puerto que hay que ingresar en la configuración Wi-Fi del teléfono;
- la huella digital SHA-256 de la CA, para compararla en el teléfono y con `openssl x509 -noout -fingerprint -sha256 -in ~/.peeling-machine/ca.crt`;
- los pasos para iOS, Android y navegadores de escritorio, y lo que expone la activación de red local.

`/setup` es la página del teléfono: la descarga de la CA, su huella digital, los pasos para iOS y Android y el proxy que hay que ingresar. No necesita token, ya que el teléfono aún no tiene uno, y no muestra nada que `/api/ca` y el puerto de proxy abierto no revelen ya (ni token, ni tráfico, ni la lista de tus direcciones). Funciona antes o después de configurar el proxy del teléfono.

### A mano

En el teléfono:

1. Descarga la CA desde `http://<your-ip>:9090/api/ca` (no se necesita token) e instálala. Lee primero [La CA raíz](11-security.md#la-ca-raíz).
   - **iOS:** ábrela en Safari y permite la descarga, luego Configuración → General → VPN y administración de dispositivos → instala el perfil, y luego Configuración → General → Información → Configuración de confianza de certificados → activa la confianza total. Sin el último paso, HTTPS sigue fallando.
   - **Android:** Configuración → Seguridad y privacidad → Más opciones de seguridad → Encriptación y credenciales → Instalar un certificado → Certificado de CA → elige el `peeling-machine-ca.crt` descargado (los menús varían según el fabricante; busca "certificado de CA" en Configuración). Desde Android 7, las apps confían en las CA instaladas por el usuario solo si su configuración de seguridad de red lo permite: Chrome y las compilaciones de depuración que lo habilitan (`<debug-overrides>` con `<certificates src="user"/>`) funcionan, la mayoría de las demás apps no, y algunas fijan sus certificados. Usa [TLS passthrough](#tls-passthrough) para los hosts que deban seguir funcionando. Firefox para Android tiene su propio almacén.
2. Configura el proxy HTTP de la red Wi-Fi con la dirección de tu computadora en la red local, puerto `8080`, sin autenticación.
3. Para usar la GUI en el teléfono, ejecuta `peeling-machine api url --api-addr <your-ip>:9090` y abre el enlace una vez en el teléfono. Cambia el token por una cookie de sesión y lo quita de la URL; después de reiniciar Peeling Machine, vuelve a abrir el enlace. Sin él, el teléfono ve una página "Se requiere un token". La página de vinculación no muestra el token a propósito.

`/api/ca` se sirve como `application/x-x509-ca-cert` (un archivo PEM llamado `peeling-machine-ca.crt`), el tipo que iOS ofrece instalar como perfil y que acepta el instalador de certificados de Android.

Cuando termines, detén el proceso o vuelve a iniciarlo con las direcciones predeterminadas, y quita la CA del teléfono ([Quitar la CA](01-install.md#quitar-la-ca)).

## Pasar por otro proxy

De forma predeterminada, Peeling Machine se conecta directamente a los servidores. Para enviar su tráfico upstream a través de otro proxy (un proxy HTTP de la empresa, un túnel SOCKS5), indica exactamente uno de:

```bash
# HTTP (or HTTPS) upstream proxy. Basic auth in the URL becomes Proxy-Authorization.
peeling-machine --upstream-http=http://user:pass@corp-proxy.local:8080

# SOCKS5 upstream. Accepts bare host:port or a full socks5:// URL.
peeling-machine --upstream-socks5=socks5://user:pass@127.0.0.1:1080
```

Si se configuran ambos, gana `--upstream-http` y se registra una advertencia. El upstream elegido se registra al iniciar, con las credenciales ocultas.

### Reglas por host

Para un control más fino, apunta `--proxies-config` a un archivo JSON que asigna globs de host a upstreams:

```json
{
  "rules": [
    { "match": { "host": "*.corp.internal" }, "via": "http://corp-proxy:8080" },
    { "match": { "host": "api.example.com" }, "via": "direct" },
    { "match": { "host": "*" },                "via": "socks5://127.0.0.1:1080" }
  ]
}
```

Las reglas se evalúan de arriba abajo, gana la primera que coincide, y las ediciones del archivo se aplican en un par de segundos, sin reiniciar. Una edición rota mantiene en uso las reglas anteriores. El archivo tiene prioridad sobre `--upstream-http` y `--upstream-socks5`. Esquema completo: [`docs/proxies.md`](../../proxies.md).

Todos los destinos, por SOCKS5 o no, y también las reproducciones, pasan por la misma cadena upstream. Un cliente no puede alcanzar los propios puertos de Peeling Machine a través del proxy, y un cliente en otra computadora no puede alcanzar el loopback de esta ([Acceso a la API](11-security.md#acceso-a-la-api)).
