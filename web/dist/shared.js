// relaypool 控制台共享字典、模型分类与纯文本复制工具。
(function (root) {
  "use strict";

  const PROVIDER_NAMES = {
    workbuddy: "WorkBuddy",
    qoder: "Qoder",
    openai: "OpenAI",
    claude: "Claude",
    gemini: "Gemini",
    deepseek: "DeepSeek",
    codex: "Codex",
    codearts: "华为云码道",
    officeace: "果办 OfficeAce",
    "trae-intl": "Trae 国际",
    trae: "Trae 国内",
    "openai-compatible": "兼容 API",
    grok: "Grok",
    qwen: "通义千问",
    glm: "智谱 GLM",
    kimi: "Kimi",
    doubao: "豆包",
    hunyuan: "腾讯混元",
    mimo: "小米 MiMo",
    unattributed: "未分配渠道",
  };

  function providerName(id, fallback = "未分配渠道") {
    return PROVIDER_NAMES[id] || id || fallback;
  }

  function stripModelWrappers(modelId) {
    let s = String(modelId || "").trim().toLowerCase();
    const modelsMarker = s.indexOf("/models/");
    if (modelsMarker >= 0) s = s.slice(modelsMarker + 8);
    else if (s.includes("/")) s = s.slice(s.lastIndexOf("/") + 1);
    for (const p of ["us.", "eu.", "ap.", "apac.", "global."]) {
      if (s.startsWith(p) && s.length > p.length + 2) { s = s.slice(p.length); break; }
    }
    for (const p of ["anthropic.", "meta.", "mistral.", "deepseek.", "amazon.", "openai.", "google.", "cohere.", "ai21."]) {
      if (s.startsWith(p) && s.length > p.length + 2) { s = s.slice(p.length); break; }
    }
    for (const suf of ["-v1:0", "-v2:0", "-v3:0", ":free", ":thinking", ":latest", ":exacto", ":nitro", ":online", ":extended", ":floor", ":beta", ":0"]) {
      if (s.endsWith(suf) && s.length > suf.length + 2) { s = s.slice(0, -suf.length); break; }
    }
    const at = s.lastIndexOf("@");
    if (at > 2) s = s.slice(0, at);
    return s;
  }

  function classifyModel(modelId) {
    const clean = stripModelWrappers(modelId);
    if (/^(auto|default|fast|smart|balanced|reasoning|coding|code|agent|pro|mini|lite|fast-model|balanced-model|deep-model|space-bunny)$/.test(clean)) return { id: "routing", label: "智能路由档位", order: 85 };
    if (/(embed|embedding|rerank|bge-|bge\.|whisper|tts|asr)/.test(clean)) return { id: "embedding", label: "向量与语音", order: 82 };
    if (/(kling|jimeng|sora|vidu|flux|dall-e|imagen|midjourney|seedance|seedream|video|image|cogview|wanx|veo|luma|runway|hailuo)/.test(clean)) return { id: "media", label: "图像与视频", order: 80 };
    if (clean.includes("deepseek")) return { id: "deepseek", label: "DeepSeek", order: 10 };
    if (/(^|[-_/])(chatglm|glm|zhipu)/.test(clean) || clean.includes("glm")) return { id: "glm", label: "GLM · 智谱", order: 15 };
    if (clean.includes("kimi") || clean.includes("moonshot")) return { id: "kimi", label: "Kimi", order: 20 };
    if (clean.includes("hunyuan") || /^hy\d/.test(clean)) return { id: "hunyuan", label: "腾讯混元", order: 25 };
    if (clean.includes("minimax") || clean.includes("abab")) return { id: "minimax", label: "MiniMax", order: 30 };
    if (clean.includes("qwen") || clean.includes("qwq")) return { id: "qwen", label: "通义千问", order: 32 };
    if (clean.includes("claude")) return { id: "claude", label: "Claude", order: 35 };
    if (/^(gpt|o1|o3|o4|chatgpt)/.test(clean) || clean.includes("codex")) return { id: "openai", label: "OpenAI / GPT", order: 40 };
    if (clean.includes("gemini")) return { id: "gemini", label: "Gemini", order: 45 };
    if (clean.includes("grok")) return { id: "grok", label: "Grok", order: 47 };
    if (clean.includes("mimo")) return { id: "mimo", label: "小米 MiMo", order: 48 };
    if (clean.startsWith("step-") || clean.includes("stepfun")) return { id: "step", label: "阶跃星辰", order: 50 };
    if (clean.includes("doubao") || clean.includes("skylark")) return { id: "doubao", label: "豆包 · 字节", order: 52 };
    if (clean.includes("llama")) return { id: "llama", label: "Llama · Meta", order: 54 };
    if (/(mistral|mixtral|codestral|pixtral|ministral)/.test(clean)) return { id: "mistral", label: "Mistral", order: 56 };
    if (clean.includes("ernie")) return { id: "ernie", label: "文心一言", order: 58 };
    if (clean.includes("spark")) return { id: "spark", label: "讯飞星火", order: 60 };
    if (clean.includes("internlm")) return { id: "internlm", label: "书生 · 浦语", order: 62 };
    if (clean.includes("command-r") || clean.startsWith("aya-")) return { id: "cohere", label: "Cohere", order: 64 };
    if (clean.startsWith("nova-") || clean.includes("nova-pro") || clean.includes("nova-lite") || clean.includes("nova-micro")) return { id: "nova", label: "Amazon Nova", order: 66 };
    return { id: "other", label: "其他模型", order: 90 };
  }

  async function copyPlainText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(text);
        return;
      } catch { /* 回退到临时文本框选区复制 */ }
    }
    const active = document.activeElement;
    const start = active?.selectionStart;
    const end = active?.selectionEnd;
    const direction = active?.selectionDirection;
    const input = document.createElement("textarea");
    input.value = text;
    input.style.position = "fixed";
    input.style.opacity = "0";
    // 局域网 HTTP 复制不能抢走草稿焦点，失败时也必须移除临时节点。
    try {
      document.body.append(input);
      input.select();
      if (!document.execCommand("copy")) throw new Error("浏览器拒绝复制，请手动选择复制");
    } finally {
      input.remove();
      if (active?.isConnected) {
        active.focus({ preventScroll: true });
        if (typeof start === "number" && typeof end === "number" && active.setSelectionRange) {
          active.setSelectionRange(start, end, direction);
        }
      }
    }
  }

  root.RPShared = {
    PROVIDER_NAMES,
    providerName,
    stripModelWrappers,
    classifyModel,
    copyPlainText,
  };
  root.RPPROVIDER = providerName;
})(typeof window !== "undefined" ? window : globalThis);
