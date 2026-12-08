package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
)

// wpState scripts a fake WordPress for the neutralisation step. It answers
// wp-cli execs from in-memory options and cron hooks and records mutations.
type wpState struct {
	cliPresent  bool
	installed   bool
	options     map[string]string
	hooks       []string
	readyAfter  int // number of not-ready probes before the DB answers
	notReadyFor int
	failOn      string // wp subcommand ("option delete", ...) that errors
	mutations   []string
}

// fakeExit mimics *exec.ExitError: `wp option get` exits 1 for a missing option.
type fakeExit struct{ code int }

func (e fakeExit) Error() string { return "exit status " + strconv.Itoa(e.code) }
func (e fakeExit) ExitCode() int { return e.code }

func newWPState() *wpState {
	return &wpState{cliPresent: true, installed: true, options: map[string]string{}}
}

// wpSub returns the wp-cli arguments after --path=..., or nil if args is not a wp exec.
func wpSub(args []string) []string {
	for i, a := range args {
		if strings.HasPrefix(a, "--path=") {
			return args[i+1:]
		}
	}
	return nil
}

func (s *wpState) attach(f *fakeRunner) {
	f.captureFn = func(args []string) (string, error, bool) {
		if len(args) >= 4 && args[0] == "exec" && args[1] == "wp-wordpress" && args[2] == "test" {
			if s.cliPresent {
				return "", nil, true
			}
			return "", errors.New("missing"), true
		}
		sub := wpSub(args)
		if sub == nil {
			return "", nil, false
		}
		joined := strings.Join(sub, " ")
		if s.failOn != "" && strings.HasPrefix(joined, s.failOn) {
			return "", errors.New("boom"), true
		}
		switch {
		case sub[0] == "eval":
			if s.notReadyFor < s.readyAfter {
				s.notReadyFor++
				return "", errors.New("not ready"), true
			}
			return "", nil, true
		case joined == "core is-installed":
			if s.installed {
				return "", nil, true
			}
			return "", errors.New("not installed"), true
		case sub[0] == "option" && sub[1] == "get":
			if v, ok := s.options[sub[2]]; ok {
				return v, nil, true // a secret-looking value the step must never log
			}
			return "", fakeExit{1}, true
		case sub[0] == "option" && sub[1] == "update":
			s.options[sub[2]] = sub[3]
			s.mutations = append(s.mutations, "update "+sub[2]+"="+sub[3])
			return "Success", nil, true
		case sub[0] == "option" && sub[1] == "delete":
			delete(s.options, sub[2])
			s.mutations = append(s.mutations, "delete "+sub[2])
			return "Success", nil, true
		case sub[0] == "cron" && sub[2] == "list":
			return "hook\n" + strings.Join(s.hooks, "\n"), nil, true
		case sub[0] == "cron" && sub[2] == "delete":
			var keep []string
			for _, h := range s.hooks {
				if h != sub[3] {
					keep = append(keep, h)
				}
			}
			s.hooks = keep
			s.mutations = append(s.mutations, "unschedule "+sub[3])
			return "Success", nil, true
		}
		return "", nil, false
	}
}

func TestNeutraliseUpdraft(t *testing.T) {
	const secret = "AKIASECRETKEYVALUE"
	tests := []struct {
		name       string
		setup      func(s *wpState)
		wantErr    string
		wantMut    []string
		wantOpts   map[string]string
		wantHooks  []string
		wantInstal bool
	}{
		{
			name: "armed site from prod dump",
			setup: func(s *wpState) {
				s.options["updraft_service"] = "s3"
				s.options["updraft_s3"] = secret
				s.options["blogname"] = "x"
				s.hooks = []string{"updraft_backup", "updraft_backup_database", "wp_version_check"}
			},
			wantMut: []string{"update updraft_service=none", "delete updraft_s3",
				"unschedule updraft_backup", "unschedule updraft_backup_database"},
			wantOpts:  map[string]string{"updraft_service": "none", "blogname": "x"},
			wantHooks: []string{"wp_version_check"},
		},
		{
			name: "idempotent second run changes nothing",
			setup: func(s *wpState) {
				s.options["updraft_service"] = "none"
				s.hooks = []string{"wp_version_check"}
			},
			wantMut:   []string{"update updraft_service=none"},
			wantOpts:  map[string]string{"updraft_service": "none"},
			wantHooks: []string{"wp_version_check"},
		},
		{
			name:      "UpdraftPlus not installed leaves no stray option",
			setup:     func(s *wpState) { s.hooks = []string{"wp_version_check"} },
			wantOpts:  map[string]string{},
			wantHooks: []string{"wp_version_check"},
		},
		{
			name:      "WordPress not installed is a no-op",
			setup:     func(s *wpState) { s.installed = false },
			wantOpts:  map[string]string{},
			wantHooks: nil,
		},
		{
			name:    "delete failure fails up",
			setup:   func(s *wpState) { s.options["updraft_s3"] = secret; s.failOn = "option delete" },
			wantErr: "delete option updraft_s3",
		},
		{
			name:    "option check failure is not read as absent",
			setup:   func(s *wpState) { s.options["updraft_s3"] = secret; s.failOn = "option get" },
			wantErr: "check option updraft_service",
		},
		{
			name:    "cron list failure fails up",
			setup:   func(s *wpState) { s.options["updraft_s3"] = secret; s.failOn = "cron event list" },
			wantErr: "list wp-cron events",
		},
		{
			name:      "waits for WordPress to become ready",
			setup:     func(s *wpState) { s.readyAfter = 3 },
			wantOpts:  map[string]string{},
			wantHooks: nil,
		},
		{
			name:    "never ready times out",
			setup:   func(s *wpState) { s.readyAfter = 1 << 30 },
			wantErr: "not ready for wp-cli",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeRunner()
			s := newWPState()
			tt.setup(s)
			s.attach(f)
			var out bytes.Buffer
			err := neutraliseUpdraft(context.Background(), f, &out, defaultPodmanConfig(), fastUpOptions())
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if strings.Contains(out.String(), secret) {
				t.Fatalf("output leaked an option value: %q", out.String())
			}
			if tt.wantErr != "" {
				return
			}
			if tt.wantMut != nil && strings.Join(s.mutations, "|") != strings.Join(tt.wantMut, "|") {
				t.Errorf("mutations = %v, want %v", s.mutations, tt.wantMut)
			}
			if tt.wantMut == nil && len(s.mutations) != 0 {
				t.Errorf("unexpected mutations %v", s.mutations)
			}
			for k, v := range tt.wantOpts {
				if s.options[k] != v {
					t.Errorf("option %s = %q, want %q", k, s.options[k], v)
				}
			}
			if _, ok := s.options["updraft_s3"]; ok {
				t.Errorf("updraft_s3 still present")
			}
			if len(tt.wantOpts) == 0 && len(s.options) != 0 {
				t.Errorf("stray options created: %v", s.options)
			}
			if strings.Join(s.hooks, "|") != strings.Join(tt.wantHooks, "|") {
				t.Errorf("hooks = %v, want %v", s.hooks, tt.wantHooks)
			}
		})
	}
}

func TestNeutraliseUpdraftInstallsWPCLI(t *testing.T) {
	t.Run("missing wp-cli is installed once, before any wp call", func(t *testing.T) {
		f := newFakeRunner()
		s := newWPState()
		s.cliPresent = false
		s.attach(f)
		if err := neutraliseUpdraft(context.Background(), f, io.Discard, defaultPodmanConfig(), fastUpOptions()); err != nil {
			t.Fatal(err)
		}
		if len(f.runCalls) != 1 {
			t.Fatalf("runCalls = %v, want exactly the install", f.runCalls)
		}
		script := strings.Join(f.runCalls[0], " ")
		for _, want := range []string{"exec wp-wordpress sh -c", "v" + wpCLIVersion, wpCLISHA512, "sha512sum -c", "install -m 0755"} {
			if !strings.Contains(script, want) {
				t.Errorf("install argv missing %q: %s", want, script)
			}
		}
	})
	t.Run("present wp-cli is not reinstalled", func(t *testing.T) {
		f := newFakeRunner()
		newWPState().attach(f)
		if err := neutraliseUpdraft(context.Background(), f, io.Discard, defaultPodmanConfig(), fastUpOptions()); err != nil {
			t.Fatal(err)
		}
		if len(f.runCalls) != 0 {
			t.Fatalf("unexpected Run calls %v", f.runCalls)
		}
	})
	t.Run("checksum failure fails up", func(t *testing.T) {
		f := newFakeRunner()
		s := newWPState()
		s.cliPresent = false
		s.attach(f)
		f.runFn = func([]string) error { return errors.New("sha512sum: FAILED") }
		err := neutraliseUpdraft(context.Background(), f, io.Discard, defaultPodmanConfig(), fastUpOptions())
		if err == nil || !strings.Contains(err.Error(), "install wp-cli") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestUpdraftHooks(t *testing.T) {
	got := updraftHooks("hook\nupdraft_backup\n\"updraft_backup_database\"\nupdraft_backup\nwp_cron_x\nupdraft_resume\r\n")
	want := "updraft_backup,updraft_backup_database,updraft_resume"
	if strings.Join(got, ",") != want {
		t.Errorf("got %v want %s", got, want)
	}
}

func TestWpArgvShape(t *testing.T) {
	cfg := defaultPodmanConfig()
	got := strings.Join(cfg.wpOptionUpdateArgv("updraft_service", "none"), " ")
	want := "exec --user www-data wp-wordpress php -d error_reporting=0 /usr/local/bin/wp --path=/var/www/html option update updraft_service none"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	cfg.WebCtr = "other-web"
	if !contains(cfg.wpCLIPresentArgv(), "other-web") || !contains(cfg.wpCronDeleteArgv("updraft_backup"), "other-web") {
		t.Errorf("WebCtr override not honoured")
	}
}

// TestUpNeutralisesBetweenWordPressAndGrimoire proves ordering: the step runs
// after the WordPress container starts and before the grimoire container does,
// and a failure stops up before grimoire starts.
func TestUpNeutralisesBetweenWordPressAndGrimoire(t *testing.T) {
	cfg := defaultPodmanConfig()
	newF := func() (*fakeRunner, *wpState) {
		f := newFakeRunner()
		f.existsOK["wp-db-password"] = true
		f.existsOK["wp-db-root-password"] = true
		s := newWPState()
		s.options["updraft_s3"] = "k"
		s.attach(f)
		return f, s
	}
	t.Run("order", func(t *testing.T) {
		f, s := newF()
		if err := podmanUp(context.Background(), f, io.Discard, cfg, fastUpOptions()); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.options["updraft_s3"]; ok {
			t.Fatal("updraft_s3 not deleted by up")
		}
		var wpRun, grimRun = -1, -1
		for i, c := range f.runCalls {
			if isRunOf(c, cfg.WebCtr) {
				wpRun = i
			}
			if isRunOf(c, cfg.GrimoireCtr) {
				grimRun = i
			}
		}
		if wpRun < 0 || grimRun < 0 || wpRun > grimRun {
			t.Fatalf("bad run order wp=%d grimoire=%d", wpRun, grimRun)
		}
	})
	t.Run("failure stops before grimoire starts", func(t *testing.T) {
		f, s := newF()
		s.failOn = "option delete"
		var out bytes.Buffer
		err := podmanUp(context.Background(), f, &out, cfg, fastUpOptions())
		if err == nil || !strings.Contains(err.Error(), "neutralise UpdraftPlus") {
			t.Fatalf("err = %v", err)
		}
		for _, c := range f.runCalls {
			if isRunOf(c, cfg.GrimoireCtr) {
				t.Fatal("grimoire started despite neutralisation failure")
			}
		}
		if strings.Contains(out.String(), "Stack is up") {
			t.Fatal("reported up despite failure")
		}
	})
}
