package seed

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Config is one run of the seed.
type Config struct {
	Client *Client
	// TokensOut is where the producer reads its two env tokens from, as
	// LOOM_PROD_TOKEN=... lines. The tokens are minted only when it is absent: a
	// token's secret is shown once, so a re-run must not invalidate the file.
	TokensOut string
	// Tokens, when set, takes the minted tokens by env instead of TokensOut, for
	// a producer in this process. It is called once per run, with fresh tokens.
	Tokens func(map[string]string) error
	// Wait is how long to give the producer to send its first lines and the
	// files that read them to save. Default 10 minutes.
	Wait time.Duration
	// Poll is the pause between tries. Default 5 seconds.
	Poll time.Duration
	Logf func(format string, args ...any)
}

// Run seeds the stack. It is idempotent: a second run changes nothing.
func Run(ctx context.Context, cfg Config) error {
	if cfg.Wait == 0 {
		cfg.Wait = 10 * time.Minute
	}
	if cfg.Poll == 0 {
		cfg.Poll = 5 * time.Second
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	c := cfg.Client
	if err := c.Namespace(ctx, Namespace); err != nil {
		return fmt.Errorf("namespace: %w", err)
	}
	for name, value := range Secrets {
		if err := c.Secret(ctx, name, value); err != nil {
			return fmt.Errorf("secret %s: %w", name, err)
		}
	}
	if err := mintTokens(ctx, cfg); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Wait)
	defer cancel()
	// The producer starts once the tokens exist; its lines make the sources.
	if err := configureSources(ctx, cfg); err != nil {
		return err
	}
	return writeFiles(ctx, cfg)
}

func mintTokens(ctx context.Context, cfg Config) error {
	stamp := time.Now().UTC().Format("20060102-150405")
	if cfg.Tokens != nil {
		byEnv := map[string]string{}
		for _, env := range Envs {
			raw, err := cfg.Client.Token(ctx, Namespace, env, "loom-"+env+"-"+stamp)
			if err != nil {
				return fmt.Errorf("token %s: %w", env, err)
			}
			byEnv[env] = raw
		}
		return cfg.Tokens(byEnv)
	}
	if _, err := os.Stat(cfg.TokensOut); err == nil {
		cfg.Logf("tokens: %s exists, not minting", cfg.TokensOut)
		return nil
	}
	var b strings.Builder
	for _, env := range Envs {
		raw, err := cfg.Client.Token(ctx, Namespace, env, "loom-"+env+"-"+stamp)
		if err != nil {
			return fmt.Errorf("token %s: %w", env, err)
		}
		fmt.Fprintf(&b, "LOOM_%s_TOKEN=%s\n", strings.ToUpper(env), raw)
	}
	if err := os.MkdirAll(filepath.Dir(cfg.TokensOut), 0o755); err != nil {
		return err
	}
	// Written whole and renamed in, so the producer never reads half a file.
	tmp := cfg.TokensOut + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	cfg.Logf("tokens: minted %d into %s", len(Envs), cfg.TokensOut)
	return os.Rename(tmp, cfg.TokensOut)
}

// configureSources waits for each Loom app to appear awaiting a schema and gives
// it LoomSchema. An app a previous run already configured is skipped.
func configureSources(ctx context.Context, cfg Config) error {
	todo := map[string]bool{}
	for _, a := range Apps {
		todo[a] = true
	}
	for len(todo) > 0 {
		if done, err := cfg.Client.Sources(ctx); err != nil {
			cfg.Logf("sources: %v", err)
		} else {
			for _, s := range done {
				if s.Namespace == Namespace && s.Status != "pending" && s.Status != "sampling" {
					delete(todo, s.Service)
				}
			}
		}
		pending, err := cfg.Client.PendingSources(ctx, Namespace)
		if err != nil {
			cfg.Logf("pending sources: %v", err)
		}
		for _, p := range pending {
			if !todo[p.Service] || p.Status != "pending" {
				continue
			}
			if err := cfg.Client.Configure(ctx, Namespace, p.Service, LoomSchema); err != nil {
				cfg.Logf("configure %s: %v", p.Service, err)
				continue
			}
			cfg.Logf("sources: configured %s/%s", Namespace, p.Service)
			delete(todo, p.Service)
		}
		if len(todo) == 0 {
			break
		}
		if err := sleep(ctx, cfg.Poll); err != nil {
			return fmt.Errorf("waiting for %v to send lines: %w", keys(todo), err)
		}
	}
	return nil
}

// writeFiles writes every file, retrying the ones the stack refuses until the
// sources they read exist.
func writeFiles(ctx context.Context, cfg Config) error {
	files := Files()
	for len(files) > 0 {
		var failed []File
		var lastErr error
		for _, f := range files {
			if err := writeFile(ctx, cfg, f); err != nil {
				cfg.Logf("write %s: %v", f.Path, err)
				failed, lastErr = append(failed, f), err
			}
		}
		if len(failed) == 0 {
			return nil
		}
		files = failed
		if err := sleep(ctx, cfg.Poll); err != nil {
			return fmt.Errorf("writing %s: %w (last error: %v)", files[0].Path, err, lastErr)
		}
	}
	return nil
}

func writeFile(ctx context.Context, cfg Config, f File) error {
	last := f.Versions[len(f.Versions)-1]
	have, ok, err := cfg.Client.ReadFile(ctx, f.Path)
	if err != nil {
		return err
	}
	if ok && have == last.Content {
		return nil
	}
	versions := f.Versions
	if ok {
		// Someone already has a version here: add only the newest.
		versions = f.Versions[len(f.Versions)-1:]
	}
	for _, v := range versions {
		if err := cfg.Client.WriteFile(ctx, f.Path, v.Content); err != nil {
			return err
		}
	}
	cfg.Logf("wrote %s (%d version(s))", f.Path, len(versions))
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
