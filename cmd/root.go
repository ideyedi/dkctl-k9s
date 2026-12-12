// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Modified for dkctl: P1 public entry point ExecuteArgs and ValidateConfig. See PATCHES.md.
// Modified for dkctl: P2 lazy log location init and SetupLogging. See PATCHES.md.
// Modified for dkctl: P3 SetKubectl. See PATCHES.md.

package cmd

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/color"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/config/data"
	cfgjson "github.com/derailed/k9s/internal/config/json"
	"github.com/derailed/k9s/internal/slogs"
	"github.com/derailed/k9s/internal/view"
	"github.com/lmittmann/tint"
	"github.com/mattn/go-colorable"
	"github.com/spf13/cobra"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/klog/v2"
)

const (
	appName      = config.AppName
	shortAppDesc = "A graphical CLI for your Kubernetes cluster management."
	longAppDesc  = "K9s is a CLI to view and manage your Kubernetes clusters."
)

var _ data.KubeSettings = (*client.Config)(nil)

var (
	version, commit, date, skipLatestRevCheck = "dev", "dev", client.NA, ""
	k9sFlags                                  *config.Flags
	k8sFlags                                  *genericclioptions.ConfigFlags

	rootCmd = &cobra.Command{
		Use:   appName,
		Short: shortAppDesc,
		Long:  longAppDesc,
		RunE:  run,
	}

	out = colorable.NewColorableStdout()
)

type flagError struct{ err error }

func (e flagError) Error() string { return e.err.Error() }

func setClientVersion(v string) {
	client.Version = v
}

var (
	logLocOnce sync.Once
	errLogLoc  error
)

// ensureLogLoc initializes the k9s log location once. It is deliberately not
// called from init(): importing this package must not touch the filesystem,
// and an embedding program sets K9S_LOGS_DIR/K9S_CONFIG_DIR before running.
func ensureLogLoc() error {
	logLocOnce.Do(func() {
		errLogLoc = config.InitLogLoc()
	})
	return errLogLoc
}

// logFilePath returns the --logFile value, or the default log file.
func logFilePath() string {
	if k9sFlags != nil && k9sFlags.LogFile != nil && *k9sFlags.LogFile != "" {
		return *k9sFlags.LogFile
	}
	return config.AppLogFile
}

// SetupLogging configures klog for an embedded k9s the way upstream main.go
// does in init(): klog output goes to the k9s log file (the --logFile value
// found in args, or the default log file) and never to the terminal. klog
// flags are registered on a private FlagSet, so nothing is added to
// flag.CommandLine.
func SetupLogging(args []string) error {
	if err := ensureLogLoc(); err != nil {
		return fmt.Errorf("k9s log location: %w", err)
	}
	logFile := logFileFromArgs(args)
	if logFile == "" {
		logFile = config.AppLogFile
	}
	fs := flag.NewFlagSet("k9s-klog", flag.ContinueOnError)
	klog.InitFlags(fs)
	for _, kv := range [][2]string{
		{"log_file", logFile},
		{"logtostderr", "false"},
		{"alsologtostderr", "false"},
		{"stderrthreshold", "fatal"},
		{"v", "-10"},
	} {
		if err := fs.Set(kv[0], kv[1]); err != nil {
			return fmt.Errorf("klog %s: %w", kv[0], err)
		}
	}
	return nil
}

// logFileFromArgs returns the --logFile value in args ("--logFile X" or
// "--logFile=X"), or "".
func logFileFromArgs(args []string) string {
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == "--logFile" && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "--logFile="); ok {
			return v
		}
	}
	return ""
}

func init() {
	setClientVersion(version)

	rootCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return flagError{err: err}
	})

	rootCmd.AddCommand(versionCmd(), infoCmd())
	initK9sFlags()
	initK8sFlags()
}

// Execute root command.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

// ExecuteArgs runs the k9s root command as an embedded command named use
// (e.g. "dkctl tui") with args, and returns the error instead of exiting.
// A nil args is replaced by an empty slice: cobra falls back to os.Args[1:]
// when its args are nil, which would make k9s parse the host program's
// arguments.
func ExecuteArgs(use string, args []string) error {
	if args == nil {
		args = []string{}
	}
	rootCmd.Use = use
	rootCmd.SetArgs(args)
	return rootCmd.Execute()
}

// SetKubectl makes k9s run kubectl as bin with prefixArgs prepended (for
// example SetKubectl("/usr/local/bin/dkctl", "kubectl")) for edit, shell,
// attach, cp, node shell, apply/delete and plugins whose command is kubectl,
// instead of looking kubectl up in PATH.
func SetKubectl(bin string, prefixArgs ...string) {
	prefix := append([]string(nil), prefixArgs...)
	view.SetKubectlResolver(func() (string, []string, error) {
		return bin, prefix, nil
	})
}

// ValidateConfig validates a k9s configuration document against the k9s
// JSON schemas. kind is one of config, hotkeys, aliases, plugins, views,
// skin or context.
func ValidateConfig(kind string, bb []byte) error {
	switch kind {
	case "config":
		return data.JSONValidator.Validate(cfgjson.K9sSchema, bb)
	case "hotkeys":
		return data.JSONValidator.Validate(cfgjson.HotkeysSchema, bb)
	case "aliases":
		return data.JSONValidator.Validate(cfgjson.AliasesSchema, bb)
	case "plugins":
		_, err := data.JSONValidator.ValidatePlugins(bb)
		return err
	case "views":
		return data.JSONValidator.Validate(cfgjson.ViewsSchema, bb)
	case "skin":
		return data.JSONValidator.Validate(cfgjson.SkinSchema, bb)
	case "context":
		return data.JSONValidator.Validate(cfgjson.ContextSchema, bb)
	default:
		return fmt.Errorf("unknown k9s config kind %q", kind)
	}
}

func run(*cobra.Command, []string) error {
	if err := ensureLogLoc(); err != nil {
		return fmt.Errorf("fail to init k9s logs location: %w", err)
	}
	if err := config.InitLocs(); err != nil {
		return err
	}
	logPath := logFilePath()
	logFile, err := os.OpenFile(
		logPath,
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		data.DefaultFileMod,
	)
	if err != nil {
		return fmt.Errorf("log file %q init failed: %w", logPath, err)
	}
	defer func() {
		if logFile != nil {
			_ = logFile.Close()
		}
	}()
	defer func() {
		if err := recover(); err != nil {
			slog.Error("Boom!! k9s init failed", slogs.Error, err)
			slog.Error("", slogs.Stack, string(debug.Stack()))
			printLogo(color.Red)
			fmt.Printf("%s", color.Colorize("Boom!! ", color.Red))
			fmt.Printf("%v.\n", err)
		}
	}()

	slog.SetDefault(slog.New(tint.NewTextHandler(logFile, &tint.Options{
		Level:      parseLevel(*k9sFlags.LogLevel),
		TimeFormat: time.RFC3339,
	})))

	cfg, err := loadConfiguration()
	if err != nil {
		// Only warn if there's an actual context configured
		if cfg != nil && cfg.K9s.ActiveContextName() != "" {
			slog.Warn("Fail to load global/context configuration", slogs.Error, err)
		}
	}
	app := view.NewApp(cfg)
	if app.Config.K9s.DefaultView != "" {
		app.Config.SetActiveView(app.Config.K9s.DefaultView)
	}

	if err := app.Init(version, int(*k9sFlags.RefreshRate)); err != nil {
		return err
	}
	if err := app.Run(); err != nil {
		return err
	}
	if view.ExitStatus != "" {
		return fmt.Errorf("view exit status %s", view.ExitStatus)
	}

	return nil
}

func loadConfiguration() (*config.Config, error) {
	slog.Info("🐶 K9s starting up...")

	k8sCfg := client.NewConfig(k8sFlags)
	k9sCfg := config.NewConfig(k8sCfg)
	var errs error

	conn, err := client.InitConnection(k8sCfg, slog.Default())
	if err != nil {
		errs = errors.Join(errs, err)
	}
	k9sCfg.SetConnection(conn)

	if err := k9sCfg.Load(config.AppConfigFile, false); err != nil {
		errs = errors.Join(errs, err)
	}
	k9sCfg.K9s.Override(k9sFlags)
	if err := k9sCfg.Refine(k8sFlags, k9sFlags, k8sCfg); err != nil {
		slog.Error("Fail to refine k9s config", slogs.Error, err)
		errs = errors.Join(errs, err)
	}
	if skipLatestRevCheck != "" {
		if b, err := strconv.ParseBool(skipLatestRevCheck); err == nil {
			k9sCfg.K9s.SkipLatestRevCheck = b
		}
	}

	// Try to access server version if that fail. Connectivity issue?
	// Skip connectivity checks if no context is configured
	if k9sCfg.K9s.ActiveContextName() != "" {
		if !conn.CheckConnectivity() {
			ctx := k9sCfg.K9s.ActiveContextName()
			errs = errors.Join(errs, fmt.Errorf("cannot connect to context: %s", ctx))
		}
		if !conn.ConnectionOK() {
			slog.Warn("💣 Kubernetes connectivity toast!")
			errs = errors.Join(errs, fmt.Errorf("k8s connection failed for context: %s", k9sCfg.K9s.ActiveContextName()))
		} else {
			slog.Info("✅ Kubernetes connectivity OK")
		}
	} else {
		slog.Info("No context configured")
	}

	if err := k9sCfg.Save(false); err != nil {
		slog.Error("K9s config save failed", slogs.Error, err)
		errs = errors.Join(errs, err)
	}

	return k9sCfg, errs
}

func parseLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func initK9sFlags() {
	k9sFlags = config.NewFlags()
	rootCmd.Flags().Float32VarP(
		k9sFlags.RefreshRate,
		"refresh", "r",
		config.DefaultRefreshRate,
		"Specify the default refresh rate as a float (sec)",
	)
	rootCmd.Flags().StringVarP(
		k9sFlags.LogLevel,
		"logLevel", "l",
		config.DefaultLogLevel,
		"Specify a log level (error, warn, info, debug)",
	)
	rootCmd.Flags().StringVarP(
		k9sFlags.LogFile,
		"logFile", "",
		"",
		"Specify the log file (default: k9s.log in the k9s logs directory)",
	)
	rootCmd.Flags().BoolVar(
		k9sFlags.Headless,
		"headless",
		false,
		"Turn K9s header off",
	)
	rootCmd.Flags().BoolVar(
		k9sFlags.Logoless,
		"logoless",
		false,
		"Turn K9s logo off",
	)
	rootCmd.Flags().BoolVar(
		k9sFlags.Crumbsless,
		"crumbsless",
		false,
		"Turn K9s crumbs off",
	)
	rootCmd.Flags().BoolVar(
		k9sFlags.Splashless,
		"splashless",
		false,
		"Turn K9s splash screen off",
	)
	rootCmd.Flags().BoolVar(
		k9sFlags.Invert,
		"invert",
		false,
		"Invert skin (dark to light, light to dark), preserving colors",
	)
	rootCmd.Flags().BoolVarP(
		k9sFlags.AllNamespaces,
		"all-namespaces", "A",
		false,
		"Launch K9s in all namespaces",
	)
	rootCmd.Flags().StringVarP(
		k9sFlags.Command,
		"command", "c",
		config.DefaultCommand,
		"Overrides the default resource to load when the application launches",
	)
	rootCmd.Flags().BoolVar(
		k9sFlags.ReadOnly,
		"readonly",
		false,
		"Sets readOnly mode by overriding readOnly configuration setting",
	)
	rootCmd.Flags().BoolVar(
		k9sFlags.Write,
		"write",
		false,
		"Sets write mode by overriding the readOnly configuration setting",
	)
	rootCmd.Flags().StringVar(
		k9sFlags.ScreenDumpDir,
		"screen-dump-dir",
		"",
		"Sets a path to a dir for a screen dumps",
	)
	rootCmd.Flags()
}

func initK8sFlags() {
	k8sFlags = genericclioptions.NewConfigFlags(client.UsePersistentConfig)

	rootCmd.Flags().StringVar(
		k8sFlags.KubeConfig,
		"kubeconfig",
		"",
		"Path to the kubeconfig file to use for CLI requests",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.Timeout,
		"request-timeout",
		"",
		"The length of time to wait before giving up on a single server request",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.Context,
		"context",
		"",
		"The name of the kubeconfig context to use",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.ClusterName,
		"cluster",
		"",
		"The name of the kubeconfig cluster to use",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.AuthInfoName,
		"user",
		"",
		"The name of the kubeconfig user to use",
	)

	rootCmd.Flags().StringVarP(
		k8sFlags.Namespace,
		"namespace",
		"n",
		"",
		"If present, the namespace scope for this CLI request",
	)

	initAsFlags()
	initCertFlags()
	initK8sFlagCompletion()
}

func initAsFlags() {
	rootCmd.Flags().StringVar(
		k8sFlags.Impersonate,
		"as",
		"",
		"Username to impersonate for the operation",
	)

	rootCmd.Flags().StringArrayVar(
		k8sFlags.ImpersonateGroup,
		"as-group",
		[]string{},
		"Group to impersonate for the operation",
	)
}

func initCertFlags() {
	rootCmd.Flags().BoolVar(
		k8sFlags.Insecure,
		"insecure-skip-tls-verify",
		false,
		"If true, the server's caCertFile will not be checked for validity",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.CAFile,
		"certificate-authority",
		"",
		"Path to a cert file for the certificate authority",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.KeyFile,
		"client-key",
		"",
		"Path to a client key file for TLS",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.CertFile,
		"client-certificate",
		"",
		"Path to a client certificate file for TLS",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.BearerToken,
		"token",
		"",
		"Bearer token for authentication to the API server",
	)
}

type (
	k8sPickerFn[T any] func(cfg *api.Config) map[string]T
	completeFn         func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective)
)

func initK8sFlagCompletion() {
	_ = rootCmd.RegisterFlagCompletionFunc("context", k8sFlagCompletion(func(cfg *api.Config) map[string]*api.Context {
		return cfg.Contexts
	}))

	_ = rootCmd.RegisterFlagCompletionFunc("cluster", k8sFlagCompletion(func(cfg *api.Config) map[string]*api.Cluster {
		return cfg.Clusters
	}))

	_ = rootCmd.RegisterFlagCompletionFunc("user", k8sFlagCompletion(func(cfg *api.Config) map[string]*api.AuthInfo {
		return cfg.AuthInfos
	}))

	_ = rootCmd.RegisterFlagCompletionFunc("namespace", func(_ *cobra.Command, _ []string, s string) ([]string, cobra.ShellCompDirective) {
		conn := client.NewConfig(k8sFlags)
		if c, err := client.InitConnection(conn, slog.Default()); err == nil {
			if nss, err := c.ValidNamespaceNames(); err == nil {
				return filterFlagCompletions(nss, s)
			}
		}

		return nil, cobra.ShellCompDirectiveError
	})
}

func k8sFlagCompletion[T any](picker k8sPickerFn[T]) completeFn {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		conn := client.NewConfig(k8sFlags)
		cfg, err := conn.RawConfig()
		if err != nil {
			slog.Error("K8s raw config getter failed", slogs.Error, err)
		}

		return filterFlagCompletions(picker(&cfg), toComplete)
	}
}

func filterFlagCompletions[T any](m map[string]T, s string) ([]string, cobra.ShellCompDirective) {
	cc := make([]string, 0, len(m))
	for name := range m {
		if strings.HasPrefix(name, s) {
			cc = append(cc, name)
		}
	}

	return cc, cobra.ShellCompDirectiveNoFileComp
}
