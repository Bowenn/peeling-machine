package api

import "html/template"

// The pairing pages' templates (pair.go). Plain HTML and inline CSS, no
// scripts: they must work when the SPA bundle doesn't, and their CSP
// allows nothing else. Every sentence comes from the catalog's pages
// section (internal/i18n/locales) through .L.T (text) or .L.F (text with
// {placeholders} filled by strong / code / link); see pagelang.go.
// Commands, flags, paths and the proxy's WARN lines stay as they are.

const pairCommon = `
{{define "head"}}<!doctype html>
<html lang="{{.Code}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>{{.Title}}</title>
<style>
:root{color-scheme:light dark}
body{font:16px/1.45 system-ui,sans-serif;max-width:46rem;margin:2rem auto;padding:0 1rem}
:lang(zh-CN) body{font-family:system-ui,"PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif}
:lang(ja) body{font-family:system-ui,"Hiragino Sans","Yu Gothic UI","Noto Sans CJK JP",sans-serif}
:lang(ko) body{font-family:system-ui,"Apple SD Gothic Neo","Malgun Gothic","Noto Sans CJK KR",sans-serif}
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
.langs{margin:2.5rem 0 1rem;padding-top:.8rem;border-top:1px solid #8884;font-size:.9rem;display:flex;flex-wrap:wrap;gap:.3rem .9rem}
</style></head><body>{{end}}

{{define "fingerprint"}}<p>{{.T "setup.fingerprint"}}</p>{{end}}

{{define "ios"}}<h3>iPhone / iPad</h3>
<ol>
<li>{{.F "setup.ios.step1" "safari" (strong "Safari") "download" (strong (.T "setup.download")) "allow" (strong (.T "setup.ios.allow"))}}</li>
<li>{{.F "setup.ios.step2" "ca" (strong "Peeling Machine Root CA")}}</li>
<li>{{.F "setup.ios.step3" "trust" (strong (.T "setup.ios.trust-settings"))}}</li>
<li>{{.T "setup.ios.step4"}}</li>
</ol>{{end}}

{{define "android"}}<h3>Android</h3>
<ol>
<li>{{.F "setup.android.step1" "download" (strong (.T "setup.download")) "file" (code "peeling-machine-ca.crt")}}</li>
<li>{{.F "setup.android.step2" "cacert" (strong (.T "setup.android.ca-certificate"))}}</li>
<li>{{.T "setup.android.step3"}}</li>
</ol>
<p class="note">{{.F "setup.android.note" "overrides" (code "<debug-overrides>") "user" (code "src=\"user\"") "flag" (code "--tls-passthrough '<host glob>'")}}</p>{{end}}

{{define "wifi"}}<ol>
<li><strong>iOS:</strong> {{.T "setup.wifi.ios"}}</li>
<li><strong>Android:</strong> {{.T "setup.wifi.android"}}</li>
</ol>{{end}}

{{define "remove"}}<p>{{.F "setup.remove" "cakey" (code "ca.key")}}</p>{{end}}
` + langSwitch

const pairHTML = `{{template "head" .L}}
<h1>{{.L.T "pair.heading"}}</h1>
<p class="lead">{{.L.T "pair.lead"}}</p>

{{if not (and .APIOnLAN .ProxyOnLAN)}}
<h2>{{.L.T "pair.open.heading"}}</h2>
<p>{{.L.T "pair.open.intro"}}</p>
<ul>
{{if not .ProxyOnLAN}}<li>{{.L.F "pair.open.proxy" "addr" (code (or .ProxyAddr (.L.T "pair.open.unknown")))}}</li>{{end}}
{{if not .APIOnLAN}}<li>{{.L.F "pair.open.api" "addr" (code (or .APIAddr (.L.T "pair.open.unknown")))}}</li>{{end}}
</ul>
<p>{{.L.F "pair.open.restart" "any" (code "0.0.0.0")}}</p>
<pre>peeling-machine --proxy-addr 0.0.0.0:{{.ProxyPort}} --api-addr 0.0.0.0:{{.APIPort}}</pre>
<p>{{.L.F "pair.open.warn" "warn" (code "WARN:")}}</p>
<pre>WARN: proxy listening on 0.0.0.0:{{.ProxyPort}}, beyond loopback. Anyone who can reach it can use it as an open HTTP / SOCKS5 proxy, and their traffic is captured.
WARN: API listening on 0.0.0.0:{{.APIPort}}, beyond loopback. It serves decrypted traffic; other devices need the API token.</pre>
<p>{{.L.T "pair.open.reload"}}</p>
{{else if not .Selected}}
<h2>{{.L.T "pair.nolan.heading"}}</h2>
<p>{{.L.F "pair.nolan.body" "err" (or (and .ListErr (printf " (%s)" .ListErr)) "")}}</p>
{{else}}
<h2>{{.L.T "pair.scan.heading"}}</h2>
{{if gt (len .Choices) 1}}<p>{{.L.T "pair.scan.several"}}</p>
<ul class="picker">{{range .Choices}}<li>{{if .Selected}}<strong>{{.Host}}{{if .Iface}} ({{.Iface}}){{end}}</strong>{{else}}<a href="{{.Href}}">{{.Host}}{{if .Iface}} ({{.Iface}}){{end}}</a>{{end}}</li>{{end}}</ul>{{end}}
<div class="pair">
{{.QR}}
<div>
<p>{{.L.T "pair.scan.camera"}}</p>
<p class="mono">{{.Selected.SetupURL}}</p>
<dl><dt>{{.L.T "pair.proxy-server"}}</dt><dd class="mono">{{.Selected.ProxyHost}}</dd><dt>{{.L.T "setup.port"}}</dt><dd class="mono">{{.ProxyPort}}</dd></dl>
<p>{{.L.F "pair.scan.order" "before" (strong (.L.T "pair.scan.before"))}}</p>
</div>
</div>

<h2>{{.L.T "pair.ca.heading"}}</h2>
{{template "fingerprint" .L}}
<p class="fp mono">{{.Fingerprint}}</p>
<p>{{.L.F "pair.ca.compare" "cmd" (code (printf "openssl x509 -noout -fingerprint -sha256 -in '%s'" .CAPath)) "download" (link "/api/ca" (.L.T "setup.download")) "path" (code "/api/ca")}}</p>
{{template "ios" .L}}
{{template "android" .L}}

<h2>{{.L.T "pair.wifi.heading"}}</h2>
<p>{{.L.F "pair.wifi.intro" "host" (code .Selected.ProxyHost) "port" (code .ProxyPort)}}</p>
{{template "wifi" .L}}
<p>{{.L.T "pair.wifi.after"}}</p>

<h2>{{.L.T "pair.gui.heading"}}</h2>
<p>{{.L.T "pair.gui.intro"}}</p>
<pre>peeling-machine api url --api-addr {{.Selected.Host}}:{{.APIPort}}</pre>
<p>{{.L.F "pair.gui.cadir" "flag" (code "--ca-dir")}}</p>
{{end}}

<h2>{{.L.T "pair.desktop.heading"}}</h2>
<ul>
<li>{{.L.F "pair.desktop.system" "port" (code .ProxyPort) "macos" (code "security add-trusted-cert") "crt" (code ".crt") "linuxdir" (code "/usr/local/share/ca-certificates/") "linuxcmd" (code "update-ca-certificates")}}</li>
<li>{{.L.F "pair.desktop.firefox" "firefox" (strong "Firefox")}}</li>
</ul>

<h2>{{.L.T "pair.lan.heading"}}</h2>
<div class="warn">
<ul>
<li>{{.L.F "pair.lan.noauth" "lead" (strong (.L.T "pair.lan.noauth-lead"))}}</li>
<li>{{.L.T "pair.lan.idle"}}</li>
<li>{{.L.T "pair.lan.udp"}}</li>
<li>{{.L.T "pair.lan.tunnel"}}</li>
</ul>
<p>{{.L.T "pair.lan.trust"}}</p>
</div>
{{template "remove" .L}}
{{template "langs" .L}}
</body></html>
`

const setupHTML = `{{template "head" .L}}
<h1>{{.L.T "setup.heading"}}</h1>
<p class="lead">{{.L.T "setup.lead"}}</p>

<h2>{{.L.T "setup.ca.heading"}}</h2>
<p><a class="btn" href="/api/ca">{{.L.T "setup.download"}}</a></p>
{{template "fingerprint" .L}}
<p class="fp mono">{{.Fingerprint}}</p>
<p>{{.L.T "setup.ca.match"}}</p>
{{template "ios" .L}}
{{template "android" .L}}

<h2>{{.L.T "setup.wifi.heading"}}</h2>
{{if .ProxyOnLAN}}
<dl><dt>{{.L.T "setup.server"}}</dt><dd class="mono">{{.ProxyHost}}</dd><dt>{{.L.T "setup.port"}}</dt><dd class="mono">{{.ProxyPort}}</dd><dt>{{.L.T "setup.auth"}}</dt><dd>{{.L.T "setup.auth-off"}}</dd></dl>
{{template "wifi" .L}}
{{else}}
<p class="warn">{{.L.F "setup.loopback" "flag" (code (printf "--proxy-addr 0.0.0.0:%s" .ProxyPort))}}</p>
{{end}}

<h2>{{.L.T "setup.done.heading"}}</h2>
{{template "remove" .L}}
{{template "langs" .L}}
</body></html>
`

func pageTemplate(name, body string) *template.Template {
	return template.Must(template.Must(template.New("common").Funcs(pageFuncs).Parse(pairCommon)).New(name).Parse(body))
}

var (
	pairTmpl  = pageTemplate("pair", pairHTML)
	setupTmpl = pageTemplate("setup", setupHTML)
)
