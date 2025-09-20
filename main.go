package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const (
	EnvPrefix = "TEST_RUNNER_"
)

var (
	debug   = log.New(io.Discard, "DEBUG: ", log.LstdFlags)
	debugIO = io.Discard
)

func init() {
	if os.Getenv("DEBUG") == "1" {
		debug.SetOutput(os.Stderr)
		debugIO = os.Stderr
	}
}

func main() {
	rootCmd := createRootCommand()
	if err := rootCmd.Execute(); err != nil {
		cobra.CheckErr(err)
	}
}

type Config struct {
	WorkingDir                  string            `yaml:"WorkingDir"`
	OutputDir                   string            `yaml:"OutputDir"`
	Project                     string            `yaml:"Project" validate:"required"`
	Scheme                      string            `yaml:"Scheme" validate:"required"`
	OnlyTesting                 string            `yaml:"OnlyTesting"`
	Devices                     []ConfigDevice    `yaml:"Devices"`
	StatusBar                   ConfigStatusBar   `yaml:"StatusBar"`
	Env                         map[string]string `yaml:"Env"`
	SkipMacroValidation         bool              `yaml:"SkipMacroValidation"`
	SkipPackagePluginValidation bool              `yaml:"SkipPackagePluginValidation"`
}

type ConfigDevice struct {
	ID         string `yaml:"ID"`
	Name       string `yaml:"Name"`
	Platform   string `yaml:"Platform"`
	OS         string `yaml:"OS"`
	Appearance string `yaml:"Appearance" validate:"omitempty,oneof=light dark"`
	Prefix     string `yaml:"Prefix"`
}

type ConfigStatusBar struct {
	Override     bool   `yaml:"Override"`
	Clear        bool   `yaml:"Clear"`
	Time         string `yaml:"Time"`
	DataNetwork  string `yaml:"DataNetwork"`
	WiFiMode     string `yaml:"WiFiMode"`
	WiFiBars     string `yaml:"WiFiBars"`
	OperatorName string `yaml:"OperatorName"`
	BatteryState string `yaml:"BatteryState"`
	BatteryLevel string `yaml:"BatteryLevel"`
	CellularMode string `yaml:"CellularMode"`
	CellularBars string `yaml:"CellularBars"`
}

func createRootCommand() *cobra.Command {
	var (
		flagBindAddr   string
		flagBindPort   string
		flagConfigFile string
		flagConfigPath string
	)

	cmd := &cobra.Command{
		Use:   "snapper",
		Short: "",
		Long:  "",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancelWithErr := context.WithCancelCause(cmd.Context())
			defer cancelWithErr(nil)

			logger := log.New(cmd.ErrOrStderr(), "", log.LstdFlags)

			if !filepath.IsAbs(flagConfigPath) {
				absPath, err := filepath.Abs(flagConfigPath)
				if err != nil {
					return err
				}
				flagConfigPath = absPath
			}
			configPath := filepath.Join(flagConfigPath, flagConfigFile)
			config, err := loadConfigFile(configPath)
			if err != nil {
				return err
			}
			server := &http.Server{
				Addr:    net.JoinHostPort(flagBindAddr, flagBindPort),
				Handler: createHandler(config),
			}
			defer func() {
				err := server.Shutdown(ctx)
				if err != nil {
					logger.Printf("HTTP Server Shutdown Error: %v", err)
					cancelWithErr(err)
				}
			}()

			go func() {
				logger.Printf("HTTP Server: %s", server.Addr)
				err := server.ListenAndServe()

				if errors.Is(err, http.ErrServerClosed) {
					debug.Print("HTTP Server Shutdown")
				} else if err != nil {
					logger.Printf("HTTP Server Shutdown Error: %v", err)
					cancelWithErr(err)
				}
			}()

			debug.Print("Waiting for HTTP Server to start...")
			time.Sleep(500 * time.Millisecond)

			for _, device := range config.Devices {
				if err := execDevice(ctx, device, config, logger, server.Addr); err != nil {
					cancelWithErr(err)
					break
				}
			}

			return ctx.Err()
		},
	}

	cmd.PersistentFlags().StringVar(&flagBindAddr, "bind-addr", "127.0.0.1", "address to bind to")
	cmd.PersistentFlags().StringVar(&flagBindPort, "bind-port", "9410", "port to bind to")
	cmd.PersistentFlags().StringVar(&flagConfigFile, "config-file", ".snapper.yml", "path to config file")
	cmd.PersistentFlags().StringVar(&flagConfigPath, "config-path", ".", "path to config directory")

	return cmd
}

func loadConfigFile(path string) (Config, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return Config{}, nil
		}
		return Config{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer f.Close()

	config := Config{
		WorkingDir: ".",
		OutputDir:  ".",
		StatusBar: ConfigStatusBar{
			Override:     true,
			Clear:        true,
			Time:         "9:41",
			DataNetwork:  "wifi",
			WiFiMode:     "active",
			WiFiBars:     "3",
			OperatorName: "",
			BatteryState: "discharging",
			BatteryLevel: "100",
			CellularMode: "active",
			CellularBars: "4",
		},
	}

	if err := yaml.NewDecoder(f).Decode(&config); err != nil {
		return Config{}, err
	}

	return config, nil
}

func execDevice(ctx context.Context, device ConfigDevice, config Config, logger *log.Logger, endpoint string) error {
	deviceID, err := resolveDeviceID(ctx, device)
	if err != nil {
		return err
	}

	bootCleanup, err := bootSimulator(ctx, deviceID)
	if err != nil {
		return err
	}
	defer bootCleanup(ctx)

	if device.Appearance != "" {
		if err := updateSimulatorAppearance(ctx, deviceID, device.Appearance); err != nil {
			return err
		}
	}

	if config.StatusBar.Override {
		statusCleanup, err := updateSimulatorStatusBar(ctx, deviceID, config.StatusBar)
		if err != nil {
			return err
		}
		defer statusCleanup(ctx)
	}
	logger.Print("Running Tests...")
	platform := device.Platform
	if platform == "" {
		platform = "iOS Simulator"
	}

	args := []string{"test", "-project", config.Project, "-scheme", config.Scheme, "-destination", fmt.Sprintf("platform=%s,id=%s", platform, deviceID)}
	if config.SkipMacroValidation {
		args = append(args, "-skipMacroValidation")
	}
	if config.SkipPackagePluginValidation {
		args = append(args, "-skipPackagePluginValidation")
	}

	workingDir, err := filepath.Abs(config.WorkingDir)
	if err != nil {
		return err
	}
	debug.Printf("Working Directory: %s", workingDir)

	var (
		stderr bytes.Buffer
	)

	filePrefix := device.Prefix

	if device.Appearance != "" {
		if filePrefix != "" {
			filePrefix += "_"
		}
		filePrefix += device.Appearance
	}

	cmd := command(ctx, "xcodebuild", args...)
	if os.Getenv("XCODE_BUILD_OUT") == "0" {
		cmd.Stdout = io.Discard
		cmd.Stderr = &stderr
	} else {
		cmd.Stdout = debugIO
		cmd.Stderr = io.MultiWriter(&stderr, debugIO)
	}
	cmd.Dir = workingDir
	cmd.Env = []string{
		fmt.Sprintf("%sSNAPPER_ENDPOINT=http://%s/upload", EnvPrefix, endpoint),
		fmt.Sprintf("%sSNAPPER_PREFIX=%s", EnvPrefix, filePrefix),
	}
	for k, v := range config.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s%s=%s", EnvPrefix, k, v))
	}

	count := 0
	for {
		count++
		err := checkServerStatus(ctx, endpoint)
		if err == nil {
			break
		}
		if count > 10 {
			return err
		}
		time.Sleep(1 * time.Second)
	}

	err = cmd.Run()
	if err == nil {
		debug.Printf("Tests Passed: %s on %s", config.Scheme, device.Name)
		return nil
	}

	fmt.Fprintf(os.Stderr, "xcodebuild stderr:\n%s\n", stderr.String())

	return err
}

func resolveDeviceID(ctx context.Context, device ConfigDevice) (string, error) {
	if device.ID != "" {
		return device.ID, nil
	}

	debug.Print("Resolving Device ID")

	var output bytes.Buffer

	cmd := command(ctx, "xcrun", "simctl", "list", "devices", "--json")
	cmd.Stdout = &output
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", err
	}

	var devices simDevicesJSON
	if err := json.Unmarshal(output.Bytes(), &devices); err != nil {
		return "", err
	}

	os := "com.apple.CoreSimulator.SimRuntime." + device.OS
	list, ok := devices.Devices[os]
	if !ok {
		return "", fmt.Errorf("no devices found for OS version: %s", device.OS)
	}

	for _, d := range list {
		if d.Name == device.Name {
			if d.IsAvailable {
				debug.Printf("Resolved Device ID: %s", d.ID)
				return d.ID, nil
			} else {
				return "", fmt.Errorf("device %s found but not available: %s", device.Name, d.AvailabilityErr)
			}
		}
	}

	return "", fmt.Errorf("no device found with name: %s", device.Name)
}

type simDevicesJSON struct {
	Devices map[string][]struct {
		ID              string `json:"udid"`
		State           string `json:"state"`
		Name            string `json:"name"`
		IsAvailable     bool   `json:"isAvailable"`
		AvailabilityErr string `json:"availabilityError"`
	} `json:"devices"`
}

func bootSimulator(ctx context.Context, deviceID string) (func(context.Context), error) {
	debug.Printf("Booting Simulator: %s", deviceID)

	cmd := command(ctx, "xcrun", "simctl", "boot", deviceID)
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			// If the simulator is already booted, ignore the error.
			if exitErr.ExitCode() == 149 {
				debug.Printf("Simulator %s already booted", deviceID)
				return func(context.Context) {}, nil
			}
		}
		return nil, err
	}
	return func(context.Context) {}, nil
}

func updateSimulatorAppearance(ctx context.Context, deviceID string, appearance string) error {
	debug.Printf("Updating Simulator Appearance: %s -> %s", deviceID, appearance)

	cmd := command(ctx, "xcrun", "simctl", "ui", deviceID, "appearance", appearance)
	return cmd.Run()
}

func updateSimulatorStatusBar(ctx context.Context, deviceID string, statusBar ConfigStatusBar) (func(context.Context), error) {
	debug.Printf("Updating Simulator Status Bar: %s", deviceID)

	args := []string{"simctl", "status_bar", deviceID, "override"}
	if statusBar.Time != "" {
		args = append(args, "--time", statusBar.Time)
	}
	if statusBar.DataNetwork != "" {
		args = append(args, "--dataNetwork", statusBar.DataNetwork)
	}
	if statusBar.WiFiMode != "" {
		args = append(args, "--wifiMode", statusBar.WiFiMode)
	}
	if statusBar.WiFiBars != "" {
		args = append(args, "--wifiBars", statusBar.WiFiBars)
	}
	if statusBar.OperatorName != "" {
		args = append(args, "--operatorName", statusBar.OperatorName)
	}
	if statusBar.BatteryState != "" {
		args = append(args, "--batteryState", statusBar.BatteryState)
	}
	if statusBar.BatteryLevel != "" {
		args = append(args, "--batteryLevel", statusBar.BatteryLevel)
	}
	if statusBar.CellularMode != "" {
		args = append(args, "--cellularMode", statusBar.CellularMode)
	}
	if statusBar.CellularBars != "" {
		args = append(args, "--cellularBars", statusBar.CellularBars)
	}

	cmd := command(ctx, "xcrun", args...)
	if err := cmd.Run(); err != nil {
		return nil, err
	}

	return func(ctx context.Context) {
		if statusBar.Clear {
			// TODO: Fix clearing status bar causing issues with subsequent boots.
			// if err := clearSimulatorStatusBar(ctx, deviceID); err != nil {
			// 	log.Printf("Error clearing status bar for simulator %s: %v", deviceID, err)
			// }
		}
	}, nil
}

/**

func clearSimulatorStatusBar(ctx context.Context, deviceID string) error {
	debug.Printf("Clearing Simulator Status Bar: %s", deviceID)

	return command(ctx, "xcrun", "simctl", "status_bar", deviceID, "clear").Run()
}

*/

func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = debugIO
	cmd.Stderr = debugIO
	return cmd
}

func checkServerStatus(ctx context.Context, endpoint string) error {
	debug.Printf("Checking server status: %s", endpoint)

	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://%s/up", endpoint), nil)
	if err != nil {
		return err
	}

	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("server returned non-204 status: %d", response.StatusCode)
	}

	return nil
}

func createHandler(config Config) http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /up", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Handle("POST /upload", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()

		contentDisposition := r.Header.Get("Content-Disposition")
		var filename string
		if contentDisposition != "" {
			_, params, err := mime.ParseMediaType(contentDisposition)
			if err == nil {
				filename = params["filename"]
			}
		}

		if filename == "" {
			http.Error(w, "Missing filename in Content-Disposition header", http.StatusBadRequest)
			return
		}

		outDir, err := filepath.Abs(config.OutputDir)
		if err != nil {
			http.Error(w, "Invalid output directory", http.StatusInternalServerError)
			return
		}

		if err := writeFile(r.Context(), outDir, filename, r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusCreated)
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		debug.Printf("HTTP: %s %s", r.Method, r.URL.Path)
		mux.ServeHTTP(w, r)
	})
}

func writeFile(ctx context.Context, path, name string, data io.Reader) error {
	full := filepath.Join(path, name)

	debug.Printf("Writing File: %s", full)

	dirStat, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return errors.Wrap(err, "creating output directory")
		}
	} else if err != nil {
		return errors.Wrap(err, "checking output directory")
	} else if !dirStat.IsDir() {
		return fmt.Errorf("output path is not a directory: %s", path)
	}

	file, err := os.CreateTemp(path, "upload-*.png")
	if err != nil {
		return err
	}
	defer func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}()

	_, err = io.Copy(file, data)
	if err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}

	return os.Rename(file.Name(), full)
}
