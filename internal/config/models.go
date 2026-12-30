package config

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const builtinModel = "default"

func validModelName(name string) bool {
	if name == "" || strings.Contains(name, ".") || strings.ContainsAny(name, " \t\n:/") {
		return false
	}
	return true
}

func (c *Config) editMain(fn func(*Model)) {
	if c.Models == nil {
		c.Models = map[string]Model{}
	}
	name := strings.TrimSpace(c.Roles.Main)
	if name == "" {
		name = builtinModel
		c.Roles.Main = name
	}
	m := c.Models[name]
	if m.Endpoint == "" && name == builtinModel {
		m.Endpoint = "http://localhost:8000/v1"
	}
	fn(&m)
	c.Models[name] = m
}

func (c *Config) editFast(fn func(*Model)) {
	if c.Models == nil {
		c.Models = map[string]Model{}
	}
	name := strings.TrimSpace(c.Roles.Fast)
	if name == "" {
		name = "fast"
	}
	m := c.Models[name]
	fn(&m)
	c.Models[name] = m
}

func applyModelMap(c *Config, n *yaml.Node, full string, mentioned map[string]bool) error {
	if n == nil || isNull(n) {
		return nil
	}
	if n.Kind == yaml.AliasNode {
		return applyModelMap(c, n.Alias, full, mentioned)
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("config: %s must be a mapping (line %d)", full, n.Line)
	}
	if c != nil && c.Models == nil {
		c.Models = map[string]Model{}
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		kn := n.Content[i]
		vn := n.Content[i+1]
		name := kn.Value
		if !validModelName(name) {
			return fmt.Errorf("config: %s.%s is not a valid model name (line %d)", full, name, kn.Line)
		}
		if mentioned != nil {
			mentioned[name] = true
		}
		var m Model
		if c != nil {
			m = c.Models[name]
		}
		if err := applyModelFields(&m, vn, full+"."+name); err != nil {
			return err
		}
		if c != nil {
			c.Models[name] = m
		}
	}
	return nil
}

func applyModelFields(m *Model, n *yaml.Node, full string) error {
	if n == nil || isNull(n) {
		return nil
	}
	if n.Kind == yaml.AliasNode {
		return applyModelFields(m, n.Alias, full)
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("config: %s must be a mapping (line %d)", full, n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		kn := n.Content[i]
		vn := n.Content[i+1]
		switch kn.Value {
		case "endpoint":
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.endpoint must be a string (line %d)", full, vn.Line)
			}
			m.Endpoint = vn.Value
		case "model":
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.model must be a string (line %d)", full, vn.Line)
			}
			m.Model = vn.Value
		case "api_key_env":
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.api_key_env must be a string (line %d)", full, vn.Line)
			}
			m.APIKeyEnv = vn.Value
		case "max_tokens_field":
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.max_tokens_field must be a string (line %d)", full, vn.Line)
			}
			m.MaxTokensField = vn.Value
		case "send_temperature":
			b, err := parseBool(vn, full+".send_temperature")
			if err != nil {
				return err
			}
			m.SendTemperature = &b
		case "price_in", "price_out", "price_cached", "day_limit":
			if kn.Value == "price_cached" && isNull(vn) {
				continue
			}
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.%s must be a number (line %d)", full, kn.Value, vn.Line)
			}
			v, err := strconv.ParseFloat(vn.Value, 64)
			if err != nil || !ValidPrice(v) {
				return fmt.Errorf("config: %s.%s must be a number >= 0 (line %d)", full, kn.Value, vn.Line)
			}
			switch kn.Value {
			case "price_in":
				m.PriceIn = v
			case "price_out":
				m.PriceOut = v
			case "day_limit":
				m.DayLimit = v
			default:
				m.PriceCached = &v
			}
		case "thinking_kwargs":
			b, err := parseBool(vn, full+".thinking_kwargs")
			if err != nil {
				return err
			}
			m.ThinkingKwargs = b
		case "context":
			v, err := parseInt(vn, full+".context")
			if err != nil {
				return err
			}
			if v < 0 {
				return fmt.Errorf("config: %s.context must be >= 0, got %d", full, v)
			}
			m.Context = v
		case "notes":
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.notes must be a string (line %d)", full, vn.Line)
			}
			m.Notes = vn.Value
		case "max_concurrent":
			v, err := parseInt(vn, full+".max_concurrent")
			if err != nil {
				return err
			}
			if v < 0 {
				return fmt.Errorf("config: %s.max_concurrent must be >= 0, got %d", full, v)
			}
			m.MaxConcurrent = v
		case "tool_choice_mode":
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.tool_choice_mode must be a string (line %d)", full, vn.Line)
			}
			m.ToolChoiceMode = vn.Value
		case "thinking_mode":
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.thinking_mode must be a string (line %d)", full, vn.Line)
			}
			m.ThinkingMode = vn.Value
		case "reasoning_effort":
			if vn.Kind != yaml.ScalarNode {
				return fmt.Errorf("config: %s.reasoning_effort must be a string (line %d)", full, vn.Line)
			}
			m.ReasoningEffort = vn.Value
		case "vision":
			if isNull(vn) {
				continue
			}
			b, err := parseBool(vn, full+".vision")
			if err != nil {
				return err
			}
			m.Vision = &b
		default:
			return fmt.Errorf("unknown key %q at line %d", full+"."+kn.Value, kn.Line)
		}
	}
	return nil
}

func validateModels(c Config) error {
	if len(c.Models) == 0 {
		return fmt.Errorf("config: models: at least one model is required")
	}
	names := c.ModelNames()
	main := strings.TrimSpace(c.Roles.Main)
	if main == "" {
		return fmt.Errorf("config: roles.main is empty; valid names: %s", strings.Join(names, ", "))
	}
	m, ok := c.Models[main]
	if !ok {
		return fmt.Errorf("config: roles.main %q is not a configured model; valid names: %s", main, strings.Join(names, ", "))
	}
	if err := requireURL("models."+main+".endpoint", m.Endpoint); err != nil {
		return err
	}
	if m.Context < 0 {
		return fmt.Errorf("config: models.%s.context must be >= 0, got %d", main, m.Context)
	}
	if fast := strings.TrimSpace(c.Roles.Fast); fast != "" {
		fm, ok := c.Models[fast]
		if !ok {
			return fmt.Errorf("config: roles.fast %q is not a configured model; valid names: %s", fast, strings.Join(names, ", "))
		}
		if err := requireURL("models."+fast+".endpoint", fm.Endpoint); err != nil {
			return err
		}
	}
	if err := optionalURL("roles.embed", c.Roles.Embed); err != nil {
		return err
	}
	if strings.TrimSpace(c.Roles.Embed) != "" && URLResolvesRemote(c.Roles.Embed) {
		return fmt.Errorf("config: roles.embed must be a loopback or private endpoint; a remote embedding service is not supported")
	}
	if err := optionalURL("roles.rerank", c.Roles.Rerank); err != nil {
		return err
	}
	for name, m := range c.Models {
		switch strings.ToLower(strings.TrimSpace(m.ToolChoiceMode)) {
		case "", "named", "required", "auto":
		default:
			return fmt.Errorf("config: models.%s.tool_choice_mode must be named, required or auto, got %q", name, m.ToolChoiceMode)
		}
		switch strings.ToLower(strings.TrimSpace(m.ThinkingMode)) {
		case "", "enabled", "disabled":
		default:
			return fmt.Errorf("config: models.%s.thinking_mode must be enabled or disabled, got %q", name, m.ThinkingMode)
		}
		switch strings.ToLower(strings.TrimSpace(m.ReasoningEffort)) {
		case "", "default", "none", "minimal", "low", "medium", "high":
		default:
			return fmt.Errorf("config: models.%s.reasoning_effort must be default, none, minimal, low, medium or high, got %q", name, m.ReasoningEffort)
		}
		switch m.TokensField() {
		case "max_tokens", "max_completion_tokens":
		default:
			return fmt.Errorf("config: models.%s.max_tokens_field must be max_tokens or max_completion_tokens", name)
		}
		if !ValidPrice(m.PriceIn) || !ValidPrice(m.PriceOut) || m.PriceCached != nil && !ValidPrice(*m.PriceCached) {
			return fmt.Errorf("config: models.%s prices must be >= 0", name)
		}
		if problem := m.DayLimitProblem(); problem != "" {
			return fmt.Errorf("config: models.%s.%s", name, problem)
		}
	}
	return nil
}

// DayLimitProblem says why the day_limit of a model cannot work, or "".
func (m Model) DayLimitProblem() string {
	switch {
	case !ValidPrice(m.DayLimit):
		return "day_limit must be a number >= 0"
	case m.DayLimit > 0 && !m.Remote():
		return "day_limit is only for a remote model: one on this machine costs nothing"
	case m.DayLimit > 0 && m.PriceIn <= 0 && m.PriceOut <= 0:
		return "day_limit needs the prices of the model: set price_in and price_out"
	}
	return ""
}

// ModelFor finds the entry of a recorded call. id is the model id the server was
// asked for, endpoint the recorded address or "". When several entries have the
// id, the endpoint decides, then the roles, then the name. An entry without an
// id uses what its server offers, so only the endpoint can tell that it served.
func (c Config) ModelFor(id, endpoint string) (Model, bool) {
	address := func(raw string) string { return strings.TrimRight(strings.TrimSpace(raw), "/") }
	var first Model
	found := false
	for _, name := range append([]string{c.Roles.Main, c.Roles.Fast}, c.ModelNames()...) {
		m, ok := c.Models[strings.TrimSpace(name)]
		if !ok {
			continue
		}
		served := endpoint != "" && address(m.Endpoint) == address(endpoint)
		if served && (m.Model == id || m.Model == "") {
			return m, true
		}
		if m.Model == id && !found {
			first, found = m, true
		}
	}
	return first, found
}

func optionalURL(name, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	return requireURL(name, raw)
}

// ValidPrice refuses a negative price, and NaN and infinity, which are no
// price and have no JSON form.
func ValidPrice(v float64) bool { return v >= 0 && !math.IsInf(v, 1) }

func formatPrice(v float64) string {
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func pruneBuiltinModel(c *Config, mentioned map[string]bool, saw bool) {
	if c == nil || !saw || mentioned["default"] {
		return
	}
	if c.Roles.Main == builtinModel || c.Roles.Fast == builtinModel {
		return
	}
	m, ok := c.Models[builtinModel]
	if !ok {
		return
	}
	if m.Endpoint == "http://localhost:8000/v1" && m.Model == "" && !m.ThinkingKwargs && m.Context == 0 && m.Notes == "" {
		delete(c.Models, builtinModel)
	}
}

func applyModelEnv(c *Config, src map[string]string) error {
	if v, ok := os.LookupEnv("KONSOLAI_ENDPOINT"); ok && strings.TrimSpace(v) != "" {
		if err := requireURL("KONSOLAI_ENDPOINT", v); err != nil {
			return err
		}
		c.editMain(func(m *Model) { m.Endpoint = v })
		noteModelEnv(src, "models."+c.Roles.Main+".endpoint")
	}
	if v, ok := os.LookupEnv("KONSOLAI_MODEL"); ok && v != "" {
		c.editMain(func(m *Model) { m.Model = v })
		noteModelEnv(src, "models."+c.Roles.Main+".model")
	}
	if v, ok := os.LookupEnv("KONSOLAI_FAST_ENDPOINT"); ok && strings.TrimSpace(v) != "" {
		if err := requireURL("KONSOLAI_FAST_ENDPOINT", v); err != nil {
			return err
		}
		c.editFast(func(m *Model) { m.Endpoint = v })
	}
	if v, ok := os.LookupEnv("KONSOLAI_FAST_MODEL"); ok && v != "" {
		c.editFast(func(m *Model) { m.Model = v })
	}
	if v, ok := os.LookupEnv("KONSOLAI_EMBED_ENDPOINT"); ok && strings.TrimSpace(v) != "" {
		if err := optionalURL("KONSOLAI_EMBED_ENDPOINT", v); err != nil {
			return err
		}
		c.Roles.Embed = v
		if src != nil {
			src["roles.embed"] = "env"
		}
	}
	if v, ok := os.LookupEnv("KONSOLAI_RERANK_ENDPOINT"); ok && strings.TrimSpace(v) != "" {
		if err := optionalURL("KONSOLAI_RERANK_ENDPOINT", v); err != nil {
			return err
		}
		c.Roles.Rerank = v
		if src != nil {
			src["roles.rerank"] = "env"
		}
	}
	return nil
}

func noteModelEnv(src map[string]string, path string) {
	if src != nil {
		src[path] = "env"
	}
}

// migrateLegacyShape rewrites llm/fast/rag endpoint keys into models and roles.
func migrateLegacyShape(n *yaml.Node) {
	if n == nil || n.Kind != yaml.MappingNode {
		return
	}
	migrateLLM(n)
	migrateFast(n)
	migrateRAG(n)
	migrateBuildThinking(n)
}

func migrateLLM(n *yaml.Node) {
	llm := mapValue(n, "llm")
	if llm == nil || llm.Kind != yaml.MappingNode {
		return
	}
	ep := scalarOf(mapValue(llm, "endpoint"))
	model := scalarOf(mapValue(llm, "model"))
	think := mapValue(llm, "thinking_kwargs")
	if ep == "" && model == "" && think == nil {
		return
	}
	models := ensureMap(n, "models")
	def := ensureMap(models, builtinModel)
	if ep != "" && scalarOf(mapValue(def, "endpoint")) == "" {
		setScalar(def, "endpoint", ep)
	}
	if model != "" && mapValue(def, "model") == nil {
		setScalar(def, "model", model)
	}
	if think != nil && mapValue(def, "thinking_kwargs") == nil {
		setScalar(def, "thinking_kwargs", think.Value)
	}
	deleteKey(llm, "endpoint")
	deleteKey(llm, "model")
	deleteKey(llm, "thinking_kwargs")
	roles := ensureMap(n, "roles")
	if mapValue(roles, "main") == nil {
		setScalar(roles, "main", builtinModel)
	}
}

func migrateFast(n *yaml.Node) {
	fast := mapValue(n, "fast")
	if fast == nil || fast.Kind != yaml.MappingNode {
		return
	}
	ep := scalarOf(mapValue(fast, "endpoint"))
	model := scalarOf(mapValue(fast, "model"))
	think := mapValue(fast, "thinking_kwargs")
	en := mapValue(fast, "enabled")
	if ep == "" && model == "" && think == nil && en == nil {
		return
	}
	enabled := true
	if en != nil && strings.EqualFold(strings.TrimSpace(en.Value), "false") {
		enabled = false
	}
	if enabled && ep != "" {
		models := ensureMap(n, "models")
		fm := ensureMap(models, "fast")
		if scalarOf(mapValue(fm, "endpoint")) == "" {
			setScalar(fm, "endpoint", ep)
		}
		if model != "" && mapValue(fm, "model") == nil {
			setScalar(fm, "model", model)
		}
		if think != nil && mapValue(fm, "thinking_kwargs") == nil {
			setScalar(fm, "thinking_kwargs", think.Value)
		}
		roles := ensureMap(n, "roles")
		if mapValue(roles, "fast") == nil {
			setScalar(roles, "fast", "fast")
		}
	}
	deleteKey(fast, "endpoint")
	deleteKey(fast, "model")
	deleteKey(fast, "thinking_kwargs")
	deleteKey(fast, "enabled")
}

func migrateRAG(n *yaml.Node) {
	rag := mapValue(n, "rag")
	if rag == nil || rag.Kind != yaml.MappingNode {
		return
	}
	if ep := scalarOf(mapValue(rag, "embed_endpoint")); ep != "" {
		roles := ensureMap(n, "roles")
		if mapValue(roles, "embed") == nil {
			setScalar(roles, "embed", ep)
		}
		deleteKey(rag, "embed_endpoint")
	}
	if ep := scalarOf(mapValue(rag, "rerank_endpoint")); ep != "" {
		roles := ensureMap(n, "roles")
		if mapValue(roles, "rerank") == nil {
			setScalar(roles, "rerank", ep)
		}
		deleteKey(rag, "rerank_endpoint")
	}
}

func migrateBuildThinking(n *yaml.Node) {
	agent := mapValue(n, "agent")
	if agent == nil || agent.Kind != yaml.MappingNode {
		return
	}
	bt := mapValue(agent, "build_thinking")
	if bt == nil || bt.Kind != yaml.ScalarNode {
		return
	}
	if mapValue(agent, "think_act") == nil {
		setScalar(agent, "think_act", bt.Value)
	}
}

func writeModels(b *strings.Builder, c Config, indent int, mask bool) {
	pad := strings.Repeat("  ", indent)
	fmt.Fprintf(b, "%smodels:\n", pad)
	names := c.ModelNames()
	if len(names) == 0 {
		names = []string{builtinModel}
	}
	sort.Strings(names)
	for _, name := range names {
		m := c.Models[name]
		if c.Models == nil && name == builtinModel {
			m = Model{Endpoint: "http://localhost:8000/v1"}
		}
		endpoint := m.Endpoint
		if mask {
			endpoint = maskEndpoint(endpoint)
		}
		fmt.Fprintf(b, "%s  %s:\n", pad, name)
		fmt.Fprintf(b, "%s    endpoint: %s   # OpenAI-compatible API base\n", pad, yamlScalar(endpoint))
		fmt.Fprintf(b, "%s    model: %s   # empty uses the server default\n", pad, yamlScalar(m.Model))
		fmt.Fprintf(b, "%s    api_key_env: %s   # environment variable holding the bearer key\n", pad, yamlScalar(m.APIKeyEnv))
		fmt.Fprintf(b, "%s    max_tokens_field: %s   # max_tokens or max_completion_tokens\n", pad, yamlScalar(m.MaxTokensField))
		fmt.Fprintf(b, "%s    send_temperature: %s   # some providers reject temperature\n", pad, strconv.FormatBool(m.SendsTemperature()))
		fmt.Fprintf(b, "%s    price_in: %s   # USD per million input tokens\n", pad, formatPrice(m.PriceIn))
		fmt.Fprintf(b, "%s    price_out: %s   # USD per million output tokens\n", pad, formatPrice(m.PriceOut))
		if m.PriceCached != nil {
			fmt.Fprintf(b, "%s    price_cached: %s   # USD per million cached input tokens\n", pad, formatPrice(*m.PriceCached))
		} else if !mask {
			// Only a written file lists the key while it is not set.
			fmt.Fprintf(b, "%s    price_cached: null   # USD per million cached input tokens; null: they cost price_in\n", pad)
		}
		fmt.Fprintf(b, "%s    thinking_kwargs: %s   # send chat_template_kwargs.enable_thinking\n", pad, strconv.FormatBool(m.ThinkingKwargs))
		fmt.Fprintf(b, "%s    tool_choice_mode: %s   # named, required or auto when a tool is forced\n", pad, yamlScalar(m.ToolChoiceMode))
		fmt.Fprintf(b, "%s    thinking_mode: %s   # enabled or disabled (DeepSeek thinking toggle)\n", pad, yamlScalar(m.ThinkingMode))
		fmt.Fprintf(b, "%s    reasoning_effort: %s   # default, none, minimal, low, medium or high\n", pad, yamlScalar(m.ReasoningEffort))
		if m.Vision != nil {
			fmt.Fprintf(b, "%s    vision: %s   # the model can read pictures\n", pad, strconv.FormatBool(*m.Vision))
		} else if !mask {
			fmt.Fprintf(b, "%s    vision: null   # true when the model can read pictures; null: only deepseek-flash can\n", pad)
		}
		fmt.Fprintf(b, "%s    context: %d   # 0 uses the server context window\n", pad, m.Context)
		fmt.Fprintf(b, "%s    notes: %s   # optional note\n", pad, yamlScalar(m.Notes))
		if m.DayLimit > 0 {
			fmt.Fprintf(b, "%s    day_limit: %s   # the most USD this model may cost in a day\n", pad, formatPrice(m.DayLimit))
		}
		if m.MaxConcurrent > 0 {
			// Written only when set, so a config that never added a model with
			// /set model add renders exactly as before.
			fmt.Fprintf(b, "%s    max_concurrent: %d   # concurrent requests while agents are enabled\n", pad, m.MaxConcurrent)
		}
	}
}

// maskEndpoint hides the password of a URL that carries one, without re-encoding
// the rest of the line.
func maskEndpoint(raw string) string {
	if !urlHasPassword(raw) {
		return raw
	}
	s := strings.TrimSpace(raw)
	scheme := strings.Index(s, "://")
	at := strings.LastIndex(s, "@")
	if scheme < 0 || at < scheme {
		return "***"
	}
	userinfo := s[scheme+3 : at]
	if colon := strings.IndexByte(userinfo, ':'); colon >= 0 {
		userinfo = userinfo[:colon]
	}
	return s[:scheme+3] + userinfo + ":***" + s[at:]
}

func urlHasPassword(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.User == nil {
			return false
		}
		_, ok := u.User.Password()
		return ok
	}
	for _, field := range strings.Fields(raw) {
		k, v, ok := strings.Cut(field, "=")
		if ok && strings.EqualFold(k, "password") && v != "" {
			return true
		}
	}
	return false
}

func writeModelDiff(b *strings.Builder, base, fileCfg, full Config) {
	names := map[string]struct{}{}
	for _, n := range base.ModelNames() {
		names[n] = struct{}{}
	}
	for _, n := range full.ModelNames() {
		names[n] = struct{}{}
	}
	ordered := make([]string, 0, len(names))
	for n := range names {
		ordered = append(ordered, n)
	}
	sort.Strings(ordered)
	fields := []struct {
		name string
		get  func(Model) string
	}{
		{"endpoint", func(m Model) string { return m.Endpoint }},
		{"model", func(m Model) string { return m.Model }},
		{"thinking_kwargs", func(m Model) string { return strconv.FormatBool(m.ThinkingKwargs) }},
		{"tool_choice_mode", func(m Model) string { return m.ToolChoiceMode }},
		{"thinking_mode", func(m Model) string { return m.ThinkingMode }},
		{"reasoning_effort", func(m Model) string { return m.ReasoningEffort }},
		{"context", func(m Model) string { return strconv.Itoa(m.Context) }},
		{"notes", func(m Model) string { return m.Notes }},
		{"max_concurrent", func(m Model) string { return strconv.Itoa(m.MaxConcurrent) }},
	}
	for _, name := range ordered {
		for _, f := range fields {
			dv := f.get(base.Models[name])
			fv := f.get(fileCfg.Models[name])
			ev := f.get(full.Models[name])
			if ev == dv {
				continue
			}
			source := "file"
			if ev != fv {
				source = "env"
			}
			fmt.Fprintf(b, "models.%s.%s  %s -> %s  (%s)\n", name, f.name, yamlScalar(dv), yamlScalar(ev), source)
		}
	}
}
