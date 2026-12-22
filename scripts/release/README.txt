Peeling Machine
===============

A local HTTP/HTTPS debugging proxy: it records the traffic you send through
it (HTTPS decrypted with its own root CA, WebSockets, raw TCP and UDP) and
shows it in a web GUI that is built into this one binary.

Start it:

    peeling-machine

The proxy listens on 127.0.0.1:8080 (HTTP proxy and SOCKS5); open the GUI
at http://127.0.0.1:9090/ . To see HTTPS, trust the root CA it creates in
~/.peeling-machine/ca.crt (peeling-machine ca export prints the path).

    peeling-machine version     which build this is
    peeling-machine --help      the flags

Put the binary in a folder on your PATH. The binaries aren't signed: on
macOS run `xattr -d com.apple.quarantine peeling-machine` once, or allow
it in System Settings > Privacy & Security; on Windows choose
"More info" > "Run anyway" in the SmartScreen dialog.

User guide (install, trusting the CA, everything else):
    https://bowenn.github.io/peeling-machine/
Source and releases:
    https://github.com/Bowenn/peeling-machine

Peeling Machine is under the MIT License (LICENSE). The third-party code it
includes and its licences are listed in THIRD_PARTY_NOTICES.txt.
