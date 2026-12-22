// Command notices writes THIRD_PARTY_NOTICES.txt: the licences of the
// third-party code inside a release binary.
//
//	go run ./scripts/notices -o THIRD_PARTY_NOTICES.txt
//
// It needs the Go module cache (go mod download) and web/node_modules plus
// a GUI build's dependencies (cd web && pnpm install). Sources, all from
// the toolchains themselves:
//
//   - the Go standard library and runtime: LICENSE and PATENTS in
//     $(go env GOROOT);
//   - Go modules: go list -deps of the binary's package for each release
//     target (darwin / linux / windows × amd64 / arm64, CGO_ENABLED=0),
//     with the licence files at each module's root in the module cache;
//   - JS packages bundled into web/dist: pnpm licenses list --prod --json;
//   - build-tool runtime code in the bundle: Vite's modulepreload polyfill
//     and Rolldown's module runtime helpers (Vite's core licence only; the
//     rest of its LICENSE.md covers Vite's own dependencies, which don't
//     end up in the bundle).
//
// The release workflow's GoReleaser before hook runs it, so every release
// carries the notice of its own dependencies.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var targets = []struct{ goos, goarch string }{
	{"darwin", "amd64"}, {"darwin", "arm64"},
	{"linux", "amd64"}, {"linux", "arm64"},
	{"windows", "amd64"}, {"windows", "arm64"},
}

func main() {
	out := flag.String("o", "", "write to this file instead of stdout")
	web := flag.String("web", "web", "the GUI's directory (with node_modules installed)")
	pkg := flag.String("pkg", "./cmd/peeling-machine", "the binary's main package")
	flag.Parse()

	if err := run(*out, *web, *pkg); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

func run(out, web, pkg string) error {
	goroot, err := command("", nil, "go", "env", "GOROOT")
	if err != nil {
		return err
	}
	gofiles, err := goFiles(strings.TrimSpace(string(goroot)))
	if err != nil {
		return err
	}

	comps, err := goModules(pkg)
	if err != nil {
		return err
	}
	js, err := jsPackages(web)
	if err != nil {
		return err
	}
	comps = append(comps, js...)

	var buf bytes.Buffer
	if err := render(&buf, gofiles, comps); err != nil {
		return err
	}
	if out == "" {
		_, err = os.Stdout.Write(buf.Bytes())
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

// goModules lists the modules compiled into pkg on any release target.
func goModules(pkg string) ([]component, error) {
	const format = `{{with .Module}}{{if not .Main}}{{.Path}}	{{.Version}}	{{with .Replace}}{{.Dir}}{{else}}{{.Dir}}{{end}}{{end}}{{end}}`
	seen := map[string]bool{}
	var comps []component
	for _, t := range targets {
		env := []string{"GOOS=" + t.goos, "GOARCH=" + t.goarch, "CGO_ENABLED=0"}
		list, err := command("", env, "go", "list", "-deps", "-f", format, pkg)
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(bytes.NewReader(list))
		for sc.Scan() {
			fields := strings.Split(sc.Text(), "\t")
			if len(fields) != 3 {
				continue // a standard library package
			}
			path, version, dir := fields[0], fields[1], fields[2]
			if seen[path+"@"+version] {
				continue
			}
			seen[path+"@"+version] = true
			if dir == "" {
				return nil, fmt.Errorf("%s %s is not in the module cache (go mod download)", path, version)
			}
			files, err := licenseFiles(dir)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", path, version, err)
			}
			comps = append(comps, component{Name: path, Version: version, Ecosystem: ecoGo, Files: files})
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	return comps, nil
}

// jsPackages lists the production packages and the build tools whose
// runtime code lands in the bundle.
func jsPackages(web string) ([]component, error) {
	list, err := command(web, nil, "pnpm", "licenses", "list", "--prod", "--json")
	if err != nil {
		return nil, err
	}
	pkgs, err := parsePnpm(list)
	if err != nil {
		return nil, err
	}
	var comps []component
	for _, p := range pkgs {
		files, err := licenseFiles(p.Dir)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", p.Name, p.Version, err)
		}
		comps = append(comps, component{Name: p.Name, Version: p.Version, Ecosystem: ecoJS, Files: files})
	}

	vite, err := filepath.EvalSymlinks(filepath.Join(web, "node_modules", "vite"))
	if err != nil {
		return nil, fmt.Errorf("vite (pnpm install in %s): %w", web, err)
	}
	// pnpm puts a package's dependencies next to it.
	rolldown, err := filepath.EvalSymlinks(filepath.Join(vite, "..", "rolldown"))
	if err != nil {
		return nil, fmt.Errorf("rolldown next to vite: %w", err)
	}
	for _, tool := range []struct{ dir, note string }{
		{vite, "modulepreload polyfill"},
		{rolldown, "module runtime helpers"},
	} {
		c, err := buildTool(tool.dir, tool.note)
		if err != nil {
			return nil, err
		}
		comps = append(comps, c)
	}
	return comps, nil
}

// buildTool reads a build tool's name, version and LICENSE / LICENSE.md,
// cut before the licences of the tool's own bundled dependencies.
func buildTool(dir, note string) (component, error) {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return component{}, err
	}
	var meta struct{ Name, Version string }
	if err := json.Unmarshal(b, &meta); err != nil {
		return component{}, fmt.Errorf("%s: %w", dir, err)
	}
	files, err := licenseFiles(dir)
	if err != nil {
		return component{}, err
	}
	for i := range files {
		files[i].Text = trimAt(files[i].Text, "# Licenses of bundled dependencies")
	}
	return component{Name: meta.Name, Version: meta.Version, Ecosystem: ecoJS, Note: note, Files: files}, nil
}

func command(dir string, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
