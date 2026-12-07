package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/mcp"
	"github.com/fastschema/qjs"
	"go.laravel.com/web"
)

/* Code mode (opt-in, Config.API.CodeMode): the cms_run MCP tool runs a
JavaScript snippet in QuickJS compiled to WebAssembly (wazero, no cgo), with
the cms tools as plain synchronous functions on a `cms` object. An agent that
builds ten pages writes one loop instead of thirty tool calls, and only what
the script returns goes back into its context. Each call is a fresh VM with a
memory and a time limit; the functions run the same handlers as the tools,
as the same token, so a read token still cannot write. */

// codeLimits bound one cms_run.
var codeLimits = struct {
	memory  int
	seconds int
	calls   int
	result  int
	logs    int
}{memory: 64 << 20, seconds: 20, calls: 500, result: 64 << 10, logs: 16 << 10}

// jsName is a tool's function name in code mode: cms_list_pages → listPages.
func jsName(tool string) string {
	parts := strings.Split(strings.TrimPrefix(tool, "cms_"), "_")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
	}

	return strings.Join(parts, "")
}

// codeTypes is the TypeScript the agent writes against.
func codeTypes() string {
	var b strings.Builder
	b.WriteString("declare const cms: {\n")
	for _, t := range cmsTools() {
		fmt.Fprintf(&b, "  /** %s */\n  %s(args%s: Record<string, any>): any;\n", t.description, jsName(t.name), map[bool]string{true: "", false: "?"}[t.page || len(t.required) > 0])
	}
	b.WriteString("};\ndeclare const console: { log(...v: any[]): void };\n")

	return b.String()
}

func (c *CMS) codeTool() mcp.Tool {
	return mcp.Tool{
		Name: "cms_run",
		Description: "Run JavaScript (ES2023, synchronous) against the cms, for work that takes many calls: loops, bulk edits, reading many pages. " +
			"The cms tools are functions on `cms` taking the tool's arguments; a refusal throws an Error whose message holds the answer. " +
			"`return` a value to get it back; console.log lines come back too. Fresh sandbox each run, no network or files, " +
			"and no transaction: each call is saved as it returns, so when the script stops on an error the earlier calls stay done " +
			"(the error names how many ran; read the pages before retrying). " +
			fmt.Sprintf("%s and %d calls at most.\n\n", c.codeTimeout(), codeLimits.calls) + codeTypes(),
		InputSchema: map[string]any{"type": "object", "required": []string{"code"}, "properties": map[string]any{
			"code": toolStr("The body of a function: statements, ending with `return …`."),
		}},
		Call: c.runCode,
	}
}

// codeTimeout is how long one cms_run may take.
func (c *CMS) codeTimeout() time.Duration {
	if c.cfg.API.CodeTimeout > 0 {
		return c.cfg.API.CodeTimeout
	}

	return time.Duration(codeLimits.seconds) * time.Second
}

// runCode is cms_run: code in a fresh VM, every cms call through runTool.
func (c *CMS) runCode(r *web.Request, args map[string]any) (any, error) {
	code, _ := args["code"].(string)
	if strings.TrimSpace(code) == "" {
		return nil, toolMessage("code is empty.")
	}
	tools := map[string]mcpTool{}
	for _, t := range cmsTools() {
		tools[jsName(t.name)] = t
	}
	// qjs's MaxExecutionTime does not stop a loop; a closed context does.
	// qjs keeps the first runtime's wazero config for the whole process, so
	// every runtime here is made with CloseOnContextDone.
	limit := c.codeTimeout()
	deadline, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	rt, err := qjs.New(qjs.Option{MemoryLimit: codeLimits.memory, Context: deadline, CloseOnContextDone: true})
	if err != nil {
		return nil, err
	}
	defer func() {
		// A closed module panics out of the call; Close may too.
		defer func() { _ = recover() }()
		rt.Close()
	}()
	ctx := rt.Context()
	var logs []string
	logBytes, calls := 0, 0
	ctx.SetFunc("__call", func(this *qjs.This) (*qjs.Value, error) {
		in := this.Args()
		name, raw := in[0].String(), in[1].String()
		reply := func(v any) (*qjs.Value, error) {
			out, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}

			return this.Context().NewString(string(out)), nil
		}
		t, ok := tools[name]
		if calls++; calls > codeLimits.calls {
			return reply(map[string]any{"error": fmt.Sprintf("More than %d cms calls in one run.", codeLimits.calls)})
		}
		if !ok {
			return reply(map[string]any{"error": "cms." + name + " is not a function."})
		}
		var callArgs map[string]any
		if err := json.Unmarshal([]byte(raw), &callArgs); err != nil {
			return reply(map[string]any{"error": "Arguments must be an object."})
		}
		value, err := c.runTool(r.WithContext(deadline), t, callArgs)
		if err != nil {
			return reply(codeFailure(deadline, t.name, err))
		}

		return reply(map[string]any{"value": value})
	})
	ctx.SetFunc("__log", func(this *qjs.This) (*qjs.Value, error) {
		line := this.Args()[0].String()
		if logBytes += len(line); logBytes > codeLimits.logs {
			if logBytes-len(line) <= codeLimits.logs {
				logs = append(logs, fmt.Sprintf("[logs cut at %d bytes]", codeLimits.logs))
			}

			return this.Context().NewUndefined(), nil
		}
		logs = append(logs, line)

		return this.Context().NewUndefined(), nil
	})
	started := time.Now()
	result, err := evalCode(ctx, codePrelude(tools)+"JSON.stringify((() => {\n"+code+"\n})() ?? null)")
	if deadline.Err() != nil {
		err = fmt.Errorf("the run took more than %s and was stopped", limit)
	}
	if err != nil {
		return nil, codeError(err, logs, calls)
	}
	defer result.Free()
	var value any
	if out := result.String(); len(out) > codeLimits.result {
		value = map[string]any{"truncated": true, "bytes": len(out), "head": out[:codeLimits.result]}
	} else if err := json.Unmarshal([]byte(out), &value); err != nil {
		value = out
	}

	return map[string]any{"result": value, "logs": logs, "calls": calls, "ms": time.Since(started).Milliseconds()}, nil
}

// codeError fails the tool (isError) with the script's error; the logs and
// the count of cms calls made before it ride in the message, since a
// failed MCP result carries only text.
func codeError(err error, logs []string, calls int) error {
	raw, _ := json.Marshal(logs)

	return toolMessage(fmt.Sprintf("%s\nlogs: %s\ncalls made before it: %d", err, raw, calls))
}

// evalCode evaluates src; a module closed by the deadline panics, which is
// an error here.
func evalCode(ctx *qjs.Context, src string) (result *qjs.Value, err error) {
	defer func() {
		if p := recover(); p != nil {
			result, err = nil, fmt.Errorf("the run was stopped: %v", p)
		}
	}()

	return ctx.Eval("run.js", qjs.Code(src))
}

// codeFailure is a tool error as the script sees it.
func codeFailure(ctx context.Context, tool string, err error) map[string]any {
	var httpErr *admin.HTTPError
	if errors.As(err, &httpErr) {
		return map[string]any{"error": httpErr.Message, "errors": httpErr.Body["errors"]}
	}
	var msg toolMessage
	if errors.As(err, &msg) {
		return map[string]any{"error": string(msg)}
	}

	slog.ErrorContext(ctx, "cms.code_call_failed", "tool", tool, "error", err)

	return map[string]any{"error": "Server error; see the application log."}
}

func codePrelude(tools map[string]mcpTool) string {
	var b strings.Builder
	b.WriteString(`const __c = (n, a) => { const r = JSON.parse(__call(n, JSON.stringify(a ?? {})));
  if (r.error !== undefined) { const e = new Error(r.errors ? r.error + " " + JSON.stringify(r.errors) : r.error); e.errors = r.errors; throw e; }
  return r.value; };
const console = { log: (...v) => __log(v.map(x => typeof x === "string" ? x : JSON.stringify(x)).join(" ")) };
const cms = new Proxy({`)
	names := slices.Sorted(maps.Keys(tools))
	for _, name := range names {
		fmt.Fprintf(&b, "%s: a => __c(%q, a), ", name, name)
	}
	known, _ := json.Marshal(strings.Join(names, ", "))
	// An unknown name throws with the list (and the camelCase form of a
	// tool's own name, cms.cms_list_pages → cms.listPages) instead of
	// QuickJS's bare "not a function".
	fmt.Fprintf(&b, `}, { get(t, k) {
  if (typeof k !== "string" || k in t) return t[k];
  const camel = k.replace(/^cms_/, "").replace(/_([a-z])/g, (_, c) => c.toUpperCase());
  const hint = camel !== k && camel in t ? " Did you mean cms." + camel + "?" : "";
  return () => { throw new Error("cms." + k + " is not a function." + hint + " The functions are: " + %s + "."); };
} });
`, known)

	return b.String()
}
