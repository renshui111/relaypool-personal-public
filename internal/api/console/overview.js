// 概览只查询现有管理接口；刷新不会发送聊天、领奖或修改账号。
(function () {
  "use strict";
  const number = value => Number.isFinite(Number(value)) ? Math.max(0, Number(value)) : 0;
  const states = [
    { key: "ready", label: "可调度", color: "#10b981" },
    { key: "cooldown", label: "冷却中", color: "#f59e0b" },
    { key: "offline", label: "需要配置", color: "#f43f5e" },
    { key: "disabled", label: "已停用", color: "#64748b" },
  ];
  function accountState(a) {
    if (!a.enabled) return "disabled";
    if (!a.has_credential) return "offline";
    if (a.status === "cooldown") return "cooldown";
    if (a.ready === false || a.status === "not_ready") return "offline";
    return "ready";
  }
  function localLabel(start) {
    const date = new Date(start);
    return Number.isFinite(date.getTime())
      ? date.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false })
      : "—";
  }
  function checkinPeriod(value, cap = {}) {
    const n = Date.parse(value);
    if (!Number.isFinite(n)) return "";
    const offset = cap.timezone === "UTC+8" ? 8 * 3600000 : 0;
    return new Date(n + offset - (Number(cap.day_start_hour) || 0) * 3600000).toISOString().slice(0, 10);
  }
  function checkinCompleted(a, nowIso = new Date().toISOString()) {
    return ["success", "already"].includes(a.last_checkin_status) && checkinPeriod(a.last_checkin_at, a.checkin) === checkinPeriod(nowIso, a.checkin);
  }
  function formatQuotaSummary(resp) {
    if (!resp) return { state: "unknown", text: "未查询" };
    if (resp.supported === false) return { state: "off", text: "不支持查询" };
    if (resp.status === "ok" && resp.quota) {
      const q = resp.quota;
      if (q.unlimited) return { state: "ok", text: "无限额度" };
      if (Number.isFinite(Number(q.remaining)) && Number.isFinite(Number(q.total)) && Number(q.total) > 0) {
        const pct = Math.max(0, Math.min(100, Math.round(Number(q.remaining) / Number(q.total) * 100)));
        const unit = q.unit ? " " + q.unit : "";
        return { state: pct <= 15 ? "warn" : "ok", text: Number(q.remaining).toLocaleString() + " / " + Number(q.total).toLocaleString() + unit, pct };
      }
      if (Number.isFinite(Number(q.remaining))) {
        return { state: "ok", text: Number(q.remaining).toLocaleString() + (q.unit ? " " + q.unit : "") };
      }
      if (Number.isFinite(Number(q.remaining_pct))) {
        const pct = Math.round(Number(q.remaining_pct));
        return { state: pct <= 15 ? "warn" : "ok", text: pct + "% 剩余", pct };
      }
      if (q.note) return { state: "ok", text: String(q.note) };
      return { state: "ok", text: "正常" };
    }
    return { state: "warn", text: resp.message || "暂不可读" };
  }
  const providerNames = {
    workbuddy: "WorkBuddy", qoder: "Qoder", openai: "OpenAI", claude: "Claude",
    gemini: "Gemini", deepseek: "DeepSeek", codex: "Codex", codearts: "华为云码道",
    officeace: "果办 OfficeAce", "trae-intl": "Trae 国际", trae: "Trae 国内",
    "openai-compatible": "兼容 API", grok: "Grok", qwen: "通义千问", glm: "智谱 GLM",
    kimi: "Kimi", doubao: "豆包", hunyuan: "腾讯混元", mimo: "小米 MiMo",
    unattributed: "未分配渠道",
  };
  const routingNames = {
    "round-robin": "均匀轮询",
    "weighted-round-robin": "平滑加权轮询",
    "adaptive":"质量加权",
    "fill-first": "优先高权重",
  };
  const refreshPreference = "relaypool.overview.autoRefresh";
  function readRefreshPreference() {
    try { return window.localStorage.getItem(refreshPreference) !== "false"; } catch { return true; }
  }

  // 与后端 internal/modelid/taxonomy.go 保持同构的模型归一、等效别名字典与大小分类引擎。
  function canonicalModel(model) {
    let id = String(model || "").trim().toLowerCase().replace(/[_ ]+/g, "-");
    let m = id.match(/^(glm|gpt|gemini|deepseek-v|minimax-m|kimi-k|qwen)[-.]?([0-9]+)[.-]([0-9]{1,2})($|-.*|v$)/);
    if (m) {
      const pfx = (m[1] === "glm" || m[1] === "gpt" || m[1] === "gemini") ? m[1] + "-" : m[1];
      return pfx + m[2] + "." + m[3] + m[4];
    }
    m = id.match(/^claude-(sonnet|opus|haiku)-([0-9]+)[.-]([0-9]{1,2})($|-.*)/);
    if (m) return "claude-" + m[1] + "-" + m[2] + "." + m[3] + m[4];
    m = id.match(/^claude-([0-9]+)[.-]([0-9]{1,2})-(sonnet|opus|haiku)($|-.*)/);
    if (m) return "claude-" + m[3] + "-" + m[1] + "." + m[2] + m[4];
    return id;
  }

  const routingMeta = {
    auto: { sub: "自动路由", name: "Auto 智能选型" },
    default: { sub: "均衡默认档", name: "Default 默认档" },
    "balanced-model": { sub: "均衡默认档", name: "Balanced 均衡档" },
    "fast-model": { sub: "轻量与极速档", name: "Fast 极速档" },
    lite: { sub: "轻量与极速档", name: "Lite 轻量档" },
    speed: { sub: "轻量与极速档", name: "Speed 极速档" },
    "deep-model": { sub: "深度思考档", name: "Deep 深度推理档" },
    "space-bunny": { sub: "平台特色档", name: "Space Bunny" },
  };
  const hostingSuffixes = [
    "-volc", "-volcano", "-ark", "-maas", "-bailian", "-aliyun",
    "-huawei", "-codearts", "-officeace", "-siliconflow",
    "-bedrock", "-vertex", "-azure", "-groq", "-together", "-fireworks",
    "-openrouter", "-novita", "-deepinfra", "-nebius", "-cerebras", "-sambanova",
    "-latest", "-official", "-free", "-online", "-nitro",
  ];
  const cloudRegionPrefixes = ["us.", "eu.", "ap.", "global."];
  const cloudVendorPrefixes = ["anthropic.", "meta.", "mistral.", "deepseek.", "amazon.", "openai.", "google.", "cohere.", "ai21."];
  const colonTagSuffixes = ["-v1:0", "-v2:0", "-v3:0", ":free", ":thinking", ":latest", ":exacto", ":nitro", ":online", ":extended", ":floor", ":beta", ":0"];
  function validDateDigits(y, m, d) {
    const yy = Number(y), mm = Number(m), dd = Number(d);
    if (mm < 1 || mm > 12 || dd < 1 || dd > 31) return false;
    const dt = new Date(Date.UTC(yy, mm - 1, dd));
    return dt.getUTCFullYear() === yy && dt.getUTCMonth() === mm - 1 && dt.getUTCDate() === dd;
  }
  function stripPlatformWrappers(s) {
    s = String(s || "").trim().toLowerCase();
    for (const p of cloudRegionPrefixes) { if (s.startsWith(p) && s.length > p.length + 2) { s = s.slice(p.length); break; } }
    for (const p of cloudVendorPrefixes) { if (s.startsWith(p) && s.length > p.length + 2) { s = s.slice(p.length); break; } }
    for (const suf of colonTagSuffixes) { if (s.endsWith(suf) && s.length > suf.length + 2) { s = s.slice(0, -suf.length); break; } }
    const at = s.lastIndexOf("@");
    if (at > 2) {
      const tag = s.slice(at + 1);
      if (tag === "latest" || (/^\d{8}$/.test(tag) && validDateDigits(tag.slice(0, 4), tag.slice(4, 6), tag.slice(6, 8))) || (/^\d{4}-\d{2}-\d{2}$/.test(tag) && validDateDigits(tag.slice(0, 4), tag.slice(5, 7), tag.slice(8, 10)))) {
        s = s.slice(0, at);
      }
    }
    return s;
  }
  function stripOneAlias(s) {
    for (const suf of hostingSuffixes) {
      if (s.endsWith(suf) && s.length > suf.length + 2) return s.slice(0, -suf.length);
    }
    const parts = s.split("-");
    const n = parts.length;
    if (n >= 4 && /^\d{4}$/.test(parts[n - 3]) && /^\d{2}$/.test(parts[n - 2]) && /^\d{2}$/.test(parts[n - 1])) {
      if (validDateDigits(parts[n - 3], parts[n - 2], parts[n - 1])) {
        const base = parts.slice(0, -3).join("-");
        if (base.length >= 3) return base;
      }
    }
    if (n >= 2) {
      const last = parts[n - 1], base = parts.slice(0, -1).join("-");
      if (base.length >= 3 && /^\d+$/.test(last)) {
        if (last.length === 8 && validDateDigits(last.slice(0, 4), last.slice(4, 6), last.slice(6, 8))) return base;
        if (last.length === 4 && base.length >= 4 && !["0128", "0256", "0512", "1024"].includes(last) && validDateDigits(2024, last.slice(0, 2), last.slice(2, 4))) return base;
      }
    }
    return s;
  }
  const brandTitle = {
    deepseek: "DeepSeek", glm: "GLM", gpt: "GPT", kimi: "Kimi", qwen: "Qwen",
    hunyuan: "混元", minimax: "MiniMax", mimo: "MiMo", claude: "Claude",
    gemini: "Gemini", doubao: "Doubao", grok: "Grok", step: "Step", kling: "可灵", codex: "Codex", qwq: "QwQ",
    llama: "Llama", mistral: "Mistral", mixtral: "Mixtral", codestral: "Codestral", ernie: "ERNIE", spark: "Spark", internlm: "InternLM", nova: "Nova", bge: "BGE",
  };
  function formatCoreDisplayName(core) {
    let parts = core.split("-");
    if (parts.length >= 2 && (parts[0] === "glm" || parts[0] === "gpt") && /^\d/.test(parts[1])) {
      const head = parts[0].toUpperCase() + "-" + parts[1].toUpperCase();
      if (parts.length === 2) return head;
      parts = [head, ...parts.slice(2)];
    } else {
      parts[0] = brandTitle[parts[0]] || (parts[0] ? parts[0][0].toUpperCase() + parts[0].slice(1) : "");
    }
    for (let i = 1; i < parts.length; i++) {
      const t = parts[i];
      if (!t) continue;
      if (i === 1 && /^[vkmr]\d/.test(t)) parts[i] = t.toUpperCase();
      else if (t === "std") parts[i] = "Std";
      else parts[i] = t[0].toUpperCase() + t.slice(1);
    }
    return parts.join(" ");
  }
  function classifyCore(core) {
    if (core.includes("video") || /^(kling|sora|veo|hailuo)-/.test(core)) return { id: "media", label: "图像与视频", order: 80, sub: "视频生成" };
    if (core.includes("image") || /^(dall-e|imagen-|flux-)/.test(core)) return { id: "media", label: "图像与视频", order: 80, sub: "图像生成与编辑" };
    if (core.includes("embedding") || core.includes("embed") || core.includes("rerank") || /^(bge-|whisper|tts-)/.test(core)) return { id: "specialized", label: "向量与语音", order: 82, sub: "Embedding / Rerank / 语音" };
    if (core.startsWith("claude")) {
      const sub = core.includes("4.5") || core.includes("4.6") ? "Claude 4.5+ 系列" : core.includes("-4") ? "Claude 4 系列" : (core.includes("3.7") || core.includes("3.5")) ? "Claude 3.7 / 3.5 系列" : "Claude 系列";
      return { id: "claude", label: "Claude", order: 10, sub };
    }
    if (/^(gpt-|chatgpt-|codex|o1|o3|o4)/.test(core)) {
      const sub = core.includes("codex") ? "Codex 编程系列" : /^(o1|o3|o4)/.test(core) ? "o 系列推理" : core.startsWith("gpt-5") ? "GPT-5 系列" : (core.startsWith("gpt-4.1") || core.startsWith("gpt-4o")) ? "GPT-4.1 / 4o 系列" : "GPT 系列";
      return { id: "openai", label: "OpenAI", order: 12, sub };
    }
    if (core.startsWith("gemini")) {
      const sub = core.startsWith("gemini-3") ? "Gemini 3 系列" : core.startsWith("gemini-2.5") ? "Gemini 2.5 系列" : "Gemini 系列";
      return { id: "gemini", label: "Gemini", order: 14, sub };
    }
    if (core.startsWith("deepseek")) {
      const sub = core.startsWith("deepseek-v4.1") ? "DeepSeek V4.1 系列" : core.startsWith("deepseek-v4") ? "DeepSeek V4 系列" : core.startsWith("deepseek-v3") ? "DeepSeek V3 系列" : core.startsWith("deepseek-r1") ? "DeepSeek R1 推理" : "DeepSeek 系列";
      return { id: "deepseek", label: "DeepSeek", order: 16, sub };
    }
    if (/^(glm|chatglm)/.test(core)) {
      const sub = core.startsWith("glm-5") ? "GLM-5 系列" : core.startsWith("glm-4") ? "GLM-4 系列" : "GLM 系列";
      return { id: "glm", label: "GLM · 智谱", order: 18, sub };
    }
    if (/^(kimi|moonshot)/.test(core)) {
      const sub = core.startsWith("kimi-k3") ? "Kimi K3 系列" : core.startsWith("kimi-k2") ? "Kimi K2 系列" : "Kimi / Moonshot";
      return { id: "kimi", label: "Kimi", order: 20, sub };
    }
    if (/^(qwen|qwq)/.test(core)) {
      const sub = core.startsWith("qwq") ? "QwQ 推理系列" : core.includes("coder") ? "Qwen Coder 编程" : /^(qwen3|qwen-3)/.test(core) ? "Qwen 3 系列" : "Qwen 通用系列";
      return { id: "qwen", label: "Qwen · 千问", order: 22, sub };
    }
    if (core.startsWith("hunyuan")) {
      const sub = core.startsWith("hunyuan-4") ? "混元 4 系列 (HY4)" : (core.startsWith("hunyuan-2") || core.includes("thinking")) ? "混元 2 / 深度思考" : "混元通用对话";
      return { id: "hunyuan", label: "腾讯混元", order: 24, sub };
    }
    if (/^(llama|meta-llama)/.test(core)) {
      const sub = core.startsWith("llama-4") ? "Llama 4 系列" : core.startsWith("llama-3") ? "Llama 3 系列" : "Llama 系列";
      return { id: "llama", label: "Llama · Meta", order: 25, sub };
    }
    if (/^(minimax|abab)/.test(core)) {
      const sub = core.startsWith("minimax-m4") ? "MiniMax M4 系列" : core.startsWith("minimax-m3") ? "MiniMax M3 系列" : core.startsWith("minimax-m2") ? "MiniMax M2 系列" : "MiniMax 系列";
      return { id: "minimax", label: "MiniMax", order: 26, sub };
    }
    if (/^(mistral|mixtral|codestral|pixtral|ministral|devstral|magistral)/.test(core)) return { id: "mistral", label: "Mistral", order: 27, sub: "Mistral 系列" };
    if (core.startsWith("doubao")) return { id: "doubao", label: "豆包", order: 28, sub: "豆包大模型" };
    if (core.startsWith("grok")) return { id: "grok", label: "Grok", order: 30, sub: "Grok 系列" };
    if (core.startsWith("mimo")) return { id: "mimo", label: "小米 MiMo", order: 32, sub: "MiMo 系列" };
    if (core.startsWith("step")) return { id: "step", label: "阶跃星辰", order: 34, sub: "Step 系列" };
    if (core.startsWith("ernie")) return { id: "ernie", label: "文心 · 百度", order: 36, sub: "ERNIE 文心系列" };
    if (/^(spark|sparkdesk)/.test(core)) return { id: "spark", label: "星火 · 讯飞", order: 38, sub: "Spark 星火系列" };
    if (core.startsWith("internlm")) return { id: "internlm", label: "书生 · InternLM", order: 40, sub: "InternLM 系列" };
    if (/^(command-r|command-a)/.test(core)) return { id: "cohere", label: "Cohere", order: 42, sub: "Command 系列" };
    if (core.startsWith("nova-")) return { id: "nova", label: "Amazon Nova", order: 44, sub: "Nova 系列" };
    return { id: "other", label: "其他模型", order: 70, sub: "通用模型" };
  }
  function analyzeModel(provider, raw) {
    const cleaned = String(raw || "").trim();
    if (!cleaned) return { core_id: "", display_name: "", category_id: "other", category_label: "其他模型", category_order: 70, subcategory: "通用模型", routable_id: "" };
    const routable = canonicalModel(cleaned);
    let rawBare = cleaned.toLowerCase();
    if (rawBare.startsWith("[")) {
      const end = rawBare.indexOf("]");
      if (end > 0 && end < rawBare.length - 1) rawBare = rawBare.slice(end + 1).trim();
    }
    const slash = rawBare.lastIndexOf("/");
    if (slash >= 0 && slash < rawBare.length - 1) rawBare = rawBare.slice(slash + 1).trim();
    const bare = canonicalModel(stripPlatformWrappers(rawBare));
    let routeID = routable;
    if (routingMeta[bare]) {
      if (!routeID.includes("/") && bare !== "space-bunny" && provider) routeID = provider + "/" + bare;
      return { core_id: bare, display_name: routingMeta[bare].name, category_id: "routing", category_label: "智能路由档位", category_order: 90, subcategory: routingMeta[bare].sub, routable_id: routeID };
    }
    let core = bare;
    if (core === "hy4std" || core === "hy4-std") core = "hunyuan-4-std";
    else if (core === "hy4flash" || core === "hy4-flash" || core === "hy4flash-free" || core === "hy4-flash-free") core = "hunyuan-4-flash";
    else if (core === "hy4-preview-x" || core === "hy4preview-x") core = "hunyuan-4-preview-x";
    else if (core.startsWith("hy4-")) core = "hunyuan-4-" + core.slice(4);
    else if (core.startsWith("hy4") && core.length > 3) core = "hunyuan-4-" + core.slice(3);
    core = core.replace(/^claude-(4|3)-(sonnet|opus|haiku)/, "claude-$2-$1");
    if (core.startsWith("meta-llama-") && core.length > 13) core = core.slice(5);
    for (;;) {
      const next = stripOneAlias(core);
      if (!next || next === core) break;
      core = next;
    }
    core = canonicalModel(core);
    const cat = classifyCore(core);
    return {
      core_id: core,
      display_name: formatCoreDisplayName(core),
      category_id: cat.id,
      category_label: cat.label,
      category_order: cat.order,
      subcategory: cat.sub,
      routable_id: routeID,
    };
  }

  // Fritsch-Carlson 单调三次样条：平滑且保证在端点间单调不越界、不穿破 X 轴。
  function monotoneSpline(seg, plotY1) {
    const n = seg.length;
    if (!n) return { d: "", areaD: "" };
    if (n === 1) {
      const pt = seg[0], half = 4;
      const d = `M${(pt.x - half).toFixed(1)},${pt.y.toFixed(1)} L${(pt.x + half).toFixed(1)},${pt.y.toFixed(1)}`;
      const areaD = `M${(pt.x - half).toFixed(1)},${plotY1} L${(pt.x - half).toFixed(1)},${pt.y.toFixed(1)} L${(pt.x + half).toFixed(1)},${pt.y.toFixed(1)} L${(pt.x + half).toFixed(1)},${plotY1} Z`;
      return { d, areaD };
    }
    if (n === 2) {
      const d = `M${seg[0].x.toFixed(1)},${seg[0].y.toFixed(1)} L${seg[1].x.toFixed(1)},${seg[1].y.toFixed(1)}`;
      const areaD = `${d} L${seg[1].x.toFixed(1)},${plotY1} L${seg[0].x.toFixed(1)},${plotY1} Z`;
      return { d, areaD };
    }
    const dx = new Array(n - 1), delta = new Array(n - 1), m = new Array(n).fill(0);
    for (let i = 0; i < n - 1; i++) {
      dx[i] = Math.max(0.01, seg[i + 1].x - seg[i].x);
      delta[i] = (seg[i + 1].y - seg[i].y) / dx[i];
    }
    m[0] = delta[0];
    m[n - 1] = delta[n - 2];
    for (let i = 1; i < n - 1; i++) {
      m[i] = delta[i - 1] * delta[i] <= 0 ? 0 : (delta[i - 1] + delta[i]) / 2;
    }
    for (let i = 0; i < n - 1; i++) {
      if (delta[i] === 0) {
        m[i] = 0;
        m[i + 1] = 0;
      } else {
        const a = m[i] / delta[i], b = m[i + 1] / delta[i], s = a * a + b * b;
        if (s > 9) {
          const t = 3 / Math.sqrt(s);
          m[i] = t * a * delta[i];
          m[i + 1] = t * b * delta[i];
        }
      }
    }
    let d = `M${seg[0].x.toFixed(1)},${seg[0].y.toFixed(1)}`;
    for (let i = 0; i < n - 1; i++) {
      const h = dx[i];
      const cp1x = seg[i].x + h / 3, cp1y = seg[i].y + m[i] * h / 3;
      const cp2x = seg[i + 1].x - h / 3, cp2y = seg[i + 1].y - m[i + 1] * h / 3;
      d += ` C${cp1x.toFixed(1)},${cp1y.toFixed(1)} ${cp2x.toFixed(1)},${cp2y.toFixed(1)} ${seg[i + 1].x.toFixed(1)},${seg[i + 1].y.toFixed(1)}`;
    }
    const areaD = `${d} L${seg[n - 1].x.toFixed(1)},${plotY1} L${seg[0].x.toFixed(1)},${plotY1} Z`;
    return { d, areaD };
  }

  window.RPOverview = {
    createVM(reactive) {
      // 计数和图表均来自实际响应，加载失败保留旧数据并明确标记。
      const vm = reactive({
        loading: false,
        refreshing: false,
        error: "",
        lastUpdated: null,
        autoRefresh: readRefreshPreference(),
        version: null,
        ready: null,
        accounts: [],
        armor: null,
        keyArmor: null,
        schedule: null,
        recent: [],
        sectionErrors: {},

        window: "24h",
        filterScope: "",
        stats: null,
        statsError: "",
        statsLoading: false,

        chartMode: "requests",
        chartStyle: "area",
        chartIndex: null,
        cursorPct: null,
        chartPinned: false,

        workspaceTab: "models",
        selectedCategory: "all",
        collapsedCategories: {},
        modelQuery: "",
        modelFilter: "all",
        selectedModel: "",
        accountSort: "requests",
        hideIdleAccounts: false,

        quotas: {},
        quotaBusy: false,
        actionBusy: "",
        actionNotice: "",
        actionError: "",

        get filterObj() {
          const scope = this.filterScope || "";
          if (scope.startsWith("p:")) return { provider: scope.slice(2), account_id: "" };
          if (scope.startsWith("a:")) return { provider: "", account_id: scope.slice(2) };
          return { provider: "", account_id: "" };
        },
        get filterActive() {
          return Boolean(this.filterObj.provider || this.filterObj.account_id);
        },
        get filterLabel() {
          const f = this.filterObj;
          if (f.provider) return "渠道：" + this.providerLabel(f.provider);
          if (f.account_id) {
            const acc = this.accounts.find(a => a.id === f.account_id);
            return "账号：" + (acc?.name || f.account_id);
          }
          return "全部节点与渠道";
        },
        get filterProviderOptions() {
          const set = new Set();
          for (const a of this.accounts) if (a.provider) set.add(a.provider);
          for (const p of (this.stats?.providers || [])) if (p.provider && p.provider !== "unattributed") set.add(p.provider);
          return [...set].map(id => ({ id, label: this.providerLabel(id) })).sort((a, b) => a.label.localeCompare(b.label));
        },

        get counts() {
          const c = { total: this.accounts.length, enabled: 0, ready: 0, cooldown: 0, offline: 0, disabled: 0, models: 0, inflight: 0, verified: 0 };
          const models = new Set();
          for (const a of this.accounts) {
            c[accountState(a)]++;
            if (a.enabled) {
              c.enabled++;
              c.inflight += number(a.in_flight);
              if (a.verification_state ? a.verification_state==="verified" : a.ready === true) c.verified++;
              for (const m of a.models || []) if (m) models.add(m);
            }
          }
          c.models = models.size;
          return c;
        },
        get summary() { return this.stats?.summary || {}; },
        get accountActivity() {
          const stats = this.stats?.accounts;
          if (!Array.isArray(stats)) return [];
          const accounts = new Map(this.accounts.map(account => [account.id, account]));
          const rows = stats.map(stat => {
            const account = accounts.get(stat.account_id);
            accounts.delete(stat.account_id);
            return { ...stat, account, name: account?.name || stat.account_id || "未记录账号" };
          });
          for (const account of accounts.values()) {
            rows.push({
              account,
              account_id: account.id,
              name: account.name || account.id,
              requests: 0,
              successes: 0,
              failures: 0,
              prompt_tokens: 0,
              completion_tokens: 0,
              total_tokens: 0,
              tokens_reported: 0,
              cached_tokens: 0,
              sample_input_tokens: 0,
              cache_samples: 0,
            });
          }
          return rows;
        },
        get visibleAccountActivity() {
          return this.hideIdleAccounts ? this.accountActivity.filter(row => number(row.requests) > 0) : this.accountActivity;
        },
        get sortedAccountActivity() {
          const rows = [...this.visibleAccountActivity];
          const stateRank = row => row.account ? { ready: 0, cooldown: 1, offline: 2, disabled: 3 }[accountState(row.account)] ?? 4 : 5;
          const cacheRate = row => number(row.sample_input_tokens) > 0 ? number(row.cached_tokens) / number(row.sample_input_tokens) : -1;
          rows.sort((a, b) => {
            if (this.accountSort === "tokens") return (number(b.total_tokens) - number(a.total_tokens)) || (number(b.requests) - number(a.requests));
            if (this.accountSort === "cache") return (cacheRate(b) - cacheRate(a)) || (number(b.requests) - number(a.requests));
            if (this.accountSort === "state") return (stateRank(a) - stateRank(b)) || (number(b.requests) - number(a.requests));
            return (number(b.requests) - number(a.requests)) || a.name.localeCompare(b.name);
          });
          return rows;
        },
        get hasIdleAccounts() {
          return this.accountActivity.some(row => number(row.requests) === 0) && this.accountActivity.some(row => number(row.requests) > 0);
        },
        get cacheTotals() {
          const s = this.stats?.summary;
          const rows = this.stats?.accounts || [];
          if (s && Number.isFinite(Number(s.cache_samples)) && (Number(s.cache_samples) > 0 || !rows.some(r => number(r.cache_samples) > 0))) {
            return {
              read: number(s.cached_input_tokens),
              input: number(s.cache_sample_input_tokens),
              samples: number(s.cache_samples),
            };
          }
          return rows.reduce((total, row) => ({
            read: total.read + number(row.cached_tokens),
            input: total.input + number(row.sample_input_tokens),
            samples: total.samples + number(row.cache_samples),
          }), { read: 0, input: 0, samples: 0 });
        },
        get cacheHitRate() {
          return this.cacheTotals.input > 0 ? this.cacheTotals.read / this.cacheTotals.input * 100 : null;
        },
        get prevSummary() { return this.stats?.prev_summary || null; },
        get failoverSummary() {
          const s = this.summary;
          return {
            total: number(s.failover_requests),
            recovered: number(s.failover_recovered),
            extra: number(s.extra_attempts),
            armor: number(s.armor_requests),
          };
        },
        get backendDiagnostics() {
          return Array.isArray(this.stats?.diagnostics) ? this.stats.diagnostics : [];
        },
        get alertDiagnostics() {
          const kinds = new Set(["provider_degraded", "model_degraded", "credential_expiring", "concurrency_saturated"]);
          return this.backendDiagnostics.filter(d => (d.severity === "critical" || d.severity === "warn") && kinds.has(d.kind));
        },
        get kpiDeltas() {
          const prev = this.prevSummary;
          if (!prev || !this.stats || !(number(prev.requests) > 0)) return {};
          const out = {};
          const pctDelta = (cur, p, unit = "较上期", invert = false) => {
            if (!(p > 0)) return null;
            const pct = (cur - p) / p * 100;
            if (!Number.isFinite(pct)) return null;
            const rounded = Math.round(pct);
            const sign = rounded > 0 ? "+" : "";
            let tone = "flat";
            if (invert) tone = rounded <= -3 ? "good" : rounded >= 3 ? "bad" : "flat";
            else if (Math.abs(rounded) >= 1) tone = rounded > 0 ? "up" : "down";
            return { text: sign + rounded + "% " + unit, tone };
          };
          out.requests = pctDelta(number(this.summary.requests), number(prev.requests));
          const prevCompleted = number(prev.successes) + number(prev.failures);
          if (this.successRate !== null && prevCompleted > 0) {
            const diff = this.successRate - number(prev.success_pct);
            const sign = diff > 0.05 ? "+" : "";
            out.success = {
              text: sign + diff.toFixed(1) + " pt",
              tone: diff >= 0.2 ? "good" : diff <= -0.2 ? "bad" : "flat",
            };
          }
          if (number(this.summary.latency_samples) > 0 && number(prev.latency_samples) > 0) {
            out.latency = pctDelta(number(this.summary.latency_avg_ms), number(prev.latency_avg_ms), "均耗", true);
          }
          if (number(this.summary.tokens_reported) > 0 && number(prev.tokens_reported) > 0) {
            out.tokens = pctDelta(number(this.summary.total_tokens), number(prev.total_tokens));
          }
          if (this.cacheHitRate !== null && number(prev.cache_sample_input_tokens) > 0) {
            const prevRate = number(prev.cached_input_tokens) / number(prev.cache_sample_input_tokens) * 100;
            const diff = this.cacheHitRate - prevRate;
            const sign = diff > 0.05 ? "+" : "";
            out.cache = {
              text: sign + diff.toFixed(1) + " pt",
              tone: diff >= 1 ? "good" : diff <= -1 ? "bad" : "flat",
            };
          }
          return out;
        },
        requestAccount(r) {
          return this.accounts.find(a => a.id === r.account_id)?.name || r.account_id || "未记录账号";
        },
        get retentionNote() {
          const days = this.stats?.retention_days;
          let note = Number.isInteger(days) ? days > 0 ? "日志保留 " + days + " 天，较早记录会清理。" : "自动清理已关闭，仍只统计现有日志。" : "保留策略尚未读取，统计仅来自现有日志。";
          if (this.stats?.logging_enabled === false) note = "请求日志记录已关闭；" + note;
          if (days > 0 && this.stats?.until && this.stats?.since && new Date(this.stats.until) - new Date(this.stats.since) > days * 86400000) note += "所选窗口超过保留期，统计可能不完整。";
          return note + " 不属于永久账本。";
        },
        get failedSections() {
          const names = { version: "版本信息", ready: "服务状态", armor: "预设目录", keyArmor: "本密钥破甲权限", schedule: "领取计划", recent: "最近调用" };
          return Object.keys(names).filter(key => this.sectionErrors[key]).map(key => names[key]);
        },
        // 有样本的零耗时属于有效数据，只有缺失或无效值显示未知。
        duration(value) {
          if (value === null || value === undefined || value === "" || !Number.isFinite(Number(value)) || Number(value) < 0) return "—";
          return Number(value) === 0 ? "0 ms" : window.RPFMT.latency(Number(value));
        },
        setAutoRefresh(enabled) {
          this.autoRefresh = !!enabled;
          try { window.localStorage.setItem(refreshPreference, String(this.autoRefresh)); } catch {}
        },
        get completed() { return number(this.summary.successes) + number(this.summary.failures); },
        get successRate() { return this.completed ? number(this.summary.successes) / this.completed * 100 : null; },
        get reliabilityTone() {
          if (this.successRate === null) return "off";
          if (this.successRate >= 98) return "ok";
          if (this.successRate >= 90) return "warn";
          return "danger";
        },
        get reliabilityBadge() {
          return { off: "待采样", ok: "稳定", warn: "正常", danger: "波动" }[this.reliabilityTone];
        },
        get reliabilityArc() {
          const c = 113.1; // 2 * PI * 18
          if (this.successRate === null) return { total: c, offset: c, color: "#64748b" };
          const pct = Math.max(0, Math.min(100, this.successRate));
          const color = this.reliabilityTone === "ok" ? "#10b981" : this.reliabilityTone === "warn" ? "#f59e0b" : "#f43f5e";
          return { total: c, offset: Number((c * (1 - pct / 100)).toFixed(2)), color };
        },
        get cacheSegments() {
          const pct = this.cacheHitRate;
          const out = [];
          for (let i = 0; i < 10; i++) {
            out.push({ idx: i, on: pct !== null && pct >= (i + 0.4) * 10 });
          }
          return out;
        },
        slotBlocks(node) {
          const max = Number(node?.max_inflight) || 0;
          if (max <= 0 || max > 8) return [];
          const active = Math.max(0, Number(node?.in_flight) || 0);
          const out = [];
          for (let i = 0; i < max; i++) out.push({ idx: i, on: i < active });
          return out;
        },
        get requestSegments() {
          return [
            { key: "successes", label: "成功", color: "#10b981" },
            { key: "failures", label: "失败", color: "#f43f5e" },
            { key: "in_flight", label: "进行中", color: "#f59e0b" },
          ].map(s => ({ ...s, value: number(this.summary[s.key]), share: this.share(this.summary[s.key], this.summary.requests) }));
        },
        get tokenParts() {
          const input = number(this.summary.prompt_tokens), output = number(this.summary.completion_tokens);
          return [
            { label: "输入", value: input, color: "#3b82f6", share: this.share(input, input + output) },
            { label: "输出", value: output, color: "#06b6d4", share: this.share(output, input + output) },
          ];
        },
        get serviceTone() {
          if (this.error || !this.ready?.ok || !this.lastUpdated) return "unknown";
          return !this.counts.ready || this.issues.length ? "attention" : "healthy";
        },
        get serviceBadge() { return { unknown: "状态待确认", attention: "需要关注", healthy: "引擎就绪" }[this.serviceTone]; },
        get topFailure() { return [...(this.stats?.errors || [])].sort((a, b) => number(b.count) - number(a.count))[0] || null; },
        get topModel() { return [...(this.stats?.models || [])].sort((a, b) => number(b.requests) - number(a.requests))[0] || null; },
        get tokenCoverage() { return this.summary.requests ? Math.min(100, number(this.summary.tokens_reported) / number(this.summary.requests) * 100) : 0; },
        get windowLabel() {
          const matched = this.windowOptions.find(w => w.key === this.window);
          return this.stats?.window_label || matched?.label || this.window;
        },
        get windowOptions() {
          return this.stats?.windows || [
            { key: "1h", label: "1 小时" },
            { key: "6h", label: "6 小时" },
            { key: "today", label: "今日" },
            { key: "24h", label: "24 小时" },
            { key: "7d", label: "7 天" },
            { key: "30d", label: "30 天" },
            { key: "all", label: "全部" },
          ];
        },
        get series() { return (this.stats?.series || []).map(p => ({ ...p, label: localLabel(p.start) })); },
        get chartUnit() { return this.chartMode === "tokens" ? "Token" : this.chartMode === "latency" ? "毫秒" : "次请求"; },
        get chartHasData() {
          if (this.chartMode === "tokens") return number(this.summary.tokens_reported) > 0;
          if (this.chartMode === "latency") return number(this.summary.latency_samples) > 0 || number(this.summary.ttfb_samples) > 0;
          return number(this.summary.requests) > 0;
        },
        get chartEmpty() {
          if (!this.stats) return "统计暂不可用，请刷新或重试。";
          if (this.chartMode === "tokens" && number(this.summary.requests) > 0) return "上游未返回用量，暂无 Token 趋势。";
          if (this.chartMode === "latency" && number(this.summary.requests) > 0) return "尚无完成请求的延迟样本。";
          return "所选时间范围内没有调用记录，开始聊天后这里会显示趋势。";
        },
        get chartLines() {
          if (this.chartMode === "tokens") {
            return [
              { key: "total_tokens", label: "总量", cls: "line-tok", color: "#3b82f6", valid: "tokens_reported" },
              { key: "prompt_tokens", label: "输入", cls: "line-ok", color: "#06b6d4", valid: "tokens_reported" },
              { key: "completion_tokens", label: "输出", cls: "line-err", color: "#10b981", valid: "tokens_reported" },
            ];
          }
          if (this.chartMode === "latency") {
            return [
              { key: "avg_latency_ms", label: "平均完成耗时", cls: "line-tok", color: "#3b82f6", valid: "latency_samples" },
              { key: "avg_ttfb_ms", label: "平均首字等待", cls: "line-ok", color: "#06b6d4", valid: "ttfb_samples" },
            ];
          }
          return [
            { key: "successes", label: "成功", cls: "line-ok", color: "#10b981" },
            { key: "failures", label: "失败", cls: "line-err", color: "#f43f5e" },
            { key: "in_flight", label: "进行中", cls: "line-pending", color: "#f59e0b" },
          ];
        },
        // 兼容旧测试口径的 0..100 视图图表几何。
        get chart() {
          const points = this.series, lines = this.chartLines;
          let max = 0;
          for (const p of points) for (const l of lines) if (!l.valid || number(p[l.valid])) max = Math.max(max, number(p[l.key]));
          const scale = max || 1, step = points.length > 1 ? 100 / (points.length - 1) : 100;
          // 缺少用量或延迟样本时断开线段，避免把未知画成零。
          const paths = lines.map(l => {
            let connected = false, d = "";
            const samples = [];
            points.forEach((p, i) => {
              if (l.valid && !number(p[l.valid])) { connected = false; return; }
              const x = i * step, y = 94 - number(p[l.key]) / scale * 88;
              samples.push({ x, y, index: i });
              d += (connected ? " L" : " M") + x.toFixed(2) + "," + y.toFixed(2);
              connected = true;
            });
            return { ...l, d, samples };
          });
          return { max, paths, step, points: points.map((p, i) => ({ index: i, x: i * step, label: p.label })) };
        },
        // 高清丝滑趋势视图（viewBox 840x220，Fritsch-Carlson 单调平滑样条 + 连续指针跟随 + 零基线去噪）。
        get chartView() {
          const W = 840, H = 220, padL = 12, padR = 12, padT = 16, padB = 18;
          const plotW = W - padL - padR, plotY0 = padT, plotY1 = H - padB, plotH = plotY1 - plotY0;
          const points = this.series, lines = this.chartLines;
          const count = points.length;
          const isRequestsBar = this.chartStyle === "bar" && this.chartMode === "requests";
          let max = 0;
          if (isRequestsBar) {
            for (const p of points) {
              max = Math.max(max, number(p.successes) + number(p.failures) + number(p.in_flight));
            }
          } else {
            for (const p of points) {
              for (const l of lines) {
                if (!l.valid || number(p[l.valid])) max = Math.max(max, number(p[l.key]));
              }
            }
          }
          const scale = max || 1;
          const step = count > 1 ? plotW / (count - 1) : plotW;
          const xAt = i => count > 1 ? padL + i * step : padL + plotW / 2;
          const yAt = val => plotY1 - number(val) / scale * plotH;

          const paths = lines.map((l, lineIdx) => {
            let d = "", areaD = "", seg = [], allZero = true;
            const samples = [];
            const flushSeg = () => {
              if (!seg.length) return;
              const spl = monotoneSpline(seg, plotY1);
              if (spl.d) d += (d ? " " : "") + spl.d;
              if (spl.areaD) areaD += (areaD ? " " : "") + spl.areaD;
              seg = [];
            };
            points.forEach((p, i) => {
              if (l.valid && !number(p[l.valid])) {
                flushSeg();
                return;
              }
              const val = number(p[l.key]);
              if (val > 0) allZero = false;
              const x = xAt(i), y = yAt(val);
              const sample = { x, y, index: i, value: val, xPct: x / W * 100, yPct: y / H * 100 };
              samples.push(sample);
              seg.push(sample);
            });
            flushSeg();
            const mutedZero = this.chartMode === "requests" && lineIdx > 0 && allZero && max > 0;
            return { ...l, gradId: "chart-grad-" + this.chartMode + "-" + lineIdx, d, areaD, samples, allZero, mutedZero };
          });

          const bars = [];
          const slotW = count > 1 ? plotW / count : Math.min(48, plotW * 0.4);
          const barW = Math.max(4, Math.min(26, slotW * 0.68));
          if (this.chartStyle === "bar" && count) {
            if (isRequestsBar) {
              points.forEach((p, i) => {
                const cx = xAt(i), bx = Math.max(padL, Math.min(W - padR - barW, cx - barW / 2));
                let curTop = plotY1;
                for (const l of lines) {
                  const val = number(p[l.key]);
                  if (!val) continue;
                  const h = Math.max(2, val / scale * plotH);
                  const y = Math.max(plotY0, curTop - h);
                  bars.push({ key: i + "-" + l.key, x: bx, y, w: barW, h: curTop - y, color: l.color, index: i });
                  curTop = y;
                }
              });
            } else {
              const barLines = this.chartMode === "tokens" ? lines.slice(1) : lines;
              const subW = Math.max(3, (barW - (barLines.length - 1) * 2) / Math.max(1, barLines.length));
              points.forEach((p, i) => {
                const cx = xAt(i), groupStart = Math.max(padL, Math.min(W - padR - barW, cx - barW / 2));
                barLines.forEach((l, li) => {
                  if (l.valid && !number(p[l.valid])) return;
                  const val = number(p[l.key]);
                  const h = val > 0 ? Math.max(2, val / scale * plotH) : 1.5;
                  bars.push({ key: i + "-" + l.key, x: groupStart + li * (subW + 2), y: plotY1 - h, w: subW, h, color: l.color, index: i });
                });
              });
            }
          }

          const hitWidth = count > 1 ? plotW / (count - 1) : plotW;
          const hitRects = points.map((p, i) => {
            const cx = xAt(i);
            const rx = i === 0 ? 0 : Math.max(0, cx - hitWidth / 2);
            const rw = i === 0 ? cx + hitWidth / 2 : (i === count - 1 ? W - rx : hitWidth);
            return { index: i, cx, x: rx, w: Math.max(1, rw), label: p.label, xPct: cx / W * 100 };
          });

          const activePct = this.chartIndex !== null && hitRects[this.chartIndex] ? hitRects[this.chartIndex].xPct : 50;
          const anchorPct = this.chartPinned || this.cursorPct === null ? activePct : this.cursorPct;
          const popoverLeftPct = Math.max(14, Math.min(86, anchorPct));
          const activeDots = this.chartIndex === null ? [] : paths.filter(line => !line.mutedZero).map(line => {
            const sample = line.samples.find(s => s.index === this.chartIndex);
            return sample ? { key: line.key, label: line.label, color: line.color, xPct: sample.xPct, yPct: sample.yPct, value: sample.value } : null;
          }).filter(Boolean);

          const primaryPath = paths.find(p => !p.mutedZero && p.samples.length) || paths[0];
          const lastSample = primaryPath && primaryPath.samples.length ? primaryPath.samples[primaryPath.samples.length - 1] : null;
          const latestDot = lastSample ? { xPct: lastSample.xPct, yPct: lastSample.yPct, color: primaryPath.color } : null;

          return {
            width: W, height: H, padL, padR, plotY0, plotY1, midY: (plotY0 + plotY1) / 2,
            max, paths, bars, hitRects, activePct, anchorPct, popoverLeftPct, activeDots, latestDot,
          };
        },
        get selectedPoint() { return this.chartIndex === null ? null : this.series[this.chartIndex] || null; },
        hoverChart(index) { if (!this.chartPinned) this.chartIndex = index; },
        pinChart(index) {
          if (this.chartPinned && this.chartIndex === index) {
            this.chartPinned = false;
            this.chartIndex = null;
            this.cursorPct = null;
          } else {
            this.chartIndex = index;
            this.chartPinned = true;
            this.cursorPct = this.chartView.hitRects[index]?.xPct ?? null;
          }
        },
        _indexFromPointer(event) {
          const n = this.series.length;
          if (!n) return { index: null, pct: null };
          const rect = event?.currentTarget?.getBoundingClientRect?.();
          if (!rect || !rect.width) return { index: this.chartIndex, pct: this.cursorPct };
          const rawPct = Math.max(0, Math.min(100, (event.clientX - rect.left) / rect.width * 100));
          const plotRatio = Math.max(0, Math.min(1, (rawPct / 100 * 840 - 12) / 816));
          const idx = n > 1 ? Math.round(plotRatio * (n - 1)) : 0;
          return { index: Math.max(0, Math.min(n - 1, idx)), pct: rawPct };
        },
        moveChart(event) {
          if (this.chartPinned || !this.series.length) return;
          const { index, pct } = this._indexFromPointer(event);
          if (pct !== null) this.cursorPct = pct;
          if (index !== null) this.chartIndex = index;
        },
        clickChart(event) {
          if (!this.series.length) return;
          const { index } = this._indexFromPointer(event);
          const targetIdx = index !== null ? index : this.chartIndex;
          if (targetIdx !== null) this.pinChart(targetIdx);
        },
        onChartKey(event) {
          const n = this.series.length;
          if (!n) return;
          if (event.key === "Escape") { this.chartPinned = false; this.chartIndex = null; this.cursorPct = null; return; }
          if (event.key === "Enter" || event.key === " ") {
            event.preventDefault();
            this.pinChart(this.chartIndex === null ? n - 1 : this.chartIndex);
            return;
          }
          if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
            event.preventDefault();
            const cur = this.chartIndex === null ? n - 1 : this.chartIndex;
            const next = Math.max(0, Math.min(n - 1, cur + (event.key === "ArrowRight" ? 1 : -1)));
            this.chartIndex = next;
            this.cursorPct = this.chartView.hitRects[next]?.xPct ?? null;
          }
        },
        leaveChart() { if (!this.chartPinned) { this.chartIndex = null; this.cursorPct = null; } },
        get chartTimezone() { try { return Intl.DateTimeFormat().resolvedOptions().timeZone; } catch { return "浏览器本地时间"; } },
        selectChartMode(mode) { this.chartMode = mode; this.chartIndex = null; this.cursorPct = null; this.chartPinned = false; },
        selectChartStyle(style) { this.chartStyle = style === "bar" ? "bar" : "area"; },

        get distribution() { return states.map(s => ({ ...s, value: this.counts[s.key] })); },
        get ringStyle() {
          let pos = 0;
          const total = this.counts.total;
          const stops = this.distribution.map(s => {
            const begin = pos;
            pos += total ? s.value / total * 100 : 0;
            return s.color + " " + begin + "% " + pos + "%";
          });
          return { background: total ? "conic-gradient(" + stops.join(",") + ")" : "var(--surface)" };
        },
        get channels() {
          const groups = new Map();
          const provStats = new Map((this.stats?.providers || []).map(p => [p.provider, p]));
          for (const a of this.accounts) {
            const key = a.provider + "/" + a.region;
            if (!groups.has(key)) {
              const ps = provStats.get(a.provider);
              groups.set(key, {
                key,
                provider: a.provider,
                label: this.providerLabel(a.provider) + (a.region === "cn" ? " · 国内" : a.region === "global" ? " · 国际" : ""),
                total: 0, ready: 0, cooldown: 0, offline: 0, disabled: 0,
                requests: number(ps?.requests), success_pct: ps?.success_pct ?? null, avg_latency_ms: ps?.avg_latency_ms,
              });
            }
            const row = groups.get(key);
            row.total++;
            row[accountState(a)]++;
          }
          return [...groups.values()].sort((a, b) => (b.requests - a.requests) || (b.total - a.total) || a.label.localeCompare(b.label));
        },
        providerLabel(id) { return providerNames[id] || id || "未分配渠道"; },
        share(count, total) { return total > 0 ? Math.min(100, number(count) / number(total) * 100) : 0; },

        get coolingItems() {
          const out = [];
          for (const a of this.accounts) {
            if (!a.enabled) continue;
            const mc = a.model_cooldowns && typeof a.model_cooldowns === "object" ? Object.keys(a.model_cooldowns) : [];
            if (a.status === "cooldown" || mc.length) {
              out.push({ id: a.id, name: a.name || a.id, accountCooling: a.status === "cooldown", modelCooldowns: mc.length });
            }
          }
          return out;
        },
        get pendingClaimAccounts() {
          const now = new Date().toISOString();
          return this.accounts.filter(a => a.enabled && a.has_credential && a.checkin?.supported && !checkinCompleted(a, now));
        },
        get quotaSupportedAccounts() {
          return this.accounts.filter(a => a.enabled && a.has_credential && a.quota_supported);
        },
        accountQuotaView(account) {
          if (!account) return { state: "off", text: "—" };
          if (!account.quota_supported) return { state: "off", text: "无查额接口" };
          return this.quotas[account.id] || { state: "idle", text: "待查询" };
        },
        get issues() {
          const out = [];
          for (const a of this.accounts) {
            if (!a.enabled) continue;
            let detail = "", priority = 1;
            if (!a.has_credential) { detail = "缺少凭证，补充后才能调用"; priority = 0; }
            else if (a.ready === false) { detail = "凭证验证异常，请检查登录态或密钥"; priority = 0; }
            else if (a.status === "cooldown") detail = "暂时冷却，预计 " + window.RPFMT.dur(a.retry_after_seconds) + "后重试";
            else if (!(a.models || []).length) detail = "暂无模型目录，请在账号详情配置或刷新";
            else if (a.last_checkin_status === "failed" || a.last_checkin_status === "error") detail = "最近领取失败，请查看账号详情中的记录";
            if (detail) out.push({ id: a.id, name: a.name || a.id, detail, priority });
          }
          return out.sort((a, b) => a.priority - b.priority);
        },
        get serviceTitle() {
          if (this.error) return "账号状态更新失败";
          if (!this.ready?.ok) return "服务状态暂不可确认";
          if (!this.counts.total) return "先添加一个账号，开启模型调度";
          if (!this.counts.ready) return "暂无可调度节点";
          if (this.coolingItems.length) return this.counts.ready + " 个节点就绪 · " + this.coolingItems.length + " 个节点处于冷却";
          if (this.issues.length) return this.counts.ready + " 个节点就绪 · " + this.issues.length + " 项配置需关注";
          return "算力号池在线 · 全部可调度节点就绪";
        },
        get serviceNote() {
          if (this.error) return "下方可能是上次成功读取的数据，点击刷新重试。";
          if (!this.ready?.ok) return "其他模块仍可查看，请刷新核对后台状态。";
          return "可调度表示凭证已配置且未冷却，具体模型权限可在聊天台实测。";
        },
        get armorLabel() { return this.keyArmor === null ? "待确认" : this.keyArmor.enabled ? "已开启" : "已关闭"; },
        get routingLabel() { const r = this.stats?.health?.routing; return routingNames[r] || r || "默认轮询"; },
        get sessionHitText() {
          const s = this.stats?.health?.session_affinity;
          if (!s) return "—";
          const total = number(s.hits) + number(s.misses);
          return total ? Math.round(number(s.hits) / total * 100) + "% 粘性" : number(s.bindings) + " 会话";
        },
        get sessionNote() {
          const s = this.stats?.health?.session_affinity;
          if (!s) return "调度与会话粘性设置";
          const total = number(s.hits) + number(s.misses);
          const hitText = total ? Math.round(number(s.hits) / total * 100) + "% 命中" : "尚无命中样本";
          return number(s.bindings) + " 个活跃会话 · " + hitText;
        },
        get scheduleLabel() {
          if (!this.schedule) return "计划未读取";
          if (!this.schedule.enabled) return "后台已关闭";
          return (this.schedule.hours || []).map(h => String(h).padStart(2, "0") + ":00").join("、") || "未配置执行时间";
        },
        get scheduleTimezone() {
          if (!this.schedule) return "";
          if (this.schedule.timezone === "Asia/Shanghai") return "北京时间";
          return "服务器时间 UTC" + (this.schedule.utc_offset || "（未知）");
        },
        get checkinCounts() {
          const eligible = this.accounts.filter(a => a.enabled && a.checkin?.supported);
          return {
            eligible: eligible.length,
            active: eligible.filter(a => a.auto_checkin).length,
            recorded: eligible.filter(a => ["success", "already"].includes(a.last_checkin_status)).length,
          };
        },

        // 以模型为主的分层拓扑数据（大分类 -> 小分类 -> 核心模型 + 跨平台别名统一）。
        modelFamily(id) { return analyzeModel("", id).category_label; },
        get modelRoutes() {
          if (Array.isArray(this.stats?.model_routes)) {
            return this.stats.model_routes.map(r => {
              if (r.category_id && r.subcategory && r.display_name) return r;
              const tax = analyzeModel("", r.model);
              return { ...r, display_name: r.display_name || tax.display_name, chat_model: r.chat_model || tax.routable_id || r.model, category_id: r.category_id || tax.category_id, category_label: r.category_label || tax.category_label, category_order: r.category_order ?? tax.category_order, subcategory: r.subcategory || tax.subcategory, aliases: r.aliases || [], variants: r.variants || [] };
            });
          }
          const map = new Map();
          const filter = this.filterObj;
          const ensure = (tax) => {
            if (!map.has(tax.core_id)) {
              map.set(tax.core_id, {
                model: tax.core_id, display_name: tax.display_name, chat_model: tax.routable_id || tax.core_id,
                category_id: tax.category_id, category_label: tax.category_label, category_order: tax.category_order, subcategory: tax.subcategory,
                providers: new Set(), aliases: new Set(), variantsMap: new Map(),
                accounts_total: 0, accounts_ready: 0, accounts_cooling: 0,
                requests: 0, successes: 0, failures: 0, in_flight: 0, success_pct: 0,
                latency_avg_ms: 0, latency_samples: 0, ttfb_avg_ms: 0, ttfb_samples: 0,
                total_tokens: 0, tokens_reported: 0, matches: [],
              });
            }
            return map.get(tax.core_id);
          };
          for (const a of this.accounts) {
            if (filter.provider && a.provider !== filter.provider) continue;
            if (filter.account_id && a.id !== filter.account_id) continue;
            const st = accountState(a);
            for (const native of (a.models || [])) {
              if (!native) continue;
              const tax = analyzeModel(a.provider, native);
              if (!tax.core_id) continue;
              const route = ensure(tax);
              if (a.provider) route.providers.add(a.provider);
              route.aliases.add(native);
              const vk = (a.provider || "unattributed") + "|" + native;
              if (!route.variantsMap.has(vk)) route.variantsMap.set(vk, { provider: a.provider || "unattributed", native_model: native, routable_model: tax.routable_id });
              const existing = route.matches.find(m => m.account_id === a.id);
              if (!existing) {
                const mc = a.model_cooldowns?.[canonicalModel(native)] || a.model_cooldowns?.[tax.core_id];
                const nodeState = st === "ready" && mc ? "model_cooldown" : st;
                route.accounts_total++;
                if (nodeState === "ready") route.accounts_ready++;
                if (nodeState === "cooldown" || nodeState === "model_cooldown") route.accounts_cooling++;
                route.matches.push({
                  account_id: a.id, account_name: a.name || a.id, provider: a.provider, region: a.region,
                  native_model: native, routable_model: tax.routable_id, enabled: !!a.enabled, state: nodeState,
                  tier: 1, primary: nodeState === "ready", priority: Number(a.priority) || 0,
                  weight: Number(a.weight) || 1, weight_share: 0,
                  in_flight: number(a.in_flight), max_inflight: number(a.effective_max_inflight || a.max_inflight),
                  retry_after_seconds: number(a.retry_after_seconds), requests: 0, successes: 0, failures: 0,
                  success_pct: 0, latency_avg_ms: 0, latency_samples: 0, ttfb_avg_ms: 0, ttfb_samples: 0, total_tokens: 0, tokens_reported: 0,
                });
              } else if (!existing.native_aliases) {
                existing.native_aliases = [existing.native_model, native];
              } else if (!existing.native_aliases.includes(native)) {
                existing.native_aliases.push(native);
              }
            }
          }
          for (const ms of (this.stats?.models || [])) {
            const tax = analyzeModel(ms.provider, ms.model);
            if (!tax.core_id) continue;
            const route = ensure(tax);
            if (ms.provider) route.providers.add(ms.provider);
            route.aliases.add(ms.model);
            route.requests += number(ms.requests);
            route.successes += number(ms.successes);
            route.failures += number(ms.failures);
            route.in_flight += number(ms.in_flight);
            route.total_tokens += number(ms.total_tokens);
            route.latency_avg_ms = number(ms.avg_latency_ms);
            route.latency_samples = number(ms.latency_samples);
            const done = route.successes + route.failures;
            route.success_pct = done ? route.successes / done * 100 : 0;
          }
          return [...map.values()]
            .map(r => ({
              ...r,
              providers: [...r.providers].sort(),
              aliases: [...r.aliases].sort(),
              variants: [...r.variantsMap.values()],
            }))
            .sort((a, b) => (b.requests - a.requests) || (b.accounts_ready - a.accounts_ready) || a.model.localeCompare(b.model));
        },
        get modelCategories() {
          const cats = new Map();
          for (const r of this.modelRoutes) {
            const id = r.category_id || "other";
            if (!cats.has(id)) {
              cats.set(id, { id, label: r.category_label || "其他模型", order: r.category_order ?? 70, count: 0, readyModels: 0, requests: 0 });
            }
            const c = cats.get(id);
            c.count++;
            if (number(r.accounts_ready) > 0) c.readyModels++;
            c.requests += number(r.requests);
          }
          return [...cats.values()].sort((a, b) => {
            const aHot = a.requests > 0 ? 0 : 1, bHot = b.requests > 0 ? 0 : 1;
            if (aHot !== bHot) return aHot - bHot;
            return (a.order - b.order) || a.label.localeCompare(b.label);
          });
        },
        get _baseFilteredModelRoutes() {
          const q = this.modelQuery.trim().toLowerCase();
          return this.modelRoutes.filter(r => {
            if (this.modelFilter === "active" && number(r.requests) === 0) return false;
            if (this.modelFilter === "multi" && number(r.accounts_total) < 2 && (r.aliases || []).length < 2) return false;
            if (this.modelFilter === "cooling" && number(r.accounts_cooling) === 0) return false;
            if (!q) return true;
            if (r.model.toLowerCase().includes(q) || (r.display_name || "").toLowerCase().includes(q)) return true;
            if ((r.category_label || "").toLowerCase().includes(q) || (r.subcategory || "").toLowerCase().includes(q)) return true;
            if ((r.aliases || []).some(a => a.toLowerCase().includes(q))) return true;
            if ((r.providers || []).some(p => this.providerLabel(p).toLowerCase().includes(q) || p.toLowerCase().includes(q))) return true;
            return (r.matches || []).some(m => (m.account_name || "").toLowerCase().includes(q) || (m.native_model || "").toLowerCase().includes(q));
          });
        },
        get filteredModelRoutes() {
          const base = this._baseFilteredModelRoutes;
          if (!this.selectedCategory || this.selectedCategory === "all") return base;
          const catRows = base.filter(r => (r.category_id || "other") === this.selectedCategory);
          return catRows.length || !base.length ? catRows : base;
        },
        get groupedModelTree() {
          const cats = new Map();
          for (const r of this.filteredModelRoutes) {
            const cid = r.category_id || "other";
            if (!cats.has(cid)) {
              cats.set(cid, { id: cid, label: r.category_label || "其他模型", order: r.category_order ?? 70, requests: 0, count: 0, collapsed: this.selectedCategory === "all" && !!this.collapsedCategories[cid], subMap: new Map() });
            }
            const cat = cats.get(cid);
            cat.count++;
            cat.requests += number(r.requests);
            const subName = r.subcategory || "通用";
            if (!cat.subMap.has(subName)) cat.subMap.set(subName, { name: subName, requests: 0, models: [] });
            const sub = cat.subMap.get(subName);
            sub.requests += number(r.requests);
            sub.models.push(r);
          }
          return [...cats.values()].sort((a, b) => {
            const aHot = a.requests > 0 ? 0 : 1, bHot = b.requests > 0 ? 0 : 1;
            if (aHot !== bHot) return aHot - bHot;
            return (a.order - b.order) || a.label.localeCompare(b.label);
          }).map(cat => ({
            id: cat.id, label: cat.label, requests: cat.requests, count: cat.count, collapsed: cat.collapsed,
            subcategories: [...cat.subMap.values()].sort((a, b) => (b.requests - a.requests) || a.name.localeCompare(b.name)).map(s => ({
              name: s.name,
              models: s.models.sort((a, b) => (number(b.requests) - number(a.requests)) || (number(b.accounts_ready) - number(a.accounts_ready)) || a.model.localeCompare(b.model)),
            })),
          }));
        },
        get activeModelRoute() {
          const list = this.filteredModelRoutes;
          if (!list.length) return null;
          return list.find(r => r.model === this.selectedModel) || list[0];
        },
        selectModel(modelId) { this.selectedModel = modelId; },
        selectCategory(catId) {
          this.selectedCategory = catId || "all";
          const list = this.filteredModelRoutes;
          if (list.length && !list.some(r => r.model === this.selectedModel)) {
            this.selectedModel = list[0].model;
          }
        },
        toggleCategoryCollapse(catId) {
          this.collapsedCategories = { ...this.collapsedCategories, [catId]: !this.collapsedCategories[catId] };
        },
        get allCategoriesCollapsed() {
          const list = this.groupedModelTree;
          return list.length > 0 && list.every(c => c.collapsed);
        },
        toggleAllCategories() {
          const collapse = !this.allCategoriesCollapsed;
          const next = { ...this.collapsedCategories };
          for (const c of this.groupedModelTree) next[c.id] = collapse;
          this.collapsedCategories = next;
        },
        matchStateLabel(node) {
          if (!node) return "未知";
          if (node.state === "ready") return "就绪";
          if (node.state === "catalog_pending") return "在线 · 待同步目录";
          if (node.state === "saturated") return "并发满载";
          if (node.state === "model_cooldown") return "单模型冷却" + (node.retry_after_seconds ? " · " + window.RPFMT.dur(node.retry_after_seconds) : "");
          if (node.state === "cooldown") return "整号冷却" + (node.retry_after_seconds ? " · " + window.RPFMT.dur(node.retry_after_seconds) : "");
          if (node.state === "offline") return "需配置/异常";
          if (node.state === "disabled") return "已停用";
          return "历史流水";
        },
        nodeTone(state) {
          if (state === "ready") return "b-ok";
          if (state === "catalog_pending" || state === "model_cooldown" || state === "cooldown" || state === "saturated") return "b-warn";
          if (state === "offline") return "b-err";
          return "b-off";
        },

        async reload(auto = false) {
          if (this.refreshing) return;
          this.refreshing = true;
          this.loading = !this.lastUpdated;
          this.error = "";
          try {
            const rawScope = this.filterScope || "";
            const filter = rawScope.startsWith("p:")
              ? { provider: rawScope.slice(2), account_id: "" }
              : rawScope.startsWith("a:")
                ? { provider: "", account_id: rawScope.slice(2) }
                : { provider: "", account_id: "" };
            if (typeof RP.overview === "function") {
              const hasAllStatic = this.version !== null && this.armor !== null && this.keyArmor !== null && this.schedule !== null && !this.failedSections.length;
              const includeStatic = auto && hasAllStatic ? 0 : 1;
              try {
                const snap = await RP.overview({
                  window: this.window,
                  provider: filter.provider,
                  account_id: filter.account_id,
                  include_static: includeStatic,
                  recent_limit: 8,
                });
                this.sectionErrors = {};
                this.statsError = "";
                if (snap.ready !== undefined) this.ready = snap.ready;
                if (Array.isArray(snap.accounts)) this.accounts = snap.accounts;
                if (Array.isArray(snap.recent)) this.recent = snap.recent;
                if (snap.stats) {
                  this.stats = snap.stats;
                  this.chartIndex = null;
                  this.cursorPct = null;
                  this.chartPinned = false;
                }
                if (snap.version !== undefined) this.version = snap.version;
                if (snap.armor !== undefined) this.armor = snap.armor;
                if (snap.key_armor !== undefined) this.keyArmor = snap.key_armor;
                if (snap.schedule !== undefined) this.schedule = snap.schedule;
                this.lastUpdated = new Date().toISOString();
                return;
              } catch (e) {
                this.error = e?.message || "概览同步失败";
                return;
              }
            }

            const allJobs = [
              ["version", () => RP.version(), true],
              ["ready", () => RP.readyz(), false],
              ["accounts", () => RP.listAccounts(), false],
              ["armor", () => RP.listArmor(), true],
              ["keyArmor", () => RP.keyPermissions().then(k => k.armor), true],
              ["schedule", () => RP.checkinSchedule(), true],
              ["recent", () => RP.listRequests({ limit: 8 }), false],
            ];
            const jobs = allJobs.filter(([key, , staticSection]) => !(auto && staticSection && this[key] !== null && !this.sectionErrors[key]));
            const results = await Promise.allSettled(jobs.map(([, run]) => run()));
            results.forEach((result, i) => {
              const key = jobs[i][0];
              if (result.status === "fulfilled") {
                this.sectionErrors[key] = "";
                this[key] = key === "accounts" || key === "recent" ? result.value.data || [] : result.value;
              } else {
                this.sectionErrors[key] = "读取失败";
                if (key === "accounts") this.error = result.reason?.message || "账号列表读取失败";
                else if (["ready", "keyArmor", "schedule"].includes(key)) this[key] = null;
              }
            });
            if (!this.error) this.lastUpdated = new Date().toISOString();
            await this.loadStats(this.window, this.filterScope);
          } finally {
            this.loading = false;
            this.refreshing = false;
          }
        },
        async loadStats(requested = this.window, scope = this.filterScope) {
          if (this.statsLoading) return false;
          this.statsLoading = true;
          this.statsError = "";
          const rawScope = scope || "";
          const filter = rawScope.startsWith("p:")
            ? { provider: rawScope.slice(2), account_id: "" }
            : rawScope.startsWith("a:")
              ? { provider: "", account_id: rawScope.slice(2) }
              : { provider: "", account_id: "" };
          // 新范围与筛选条件读取成功后再切换选中项，失败时仍展示原数据。
          try {
            const hasFilter = Boolean(filter.provider || filter.account_id);
            const data = hasFilter ? await RP.stats(requested, filter) : await RP.stats(requested);
            this.stats = data;
            this.window = requested;
            this.filterScope = rawScope;
            this.chartIndex = null;
            this.cursorPct = null;
            this.chartPinned = false;
            return true;
          } catch (e) {
            this.statsError = e?.message || "统计读取失败";
            return false;
          } finally {
            this.statsLoading = false;
          }
        },
        async setWindow(key) {
          if (!key || key === this.window || this.statsLoading || this.refreshing || !this.windowOptions.some(option => option.key === key)) return;
          await this.loadStats(key, this.filterScope);
        },
        async setFilterScope(scope) {
          const next = scope || "";
          if (next === this.filterScope || this.statsLoading || this.refreshing) return;
          await this.loadStats(this.window, next);
        },
        async clearFilter() {
          if (!this.filterScope) return;
          await this.setFilterScope("");
        },
        async filterByProvider(provider) {
          if (!provider || provider === "unattributed") return;
          const next = "p:" + provider;
          await this.loadStats(this.window, this.filterScope === next ? "" : next);
        },
        async clearCooldown(accountId, model = "") {
          if (!accountId || this.actionBusy) return;
          this.actionBusy = "cooldown:" + accountId;
          this.actionNotice = "";
          this.actionError = "";
          try {
            await RP.clearAccountCooldown(accountId, model);
            const accName = this.accounts.find(a => a.id === accountId)?.name || accountId;
            this.actionNotice = model ? `已解除 ${accName} 在模型 ${model} 上的冷却` : `已解除 ${accName} 的冷却状态`;
            await this.reload();
          } catch (e) {
            this.actionError = "解除冷却失败：" + (e?.message || e);
          } finally {
            this.actionBusy = "";
          }
        },
        async clearAllCooldowns() {
          const items = this.coolingItems;
          if (!items.length || this.actionBusy) return;
          this.actionBusy = "cooldown-all";
          this.actionNotice = "";
          this.actionError = "";
          try {
            const results = await Promise.allSettled(items.map(it => RP.clearAccountCooldown(it.id, "")));
            const ok = results.filter(r => r.status === "fulfilled").length;
            this.actionNotice = `已处理 ${ok}/${items.length} 个冷却账号的解冻请求`;
            await this.reload();
          } catch (e) {
            this.actionError = "批量解冻失败：" + (e?.message || e);
          } finally {
            this.actionBusy = "";
          }
        },
        async claimPendingBenefits() {
          const targets = this.pendingClaimAccounts;
          if (!targets.length || this.actionBusy) return;
          this.actionBusy = "claim-all";
          this.actionNotice = "";
          this.actionError = "";
          try {
            let ok = 0, fail = 0;
            for (const a of targets) {
              try {
                const res = await RP.checkinAccount(a.id);
                if (res?.status === "success" || res?.status === "already" || res?.ok) ok++;
                else fail++;
              } catch {
                fail++;
              }
            }
            this.actionNotice = fail
              ? `福利领取完成：${ok} 个成功/已领，${fail} 个需到「福利中心」核对明细`
              : `已一键领取全部 ${ok} 个待领账号福利`;
            await this.reload();
          } finally {
            this.actionBusy = "";
          }
        },
        async refreshQuotas(force = true) {
          const targets = this.quotaSupportedAccounts;
          if (!targets.length || this.quotaBusy) return;
          this.quotaBusy = true;
          try {
            const results = await Promise.allSettled(targets.map(a => RP.getAccountQuota(a.id, force)));
            const next = { ...this.quotas };
            results.forEach((res, i) => {
              const acc = targets[i];
              if (res.status === "fulfilled") next[acc.id] = formatQuotaSummary(res.value);
              else next[acc.id] = { state: "warn", text: res.reason?.message || "读取失败" };
            });
            this.quotas = next;
          } finally {
            this.quotaBusy = false;
          }
        },
      });
      return vm;
    },
  };

  // 只有当前可见的概览页轮询；离开、退出登录或正在读取时不再刷新。自动轮询跳过已加载的静态元数据。
  setInterval(() => {
    const app = window.RPAPP, vm = app?.overview;
    if (app?.authed && app.route === "overview" && vm?.autoRefresh && !document.hidden && !vm.refreshing && !vm.statsLoading) {
      vm.reload(true).catch(() => {});
    }
  }, 30000);
})();
