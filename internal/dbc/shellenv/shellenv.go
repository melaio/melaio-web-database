// Package shellenv gives child processes the PATH a terminal would have.
// A macOS app started from the Dock gets a minimal PATH (/usr/bin:/bin…), so
// tools installed with Homebrew, npm, nvm, go install or rustup would not be
// found; this asks the login shell once and adds the usual install locations.
package shellenv

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc/hidewin"
)

var (
	mu         sync.Mutex
	cached     string
	vars       map[string]string // the login shell's exported variables (NetworkEnv)
	from       string            // the process's PATH it was built from
	at         time.Time
	refreshing bool // a background rebuild is under way
)

// Path returns the augmented PATH (built while the process's own PATH, which
// comes first in it, stays the same). Older than ten minutes, the cached one is
// still returned while it is rebuilt in the background: asking the login shell
// takes as long as the user's rc files (seconds with oh-my-zsh or nvm), and a
// new terminal tab or tool lookup shouldn't wait for it.
func Path(ctx context.Context) string {
	env := os.Getenv("PATH")
	mu.Lock()
	p, f, t := cached, from, at
	if p != "" && f == env && time.Since(t) >= 10*time.Minute && !refreshing {
		refreshing = true
		go refresh(env)
	}
	mu.Unlock()
	if p != "" && f == env {
		return p
	}
	p, v := build(ctx)
	mu.Lock()
	cached, vars, from, at = p, v, env, time.Now()
	mu.Unlock()
	return p
}

// refresh rebuilds the cached PATH off the caller's path (its context may end first).
func refresh(env string) {
	p, v := build(context.Background())
	mu.Lock()
	cached, vars, from, at, refreshing = p, v, env, time.Now(), false
	mu.Unlock()
}

// NetworkVars are the login shell's variables that decide whether a CLI can
// reach its provider: proxies and extra certificate authorities.
var NetworkVars = []string{
	"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy",
	"NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE", "SSL_CERT_DIR", "REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE",
}

// NetworkEnv returns the login shell's NetworkVars as "K=V" entries, for child
// processes that talk to the network. A macOS app started from the Dock reads
// no rc file: a CLI that works in Terminal would otherwise go out without its
// proxy (a proxy that buffers the answer shows up as a stream that closes
// early). Values this process already has win, and an empty result is fine.
func NetworkEnv(ctx context.Context) []string {
	Path(ctx) // the same shell probe fills vars
	mu.Lock()
	v := vars
	mu.Unlock()
	out := []string{}
	for _, k := range NetworkVars {
		if val := v[k]; val != "" && os.Getenv(k) == "" {
			out = append(out, k+"="+val)
		}
	}
	return out
}

// Env is os.Environ() with PATH replaced by Path(ctx), plus extra entries.
func Env(ctx context.Context, extra ...string) []string {
	env := []string{}
	for _, kv := range os.Environ() {
		// Windows names it Path, and names aren't case-sensitive there: one PATH only.
		if k, _, _ := strings.Cut(kv, "="); k != "PATH" && !(runtime.GOOS == "windows" && strings.EqualFold(k, "PATH")) {
			env = append(env, kv)
		}
	}
	return append(append(env, "PATH="+Path(ctx)), extra...)
}

// Find looks a command up on the augmented PATH ("" when missing).
func Find(ctx context.Context, name string) string { return FindIn(name, Path(ctx)) }

// FindIn looks a command up on the given PATH (on Windows with the PATHEXT
// extensions: files there have no executable bit).
func FindIn(name, path string) string {
	win := runtime.GOOS == "windows"
	exts := []string{""}
	if win && filepath.Ext(name) == "" {
		exts = nil
		pe := os.Getenv("PATHEXT")
		if pe == "" {
			pe = ".com;.exe;.bat;.cmd"
		}
		for _, x := range strings.Split(strings.ToLower(pe), ";") {
			if x != "" {
				exts = append(exts, x)
			}
		}
	}
	for _, d := range filepath.SplitList(path) {
		for _, x := range exts {
			p := filepath.Join(d, name+x)
			if st, err := os.Stat(p); err == nil && !st.IsDir() && (win || st.Mode()&0o111 != 0) {
				return p
			}
		}
	}
	return ""
}

func build(ctx context.Context) (string, map[string]string) {
	seen := map[string]bool{}
	var dirs []string
	add := func(list ...string) {
		for _, d := range list {
			if d != "" && !seen[d] {
				seen[d] = true
				dirs = append(dirs, d)
			}
		}
	}
	add(filepath.SplitList(os.Getenv("PATH"))...)
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		// An app started from Explorer already has the user's PATH (no login shell to ask).
		add(filepath.Join(home, "go", "bin"), filepath.Join(home, ".cargo", "bin"), filepath.Join(home, ".bun", "bin"))
		// Where Claude Code's installer and npm -g put their commands: a CLI
		// installed after the app started is found without a restart.
		add(filepath.Join(home, ".local", "bin"))
		if ad := os.Getenv("APPDATA"); ad != "" {
			add(filepath.Join(ad, "npm"))
		}
		if gp := os.Getenv("GOPATH"); gp != "" {
			add(filepath.Join(gp, "bin"))
		}
		return strings.Join(dirs, string(os.PathListSeparator)), nil
	}
	fromShell, shellVars := loginShellPath(ctx)
	add(fromShell...)
	add(filepath.Join(home, ".local", "bin"), filepath.Join(home, ".claude", "local"),
		"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".npm-global", "bin"),
		filepath.Join(home, ".bun", "bin"), filepath.Join(home, ".volta", "bin"), filepath.Join(home, "go", "bin"),
		filepath.Join(home, ".cargo", "bin"), "/usr/local/go/bin", "/opt/homebrew/opt/go/bin", "/usr/bin", "/bin")
	if gp := os.Getenv("GOPATH"); gp != "" {
		add(filepath.Join(gp, "bin"))
	}
	if m, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin")); len(m) > 0 {
		add(m[len(m)-1])
	}
	if m, _ := filepath.Glob(filepath.Join(home, ".local", "share", "fnm", "node-versions", "*", "installation", "bin")); len(m) > 0 {
		add(m[len(m)-1])
	}
	return strings.Join(dirs, string(os.PathListSeparator)), shellVars
}

// loginShellPath asks the user's shell for its PATH and exported variables
// (picks up nvm, brew, a proxy, …), both as a login shell and as an
// interactive one: installers like Claude Code's add ~/.local/bin in
// ~/.zshrc / ~/.bashrc, which only the latter reads. So whatever `which
// claude` finds in a terminal is found here too.
func loginShellPath(ctx context.Context) ([]string, map[string]string) {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/zsh"
	}
	var login, interactive []string
	var loginVars, interactiveVars map[string]string
	var wg sync.WaitGroup
	wg.Go(func() { login, loginVars = shellPath(ctx, sh, "-lc") })
	wg.Go(func() { interactive, interactiveVars = shellPath(ctx, sh, "-ilc") })
	wg.Wait()
	vars := map[string]string{}
	for _, m := range []map[string]string{loginVars, interactiveVars} { // the interactive rc wins
		for k, v := range m {
			vars[k] = v
		}
	}
	return append(login, interactive...), vars
}

// shellPath runs the shell with flags and reads the PATH and the exported
// environment it prints (nil when it can't tell). rc files may print noise or
// fail; the markers find the two parts.
func shellPath(ctx context.Context, sh, flags string) ([]string, map[string]string) {
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := hidewin.CommandContext(cctx, sh, flags, `printf '__PATH__%s\0__ENV__\0' "$PATH"; command env -0`)
	cmd.WaitDelay = time.Second // a job an rc file starts in the background can keep stdout open
	out, _ := cmd.Output()
	s := string(out)
	i := strings.LastIndex(s, "__PATH__")
	if i < 0 {
		return nil, nil
	}
	path, env, _ := strings.Cut(s[i+len("__PATH__"):], "\x00__ENV__\x00")
	vars := map[string]string{}
	for _, kv := range strings.Split(env, "\x00") {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			vars[k] = v
		}
	}
	return filepath.SplitList(strings.TrimSpace(path)), vars
}
