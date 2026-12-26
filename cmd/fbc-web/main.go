//go:build js && wasm

package main

import (
	"bytes"
	"context"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall/js"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"fbc/common"
	"fbc/config"
	"fbc/convert"
	"fbc/misc"
	"fbc/state"
)

func main() {
	handle := js.FuncOf(func(_ js.Value, args []js.Value) any {
		req, done := args[0], args[1]
		go func() {
			result := handleRequest(req)
			done.Invoke(result)
		}()
		return nil
	})
	js.Global().Set("fbcRequest", handle)
	js.Global().Call("fbcReady")
	select {}
}

func handleRequest(req js.Value) (result map[string]any) {
	result = make(map[string]any)
	var entries, debugEntries bytes.Buffer
	var report *config.Report
	log := zap.NewNop()
	defer func() {
		if failure := recover(); failure != nil {
			result["error"] = fmt.Sprintf("conversion failed: %v", failure)
			log.Debug("Browser request panicked", zap.ByteString("stack", debug.Stack()))
		}
		if failure, ok := result["error"].(string); ok {
			log.Error("Browser request failed", zap.String("error", failure))
		}
		result["log"] = entries.String()
		if report != nil {
			report.StoreData("conversion.log", debugEntries.Bytes())
			if err := report.Close(); err != nil {
				result["reportError"] = fmt.Sprintf("Unable to finish the debug report: %v", err)
			} else {
				result["reportPath"] = report.Name()
			}
		}
	}()

	src := req.Get("source").String()
	formatName := req.Get("format").String()
	overrides := req.Get("yaml").String()
	if src != "" {
		level, err := zapcore.ParseLevel(req.Get("logLevel").String())
		if err != nil {
			result["error"] = err.Error()
			return result
		}
		encoder := zapcore.NewConsoleEncoder(zapcore.EncoderConfig{
			TimeKey:     "time",
			LevelKey:    "level",
			MessageKey:  "message",
			EncodeTime:  zapcore.ISO8601TimeEncoder,
			EncodeLevel: zapcore.CapitalLevelEncoder,
		})
		core := zapcore.NewCore(encoder, zapcore.Lock(zapcore.AddSync(&entries)), level)
		if path := req.Get("reportPath").String(); path != "" {
			reporter := config.ReporterConfig{DestinationTemplate: path}
			report, err = reporter.Prepare()
			if err != nil {
				result["reportError"] = fmt.Sprintf("Unable to create the debug report: %v", err)
			} else {
				core = zapcore.NewTee(core, zapcore.NewCore(encoder, zapcore.Lock(zapcore.AddSync(&debugEntries)), zap.DebugLevel))
				if strings.TrimSpace(overrides) != "" {
					report.StoreData("config/overrides.yaml", []byte(overrides))
				}
			}
		}
		log = zap.New(core)
		log.Debug("Browser conversion requested", zap.String("version", misc.GetVersion()),
			zap.String("build", misc.GetGitHash()), zap.String("runtime", runtime.Version()),
			zap.String("source", src), zap.String("format", formatName))
	}

	files := req.Get("assetPaths")
	cfg, effective, notices, err := config.LoadBrowserConfiguration(
		[]byte(req.Get("defaults").String()), []byte(overrides),
		func(filename string) (string, error) {
			path := files.Call("get", filename)
			if path.IsUndefined() {
				return "", fmt.Errorf("select the file referenced by the configuration: %q", filename)
			}
			return path.String(), nil
		},
	)
	if len(notices) > 0 {
		result["notices"] = strings.Join(notices, "\n")
		log.Warn("Configuration adjusted for browser conversion", zap.Strings("notices", notices))
	}
	if err != nil {
		result["error"] = err.Error()
		return result
	}
	result["yaml"] = string(effective)
	if src == "" {
		return result
	}
	report.StoreData("config/effective.yaml", effective)
	format, err := common.ParseOutputFmt(formatName)
	if err != nil {
		result["error"] = err.Error()
		return result
	}

	ctx := state.ContextWithEnv(context.Background())
	env := state.EnvFromContext(ctx)
	env.Cfg, env.Log, env.Rpt = cfg, log, report
	if err := convert.RunBrowser(ctx, src, req.Get("destination").String(), format, log); err != nil {
		result["error"] = err.Error()
	}
	return result
}
