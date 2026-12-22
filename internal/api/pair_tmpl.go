package api

import "html/template"

// The pairing pages' templates (pair.go). Plain HTML and inline CSS, no
// scripts: they must work when the SPA bundle doesn't, and their CSP
// allows nothing else.

const pairCommon = `
{{define "head"}}<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>{{.}}</title>
<style>
:root{color-scheme:light dark}
body{font:16px/1.45 system-ui,sans-serif;max-width:46rem;margin:2rem auto;padding:0 1rem}
h1{font-size:1.5rem;margin:0 0 .3rem}h2{font-size:1.15rem;margin:1.8rem 0 .4rem}h3{font-size:1rem;margin:1.2rem 0 .3rem}
code,.mono{font:14px ui-monospace,SFMono-Regular,Menlo,monospace}
code{background:#8882;padding:0 .3em;border-radius:3px}
pre{background:#8882;padding:.6rem .8rem;border-radius:4px;overflow-x:auto;font:14px ui-monospace,Menlo,monospace;white-space:pre-wrap}
.fp{word-break:break-all;background:#8882;padding:.4rem .6rem;border-radius:4px}
.lead{color:#888;margin-top:0}
.warn{border-left:4px solid #d93;padding:.2rem .9rem;background:#d931}
.note{border-left:4px solid #59d;padding:.2rem .9rem;background:#59d1}
.btn{display:inline-block;padding:.5rem 1rem;border-radius:6px;background:#2a6;color:#fff;text-decoration:none;font-weight:600}
.pair{display:flex;gap:1.5rem;flex-wrap:wrap;align-items:flex-start}
.qr{width:240px;height:240px;background:#fff;border-radius:4px}
.picker{list-style:none;padding:0;display:flex;flex-wrap:wrap;gap:.4rem}
.picker a,.picker strong{display:inline-block;padding:.25rem .6rem;border:1px solid #8886;border-radius:4px;text-decoration:none}
.picker strong{background:#2a6;color:#fff;border-color:#2a6}
dl{display:grid;grid-template-columns:max-content 1fr;gap:.2rem 1rem;margin:.4rem 0}dt{color:#888}dd{margin:0}
li{margin:.2rem 0}
</style></head><body>{{end}}

{{define "fingerprint"}}<p>SHA-256 fingerprint of the CA:</p>
<p class="fp mono">{{.}}</p>{{end}}

{{define "ios"}}<h3>iPhone / iPad</h3>
<ol>
<li>Open the setup page in <strong>Safari</strong> (other browsers can't install profiles) and tap <strong>Download the CA</strong>, then <strong>Allow</strong>.</li>
<li>Settings → General → VPN &amp; Device Management → <strong>Peeling Machine Root CA</strong> → Install. (Settings may also show "Profile Downloaded" at the top.)</li>
<li>Settings → General → About → <strong>Certificate Trust Settings</strong> → turn on full trust for Peeling Machine Root CA. Without this step, HTTPS still fails.</li>
<li>To compare the fingerprint: in the installed profile, tap the certificate → More Details → SHA-256.</li>
</ol>{{end}}

{{define "android"}}<h3>Android</h3>
<ol>
<li>Tap <strong>Download the CA</strong> in Chrome; it saves <code>peeling-machine-ca.crt</code>.</li>
<li>Settings → Security &amp; privacy → More security settings → Encryption &amp; credentials → Install a certificate → <strong>CA certificate</strong> → Install anyway → pick the file. Menus differ between makers: search Settings for "CA certificate".</li>
<li>To compare the fingerprint: Encryption &amp; credentials → Trusted credentials → User → tap the certificate.</li>
</ol>
<p class="note">Since Android 7, apps trust a CA you install only if their network security config allows user CAs. Chrome does, and so do debug builds of your own app with <code>&lt;debug-overrides&gt;</code> trusting <code>src="user"</code>. Most other apps don't, or pin their certificates: their HTTPS fails while the proxy is set. Start Peeling Machine with <code>--tls-passthrough '&lt;host glob&gt;'</code> to tunnel those hosts undecrypted. Firefox for Android keeps its own store and needs its "third-party CA certificates" setting.</p>{{end}}

{{define "wifi"}}<ol>
<li><strong>iOS:</strong> Settings → Wi-Fi → ⓘ next to the network → Configure Proxy → Manual.</li>
<li><strong>Android:</strong> Settings → Network &amp; internet → Internet → the network's settings → Edit → Advanced options → Proxy → Manual.</li>
</ol>{{end}}

{{define "remove"}}<p>When you're done, turn the Wi-Fi proxy off again and remove the CA: on iOS delete the profile under VPN &amp; Device Management; on Android, Encryption &amp; credentials → User credentials → remove it. Install it only on devices you own: anyone with this computer's <code>ca.key</code> can read the HTTPS traffic of every device that trusts it.</p>{{end}}
`

const pairHTML = `{{template "head" "Peeling Machine: pair a phone"}}
<h1>Pair a phone</h1>
<p class="lead">Capture a phone's or another device's traffic through this computer. This page changes no setting.</p>

{{if not (and .APIOnLAN .ProxyOnLAN)}}
<h2>First, open the ports to your LAN</h2>
<p>Other devices can't reach Peeling Machine yet:</p>
<ul>
{{if not .ProxyOnLAN}}<li>the proxy listens on <code>{{if .ProxyAddr}}{{.ProxyAddr}}{{else}}an unknown address{{end}}</code>, loopback only;</li>{{end}}
{{if not .APIOnLAN}}<li>the API and this page listen on <code>{{if .APIAddr}}{{.APIAddr}}{{else}}an unknown address{{end}}</code>, loopback only.</li>{{end}}
</ul>
<p>Stop it and start it again bound to your LAN (or to one address of this computer instead of <code>0.0.0.0</code>):</p>
<pre>peeling-machine --proxy-addr 0.0.0.0:{{.ProxyPort}} --api-addr 0.0.0.0:{{.APIPort}}</pre>
<p>It then prints a <code>WARN:</code> line for each port, like:</p>
<pre>WARN: proxy listening on 0.0.0.0:{{.ProxyPort}}, beyond loopback. Anyone who can reach it can use it as an open HTTP / SOCKS5 proxy, and their traffic is captured.
WARN: API listening on 0.0.0.0:{{.APIPort}}, beyond loopback. It serves decrypted traffic; other devices need the API token.</pre>
<p>Then reload this page. Read the warnings below first.</p>
{{else if not .Selected}}
<h2>No LAN address found</h2>
<p>This computer has no IPv4 address other devices could use{{if .ListErr}} ({{.ListErr}}){{end}}. Connect it to the phone's Wi-Fi network and reload this page.</p>
{{else}}
<h2>1. Scan this with the phone</h2>
{{if gt (len .Choices) 1}}<p>This computer has several addresses. Pick the one on the phone's network:</p>
<ul class="picker">{{range .Choices}}<li>{{if .Selected}}<strong>{{.Host}}{{if .Iface}} ({{.Iface}}){{end}}</strong>{{else}}<a href="{{.Href}}">{{.Host}}{{if .Iface}} ({{.Iface}}){{end}}</a>{{end}}</li>{{end}}</ul>{{end}}
<div class="pair">
{{.QR}}
<div>
<p>The camera opens the setup page with the steps for the phone and the CA download:</p>
<p class="mono">{{.Selected.SetupURL}}</p>
<dl><dt>Proxy server</dt><dd class="mono">{{.Selected.ProxyHost}}</dd><dt>Port</dt><dd class="mono">{{.ProxyPort}}</dd></dl>
<p>Open the setup page <strong>before</strong> setting the proxy, or with it set: both work.</p>
</div>
</div>

<h2>2. Install and trust the CA on the phone</h2>
{{template "fingerprint" .Fingerprint}}
<p>Compare it with what the phone shows, and with <code>openssl x509 -noout -fingerprint -sha256 -in '{{.CAPath}}'</code> here. <a href="/api/ca">Download the CA</a> (<code>/api/ca</code>, also public).</p>
{{template "ios"}}
{{template "android"}}

<h2>3. Set the phone's Wi-Fi proxy</h2>
<p>Server <code>{{.Selected.ProxyHost}}</code>, port <code>{{.ProxyPort}}</code>, no authentication:</p>
{{template "wifi"}}
<p>The phone's requests then show up in the GUI on this computer.</p>

<h2>The GUI on the phone (optional)</h2>
<p>The phone needs the API token once. Run this on this computer and open the link it prints on the phone:</p>
<pre>peeling-machine api url --api-addr {{.Selected.Host}}:{{.APIPort}}</pre>
<p>(Add <code>--ca-dir</code> if you started Peeling Machine with one.) The link swaps the token for a session cookie; open it again after a restart.</p>
{{end}}

<h2>Other computers and desktop browsers</h2>
<ul>
<li>Set the system proxy to this computer's address, port <code>{{.ProxyPort}}</code>, and install the CA: on macOS with <code>security add-trusted-cert</code> (see the README), on Windows by opening the <code>.crt</code> → Install Certificate → Trusted Root Certification Authorities, on Linux in <code>/usr/local/share/ca-certificates/</code> + <code>update-ca-certificates</code>.</li>
<li>Chrome, Edge and Safari use the system store. <strong>Firefox</strong> keeps its own: Settings → Privacy &amp; Security → Certificates → View Certificates → Authorities → Import, and tick "Trust this CA to identify websites" (or turn on its enterprise roots setting).</li>
</ul>

<h2>While the ports are open to the LAN</h2>
<div class="warn">
<ul>
<li><strong>The proxy port has no authentication.</strong> Anyone on this network can use it as an open HTTP / SOCKS5 proxy, and their traffic is captured.</li>
<li>No idle timeouts: intercepted HTTPS sessions, tunnels and upgraded connections (WebSocket, raw TCP) stay open while silent.</li>
<li>No global cap on UDP associations (each holds up to 257 sockets).</li>
<li>A client that leaves inside a tunnel isn't noticed: holds, delays and throttles inside it end only at their timeouts.</li>
</ul>
<p>Use it on a network you trust, and stop Peeling Machine or start it again with the defaults when you're done.</p>
</div>
{{template "remove"}}
</body></html>
`

const setupHTML = `{{template "head" "Peeling Machine: set up this device"}}
<h1>Set up this device</h1>
<p class="lead">Send this device's traffic through Peeling Machine on your computer.</p>

<h2>1. Install the CA</h2>
<p><a class="btn" href="/api/ca">Download the CA</a></p>
{{template "fingerprint" .Fingerprint}}
<p>It must match the fingerprint on the computer's pairing page.</p>
{{template "ios"}}
{{template "android"}}

<h2>2. Set the Wi-Fi proxy</h2>
{{if .ProxyOnLAN}}
<dl><dt>Server</dt><dd class="mono">{{.ProxyHost}}</dd><dt>Port</dt><dd class="mono">{{.ProxyPort}}</dd><dt>Authentication</dt><dd>off</dd></dl>
{{template "wifi"}}
{{else}}
<p class="warn">The proxy still listens on loopback only, so this device can't use it. On the computer, start Peeling Machine again with <code>--proxy-addr 0.0.0.0:{{.ProxyPort}}</code>, then reload this page.</p>
{{end}}

<h2>When you're done</h2>
{{template "remove"}}
</body></html>
`

var (
	pairTmpl  = template.Must(template.Must(template.New("common").Parse(pairCommon)).New("pair").Parse(pairHTML))
	setupTmpl = template.Must(template.Must(template.New("common").Parse(pairCommon)).New("setup").Parse(setupHTML))
)
