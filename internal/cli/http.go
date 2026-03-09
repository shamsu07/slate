package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/shxms/slate/internal/action"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	httpMethod        string
	httpHeaders       []string
	httpBody          string
	httpBodyFromStdin bool
	httpTimeoutMS     int
	httpJSON          bool
)

var httpCmd = &cobra.Command{
	Use:   "http <url>",
	Short: "Make one outbound HTTP request through Slate",
	Long: strings.TrimSpace(`
Make one outbound HTTP request through Slate without requiring the daemon.

Outbound HTTP is disabled by default. Set allow_http_actions=true in config.json
to enable direct CLI and API HTTP requests.

If request data is provided and --method is not set explicitly, Slate defaults
the request method to POST. Otherwise the default method is GET.
`),
	Example: strings.Join([]string{
		`  slate http https://example.com --json`,
		`  slate http -X POST -H 'Content-Type: application/json' -d '{"ping":true}' https://api.example.com/v1/ping`,
		`  cat payload.json | slate http --stdin -H 'Content-Type: application/json' https://api.example.com/v1/items`,
	}, "\n"),
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if httpBodyFromStdin && httpBody != "" {
			return fmt.Errorf("use either --data or --stdin")
		}

		body, err := resolveHTTPBody(cmd)
		if err != nil {
			return err
		}

		headers, err := parseHTTPHeaders(httpHeaders)
		if err != nil {
			return err
		}

		method := strings.TrimSpace(httpMethod)
		if method == "" {
			method = http.MethodGet
		}
		if body != "" && !cmd.Flags().Changed("method") {
			method = http.MethodPost
		}

		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, workspace, err := openWorkspace(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		svc := action.New(cfg, workspace, engine)
		result, err := svc.HTTP(action.HTTPRequest{
			Method:    method,
			URL:       args[0],
			Headers:   headers,
			Body:      body,
			TimeoutMS: httpTimeoutMS,
		})
		if err != nil {
			return fmt.Errorf("requesting %s: %w", args[0], err)
		}
		if result.Error != "" {
			return fmt.Errorf("requesting %s: %s", args[0], result.Error)
		}

		if httpJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
		}
		return writeHTTPText(cmd, result)
	},
}

func init() {
	httpCmd.Flags().StringVarP(&httpMethod, "method", "X", http.MethodGet, "HTTP method")
	httpCmd.Flags().StringArrayVarP(&httpHeaders, "header", "H", nil, "request header in 'Key: Value' form; repeatable")
	httpCmd.Flags().StringVarP(&httpBody, "data", "d", "", "request body content")
	httpCmd.Flags().BoolVar(&httpBodyFromStdin, "stdin", false, "read request body from stdin explicitly (optional when stdin is piped)")
	httpCmd.Flags().IntVar(&httpTimeoutMS, "timeout-ms", 0, "request timeout in milliseconds (default: policy or 30s)")
	httpCmd.Flags().BoolVar(&httpJSON, "json", false, "print machine-readable JSON response metadata and body")
}

func resolveHTTPBody(cmd *cobra.Command) (string, error) {
	input := cmd.InOrStdin()
	switch {
	case httpBodyFromStdin:
		data, err := readCLIWriteInput(input)
		if err != nil {
			return "", err
		}
		return string(data), nil
	case httpBody != "":
		return httpBody, nil
	case shouldAutoReadStdin(input):
		data, ok, err := maybeReadCLIWriteInput(input)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", nil
		}
		return string(data), nil
	default:
		return "", nil
	}
}

func parseHTTPHeaders(values []string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}

	headers := make(map[string]string, len(values))
	for _, raw := range values {
		idx := strings.Index(raw, ":")
		if idx <= 0 {
			return nil, fmt.Errorf("invalid header %q; expected 'Key: Value'", raw)
		}
		key := strings.TrimSpace(raw[:idx])
		if key == "" {
			return nil, fmt.Errorf("invalid header %q; missing header name", raw)
		}
		headers[key] = strings.TrimSpace(raw[idx+1:])
	}
	return headers, nil
}

func writeHTTPText(cmd *cobra.Command, result action.HTTPResult) error {
	statusText := http.StatusText(result.StatusCode)
	if statusText != "" {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "status=%d status_text=%s method=%s url=%s truncated=%t\n",
			result.StatusCode, statusText, result.Method, result.URL, result.Truncated); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "status=%d method=%s url=%s truncated=%t\n",
			result.StatusCode, result.Method, result.URL, result.Truncated); err != nil {
			return err
		}
	}

	if result.Body == "" {
		return nil
	}
	if _, err := fmt.Fprintln(cmd.OutOrStdout()); err != nil {
		return err
	}
	_, err := fmt.Fprint(cmd.OutOrStdout(), result.Body)
	return err
}
