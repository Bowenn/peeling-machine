package proxyenv

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// Var is one environment variable.
type Var struct {
	Name  string
	Value string
}

// Options shape the variables.
type Options struct {
	// ProxyLoopback sends loopback traffic (localhost, 127.0.0.1, ::1)
	// through the proxy too. By default those are added to NO_PROXY: most
	// runtimes skip the proxy for them anyway (Go always does), and the
	// API must stay reachable (the proxy refuses its own ports).
	ProxyLoopback bool
	// Token, when set, is passed as PEELING_MACHINE_API_TOKEN.
	Token string
}

// loopbackNoProxy is what NO_PROXY gets by default.
var loopbackNoProxy = []string{"localhost", "127.0.0.1", "::1"}

// ProxyNames are the proxy variables, upper and lower case: tools differ
// in which they read (curl reads only the lower-case http_proxy).
var ProxyNames = []string{
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
	"http_proxy", "https_proxy", "all_proxy", "no_proxy",
}

// certNames point at the CA certificate alone: their runtimes add it to
// their own roots.
var certNames = []string{
	"NODE_EXTRA_CA_CERTS", // Node.js, Bun
	"DENO_CERT",           // Deno
}

// bundleNames replace a program's trust store, so they point at the bundle
// (system roots + the CA): hosts that bypass the proxy (NO_PROXY, TLS
// passthrough) still verify.
var bundleNames = []string{
	"SSL_CERT_FILE",      // OpenSSL (Python ssl, Ruby, PHP, .NET on Linux), Go on Linux
	"REQUESTS_CA_BUNDLE", // Python requests, pip
	"CURL_CA_BUNDLE",     // curl
	"GIT_SSL_CAINFO",     // git over https
	"AWS_CA_BUNDLE",      // AWS CLI and SDKs
	"CARGO_HTTP_CAINFO",  // cargo
}

// Vars are the variables that route a program through the instance a
// describes and make it trust the CA. environ is the environment they go
// into (os.Environ()): its NO_PROXY entries are kept.
func Vars(a Addrs, environ []string, o Options) []Var {
	var vs []Var
	add := func(name, value string) { vs = append(vs, Var{name, value}) }
	noProxy := mergeNoProxy(environ, o.ProxyLoopback)
	// ALL_PROXY is the HTTP proxy too, not the port's SOCKS5: some clients
	// set up every proxy variable they find when they start (Python's
	// httpx), and fail on a socks5h:// one without a SOCKS package.
	for _, n := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		add(n, a.ProxyURL)
	}
	add("NO_PROXY", noProxy)
	for _, n := range []string{"http_proxy", "https_proxy", "all_proxy"} {
		add(n, a.ProxyURL)
	}
	add("no_proxy", noProxy)
	// Node's own http and fetch read the proxy variables only with this
	// (Node 22.21+, 24+); older versions ignore it.
	add("NODE_USE_ENV_PROXY", "1")
	for _, n := range certNames {
		add(n, a.CACert)
	}
	bundle := a.CABundle
	if bundle == "" {
		bundle = a.CACert
	}
	for _, n := range bundleNames {
		add(n, bundle)
	}
	add("PEELING_MACHINE_CA_DIR", a.CADir)
	if a.APIURL != "" {
		add("PEELING_MACHINE_API_URL", a.APIURL)
		if o.Token != "" {
			add("PEELING_MACHINE_API_TOKEN", o.Token)
		}
	}
	return dedupe(vs)
}

// dedupe drops a variable named like an earlier one: on Windows, where
// names ignore case, http_proxy is HTTP_PROXY.
func dedupe(vs []Var) []Var {
	out := vs[:0]
	for _, v := range vs {
		dup := false
		for _, o := range out {
			if sameName(o.Name, v.Name) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, v)
		}
	}
	return out
}

// Names are every variable Vars may set, for unsetting them.
func Names() []string {
	var ns []string
	ns = append(ns, ProxyNames...)
	ns = append(ns, "NODE_USE_ENV_PROXY")
	ns = append(ns, certNames...)
	ns = append(ns, bundleNames...)
	return append(ns, "PEELING_MACHINE_CA_DIR", "PEELING_MACHINE_API_URL", "PEELING_MACHINE_API_TOKEN")
}

// mergeNoProxy joins the NO_PROXY and no_proxy of environ (in that order,
// without repeats) and, unless loopback is proxied, the loopback names.
func mergeNoProxy(environ []string, proxyLoopback bool) string {
	var out []string
	seen := map[string]bool{}
	add := func(e string) {
		e = strings.TrimSpace(e)
		if e != "" && !seen[strings.ToLower(e)] {
			seen[strings.ToLower(e)] = true
			out = append(out, e)
		}
	}
	for _, name := range []string{"NO_PROXY", "no_proxy"} {
		if v, ok := lookup(environ, name); ok {
			for e := range strings.SplitSeq(v, ",") {
				add(e)
			}
		}
	}
	if !proxyLoopback {
		for _, e := range loopbackNoProxy {
			add(e)
		}
	}
	return strings.Join(out, ",")
}

// lookup finds name in environ (exactly; NO_PROXY and no_proxy are two
// variables outside Windows).
func lookup(environ []string, name string) (string, bool) {
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && sameName(k, name) {
			return v, true
		}
	}
	return "", false
}

func sameName(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Merge returns environ with vs set: an existing variable of the same name
// is replaced (one entry each, in vs's order at the end).
func Merge(environ []string, vs []Var) []string {
	out := make([]string, 0, len(environ)+len(vs))
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		replaced := false
		for _, v := range vs {
			if sameName(k, v.Name) {
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, kv)
		}
	}
	for _, v := range vs {
		out = append(out, v.Name+"="+v.Value)
	}
	return out
}

// Shells are the formats Format knows.
var Shells = []string{"sh", "fish", "powershell", "dotenv", "json"}

// Format prints vs for a shell to evaluate: sh (export, also bash and
// zsh), fish, powershell, dotenv (NAME=value lines: $GITHUB_ENV, docker
// --env-file) or json (one object, for programs). With unset, it prints
// what removes the variables named instead (json: their names with null).
func Format(shell string, vs []Var, unset bool) (string, error) {
	var b strings.Builder
	switch shell {
	case "sh", "bash", "zsh":
		if unset {
			names := make([]string, len(vs))
			for i, v := range vs {
				names[i] = v.Name
			}
			fmt.Fprintf(&b, "unset %s\n", strings.Join(names, " "))
			break
		}
		for _, v := range vs {
			fmt.Fprintf(&b, "export %s=%s\n", v.Name, shQuote(v.Value))
		}
	case "fish":
		for _, v := range vs {
			if unset {
				fmt.Fprintf(&b, "set -e %s\n", v.Name)
			} else {
				fmt.Fprintf(&b, "set -gx %s %s\n", v.Name, fishQuote(v.Value))
			}
		}
	case "powershell", "pwsh":
		for _, v := range vs {
			if unset {
				fmt.Fprintf(&b, "Remove-Item -ErrorAction SilentlyContinue Env:%s\n", v.Name)
			} else {
				fmt.Fprintf(&b, "$env:%s = %s\n", v.Name, psQuote(v.Value))
			}
		}
	case "dotenv":
		if unset {
			return "", errors.New("dotenv cannot unset variables")
		}
		for _, v := range vs {
			if strings.ContainsAny(v.Value, "\r\n") {
				return "", fmt.Errorf("%s: a line break cannot be written as dotenv", v.Name)
			}
			fmt.Fprintf(&b, "%s=%s\n", v.Name, v.Value)
		}
	case "json":
		b.WriteString("{")
		for i, v := range vs {
			if i > 0 {
				b.WriteString(",")
			}
			k, _ := json.Marshal(v.Name)
			b.Write(k)
			b.WriteString(":")
			if unset {
				b.WriteString("null")
			} else {
				val, _ := json.Marshal(v.Value)
				b.Write(val)
			}
		}
		b.WriteString("}\n")
	default:
		return "", fmt.Errorf("unknown shell %q (want %s)", shell, strings.Join(Shells, ", "))
	}
	return b.String(), nil
}

// UnsetVars are Names as variables to unset (Format with unset).
func UnsetVars() []Var {
	ns := Names()
	vs := make([]Var, len(ns))
	for i, n := range ns {
		vs[i] = Var{Name: n}
	}
	return vs
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func fishQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
