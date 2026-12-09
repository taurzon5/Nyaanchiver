package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/diagnostics"
	"github.com/taurzon5/Nyaanchiver/src/internal/logger"

	"github.com/urfave/cli/v3"
)

func logsCommand() *cli.Command {
	return &cli.Command{
		Name:  "logs",
		Usage: "View daemon logs",
		Flags: []cli.Flag{
			&cli.IntFlag{
				Name:    "lines",
				Aliases: []string{"n"},
				Usage:   "Number of lines to load",
				Value:   1000,
			},
			&cli.StringFlag{
				Name:    "level",
				Aliases: []string{"l"},
				Usage:   "Filter by level: all, debug, info, warn, error",
				Value:   "all",
			},
			&cli.StringFlag{
				Name:    "search",
				Aliases: []string{"q"},
				Usage:   "Filter lines containing text",
			},
			&cli.StringFlag{
				Name:  "file",
				Usage: "Read an older log file, a NAME from `logs files`, instead of daemon.log",
			},
		},
		Action: func(_ context.Context, c *cli.Command) error {
			return handleLogs(c.Int("lines"), c.String("level"), c.String("search"), c.String("file"))
		},
		Commands: []*cli.Command{
			{
				Name:  "files",
				Usage: "List the log files: daemon.log, then the older, rotated ones, newest first",
				Description: "Reads the data folder on this machine; with no data folder here it asks the daemon at\n" +
					"NYAANCHIVER_API_ENDPOINT. Read one with `logs --file NAME`.",
				Action: func(_ context.Context, _ *cli.Command) error {
					return handleLogFiles()
				},
			},
			{
				Name:  "export",
				Usage: "Write every log, redacted, into a zip to hand over when looking for a bug",
				Description: "Reads the data folder on this machine, the system service's when run as root\n" +
					"(install.sh --system, the LXC), with the daemon running or not; with no data folder here it\n" +
					"downloads the export from the daemon at NYAANCHIVER_API_ENDPOINT instead. The zip holds the bug\n" +
					"report, daemon.log with its rotated files, the crash files and, with titles kept, the\n" +
					"qBittorrent, browser and (as root) service journal logs. README.txt in it lists what is\n" +
					"in it and what is missing. Search daemon.log for a check_id, search_id or request_id to\n" +
					"follow one bug.",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "output", Aliases: []string{"o"}, Usage: "Write the zip to PATH (default: nyaanchiver-logs-<date>.zip here)"},
					&cli.BoolFlag{Name: "no-titles", Usage: "Hide anime titles (and leave the free-text logs out)"},
					&cli.StringFlag{Name: "since", Usage: "Only what was logged in the last DURATION: 24h, 90m, 7d (default: everything on disk)"},
				},
				Action: func(_ context.Context, c *cli.Command) error {
					return handleLogsExport(c.String("output"), !c.Bool("no-titles"), c.String("since"))
				},
			},
		},
	}
}

// handleLogsExport writes the log export (decisions/222): built from the local data folder when there
// is one, else downloaded from the daemon.
func handleLogsExport(output string, titles bool, since string) error {
	d, err := diagnostics.ParseSince(since)
	if err != nil {
		return err
	}
	if output == "" {
		output = diagnostics.ExportFileName(time.Now())
	}
	dir, dirErr := localDataDir()
	var data []byte
	if dirErr == nil && hasDaemonData(dir) {
		var buf bytes.Buffer
		opts := diagnostics.ExportOptions{Titles: titles, Since: d, Journal: true}
		if err := diagnostics.ExportLogs(dir, opts, &buf); err != nil {
			return fmt.Errorf("failed to export the logs: %w", err)
		}
		data = buf.Bytes()
	} else if data, err = getClient().ExportLogs(titles, since); err != nil {
		return err
	}
	if err := os.WriteFile(output, data, 0600); err != nil {
		return fmt.Errorf("failed to write %s: %w", output, err)
	}
	if outputJSON {
		outputJSONResponse(map[string]any{"path": output, "bytes": len(data)})
		return nil
	}
	fmt.Printf("Wrote the logs to %s (%d KiB)\n", output, (len(data)+1023)/1024)
	return nil
}

const (
	ansiReset  = "\033[0m"
	ansiRed    = "\033[31m"
	ansiYellow = "\033[33m"
	ansiCyan   = "\033[36m"
	ansiDim    = "\033[2m"
	ansiBold   = "\033[1m"
)

type parsedLogLine struct {
	level     string
	timestamp string
	message   string
	extras    string
	raw       string
}

func parseLog(line string) parsedLogLine {
	if len(line) > 0 && line[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &obj); err == nil {
			var level, timestamp, message string
			if v, ok := obj["level"]; ok {
				_ = json.Unmarshal(v, &level)
			}
			if v, ok := obj["time"]; ok {
				_ = json.Unmarshal(v, &timestamp)
			}
			if v, ok := obj["message"]; ok {
				_ = json.Unmarshal(v, &message)
			}
			if level == "" {
				level = "info"
			}
			var extParts []string
			for k, v := range obj {
				if k == "level" || k == "time" || k == "message" {
					continue
				}
				var s string
				if err := json.Unmarshal(v, &s); err != nil {
					s = string(v)
				}
				extParts = append(extParts, fmt.Sprintf(`"%s"="%s"`, k, s))
			}
			sort.Strings(extParts)
			return parsedLogLine{
				level:     level,
				timestamp: timestamp,
				message:   message,
				extras:    strings.Join(extParts, " "),
				raw:       line,
			}
		}
	}

	abbrs := map[string]string{"DBG": "debug", "INF": "info", "WRN": "warn", "ERR": "error", "FAT": "error"}
	for abbr, lvl := range abbrs {
		if strings.Contains(line, abbr) {
			return parsedLogLine{level: lvl, message: line, raw: line}
		}
	}

	lower := strings.ToLower(line)
	level := "info"
	if strings.Contains(lower, "error") || strings.Contains(lower, "err") {
		level = "error"
	} else if strings.Contains(lower, "warn") {
		level = "warn"
	} else if strings.Contains(lower, "debug") || strings.Contains(lower, "dbg") {
		level = "debug"
	}
	return parsedLogLine{level: level, message: line, raw: line}
}

func levelAbbr(level string) string {
	switch level {
	case "debug":
		return "DEBU"
	case "info":
		return "INFO"
	case "warn":
		return "WARN"
	case "error":
		return "ERRO"
	default:
		if len(level) >= 4 {
			return strings.ToUpper(level[:4])
		}
		return strings.ToUpper(level)
	}
}

func levelAnsi(level string) string {
	switch level {
	case "error":
		return ansiRed
	case "warn":
		return ansiYellow
	case "debug":
		return ansiDim
	default:
		return ansiCyan
	}
}

func useColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	stat, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (stat.Mode() & os.ModeCharDevice) != 0
}

// handleLogFiles lists the log files: from the local data folder when there is one, else from the
// daemon.
func handleLogFiles() error {
	var list []diagnostics.LogFile
	if dir, err := localDataDir(); err == nil && hasDaemonData(dir) {
		list = diagnostics.DaemonLogFiles(dir)
	} else if list, err = getClient().LogFiles(); err != nil {
		return err
	}
	if outputJSON {
		if list == nil {
			list = []diagnostics.LogFile{}
		}
		outputJSONResponse(list)
		return nil
	}
	if len(list) == 0 {
		fmt.Println("No log files.")
		return nil
	}
	for _, f := range list {
		note := ""
		if f.Current {
			note = "  (current)"
		}
		fmt.Printf("%-44s %8d KiB  ended %s%s\n", f.Name, (f.Size+1023)/1024, f.Ended.Local().Format("2006-01-02 15:04"), note)
	}
	return nil
}

// readLogLines is the last lines of daemon.log, or of the named log file, from the local data
// folder when there is one, else from the daemon; total counts the file's lines when known.
func readLogLines(lines int, name string) (allLines []string, total int, err error) {
	dir, dirErr := localDataDir()
	if dirErr != nil || !hasDaemonData(dir) {
		allLines, err = getClient().Logs(lines, name)
		return allLines, len(allLines), err
	}
	if name != "" {
		allLines, err = diagnostics.TailDaemonLogFile(dir, name, lines)
		if errors.Is(err, diagnostics.ErrUnknownLogFile) {
			return nil, 0, fmt.Errorf("no log file named %q in %s: `logs files` lists them", name, dir)
		}
		return allLines, len(allLines), err
	}
	logPath := filepath.Join(dir, "daemon.log")
	if _, err := os.Stat(logPath); os.IsNotExist(err) {
		return nil, 0, fmt.Errorf("log file not found: %s", logPath)
	}
	file, err := os.Open(logPath)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to open log file: %w", err)
	}
	defer file.Close()
	allLines, total, err = logger.TailLines(file, lines)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to read log file: %w", err)
	}
	return allLines, total, nil
}

func handleLogs(lines int, filterLevel, searchQuery, name string) error {
	allLines, total, err := readLogLines(lines, name)
	if err != nil {
		return err
	}

	searchLower := strings.ToLower(strings.TrimSpace(searchQuery))
	var filtered []parsedLogLine
	for _, line := range allLines {
		if line == "" {
			continue
		}
		p := parseLog(line)
		if filterLevel != "all" && filterLevel != "" && p.level != filterLevel {
			continue
		}
		if searchLower != "" && !strings.Contains(strings.ToLower(line), searchLower) {
			continue
		}
		filtered = append(filtered, p)
	}

	if outputJSON {
		rawLines := make([]string, len(filtered))
		for i, p := range filtered {
			rawLines[i] = p.raw
		}
		outputJSONResponse(map[string]interface{}{
			"lines": rawLines,
			"total": total,
			"shown": len(filtered),
		})
		return nil
	}

	color := useColor()
	for _, p := range filtered {
		var sb strings.Builder
		if color {
			sb.WriteString(levelAnsi(p.level))
			sb.WriteString(ansiBold)
		}
		sb.WriteString(levelAbbr(p.level))
		if color {
			sb.WriteString(ansiReset)
		}
		sb.WriteString(" ")
		if p.timestamp != "" {
			if color {
				sb.WriteString(ansiDim)
			}
			sb.WriteString(p.timestamp)
			if color {
				sb.WriteString(ansiReset)
			}
			sb.WriteString(" ")
		}
		sb.WriteString(p.message)
		if p.extras != "" {
			if color {
				sb.WriteString(ansiDim)
			}
			sb.WriteString(" ")
			sb.WriteString(p.extras)
			if color {
				sb.WriteString(ansiReset)
			}
		}
		fmt.Println(sb.String())
	}

	isFiltered := (filterLevel != "all" && filterLevel != "") || searchLower != ""
	suffix := ""
	if isFiltered {
		suffix = " (filtered)"
	}
	fmt.Fprintf(os.Stderr, "%d of %d lines%s\n", len(filtered), total, suffix)

	return nil
}
