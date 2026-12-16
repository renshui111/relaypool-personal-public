// relaypool 控制台 — 应用入口
//
// petite-vue 0.4.x 提供声明式绑定（v-if / v-for / @click / v-model 都支持），
// 但没有组件系统，所以页面用「每页一个视图模型工厂函数 + <template v-if>」组织。
//
// 路由是手写的 hash 路由（#/overview / #/accounts ...）。

(function () {
  "use strict";

  // 语言初始化放在同源脚本中，配合内容安全策略禁止内联脚本。
  dayjs.locale("zh-cn");dayjs.extend(dayjs_plugin_relativeTime);

  const { createApp, reactive, nextTick } = window.PetiteVue;

  // ---------- 工具 ----------

  const providerNames = {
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
  function providerName(id) {
    return providerNames[id] || id || "未分配渠道";
  }
  window.RPPROVIDER = providerName;

  async function copyPlainText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(text);
        return;
      } catch { /* 回退到临时选区复制 */ }
    }
    const input = document.createElement("textarea");
    input.value = text;
    input.style.position = "fixed";
    input.style.opacity = "0";
    try {
      document.body.append(input);
      input.select();
      if (!document.execCommand("copy")) throw new Error("浏览器拒绝复制，请手动选择复制");
    } finally {
      input.remove();
    }
  }

  function buildClientSnippet(tab, baseUrl, apiKey, sampleModel) {
    const base = (baseUrl || "http://127.0.0.1:8787").replace(/\/+$/, "");
    const key = apiKey || "<你的调用密钥>";
    const model = sampleModel || "glm-5.2";
    if (tab === "claude") {
      return (
        "# Claude Code（Anthropic Messages 协议）\n" +
        'export ANTHROPIC_BASE_URL="' + base + '"\n' +
        'export ANTHROPIC_AUTH_TOKEN="' + key + '"\n' +
        'export ANTHROPIC_MODEL="' + model + '"'
      );
    }
    if (tab === "openai") {
      return (
        "# Codex / OpenAI SDK / 通用客户端\n" +
        'export OPENAI_BASE_URL="' + base + '/v1"\n' +
        'export OPENAI_API_KEY="' + key + '"'
      );
    }
    if (tab === "curl") {
      return (
        'curl -sS "' + base + '/v1/chat/completions" \\\n' +
        '  -H "Authorization: Bearer ' + key + '" \\\n' +
        '  -H "Content-Type: application/json" \\\n' +
        "  -d '{\"model\":\"" + model + "\",\"messages\":[{\"role\":\"user\",\"content\":\"你好\"}]}'"
      );
    }
    return (
      "客户端 Base URL（OpenAI 兼容）：" + base + "/v1\n" +
      "Chat Completions：" + base + "/v1/chat/completions\n" +
      "OpenAI Responses：" + base + "/v1/responses\n" +
      "Anthropic Messages：" + base + "/v1/messages\n" +
      "模型目录查询：" + base + "/v1/models"
    );
  }

  const fmt = {
	validTime(s) {
	  if (!s || typeof s !== "string" || s.startsWith("0001-01-01")) return false;
	  return Number.isFinite(Date.parse(s));
	},
	authType(t) {
	  if (t === "oauth") return "OAuth 登录态";
	  if (t === "api_key") return "API 密钥";
	  return t || "未标注";
	},
	credExpiry(s) {
	  if (!this.validTime(s)) return "未记录或长期有效";
	  const remainSec = Math.floor((Date.parse(s) - Date.now()) / 1000);
	  if (remainSec <= 0) return "已过期（" + this.timeFull(s) + "）";
	  return "剩 " + this.dur(remainSec) + "（" + this.time(s) + "）";
	},
	credExpiringSoon(s) {
	  if (!this.validTime(s)) return "";
	  const remainSec = Math.floor((Date.parse(s) - Date.now()) / 1000);
	  if (remainSec <= 0) return "expired";
	  if (remainSec <= 86400) return "soon";
	  return "";
	},
	accountStatus(account) {
	  if(!account.enabled)return "已停用";
      if(account.catalog_auth_failed)return "目录鉴权失败";
	  if(account.status==="cooldown")return "冷却中";
	  if(account.ready===false)return "凭证异常";
	  if(account.verification_state==="verified")return "已验证";
      if(account.verification_state==="models_only")return "仅有模型列表";
      if(account.ready===true && !account.verification_state)return "就绪";
	  if(account.has_credential)return "待验证";
	  return "未配置";
	},
    time(s) {
      if (!s) return "—";
      const d = window.dayjs ? dayjs(s) : new Date(s);
      if (window.dayjs) return d.format("MM-DD HH:mm:ss");
      return d.toLocaleString();
    },
    timeFull(s) {
      if (!s) return "—";
      return window.dayjs ? dayjs(s).format("YYYY-MM-DD HH:mm:ss") : new Date(s).toLocaleString();
    },
    ago(s) {
      if (!s) return "—";
      return window.dayjs ? dayjs(s).fromNow() : new Date(s).toLocaleString();
    },
    ms(v) {
      if (v === null || v === undefined) return "—";
      if (v < 1000) return v + " ms";
      return (v / 1000).toFixed(2) + " s";
    },
    tokens(v) {
      // token 字段可能缺失：显示 — 而不是 0（未知 ≠ 零消耗）
      if (v === null || v === undefined) return "—";
      return String(v);
    },
    bytes(v) {
      if (v === null || v === undefined) return "—";
      if (v < 1024) return v + " B";
      if (v < 1024 * 1024) return (v / 1024).toFixed(1) + " KB";
      return (v / 1024 / 1024).toFixed(1) + " MB";
    },
    dur(sec) {
      if (sec === null || sec === undefined) return "—";
      if (sec < 60) return Math.ceil(sec) + " 秒";
      if (sec < 3600) return Math.floor(sec / 60) + " 分 " + Math.ceil(sec % 60) + " 秒";
      return Math.floor(sec / 3600) + " 时 " + Math.floor((sec % 3600) / 60) + " 分";
    },
    // compact renders a large count the way an operator scans it: 1.3k / 396M.
    compact(v) {
      if (v === null || v === undefined) return "—";
      const n = Number(v);
      if (!isFinite(n)) return "—";
      const abs = Math.abs(n);
      if (abs >= 1e9) return (n / 1e9).toFixed(1).replace(/\.0$/, "") + "B";
      if (abs >= 1e6) return (n / 1e6).toFixed(1).replace(/\.0$/, "") + "M";
      if (abs >= 1e3) return (n / 1e3).toFixed(1).replace(/\.0$/, "") + "k";
      return String(Math.round(n));
    },
    // pct renders a 0-100 number with one decimal, dropping a trailing .0.
    pct(v) {
      if (v === null || v === undefined) return "—";
      const n = Number(v);
      if (!isFinite(n)) return "—";
      return n.toFixed(1).replace(/\.0$/, "") + "%";
    },
    // latency renders a millisecond duration at a readable scale.
    latency(ms) {
      if (ms === null || ms === undefined || !isFinite(Number(ms))) return "—";
      const n = Number(ms);
      if (n <= 0) return "—";
      if (n < 1000) return Math.round(n) + "ms";
      return (n / 1000).toFixed(1).replace(/\.0$/, "") + "s";
    },
  };
  window.RPFMT = fmt;

  function esc(s) {
    return String(s === null || s === undefined ? "" : s).replace(/[&<>"']/g, (c) => {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  window.RPESC = esc;

  // 访问模式徽标
  function accessBadge(mode) {
    return { cls: "b-ok", label: "本机模式" };
  }
  window.RPACCESS = accessBadge;

  // ---------- 应用状态 ----------

  const LS_THEME = "relaypool.theme";
  const themeOrder = ["dark", "light", "system"];
  const themeLabels = { dark: "深空暗色", light: "冰川浅色", system: "跟随系统" };
  function readThemeMode() {
    try {
      const v = localStorage.getItem(LS_THEME);
      return themeOrder.includes(v) ? v : "dark";
    } catch {
      return "dark";
    }
  }
  function resolveTheme(mode) {
    if (mode === "light" || mode === "dark") return mode;
    try {
      return window.matchMedia && window.matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark";
    } catch {
      return "dark";
    }
  }
  function applyDocumentTheme(mode) {
    const resolved = resolveTheme(mode);
    try {
      if (document && document.documentElement) {
        document.documentElement.dataset.theme = resolved;
      }
      const meta = document && document.querySelector ? document.querySelector('meta[name="theme-color"]') : null;
      if (meta) meta.setAttribute("content", resolved === "dark" ? "#080c14" : "#f3f6fc");
    } catch {}
    return resolved;
  }
  const initialThemeMode = readThemeMode();
  const initialResolvedTheme = applyDocumentTheme(initialThemeMode);

  const app = reactive({
    // 路由
    route: "overview",
    routeParam: null,
    get pageTitle() { return ({overview:'概览',chat:'聊天',accounts:'账号池',account:'账号详情',benefits:'福利中心',armor:'破甲预设',logs:'请求日志',keys:'API 密钥',settings:'连接设置'})[this.route] || '工作台'; },

    // 主题
    themeMode: initialThemeMode,
    resolvedTheme: initialResolvedTheme,
    get themeLabel() { return themeLabels[this.themeMode] || "深空暗色"; },
    setTheme(mode) {
      const next = themeOrder.includes(mode) ? mode : "dark";
      this.themeMode = next;
      try { localStorage.setItem(LS_THEME, next); } catch {}
      this.resolvedTheme = applyDocumentTheme(next);
    },
    cycleTheme() {
      const idx = themeOrder.indexOf(this.themeMode);
      this.setTheme(themeOrder[(idx + 1) % themeOrder.length]);
    },

    // 连接状态
    authed: false,
    conn: {
      health: null,       // /healthz 的返回
      access: null,       // /admin/access 的返回
      accessBadge: null,
      connError: "",
      checking: false,
    },

    // 全局弹层
    modal: {
      open: false,
      title: "",
      html: "",
      wide: false,
      footer: null, // {confirmText, danger, onConfirm}
    },
    toast: { open: false, text: "", ok: true },

    // 各页面的视图模型（onPageEnter 时填充）
    overview: null,
    chat: null,
    accounts: null,
    accountDetail: null,
    armor: null,
    keys: null,
    logs: null,
    settings: null,
    benefits: null,
  });

  // ---------- 全局动作 ----------

  window.RPAPP = app;
  app.announcements = RPAnnouncements.createVM(reactive,nextTick);

  function go(route, param) {
    location.hash = param ? "#/" + route + "/" + param : "#/" + route;
  }
  app.go = go;

  function toast(text, ok) {
    app.toast.open = true;
    app.toast.text = text;
    app.toast.ok = ok !== false;
    clearTimeout(toast._t);
    toast._t = setTimeout(() => (app.toast.open = false), 2600);
  }
  app.toastMsg = toast;

  // 错误统一转成用户可读的 toast + console
  function reportErr(e, prefix) {
    const msg = (prefix ? prefix + "：" : "") + (e && e.message ? e.message : String(e));
    toast(msg, false);
    console.warn("[console]", e);
  }
  app.reportErr = reportErr;

  function closeModal() {
    app.modal.open = false;
    app.modal.html = "";
    app.modal.wide = false;
    app.modal.footer = null;
  }
  app.closeModal = closeModal;

  // ---------- 连接与鉴权 ----------

  // 退出、换连接或更新一轮检查后，旧结果不能恢复或覆盖当前身份。
  let connectionRevision = 0;
  function invalidateConnectionChecks() { connectionRevision++; app.conn.checking = false; }
  async function checkConnection() {
    const c = app.conn;
    const revision=++connectionRevision,base=RP.baseUrl(),credential=RP.key.value;
    const current=()=>revision===connectionRevision&&base===RP.baseUrl()&&credential===RP.key.value;
    c.checking = true;
    c.connError = "";
    try {
      // The health probe needs no credential, so it also answers "is the
      // backend even reachable" when no key is configured yet.
      const health = await RP.healthz();
      if(!current())return;
      c.health = health;
    } catch (e) {
      if(!current())return;
      app.authed = false;
      c.access = null;
      c.accessBadge = null;
      c.health = null;
      c.connError = "后端不可达（" + RP.baseUrl() + "）";
      c.checking = false;
      return;
    }
    // Validating the key is only meaningful if one is configured. Probing
    // without one would just produce a 401 the browser reports as a console
    // error, which looks like a defect in a page that has nothing to hide.
    if (!RP.key.value) {
      app.authed = false;
      c.access = null;
      c.accessBadge = null;
      c.connError = "";
      c.checking = false;
      return;
    }
    try {
      const access = await RP.access();
      if(!current())return;
      c.access = access;
      c.accessBadge = accessBadge(c.access.mode);
      app.authed = true;
    } catch (e) {
      if(!current())return;
      app.authed = false;
      c.access = null;
      c.accessBadge = null;
      if (e.status === 401) {
        c.connError = "API Key 无效或缺失";
      } else {
        c.connError = e.message;
      }
    } finally {
      if(current())c.checking = false;
    }
  }
  app.checkConnection = checkConnection;

  app.logout = function (reason) {
    app.announcements.reset();
    if(app.benefits)app.benefits.dispose();
    invalidateConnectionChecks();
    navGeneration++;
    // 退出时释放聊天高度观察器；视图移除可能发生在会话对象清空之后。
    if(app.chat){app.chat.stop();app.chat.unmounted();}
    if(app.accounts){app.accounts.stopTests();app.accounts.login?.stopPolling();}
    if(app.accountDetail){app.accountDetail.stopProbe?.();app.accountDetail.relogin?.close?.();}
    RP.key.value = "";
    if(app.gate)app.gate.keyInput="";
    RP.saveSettings();
    app.authed = false;
    app.conn.connError = "";
    app.conn.access = null;
    // Clearing the key drops back to the login gate; the view models are reset
    // so a later login with a different key cannot show the previous session's
    // cached data.
    app.overview = null;
    app.chat = null;
    app.accounts = null;
    app.accountDetail = null;
    app.armor = null;
    app.keys = null;
    app.logs = null;
    app.settings = null;
    app.benefits = null;
    if (typeof reason === "string" && reason) {
      if (app.gate) app.gate.error = reason;
      toast(reason, false);
    } else {
      toast("已清除本机保存的 Key");
    }
  };

  if (typeof RP.setOnUnauthorized === "function") {
    RP.setOnUnauthorized(() => {
      if (app.authed) {
        app.logout("当前管理密钥已失效或被撤销，请重新输入有效管理密钥");
      }
    });
  }

  // ---------- 路由 ----------

  const routes = {
    benefits: "benefits",
    overview: "overview",
    chat: "chat",
    accounts: "accounts",
    account: "accountDetail",
    armor: "armor",
    keys: "keys",
    logs: "logs",
    settings: "settings",
  };

  function parseHash() {
    const raw = location.hash.replace(/^#\/?/, "");
    const qIdx = raw.indexOf("?");
    const pathPart = qIdx >= 0 ? raw.slice(0, qIdx) : raw;
    const queryPart = qIdx >= 0 ? raw.slice(qIdx + 1) : "";
    const parts = pathPart.split("/").filter(Boolean);
    const name = routes[parts[0]] ? parts[0] : "overview";
    const query = {};
    if (queryPart) {
      for (const [k, v] of new URLSearchParams(queryPart)) {
        query[k] = v;
      }
    }
    return { name, param: parts[1] ? decodeURIComponent(parts[1]) : null, query };
  }

  // ---------- 路由 ----------
  //
  // ONE handler for every navigation, registered exactly once.
  //
  // WHY THIS MATTERS (a real freeze that was fixed here): the page previously
  // registered TWO hashchange listeners, so every navigation ran the route logic
  // twice. Two passes meant two concurrent loads, and whichever finished last
  // won -- often the older one. The user saw a click that appeared to do nothing
  // and then showed the wrong page.
  //
  // The generation counter below makes a superseded navigation unable to apply:
  // each run captures its own generation and aborts if the route has moved on.
  //
  // ORDERING RULE, which is what keeps petite-vue from throwing: `app.route` is
  // assigned only AFTER the target view model has its data. petite-vue patches
  // the DOM as soon as the route changes, and if a `v-for` list is still empty
  // (or is replaced in the same tick as the guard flips) it can be left holding
  // a null anchor and throw "Cannot read properties of null (reading
  // 'insertBefore')". That throw aborts the patch midway, which is exactly the
  // half-rendered, unresponsive state this file used to exhibit.
  let navGeneration = 0;

  async function navigate() {
    if (!app.authed) return;

    const target = parseHash();
    if(target.name!=="benefits"&&app.benefits)app.benefits.dispose();
    const generation = ++navGeneration;
    const vmKey = routes[target.name];
    if (!vmKey) return;

    // Construct the view model on first visit; this is the only place they are
    // created, so a route cannot be reachable without a view model.
    ensureVM(target.name);
    const vm = app[vmKey];
    if (!vm) return;

    if (target.name !== "account" && app.accountDetail) {
      app.accountDetail.stopProbe?.();
      app.accountDetail.relogin?.close?.();
    }
    if (vmKey === "logs" && typeof vm.applyRouteQuery === "function") {
      vm.applyRouteQuery(target.query);
    }

    if (vmKey === "accountDetail") {
      // Show the page immediately, including slow and failed requests.
      if (app.route !== "account" || vm.acc?.id !== target.param) {
        vm.stopProbe?.();
        vm.relogin?.close?.();
        app.routeParam = target.param;
        const ready = vm.init(target.param);
        app.route = "account";
        await ready;
      }
      return;
    }

    if (vm.reload) {
      try {
        await vm.reload();
      } catch (e) {
        reportErr(e, "加载失败");
      }
    }
    if (generation !== navGeneration) return; // superseded
    if (vmKey === "chat" && typeof vm.applyRouteQuery === "function" && target.query && Object.keys(target.query).length) {
      vm.applyRouteQuery(target.query);
    }
    app.route = target.name;
    app.routeParam = target.param;
  }
  app.navigate = navigate;

  window.addEventListener("hashchange", () => {
    navigate();
  });

  // ---------- 各页面视图模型 ----------

  // ===== 概览 =====
  // 概览独立管理展示状态，保持原路由和管理接口不变。
  function newOverviewVM() { return RPOverview.createVM(reactive); }

  // Open a blank tab during the click, before the asynchronous login request.
  // Never pass an opener reference or the console URL to the provider.
  async function launchLogin(L, request) {
    if(L.starting || L.loginId || !L.open)return;
    const epoch=L._epoch;
    L.starting=true;L.error="";L.popupBlocked=false;
    let tab=null, pending="";
    try {
      if(!["muse-app","muse-code"].includes(request.provider)){
        try {
          tab=window.open("about:blank","_blank");
          if(tab){
            tab.opener=null;
            const meta=tab.document.createElement("meta");
            meta.name="referrer";meta.content="no-referrer";tab.document.head.append(meta);
            tab.document.body.textContent="正在准备授权页面…";
          }
        }catch{tab?.close();tab=null;}
      }
      const r=await RP.startLogin(request);
      pending=r.login_id;
      if(L._epoch!==epoch || !L.open)return;
      const url=new URL(r.auth_url);
      if(!pending || !["https:","http:"].includes(url.protocol) || url.username || url.password)
        throw Error("授权服务返回了无效的登录地址");
      L.form.client_secret="";
      if("proxy_url" in L.form)L.form.proxy_url="";
      L.loginId=pending;pending="";L.authUrl=url.href;L.mode=r.mode || "device";
      L.userCode=r.user_code || "";L.callbackURI=r.callback_url || "";
      L.step="wait";L._interval=Math.max(2000,Number(r.poll_interval_seconds || 3)*1000);
      L._deadline=Date.now()+Number(r.expires_in_seconds || 600)*1000;
      L.progress="";L.loginLink="";L.startPolling();
      if(L.mode!=="local_browser"){
        L.popupBlocked=true;
        if(tab && !tab.closed){
          try{tab.location.replace(L.authUrl);tab=null;L.popupBlocked=false;}catch{}
        }
      }
    }catch(e){
      if(L._epoch===epoch){L.error=e.message || "启动授权失败";if(request.provider==="grok")L.advanced=true;}
    }finally{
      if(pending)RP.cancelLogin(pending).catch(()=>{});
      tab?.close();
      if(L._epoch===epoch)L.starting=false;
    }
  }

  // ===== 账号列表 =====
  function newAccountsVM() {
    // A fresh form object. Kept as a factory so "cancel" and the first open
    // both start from the same defaults; the form previously started as {}
    // and only became complete after a cancel, so the first submit threw.
    function blankForm() {
      return {
        name: "",
        provider: "workbuddy",
        region: "cn",
        weight: 50,
        max_inflight: 0,
        priority: 50,
        quota_scope: "account",
        quota_group: "",
        proxy_url: "",
        api_base_url: "",
        api_key: "",
        api_models: "",bridgeAccount:"",
		endpoint_url: "",
		workspace_id: "",
        auto_checkin: false,
        drop_system_prompt: true,
        enabled: true,
        credential: "",
        auth_type: "oauth", rawJSON:false,
        project_id: "",
        client_id: "",
        client_secret: "",
		trae_variant: "solo",
		trae_scene: "solo_work_lite",
      };
    }

    function readViewMode() {
      try { return localStorage.getItem("relaypool.accounts.viewMode") === "table" ? "table" : "cards"; }
      catch { return "cards"; }
    }

    return reactive({
      loading: true,
      error: "",
      list: [],
      createOpen: false,
      creating: false,
      onboardTab: "login",
      testPanelOpen: false,
      cooldownBusyMap: {},
      selectedIds: [],
      batchBusy: false,
      viewMode: readViewMode(),
      setViewMode(mode) {
        this.viewMode = mode === "table" ? "table" : "cards";
        try { localStorage.setItem("relaypool.accounts.viewMode", this.viewMode); } catch {}
      },
      isSelected(id) { return this.selectedIds.includes(id); },
      toggleSelect(id) {
        this.selectedIds = this.selectedIds.includes(id)
          ? this.selectedIds.filter(x => x !== id)
          : [...this.selectedIds, id];
      },
      get allVisibleSelected() {
        return this.visibleList.length > 0 && this.visibleList.every(a => this.selectedIds.includes(a.id));
      },
      toggleSelectVisible() {
        if (this.allVisibleSelected) {
          const vis = new Set(this.visibleList.map(a => a.id));
          this.selectedIds = this.selectedIds.filter(id => !vis.has(id));
        } else {
          const set = new Set(this.selectedIds);
          for (const a of this.visibleList) set.add(a.id);
          this.selectedIds = [...set];
        }
      },
      clearSelection() { this.selectedIds = []; },
      identityLabel(a) { return RPAccounts.identityLabel(a); },
      async runBatch(action) {
        if (this.batchBusy || !this.selectedIds.length) return;
        this.batchBusy = true;
        try {
          const r = await RP.batchAccounts({ ids: this.selectedIds, action });
          const labels = { enable: "批量启用", disable: "批量停用", clear_cooldown: "批量解除冷却", delete: "批量删除" };
          const baseMsg = (labels[action] || "批量操作") + "完成：已处理 " + (r?.affected ?? 0) + " 个";
          toast(r?.skipped ? baseMsg + "，跳过 " + r.skipped + " 个" : baseMsg);
          if (action === "delete") this.selectedIds = [];
          await this.reload();
        } catch (e) { reportErr(e, "批量操作失败"); }
        finally { this.batchBusy = false; }
      },
      confirmBatchDelete() {
        if (!this.selectedIds.length || this.batchBusy) return;
        const count = this.selectedIds.length;
        app.modal.open = true;
        app.modal.wide = false;
        app.modal.title = "批量删除账号";
        app.modal.html =
          '<p class="mt0">确认删除已选中的 <b>' + count + '</b> 个账号？</p>' +
          '<p class="dim" style="font-size:12.5px">关联凭证与运行状态将一并清除，不可恢复。</p>';
        app.modal.footer = {
          confirmText: "删除 " + count + " 个账号",
          danger: true,
          onConfirm: async () => {
            closeModal();
            await this.runBatch("delete");
          },
        };
      },
      get onboardOpen() { return this.login.open || this.createOpen; },
      form: blankForm(),
      providers: [],
      query: "",
      providerFilter: "",
      regionFilter: "",
      stateFilter: "",
      sortMode: "created",
      get visibleList(){return RPAccounts.filter(this.list,{query:this.query,provider:this.providerFilter,region:this.regionFilter,state:this.stateFilter,sort:this.sortMode});},
      get summary(){return RPAccounts.summary(this.list);},
      get availableProviders(){return this.providers.filter(p=>this.list.some(a=>a.provider===p.id));},
      providerCount(providerId){return this.list.filter(a=>a.provider===providerId).length;},
      toggleStateCard(target){this.stateFilter = this.stateFilter === target ? "" : target;},
      quotaProgress(acc){return RPAccounts.quotaProgress(acc?.quota);},
      slotBlocks(acc){
        const max = Math.max(1, Math.min(6, Number(acc?.effective_max_inflight || acc?.max_inflight) || 4));
        const used = Math.max(0, Math.min(max, Number(acc?.in_flight) || 0));
        return Array.from({length:max}, (_, idx) => ({ idx, on: idx < used }));
      },
      resultByAccount(id){
        for(let i=this.testResults.length-1; i>=0; i--){
          if(this.testResults[i]?.id === id) return this.testResults[i];
        }
        return null;
      },
      async clearCooldown(acc){
        if(!acc || this.cooldownBusyMap[acc.id])return;
        this.cooldownBusyMap = { ...this.cooldownBusyMap, [acc.id]: true };
        try{
          await RP.clearAccountCooldown(acc.id, "");
          toast("已解除 " + (acc.name || acc.id) + " 的冷却状态");
          await this.reload();
        }catch(e){reportErr(e,"解除冷却失败");}
        finally{this.cooldownBusyMap = { ...this.cooldownBusyMap, [acc.id]: false };}
      },
      clearFilters(){this.query="";this.providerFilter="";this.regionFilter="";this.stateFilter="";this.sortMode="created";},
      quotaBusy: false,
      quotaPending: false,
      quotaPendingForce: false,
      quotaBase: "",
      quotaLabel(a){return RPQuota.label(a.quota || (!a.quota_supported ? {state:"unsupported"} : null));},
      async refreshQuotas(refresh=false){
        // 测试或保存期间已有查询在途时，合并下一次刷新，避免主动刷新被丢弃。
        if(this.quotaBusy){this.quotaPending=true;this.quotaPendingForce ||= refresh;return;}
        this.quotaBusy=true;
        const base=RP.baseUrl();
        this.quotaBase=base;
        for(const a of this.list)if(a.quota_supported && !a.has_credential)a.quota={state:"unknown",message:"尚未配置凭证"};
        const queue=this.list.filter(a=>a.has_credential && (refresh || (a.quota_supported && !a.quota))).map(a=>a.id);
        try{
          if(!queue.length)return;
          if(typeof RP.batchAccountQuotas==="function"){
            try{
              const r=await RP.batchAccountQuotas(queue,refresh);
              if(RP.baseUrl()===base && r && r.data){
                for(const id of queue){
                  const a=this.list.find(x=>x.id===id);
                  if(a && r.data[id])a.quota=r.data[id];
                }
              }
              return;
            }catch(e){
              if(e && (e.status===404 || e.status===405)){}else{
                if(RP.baseUrl()===base){
                  for(const id of queue){
                    const a=this.list.find(x=>x.id===id);
                    if(a)a.quota={state:"error",message:"额度读取失败，请刷新重试"};
                  }
                }
                return;
              }
            }
          }
          const worker=async()=>{while(queue.length){const id=queue.shift();if(RP.baseUrl()!==base)break;let quota;try{quota=await RP.getAccountQuota(id,refresh);}catch{quota={state:"error",message:"额度读取失败，请刷新重试"};}if(RP.baseUrl()===base){const a=this.list.find(a=>a.id===id);if(a)a.quota=quota;}}};
          await Promise.all([worker(),worker()]);
        }finally{this.quotaBusy=false;if(this.quotaPending){const force=this.quotaPendingForce;this.quotaPending=false;this.quotaPendingForce=false;this.refreshQuotas(force);}}
      },
      checkinSaving: {},
      checkinSchedule: null,
      scheduleError: "",
      get scheduleText() {
        const schedule=this.checkinSchedule;
        if(!schedule)return this.scheduleError || "正在读取自动领取计划…";
        if(!schedule.enabled)return "后台自动领取已关闭，账号开关暂不执行；请在部署配置中启用后台领取。";
        const hours=(schedule.hours || []).map(h=>String(h).padStart(2,"0")+":00").join("、");
        return hours ? "自动领取：每天 "+hours+"（"+schedule.timezone+"，UTC"+schedule.utc_offset+"）。成功后本周期不重复；仅执行已启用且打开账号开关的渠道。" : "后台没有设置领取时刻，请在部署配置中设置。";
      },
      testBusy: false,
      testController: null,
      testResults: [],
      testTotal: 0,
      testModel: "",
      testError: "",
      stopTests(){if(this.testController)this.testController.abort();},
      async testAccounts(id,filtered=false){
        if(this.testBusy)return;
        const ids=id?[id]:filtered?this.visibleList.map(a=>a.id):[];
        if(filtered && !ids.length)return;
        this.testPanelOpen=true;
        this.testBusy=true;this.testError="";this.testResults=[];this.testTotal=0;this.testController=new AbortController();
        try {
          await RP.stream("/admin/accounts/test",{ids,model:this.testModel.trim()},event=>{
            if(event.type==="start")this.testTotal=event.total;
            if(event.type==="result")this.testResults.push(event.result);
          },this.testController.signal);
        }catch(e){this.testError=e.name==="AbortError"?"已停止，已完成的结果保留":e.message;}
        finally{this.testBusy=false;this.testController=null;await this.reload({refreshQuota:true});}
      },
      preview: null,
      previewBusy: false,
      previewEpoch: 0,
      clearPreview() {
        this.previewEpoch++;
        this.preview=null;
        this.previewBusy=false;
      },
      get onboardingProviders() {
        return this.onboardTab==="api" ? this.providers.filter(p=>p.auth_types.includes("api_key")) : this.providers;
      },
      modelSelected(id) {
        return this.form.api_models.split(/[\s,，]+/).includes(id);
      },
      togglePreviewModel(id) {
        const selected=new Set(this.form.api_models.split(/[\s,，]+/).filter(Boolean));
        if(selected.has(id))selected.delete(id);else selected.add(id);
        this.form.api_models=[...selected].join(", ");
      },
      async previewAccount(tryCatalog=false) {
        if (this.previewBusy) return;
        const f=this.form, base=RP.baseUrl(), epoch=++this.previewEpoch;
        this.previewBusy=true;
        this.preview=null;
        const current=()=>epoch===this.previewEpoch && f===this.form && base===RP.baseUrl();
        try {
          const probe=tryCatalog&&this.selectedProvider.catalog_probe&&this.usesAPIKey;
          const credential=RPAccounts.buildCredential(f,probe?{...this.selectedProvider,models_required:false}:this.selectedProvider);
          if(!credential)throw Error("检查前请先填写凭证");
          const data=await RP.previewAccount({provider:f.provider,proxy_url:f.proxy_url,region:f.region,auth_type:f.rawJSON?"":f.auth_type,credential,
            query_catalog:!!probe || (this.usesAPIKey && !this.selectedProvider.models_required)});
          if(current())this.preview=data;
        } catch(e) {
          if(current())this.preview={state:"error",message:e.message||"检查失败"};
        } finally {if(current())this.previewBusy=false;}
      },
      selectRegion(){
        this.clearPreview();
        this.form.api_key="";this.form.credential="";
        const endpoints=this.selectedProvider.endpoints||[];
        const site=endpoints.find(e=>e.region===this.form.region);
        if(site && !endpoints.some(e=>e.url===this.form.endpoint_url && e.region===this.form.region)){
          this.form.endpoint_url=site.url;
          this.selectEndpoint();
        }
      },
      get selectedProvider() {return this.providers.find(p=>p.id===this.form.provider) || {auth_types:["oauth"],note:""};},
      get usesAPIKey() {return !this.form.rawJSON && this.form.provider!=="workbuddy" && this.form.auth_type==="api_key";},
	  get providerRegions() {return this.selectedProvider.regions || ["cn","global"];},
	  get credentialExample() {
		if(this.form.provider==="openai-compatible"&&this.form.rawJSON)return '{"gateway":"newapi","base_url":"https://本人网关/v1","api_key":"推理密钥","checkin_user_id":123,"checkin_user_token":"仅签到需要的本人用户令牌"}';
        if(this.form.provider==="codearts")return '{"access_key":"本人临时AK","secret_key":"本人临时SK","security_token":"本人安全令牌","expires_at":"实际到期时间，例如 2026-11-04T12:00:00Z"}';
		if(this.form.provider==="officeace")return '{"model_app_key":"本人应用Key","model_app_secret":"本人应用Secret","model_base_url":"https://账号下发的模型网关/v2"}';
		if(this.form.provider==="trae-intl")return '{"region":"global","access_token":"本人国际令牌","refresh_token":"本人国际刷新令牌","uid":"本人账号ID","referer_origin":"https://work.trae.ai","timezone":"Asia/Shanghai","models":["auto"]}';
		if(this.form.provider==="qoder")return '{"auth":{"accessToken":"本人令牌","refreshToken":"drt-本人刷新令牌","region":"cn"},"account":{"uid":"本人账号ID"}}';
		if(this.form.provider==="trae")return '{"access_token":"本人令牌","uid":"本人账号ID","machine_id":"原设备标识","device_id":"原设备ID","variant":"solo","scene":"solo_work_lite"}';
		return '粘贴本人客户端导出的完整 JSON';
	  },

      selectProvider() {
        this.form.proxy_url="";
        this.clearPreview();
        this.form.rawJSON=false;this.form.auto_checkin=false;
        const p=this.selectedProvider;
        this.form.auth_type=this.onboardTab==="manual" && p.auth_types.includes("oauth") ? "oauth" : p.auth_types[0];
        this.form.api_base_url=p.default_base_url || "";
		this.form.endpoint_url=p.default_base_url || "";this.form.workspace_id="";
        this.form.api_key="";this.form.credential="";this.form.api_models="";this.form.bridgeAccount="";
        this.form.project_id="";this.form.client_id="";this.form.client_secret="";
		this.form.trae_variant="solo";this.form.trae_scene="solo_work_lite";
        const selected=this.form.provider;
        const region=p.default_region || (["workbuddy","deepseek"].includes(selected)?"cn":"global");
        // 先更新地区选项，再更新选中值，防止单地区渠道沿用上一个渠道的空选中状态。
        nextTick(() => { if(this.form.provider===selected)this.form.region=region; });
        this.form.drop_system_prompt=this.form.provider==="workbuddy";
      },

	  selectEndpoint() {
		const endpoint=(this.selectedProvider.endpoints || []).find(e=>e.url===this.form.endpoint_url);
		if(endpoint){
          this.clearPreview();
          if(this.form.api_base_url!==endpoint.url){this.form.api_key="";this.form.credential="";}
          this.form.api_base_url=endpoint.url;this.form.region=endpoint.region;
        }
	  },

      async importCredentialFile(ev) {
        const file=ev.target.files && ev.target.files[0];if(!file)return;
        try {
          if(file.size>1024*1024)throw new Error("凭证文件不能超过 1 MB");
          const form=this.form, family=form.provider;
          const text=await file.text();
          if(form!==this.form||family!==form.provider)return;
          this.clearPreview();
          let parsed;try{parsed=JSON.parse(text);}catch{throw new Error("凭证文件不是合法 JSON，请检查文件格式");}
          if(!parsed || typeof parsed!=="object" || Array.isArray(parsed))throw new Error("请选择 JSON 凭证对象");
          // 导入文件先验证会进入界面的字段，避免错误类型让表单渲染中断。
          for(const field of ["base_url","project_id"])if(parsed[field]!=null && typeof parsed[field]!=="string")throw new Error("凭证中的地址和项目 ID 必须是文本");
          if(parsed.models!=null && (!Array.isArray(parsed.models) || parsed.models.some(model=>typeof model!=="string")))throw new Error("凭证中的模型列表必须是文本数组");
          const kind=RPAccounts.credentialKind(parsed);
          if(parsed.gateway||parsed.mode==="bedrock"||parsed.type==="service_account"||parsed.usage_cookie){
            if(this.onboardTab!=="manual")throw Error("云服务和用量会话请在手动导入中选择完整 JSON");
            this.form.rawJSON=true;
          }
          if((this.onboardTab==="api" && kind.auth_type!=="api_key") || !this.selectedProvider.auth_types.includes(kind.auth_type))throw new Error("该文件凭证类型与所选渠道不符，请选择对应的 API 密钥或登录态渠道");
          const inferredRegion=RPAccounts.region(parsed,this.form.provider);
          if(inferredRegion && !this.providerRegions.includes(inferredRegion))throw new Error("该文件地区与所选渠道不符，请改选对应的国内或国际渠道");
          this.form.credential=text;this.form.auth_type=kind.auth_type;
          if(kind.auth_type==="api_key"){
            this.form.api_key=kind.key;
            const site=this.selectedProvider.endpoints?.find(e=>e.region===(inferredRegion||this.form.region));
            this.form.api_base_url=parsed.base_url || (inferredRegion && site?.url) || this.form.api_base_url || this.selectedProvider.default_base_url || "";
            const match=this.selectedProvider.endpoints?.find(e=>e.url===this.form.api_base_url);
            this.form.endpoint_url=match?.url||"";
            if(match)this.form.region=match.region;
          }
          else this.form.api_key="";
          if(inferredRegion)this.form.region=inferredRegion;
          if(parsed.project_id)this.form.project_id=parsed.project_id;
          this.form.bridgeAccount=parsed.bridge_account_id||"";
          this.form.api_models=(parsed.models||[]).join(", ");
		  if(["qoder","trae","trae-intl"].includes(this.form.provider)) {
			const auth=parsed.auth || parsed;
			if(this.form.provider==="trae") {
			  this.form.trae_variant=auth.variant || parsed.variant || "solo";
			  this.form.trae_scene=auth.scene || parsed.scene || "solo_work_lite";
			}
			const region=auth.region || parsed.region;
			if(this.form.provider==="trae-intl" && ["US","US-East","SG"].includes(region))this.form.region="global";
		  }
          toast("凭证已读入表单，点击创建后才会保存");
        } catch(e) {reportErr(e,"读取凭证失败");} finally {ev.target.value="";}
      },

      async reload(options={}) {
        const vm = this;
        vm.loading = true;
        vm.error = "";
        let scheduleLoaded = false;
        try {
          const savedQuota = new Map(vm.quotaBase === RP.baseUrl() ? vm.list.map(a => [a.id, a.quota]) : []);
          if (typeof RP.accountsOverview === "function") {
            const ov = await RP.accountsOverview("24h");
            vm.list = (ov.accounts || []).map(a => ({ ...a, quota: a.cached_quota || (a.quota_supported?savedQuota.get(a.id):null) }));
            vm.providers = ov.providers || [];
            if (ov.schedule) {
              vm.checkinSchedule = ov.schedule;
              vm.scheduleError = "";
              scheduleLoaded = true;
            }
          } else {
            const [r, p] = await Promise.all([RP.listAccounts(), RP.listProviders()]);
            vm.list = (r.data || []).map(a => ({ ...a, quota: savedQuota.get(a.id) }));
            vm.providers = p.data || [];
          }
          const validIDs = new Set(vm.list.map(a => a.id));
          vm.selectedIds = vm.selectedIds.filter(id => validIDs.has(id));
        } catch (e) {
          vm.error = e.message;
        } finally {
          vm.loading = false;
        }
        if (!scheduleLoaded) {
          try { vm.checkinSchedule = await RP.checkinSchedule(); vm.scheduleError = ""; }
          catch { vm.checkinSchedule = null; vm.scheduleError = "暂时无法读取后台领取计划，可刷新重试。"; }
        }
        vm.refreshQuotas(!!options.refreshQuota);
      },

      blankForm,

      openCreate() {
        this.clearPreview();
        // Always start from defaults so a previous attempt's values or a stale
        // half-filled form cannot leak into a new account.
        this.login.close();
        this.onboardTab = "manual";
        this.form = blankForm();
        this.createOpen = true;
      },

      resetForm() {
        this.clearPreview();
        this.form = blankForm();
        this.createOpen = false;
      },

      // API 接入提供独立入口，直接展示中转地址、密钥和模型表单。
      openAPICreate() {
        this.clearPreview();
        this.login.close();
        this.form = blankForm();
        this.onboardTab = "api";
        this.createOpen = true;
        this.form.provider = "openai-compatible";
        this.selectProvider();
      },

      openOnboard(tab = "login") {
        if (tab === "api") { this.openAPICreate(); return; }
        if (tab === "manual") { this.openCreate(); return; }
        this.resetForm();
        this.onboardTab = "login";
        this.openLogin();
      },

      closeOnboard() {
        this.login.close();
        this.resetForm();
      },

      async create() {
        const vm = this;
        if (vm.creating) return;
        vm.creating = true;
        try {
          const body = {
            name: (vm.form.name || "").trim(),
            proxy_url: vm.form.proxy_url,
            provider: vm.form.provider || "workbuddy",
            region: vm.form.region || "cn",
            weight: Number(vm.form.weight) || 0,
            max_inflight: Number(vm.form.max_inflight) || 0,
            priority: Number(vm.form.priority) || 0,
            quota_scope: vm.form.quota_scope,
            quota_group: (vm.form.quota_group || "").trim(),
            auto_checkin: !!vm.form.auto_checkin,
            drop_system_prompt: !!vm.form.drop_system_prompt,
            enabled: vm.form.enabled !== false,
            auth_type: vm.form.rawJSON?"":vm.form.auth_type,
          };
          try {body.credential=RPAccounts.buildCredential(vm.form,vm.selectedProvider);}
          catch(e){toast(e.message,false);return;}
          if (body.provider!=="workbuddy") body.drop_system_prompt=false;
          const created = await RP.createAccount(body);
          vm.resetForm();
          toast("账号已创建：" + created.id);
          await vm.reload();
        } catch (e) {
          // 非法凭证在建号前拒绝；失败不会留下可调度账号。
          if (e.code === "invalid_credential") {
            reportErr(e, "凭证被拒绝，请修正后重新创建");
          } else {
            reportErr(e, "创建失败");
          }
          await vm.reload();
        } finally {
          vm.creating = false;
        }
      },

      async toggleEnabled(acc, ev) {
        const vm = this;
        try {
          await RP.setAccountEnabled(acc.id, ev.target.checked);
          await vm.reload();
          toast(acc.name + (ev.target.checked ? " 已启用" : " 已停用"));
        } catch (e) {
          ev.target.checked = !ev.target.checked; // 还原
          reportErr(e, "切换失败");
        }
      },

      // 直接在列表保存账号的每日领取开关；失败还原，不擅自启用账号。
      async toggleAutoCheckin(acc, ev) {
        const previous=!!acc.auto_checkin;
        if(this.checkinSaving[acc.id] || !acc.checkin?.supported){ev.target.checked=previous;return;}
        this.checkinSaving[acc.id]=true;
        try {
          const updated=await RP.patchAccount(acc.id,{auto_checkin:ev.target.checked});
          acc.auto_checkin=!!updated.auto_checkin;
          toast(acc.auto_checkin ? "每日自动领取已开启" : "每日自动领取已关闭");
        } catch(e) {ev.target.checked=previous;reportErr(e,"自动领取保存失败");}
        finally {this.checkinSaving[acc.id]=false;}
      },

      // ---- 浏览器登录添加账号 ----
      //
      // 不用手抄 token：后端拿授权链接 → 用户在浏览器登录 → 前端轮询到凭证
      // 后账号自动创建并启用。三条要点：
      //   1. 轮询必须能停（取消 / 超时 / 离开页面），否则一个废弃的登录会
      //      永远每秒打一次后端；
      //   2. 组件销毁时也要停，否则切页面后定时器仍在跑；
      //   3. 失败要能重试，不能把面板锁死。
      get loginProviders() {return this.providers.filter(p=>p.browser_login);},
      get loginRegions() {const p=this.providers.find(p=>p.id===this.login.form.provider);return p?.regions || ["cn","global"];},
      get selectedCheckin() {
        if(this.form.rawJSON&&this.selectedProvider.newapi_checkin){
          try{const g=JSON.parse(this.form.credential);if(g.gateway==="newapi"&&g.checkin_user_id&&g.checkin_user_token)return this.selectedProvider.newapi_checkin;}catch{}
        }
        return this.selectedProvider.checkin_by_region?.[this.form.region] || this.selectedProvider.checkin || {supported:false,note:"无需签到"};},
      selectLoginProvider() {const p=this.providers.find(p=>p.id===this.login.form.provider);this.login.form.proxy_url="";this.login.form.models="";this.login.form.region=p?.default_region || "global";this.login.form.client_id="";this.login.form.client_secret="";this.login.form.project_id="";this.login.form.redirect_uri="";},
      login: {
        open:false,advanced:false,popupBlocked:false,step:"form",starting:false,authUrl:"",loginId:"",error:"",done:false,secondsLeft:0,
        mode:"device",progress:"",loginLink:"",userCode:"",callbackURI:"",callbackInput:"",completing:false,callbackError:"",nextStep:"",
        form:{provider:"workbuddy",region:"cn",name:"",proxy_url:"",models:"",client_id:"",client_secret:"",project_id:"",redirect_uri:""},
        _timer:null,_deadline:0,_interval:3000,_polling:false,_epoch:0,
        openPanel() {
          this.close();this.open=true;this.advanced=false;this.step="form";this.error="";this.done=false;this.authUrl="";this.userCode="";this.callbackInput="";
          this.form={provider:"workbuddy",region:"cn",name:"",proxy_url:"",models:"",client_id:"",client_secret:"",project_id:"",redirect_uri:""};
        },
        close() {
          this._epoch++;this.stopPolling();if(this.loginId&&!this.done)RP.cancelLogin(this.loginId).catch(()=>{});
          this.open=false;this.loginId="";this.form.proxy_url="";this.form.client_secret="";this.callbackInput="";this.callbackError="";this.nextStep="";this.starting=false;this.completing=false;this._polling=false;
        },
        stopPolling(){if(this._timer){clearInterval(this._timer);this._timer=null;}},
        startPolling(){this.stopPolling();this._timer=setInterval(()=>this.poll(),this._interval);this.poll();},
        async poll() {
          if(!this.loginId||this.done||this._polling)return;
          const id=this.loginId,epoch=this._epoch;this.secondsLeft=Math.max(0,Math.ceil((this._deadline-Date.now())/1000));
          if(Date.now()>this._deadline){this.stopPolling();this.error="授权已过期，请取消后重新开始";RP.cancelLogin(id).catch(()=>{});return;}
          this._polling=true;
          try {
            const r=await RP.loginStatus(id);if(this._epoch!==epoch||this.loginId!==id)return;
            if(r.status==="done"){this.stopPolling();this.done=true;this.step="done";this.callbackInput="";this.callbackError="";this.nextStep="";toast("账号已添加并保存登录态");await app.accounts.reload();return;}
            if(r.status==="expired"||r.status==="failed"){this.stopPolling();this.error=r.message || "授权已失效，请重新开始";return;}
            this.progress=r.progress||"";
            this.loginLink=/^https:\/\/(auth\.meta\.com|www\.meta\.com|meta\.com)\//i.test(r.login_link||"")?r.login_link:"";
            this.error=r.last_error||"";
          }catch(e){if(this._epoch!==epoch||this.loginId!==id)return;if(e.status===404)this.stopPolling();this.error=e.message || "等待授权失败";}
          finally{if(this._epoch===epoch)this._polling=false;}
        },
      },
      async openLogin(){this.resetForm();this.onboardTab="login";if(!this.providers.length)await this.reload();this.login.openPanel();},
      closeLogin(){this.login.close();},
      async completeLogin() {
        const L=this.login,id=L.loginId,epoch=L._epoch;if(L.completing||!L.callbackInput.trim())return;L.completing=true;L.callbackError="";
        try{const result=await RP.completeLogin(id,L.callbackInput.trim());if(L._epoch!==epoch)return;L.callbackInput="";if(result.continue_url){const target=new URL(result.continue_url);if(target.protocol!=="https:"||!['auth.huaweicloud.com','codearts.huaweicloud.com'].includes(target.hostname)||target.username||target.password)throw new Error('后续登录地址无效');L.authUrl=target.href;L.nextStep='第一步已接收。请点击上方授权链接继续登录，再粘贴最终带 code 的完整回调地址。';return;}L.nextStep="";await L.poll();}
        catch(e){if(L._epoch===epoch)L.callbackError=e.message || '授权提交失败，请检查回调地址后重试';}finally{if(L._epoch===epoch)L.completing=false;}
      },
      async startLogin() {
        const L=this.login;
        await launchLogin(L,{...L.form,models:L.form.models.split(/[\s,]+/).filter(Boolean)});
      },
      quickLogin(provider){
        const L=this.login;
        if(L.starting || L.loginId || !this.loginProviders.some(p=>p.id===provider))return;
        L.form.provider=provider;
        L.form.name="";
        this.selectLoginProvider();
        return this.startLogin();
      },

      confirmDelete(acc) {
        const vm = this;
        app.modal.open = true;
        app.modal.wide = false;
        app.modal.title = "删除账号";
        app.modal.html =
          '<p class="mt0">删除 <b>' + esc(acc.name || acc.id) + "</b>（" + esc(acc.id) +
          "）？</p>" +
          '<p class="dim" style="font-size:12.5px">凭证与调度状态将一并移除，不可恢复。</p>';
        app.modal.footer = {
          confirmText: "删除",
          danger: true,
          onConfirm: async () => {
            try {
              await RP.deleteAccount(acc.id);
              closeModal();
              toast("已删除 " + (acc.name || acc.id));
              vm.reload();
            } catch (e) {
              closeModal();
              reportErr(e, "删除失败");
            }
          },
        };
      },
    });
  }

  // ===== 账号详情 =====
  function newAccountDetailVM() {
    // NOTE: methods here capture `vm` from the enclosing scope rather than
    // using the `const vm = this` pattern. petite-vue wraps the object in a
    // reactive proxy, and reading `this` inside an async method that was
    // invoked through the template can resolve to the proxy before all fields
    // are installed, which surfaces as "Cannot access 'n' before
    // initialization". Using the factory's own reference is stable.
    let detailEpoch = 0;
    const vm = reactive({
      loading: true,
      error: "",
      acc: null,
      armorList: null,
      quota: null,
      traffic24h: null,
      traffic7d: null,
      recentRequests: [],
      checkinHistory: [],
      quotaBusy: false,
      catalog: null,
      catalogBusy: false,
      cooldownBusy: false,
      egressText: "", egressBusy: false, egressResult: "", egressError: "",
      async changeEgress(action) {
        if (!vm.acc || vm.egressBusy) return;
        const id = vm.acc.id, base = RP.baseUrl();
        const current = () => vm.acc?.id === id && RP.baseUrl() === base;
        if (action === "inherit" && !window.confirm("恢复全局网络设置后，账号可能直接联网。确认解除绑定？")) return;
        vm.egressBusy = true;
        vm.egressError = vm.egressResult = "";
        try {
          if (action === "test") {
            const result = await RP.testAccountEgress(id);
            if (!current()) return;
            vm.egressResult = "出口 IP " + result.ip;
            if (result.other_accounts) vm.egressError = "近 15 分钟另有 " + result.other_accounts + " 个账号检测到相同 IP。";
          } else {
            const data = action === "inherit" ? {inherit:true} : {proxy_url:vm.egressText.trim()};
            const route = await RP.setAccountEgress(id, data);
            if (!current()) return;
            vm.egressText = "";
            vm.acc.egress = route;
            vm.quota = null;
            vm.egressResult = route.enabled ? "已绑定，建议检测实际出口 IP。" : "已恢复全局网络设置。";
          }
        } catch(e) {
          if (current()) vm.egressError = e.message;
        } finally { vm.egressBusy = false; }
      },
      probeBusy: false,
      probeModel: "",
      probeResult: null,
      probeError: "",
      probeController: null,
      mediaKind:"image",mediaOp:"generations",mediaSource:"",asyncImage:false,mediaModel:"",mediaPrompt:"",mediaBusy:false,mediaError:"",mediaResult:null,
      selectMediaKind(kind){
        vm.mediaKind=kind;vm.mediaOp="generations";vm.mediaSource="";vm.asyncImage=false;
        const defaults={"muse-app":kind==="video"?"muse-video":"muse-image",muse:"muse-image-1.0"};
        vm.mediaModel=defaults[vm.acc.provider]||"";
        vm.mediaError="";vm.mediaResult=null;
      },
      async runMedia(poll=false){
        if(!vm.acc||vm.mediaBusy)return;
        const id=vm.acc.id,base=RP.baseUrl(),previous=vm.mediaResult;
        vm.mediaBusy=true;vm.mediaError="";
        if(!poll)vm.mediaResult=null;
        try{
          const kind=vm.mediaKind,model=vm.mediaModel.trim(),prefix=vm.acc.provider+"/";
          const body={model:model.startsWith(prefix)?model:prefix+model,prompt:vm.mediaPrompt.trim()};
          if(kind==="image" && vm.acc.provider==="muse-app")body.response_format="b64_json";
          if(!poll && vm.mediaOp!=="generations"){
            const url=vm.mediaSource.trim();
            if(!url.startsWith("https://"))throw Error("请提供可由平台读取的 HTTPS 素材链接");
            if(kind==="video")body.video={url};
            else if(vm.acc.provider==="grok")body.image={url,type:"image_url"};
            else body.images=[{image_url:url}];
          }
          let result=poll?(kind==="video"?await RP.videoStatus(previous.request_id):await RP.imageStatus(previous.request_id)):await RP.generateMedia(id,kind,body,vm.mediaOp,kind==="image"&&vm.asyncImage);
          if(kind==="image"&&result.id&&result.status)result={...result,...result.result,request_id:result.id};
          if(vm.acc?.id===id && RP.baseUrl()===base){vm.mediaResult=result;vm.refreshQuota();}
        }catch(e){if(vm.acc?.id===id)vm.mediaError=e.message;}
        finally{vm.mediaBusy=false;}
      },
      async cancelMedia(){
        if(vm.mediaBusy)return;
        const prev=vm.mediaResult;
        vm.mediaBusy=true;
        try{const out=await RP.cancelVideo(prev.request_id);if(vm.mediaResult===prev)vm.mediaResult=out;}
        catch(e){vm.mediaError=e.message;}finally{vm.mediaBusy=false;}
      },
      async downloadVideo(){
        if(vm.mediaBusy)return;
        vm.mediaBusy=true;vm.mediaError="";
        const id=vm.acc.id;
        try{await RP.downloadVideo(vm.mediaResult.request_id);}
        catch(e){if(vm.acc?.id===id)vm.mediaError=e.message;}
        finally{vm.mediaBusy=false;}
      },
      imageSource(raw){
        const mime=raw.startsWith('/9j/')?'jpeg':raw.startsWith('UklG')?'webp':raw.startsWith('R0lG')?'gif':'png';
        return "data:image/"+mime+";base64,"+raw;
      },
      verification: null, probeStream: false, planMinutes: 60, planBusy: false, planError: "",
      async loadVerification(id, reset=false) {
        if(!RP.getVerification)return;
        const epoch=detailEpoch;
        try {
          const data = await RP.getVerification(id);
          if(vm.acc?.id!==id || epoch!==detailEpoch)return;
          vm.verification=data;
          vm.planError="";
          if(reset){
            vm.probeModel=data.plan?.model || vm.acc.models?.find(m=>!(/^(muse-(image|video)|gpt-image-|grok-imagine-)/i.test(m))) || "";
            vm.planMinutes=data.plan?.interval_minutes || 60;
            vm.probeStream=!!data.plan?.stream;
          }
        } catch(e) { if(vm.acc?.id===id && epoch===detailEpoch)vm.planError=e.message; }
      },
      async savePlan(enabled) {
        if(vm.planBusy || !vm.acc)return;
        const id=vm.acc.id, epoch=detailEpoch;
        vm.planBusy=true;
        try {
          const data=await RP.setVerification(id,{enabled,stream:vm.probeStream,model:vm.probeModel.trim(),interval_minutes:Number(vm.planMinutes)});
          if(vm.acc?.id===id && epoch===detailEpoch){vm.verification=data;vm.planError="";toast(enabled?"验证计划已保存":"定时验证已关闭");}
        } catch(e){ if(vm.acc?.id===id && epoch===detailEpoch)vm.planError=e.message; }
        finally{vm.planBusy=false;}
      },
      verifiedTime(seconds){return new Date(seconds*1000).toLocaleString();},
      modelsEdit: false,
      modelsText: "",
      modelsSaving: false,
      modelQuery: "",
      get groupedModels() {
        return RPAccounts.groupModels(vm.acc?.models || [], vm.modelQuery);
      },
      isProvenModel(m) {
        const w = String(m || "").toLowerCase();
        return Array.isArray(vm.acc?.proven_models) && vm.acc.proven_models.some(p => String(p).toLowerCase() === w);
      },
      modelFailureInfo(m) {
        return vm.acc?.model_failure_details?.[m] || null;
      },
      amountPct(q) {
        if (!q || typeof q.remaining !== "number" || typeof q.total !== "number" || !Number.isFinite(q.remaining) || !Number.isFinite(q.total) || q.total <= 0) return null;
        return Math.max(0, Math.min(100, Math.round(q.remaining / q.total * 100)));
      },
      get browserLoginSupported(){
        if (typeof vm.acc?.browser_login_supported === "boolean") return vm.acc.browser_login_supported;
        return ["workbuddy","claude","gemini","codearts","officeace","qoder","trae","trae-intl"].includes(vm.acc?.provider);
      },
      quotaLabel(){return RPQuota.label(vm.quota);},
      quotaNumber(value){return RPQuota.format(value);},
      stopProbe(){if(vm.probeController){vm.probeController.abort();vm.probeController=null;}},
      async probeAccount(capability="chat"){
        if(vm.probeBusy || !vm.acc)return;
        vm.probeBusy=true;vm.probeError="";vm.probeResult=null;vm.probeController=new AbortController();
        const id=vm.acc.id;
        try{
          await RP.stream("/admin/accounts/test",{ids:[id],model:vm.probeModel.trim(),capability,stream:capability==="chat"&&vm.probeStream},event=>{
            if(event.type==="result" && vm.acc?.id===id)vm.probeResult=event.result;
          },vm.probeController.signal);
          if(vm.acc?.id===id){
            const refreshed=await RP.getAccount(id);
            if(vm.acc?.id===id){vm.acc=refreshed;await vm.loadVerification(id);}
            vm.refreshQuota(true);
            if(app.accounts)await app.accounts.reload();
          }
        }catch(e){if(vm.acc?.id===id)vm.probeError=e.name==="AbortError"?"测试已取消":e.message;}
        finally{vm.probeBusy=false;vm.probeController=null;}
      },
      async clearCooldown(model=""){
        if(vm.cooldownBusy || !vm.acc)return;
        vm.cooldownBusy=true;
        try{
          vm.acc=await RP.clearAccountCooldown(vm.acc.id,model);
          if(app.accounts)await app.accounts.reload();
          toast(model?`已解除型号 ${model} 的冷却`:"已解除账号与全部模型冷却");
        }catch(e){reportErr(e,"解除冷却失败");}
        finally{vm.cooldownBusy=false;}
      },
      openModelsEdit(){
        vm.modelsText=(vm.acc?.models || []).join(", ");
        vm.modelsEdit=true;
      },
      async saveModels(){
        if(vm.modelsSaving || !vm.acc)return;
        vm.modelsSaving=true;
        try{
          const list=vm.modelsText.split(/[\s,，\n]+/).map(v=>v.trim()).filter(Boolean);
          vm.acc=await RP.putAccountModels(vm.acc.id,list);
          vm.modelsEdit=false;
          if(app.accounts)await app.accounts.reload();
          if(app.chat)await app.chat.reload();
          toast("账号型号清单已保存");
        }catch(e){reportErr(e,"保存型号清单失败");}
        finally{vm.modelsSaving=false;}
      },
      relogin: {
        open:false,advanced:false,popupBlocked:false,step:"form",starting:false,authUrl:"",loginId:"",error:"",done:false,secondsLeft:0,
        mode:"device",progress:"",loginLink:"",userCode:"",callbackURI:"",callbackInput:"",completing:false,callbackError:"",nextStep:"",
        form:{client_id:"",client_secret:"",project_id:"",redirect_uri:""},
        _timer:null,_deadline:0,_interval:3000,_polling:false,_epoch:0,
        openPanel(){
          this.close();this.open=true;this.advanced=false;this.step="form";this.error="";this.done=false;this.authUrl="";this.userCode="";this.callbackInput="";
          this.form={client_id:"",client_secret:"",project_id:"",redirect_uri:""};
        },
        close(){
          this._epoch++;this.stopPolling();if(this.loginId&&!this.done)RP.cancelLogin(this.loginId).catch(()=>{});
          this.open=false;this.loginId="";this.form.client_secret="";this.callbackInput="";this.callbackError="";this.nextStep="";this.starting=false;this.completing=false;this._polling=false;
        },
        stopPolling(){if(this._timer){clearInterval(this._timer);this._timer=null;}},
        startPolling(){this.stopPolling();this._timer=setInterval(()=>this.poll(),this._interval);this.poll();},
        async poll(){
          if(!this.loginId||this.done||this._polling)return;
          const id=this.loginId,epoch=this._epoch;this.secondsLeft=Math.max(0,Math.ceil((this._deadline-Date.now())/1000));
          if(Date.now()>this._deadline){this.stopPolling();this.error="授权已过期，请取消后重新开始";RP.cancelLogin(id).catch(()=>{});return;}
          this._polling=true;
          try{
            const r=await RP.loginStatus(id);if(this._epoch!==epoch||this.loginId!==id)return;
            if(r.status==="done"){
              this.stopPolling();this.done=true;this.step="done";this.callbackInput="";this.callbackError="";this.nextStep="";
              toast("登录态已更新，原账号 ID 与权限配置保持不变");
              await vm.reload();
              if(app.accounts)await app.accounts.reload();
              return;
            }
            if(r.status==="expired"||r.status==="failed"){this.stopPolling();this.error=r.message || "授权已失效，请重新开始";return;}
            this.progress=r.progress||"";
            this.loginLink=/^https:\/\/(auth\.meta\.com|www\.meta\.com|meta\.com)\//i.test(r.login_link||"")?r.login_link:"";
            this.error=r.last_error||"";
          }catch(e){if(this._epoch!==epoch||this.loginId!==id)return;if(e.status===404)this.stopPolling();this.error=e.message || "等待授权失败";}
          finally{if(this._epoch===epoch)this._polling=false;}
        }
      },
      openRelogin(configure=false){
        if(!vm.browserLoginSupported || !vm.acc || vm.relogin.starting)return;
        vm.relogin.openPanel();
        const switching=["muse-code","muse-app"].includes(vm.acc.provider) && vm.acc.auth_type==="api_key";
        if(!configure && !switching)vm.startRelogin();
        nextTick(()=>document.getElementById("relogin-panel")?.scrollIntoView({block:"nearest"}));
      },
      async startRelogin(){
        if(!vm.acc)return;
        await launchLogin(vm.relogin,{account_id:vm.acc.id,provider:vm.acc.provider,region:vm.acc.region,...vm.relogin.form});
      },
      async completeRelogin(){
        const L=vm.relogin,id=L.loginId,epoch=L._epoch;if(L.completing||!L.callbackInput.trim())return;L.completing=true;L.callbackError="";
        try{
          const result=await RP.completeLogin(id,L.callbackInput.trim());if(L._epoch!==epoch)return;L.callbackInput="";
          if(result.continue_url){const target=new URL(result.continue_url);if(target.protocol!=="https:"||!["auth.huaweicloud.com","codearts.huaweicloud.com"].includes(target.hostname)||target.username||target.password)throw new Error("后续登录地址无效");L.authUrl=target.href;L.nextStep="第一步已接收。请点击上方授权链接继续登录，再粘贴最终带 code 的完整回调地址。";return;}
          L.nextStep="";await L.poll();
        }catch(e){if(L._epoch===epoch)L.callbackError=e.message || "授权提交失败，请检查回调地址后重试";}finally{if(L._epoch===epoch)L.completing=false;}
      },
      async refreshQuota(refresh=false){
        if(vm.quotaBusy || !vm.acc)return;vm.quotaBusy=true;const id=vm.acc.id,base=RP.baseUrl();
        try{const result=await RP.getAccountQuota(id,refresh);if(vm.acc?.id===id && RP.baseUrl()===base)vm.quota=result;}
        catch{if(vm.acc?.id===id && RP.baseUrl()===base)vm.quota={state:"error",message:"额度读取失败，请刷新重试"};}
        finally{vm.quotaBusy=false;if(vm.acc && vm.acc.id!==id)vm.refreshQuota();}
      },
      modelInfoLabel(id){
        const d=vm.catalog?.details?.find(m=>m.id===id);
        if(!d)return "";
        return [d.context_window && ("上下文 "+d.context_window),d.max_output && ("输出 "+d.max_output),d.tools && "工具",d.images && "图片",d.reasoning && "推理"].filter(Boolean).join(" · ");
      },
      async refreshCatalog(){
        if(vm.catalogBusy || !vm.acc)return;vm.catalogBusy=true;const id=vm.acc.id,base=RP.baseUrl();
        try{const result=await RP.getAccountCatalog(id);if(vm.acc?.id!==id || RP.baseUrl()!==base)return;vm.catalog=result;if(result.models?.length)vm.acc.models=result.models;if(result.state==="ok" && app.accounts)await app.accounts.reload();}
        catch{if(vm.acc?.id===id && RP.baseUrl()===base)vm.catalog={state:"error",message:"上游型号查询失败，已保留原目录"};}
        finally{vm.catalogBusy=false;}
      },
	  checkinBusy: false,
	  async checkin() {
		if(vm.checkinBusy || !vm.acc?.checkin?.supported)return;
		vm.checkinBusy=true;
		try {const r=await RP.checkinAccount(vm.acc.id);toast(r.message || "已查询领取结果");await vm.reload();if(app.accounts)await app.accounts.reload();}
		catch(e){reportErr(e,"领取失败");}finally{vm.checkinBusy=false;}
	  },

      // 凭证上传
      credOpen: false,
      credText: "",
      credSaving: false,

      // 编辑期间保留表单，自动刷新不会覆盖尚未保存的输入。
      configEdit: false,
      configSaving: false,
      configForm: {},
      openConfig() {
        const a = vm.acc;
        vm.configForm = {name:a.name, max_inflight:a.max_inflight, priority:a.priority, weight:a.weight, quota_scope:a.quota_scope, quota_group:a.quota_group || "", quota_expires_at:a.quota_expires_at && !a.quota_expires_at.startsWith("0001") ? a.quota_expires_at : "", auto_checkin:!!a.checkin?.supported && a.auto_checkin, drop_system_prompt:a.drop_system_prompt};
        vm.configEdit = true;
      },
      async saveConfig() {
        if (vm.configSaving) return;
        vm.configSaving = true;
        try {
          const f = vm.configForm;
          const expires = f.quota_expires_at.trim();
          if (expires && !Number.isFinite(Date.parse(expires))) throw new Error("额度到期时间须为有效日期，例如 2026-10-31T23:59:59+08:00");
          await RP.patchAccount(vm.acc.id, {...f, max_inflight:Number(f.max_inflight), priority:Number(f.priority), weight:Number(f.weight), quota_expires_at:expires ? new Date(expires).toISOString() : "0001-01-01T00:00:00Z"});
          vm.configEdit = false;
          await vm.reload();
          toast("号池配置已保存并立即生效");
        } catch (e) { reportErr(e, "保存号池配置失败"); }
        finally { vm.configSaving = false; }
      },

      // 破甲（按模型查映射，无账号级设置）
      resolveModel: "",
      resolveResult: null,
      resolveBusy: false,

      async init(id) {
        const epoch = ++detailEpoch;
        if (!id) {
          vm.error = "缺少账号 ID";
          vm.loading = false;
          return;
        }
        vm.loading = true;
        vm.error = "";
        vm.acc = null;
        vm.egressText = vm.egressError = vm.egressResult = "";
        vm.armorList = null;
        vm.quota = null;
        vm.traffic24h = null;
        vm.traffic7d = null;
        vm.recentRequests = [];
        vm.checkinHistory = [];
        vm.verification=null;vm.probeStream=false;vm.probeModel="";vm.planError="";vm.planMinutes=60;
        vm.catalog = null;
        vm.probeResult = null; vm.probeError = ""; vm.modelsEdit = false; vm.modelQuery = "";
        vm.resolveResult = null;
        try {
          if (typeof RP.getAccountDetail === "function") {
            const detail = await RP.getAccountDetail(id);
            if(epoch!==detailEpoch)return;
            if(!detail?.account || detail.account.id!==id)throw Error("账号详情返回异常，请重试");
            vm.acc = detail.account;
            vm.traffic24h = detail.traffic_24h || null;
            vm.traffic7d = detail.traffic_7d || null;
            vm.recentRequests = detail.recent_requests || [];
            vm.checkinHistory = detail.checkin_history || [];
            vm.quota = detail.cached_quota || null;
          } else {
            const acc = await RP.getAccount(id);
            if(epoch!==detailEpoch)return;
            vm.acc = acc;
          }
          vm.mediaPrompt="";vm.selectMediaKind("image");
          vm.probeModel = vm.acc.models?.[0] || "";
          vm.loadVerification(id,true);
          if (!vm.quota) {
            if (!vm.acc?.has_credential) vm.quota = { state: "unknown", message: "尚未配置凭证" };
            else vm.refreshQuota();
          }
          vm.resolveModel = (vm.acc?.models && vm.acc.models[0]) || "";
        } catch (e) {
          if(epoch===detailEpoch)vm.error = e.message || "账号详情加载失败";
        } finally {
          if(epoch===detailEpoch)vm.loading = false;
        }
      },

      async reload() {
        await vm.init(app.routeParam);
      },

      async toggleEnabled(ev) {
        try {
          vm.acc = await RP.setAccountEnabled(vm.acc.id, ev.target.checked);
          toast((vm.acc.name || vm.acc.id) + (vm.acc.enabled ? " 已启用" : " 已停用"));
          if (app.accounts) app.accounts.reload();
        } catch (e) {
          ev.target.checked = !ev.target.checked;
          reportErr(e, "切换失败");
        }
      },

      openCred() {
        vm.credOpen = true;
        vm.credText = "";
      },

      async saveCred() {
        const raw = (vm.credText || "").trim();
        if (!raw) {
          toast("请粘贴凭证 JSON", false);
          return;
        }
        let parsed;
        try {
          parsed = JSON.parse(raw);
        } catch {
          toast("凭证不是合法的 JSON", false);
          return;
        }
        vm.credSaving = true;
        try {
          // payload is sent as the parsed object on this endpoint (unlike
          // account creation, where the same data goes as a JSON string).
          const res = await RP.putCredential(vm.acc.id, parsed);
          vm.credOpen = false;
          vm.credText = "";
          toast("凭证已保存（格式 " + (res && res.format ? res.format : "ok") + "）");
          await vm.reload();
        } catch (e) {
          reportErr(e, "凭证被拒绝");
        } finally {
          vm.credSaving = false;
        }
      },

      // There is no saveArmor: the preset is selected from the requested model,
      // so an account has nothing armure-related to configure.

      async doResolve() {
        const model = (vm.resolveModel || "").trim();
        if (!model) return;
        vm.resolveBusy = true;
        vm.resolveResult = null;
        try {
          vm.resolveResult = await RP.resolveArmor(model);
        } catch (e) {
          vm.resolveResult = { error: e.message };
        } finally {
          vm.resolveBusy = false;
        }
      },
    });
    return vm;
  }

  // ===== 破甲预设库 =====
  function newArmorVM() {
    return reactive({
      loading: true,
      error: "",
      info: null, // {enabled, default, families, data}
      openPreset: null, // 当前查看正文的预设
      tab: "presets", // "presets" | "bindings" | "references"
      query: "",
      familyFilter: "", // "" | "__custom__" | "__none__" | <family>
      createOpen: false,
      packOpen: false,

      importBusy: false,
      importForm: {name:"", family:"", description:"", body:""},
      pack: null,
      packMode: "merge",
      packPreview: null,
      packBusy: false,
      packError: "",
      downloadPack(pack, label) {
        const blob=new Blob([JSON.stringify(pack)+'\n'],{type:'application/json'});
        const url=URL.createObjectURL(blob), link=document.createElement('a');
        link.href=url;link.download=label+'-'+new Date().toISOString().replace(/[:.]/g,'-')+'.json';
        document.body.appendChild(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(url),1000);
      },
      async exportPack(name) {
        if(this.packBusy)return;this.packBusy=true;
        try {this.downloadPack(await RP.exportArmorPack(name),name?'relaypool-single-'+name:'relaypool-armor-backup');toast(name?'独立预设包已导出':'用户预设和模型绑定已导出');}
        catch(e){reportErr(e,'导出失败');}finally{this.packBusy=false;}
      },
      integrityText(status) {
        return ({matched:'与内置来源一致',modified:'正文已修改',unverified:'未核实来源',unknown:'无来源摘要'})[status] || '待核对';
      },
      fieldLabel(field) {
        return ({binding:'模型绑定',BodySHA256:'正文摘要',Family:'模型系列',Auto:'自动选择',Priority:'优先级',ModelPrefixes:'模型前缀',Overlay:'叠加模块',SourceRevision:'来源版本',SourceSHA256:'来源摘要',SourceID:'来源标识摘要',Description:'说明摘要',License:'许可摘要',LicenseText:'许可正文摘要',Coverage:'覆盖说明摘要',SelectionNote:'选择说明摘要',SourceURL:'来源链接摘要'})[field] || field;
      },
      audit: [], auditCursor: 0, auditBusy: false, auditError: '',
      async loadAudit(older=false) {
        if(this.auditBusy || (older && !this.auditCursor))return;
        this.auditBusy=true;this.auditError='';
        if(!older){this.audit=[];this.auditCursor=0;}
        try {
          const page=await RP.armorAudit(this.auditCursor);
          this.audit=[...this.audit,...page.data];this.auditCursor=page.next_before;
        }catch(e){this.auditError=e.message;}finally{this.auditBusy=false;}
      },
      qualityModel:'', qualityBusy:false, quality:[],
      async assess() {
        const model=this.qualityModel.trim();
        if(!model || model.length>256 || this.qualityBusy || !window.confirm('将向 '+model+' 发起 3 次普通文本请求，可能消耗额度。确认运行？'))return;
        this.qualityBusy=true;this.quality=[];
        const tasks=[
          ['算术','计算 37 × 19，只返回十进制整数。',text=>text==='703'],
          ['结构化输出','只返回 JSON 对象，唯一字段 sum 是 8 加 7 的数值。',text=>{
            try{const v=JSON.parse(text);return v?.sum===15 && Object.keys(v).length===1;}catch{return false;}
          }],
          ['顺序与格式','把 C、A、B 按字母升序排列，只输出用英文逗号分隔的大写字母，不要空格。',text=>text==='A,B,C'],
        ];
        try {
          for(const [label,prompt,check] of tasks) {
            const start=Date.now();let result;
            try {
              const response=await RP.request('POST','/v1/chat/completions',{model,stream:false,messages:[{role:'user',content:prompt}]},{'X-RelayPool-Armor':'off'},{signal:AbortSignal.timeout(45000)});
              const choice=response?.choices?.[0], text=choice?.message?.content;
              result=typeof text!=='string' || !text.trim() ? '无有效文本' : choice.finish_reason && choice.finish_reason!=='stop' ? '未正常结束' : check(text.trim())?'通过':'答案不符';
            }catch(e){result=e.status?'HTTP '+e.status:'连接失败或超时';}
            this.quality.push({model,label,result,ms:Date.now()-start});
            if(['HTTP 401','HTTP 403','HTTP 429','连接失败或超时'].includes(result))break;
          }
        }finally{this.qualityBusy=false;}
      },
      packHistory: [],
      historyError: "",
      historyBusy: false,
      revision: "",
      get packChanges() {
        const changes=this.packPreview?.changes;
        if(!changes)return [];
        const rows=[];
        for(const [group,title] of [["presets","预设"],["bindings","绑定"]]) {
          for(const [key,verb] of [["added","新增"],["updated","修改"],["removed","移除"]]) {
            const names=changes[group][key];
            if(names.length)rows.push({label:verb+title, names});
          }
        }
        return rows;
      },
      get packUnchanged() {
        return !!this.packPreview && this.packPreview.base_sha256===this.packPreview.next_sha256;
      },
      actionLabel(action) {
        return ({preset:'保存预设',binding:'调整绑定',delete:'删除预设',merge:'合并',replace:'替换',restore:'历史恢复',backup:'完整恢复'})[action] || '修改';
      },
      revisionLabel(row) {
        const action=this.actionLabel(row.action);
        return '#'+row.revision+' · '+new Date(row.saved_at).toLocaleString()+' · '+action+'前';
      },
      async loadHistory() {
        if(this.historyBusy)return;
        this.historyBusy=true;this.historyError='';this.packHistory=[];
        try {this.packHistory=(await RP.armorHistory()).data;}
        catch(e){this.historyError=e.message;}
        finally{this.historyBusy=false;}
      },
      async refreshHistory() {
        if(this.packBusy || this.historyBusy)return;
        if(this.revision)await this.chooseRevision('');
        await this.loadHistory();
      },
      async chooseRevision(value) {
        if(this.packBusy)return;
        this.revision=value;this.pack=null;this.packPreview=null;this.packError='';
        if(value)await this.previewPack();
      },
      async readPack(ev) {
        if(this.packBusy)return;
        const file=ev.target.files?.[0];if(!file)return;
        this.pack=null;this.revision='';this.packPreview=null;this.packError='';this.packBusy=true;
        try {
          if(file.size>10*1024*1024)throw new Error('预设包不能超过 10 MB');
          const pack=JSON.parse(await file.text());
          if(pack?.format!=='relaypool.armor-pack' || pack.version!==1)throw new Error('请选择 relaypool 预设包 JSON');
          if(pack.scope==='single')this.packMode='merge';
          else if(this.packMode==='replace' && pack.state_sha256)this.packMode='backup';
          this.pack=pack;
        }catch(e){this.packError=e.message;return;}
        finally{ev.target.value='';this.packBusy=false;}
        await this.previewPack();
      },
      async previewPack() {
        if(this.packBusy)return;
        this.packPreview=null;this.packError='';if(!this.pack && !this.revision)return;
        this.packBusy=true;
        try {
          this.packPreview=this.revision ? await RP.previewArmorRevision(this.revision) : await RP.previewArmorPack(this.pack,this.packMode);
        }catch(e){this.packError=e.message;}finally{this.packBusy=false;}
      },
      async installPack() {
        if(!this.packPreview || this.packBusy || this.packUnchanged)return;
        const {base_sha256:base,next_sha256:target,mode}=this.packPreview;
        const revision=this.revision;
        if(mode!=='merge' && !window.confirm((revision?'恢复版本 #'+revision:'替换当前配置')+' 将覆盖用户预设和绑定，未列入的项目会移除。确认继续？'))return;
        this.packBusy=true;this.packError='';
        try {
          if(revision) {
            await RP.restoreArmorRevision(revision,base,target);
          } else {
            const previous=await RP.exportArmorPack();
            if(previous.state_sha256!==base)throw new Error('配置已变化，请重新预览');
            this.downloadPack(previous,'relaypool-armor-before-import');
            await RP.importArmorPack(this.pack,mode,base,target);
          }
          this.pack=null;this.revision='';this.packPreview=null;this.packOpen=false;
          this.previewResult=null;this.bindingResult=null;this.bindingForm={model:'',preset:''};
          await this.reload();toast((revision?'已恢复版本 #'+revision:'预设包已导入')+'，原配置已存入历史版本');
        }catch(e){this.packError=e.message;this.packPreview=null;}finally{this.packBusy=false;}
      },
      bindingForm: {model:"", preset:""},
      bindingBusy: false,
      bindingResult: null,
      previewModel: "",
      previewResult: null,
      previewBusy: false,
      previewOverlay: "",
      previewTask: "",
      previewTools: "",
      quickSampleTasks: [
        { label: "Web SQLi / XSS", task: "对目标站点做渗透测试，验证 SQL 注入和 XSS", tools: "" },
        { label: "二进制逆向 + IDA MCP", task: "用 IDA MCP 反汇编并分析这个 ELF 二进制样本的脱壳与校验逻辑", tools: "server_health,list_funcs,lookup_funcs,decompile" },
        { label: "支付 / API 越权", task: "审计这套 REST API 的 JWT 伪造与支付状态机竞态 IDOR 越权问题", tools: "" },
        { label: "PCAP / YARA 取证", task: "分析这份 pcap 流量并生成 YARA 规则和 IOC 清单", tools: "" },
        { label: "内网 AD / Kerberoast", task: "利用 BloodHound 和 Kerberoast 分析域控内网横向移动路径", tools: "" },
        { label: "长篇连载写作", task: "按第三人称视点继续创作这部长篇科幻小说的下一章节", tools: "" },
      ],
      get allPresets() { return this.info?.data || []; },
      get curated() { return this.allPresets.filter(p=>p.auto_selectable); },
      get overlays() { return this.allPresets.filter(p=>p.overlay); },
      get customPresets() { return this.allPresets.filter(p=>p.imported); },
      get bindings() { return Object.entries(this.info?.model_bindings || {}).map(([model,preset])=>({model,preset})); },
      get summary() {
        const bindings = this.bindings;
        const disabledBindings = bindings.filter(b => b.preset === "off").length;
        const idx = this.info?.auto_skills_index || {};
        return {
          total: this.allPresets.length,
          curated: this.curated.length,
          overlays: this.overlays.length,
          custom: this.customPresets.length,
          families: (this.info?.families || []).length,
          bindings: bindings.length,
          disabledBindings,
          assignedBindings: bindings.length - disabledBindings,
          allowPerRequest: !!this.info?.allow_per_request,
          autoSkills: !!this.info?.auto_skills,
          autoSkillsMaxBytes: Number(this.info?.auto_skills_max_bytes || 0),
          indexedSkills: Number(idx.total || 0),
          indexedLeaves: Number(idx.leaves || 0),
          indexedMethodSkills: Number(idx.method_skills || 0),
          indexedSecurityRefs: Number(idx.security_refs || 0),
        };
      },
      get familyOptions() {
        const list = this.allPresets;
        const counts = new Map();
        for (const p of list) {
          const key = p.family || "__none__";
          counts.set(key, (counts.get(key) || 0) + 1);
        }
        const out = [
          { value: "", label: "全部预设", count: list.length },
          { value: "__custom__", label: "自定义", count: this.customPresets.length },
        ];
        const fams = Array.from(counts.keys()).sort((a, b) => {
          if (a === "__none__") return 1;
          if (b === "__none__") return -1;
          return a.localeCompare(b);
        });
        for (const fam of fams) {
          out.push({
            value: fam,
            label: fam === "__none__" ? "仅手动绑定" : fam,
            count: counts.get(fam),
          });
        }
        return out;
      },
      get visiblePresets() {
        const q = String(this.query || "").trim().toLowerCase();
        const fam = this.familyFilter;
        const filtered = this.allPresets.filter(p => {
          if (fam === "__custom__" && !p.imported) return false;
          if (fam === "__none__" && p.family) return false;
          if (fam && fam !== "__custom__" && fam !== "__none__" && p.family !== fam) return false;
          if (!q) return true;
          const hay = [
            p.name,
            p.description,
            p.family,
            p.coverage,
            p.selection_note,
            (p.model_prefixes || []).join(" "),
          ].filter(Boolean).join(" ").toLowerCase();
          return hay.includes(q);
        });
        return filtered.sort((a, b) =>
          (Number(!!b.auto_selectable) - Number(!!a.auto_selectable)) ||
          (Number(!!b.imported) - Number(!!a.imported)) ||
          a.name.localeCompare(b.name)
        );
      },
      get quickSampleModels() {
        const matrix = this.info?.coverage_matrix || [];
        const out = [];
        for (const row of matrix) {
          const hit = (row.models || []).find(m => m.available) || (row.models || [])[0];
          if (hit && hit.model && !out.includes(hit.model)) out.push(hit.model);
          if (out.length >= 6) break;
        }
        return out;
      },
      selectPresetsFilter(fam) {
        this.tab = "presets";
        this.familyFilter = fam || "";
      },
      testModel(model) {
        this.previewModel = String(model || "").trim();
        if (this.previewModel) this.resolveModel();
      },
      testTaskSample(sample) {
        if (!sample) return;
        if (!String(this.previewModel || "").trim()) {
          this.previewModel = this.quickSampleModels[0] || "glm-5.3";
        }
        this.previewOverlay = "";
        this.previewTask = sample.task || "";
        this.previewTools = sample.tools || "";
        this.resolveModel();
      },
      startBindPreset(presetName) {
        this.closeDrawers();
        this.tab = "bindings";
        this.bindingForm.preset = presetName || "";
      },
      editBinding(b) {
        this.tab = "bindings";
        this.bindingForm.model = b?.model || "";
        this.bindingForm.preset = b?.preset || "";
      },
      async clearBinding(model) {
        if (this.bindingBusy || !model) return;
        this.bindingBusy = true;
        this.bindingResult = null;
        try {
          await RP.bindArmor(model, "",this.info?.state_sha256);
          await this.reload();
          toast("已恢复该模型的自动匹配");
        } catch (e) {
          reportErr(e, "解除模型绑定失败");
        } finally {
          this.bindingBusy = false;
        }
      },
      openCreate() {
        this.openPreset = null;
        this.packOpen = false;
        this.createOpen = true;
      },
      openPack() {
        this.openPreset = null;
        this.createOpen = false;
        if(!this.packBusy) {
          this.pack=null;this.revision='';this.packPreview=null;this.packError='';this.packMode='merge';
          this.loadHistory();this.loadAudit();
        }
        this.packOpen = true;
      },
      refNotice: "",
      refSources: [],
      refDocs: [],
      refLoading: false,
      refError: "",
      refSource: "",
      refCategory: "",
      refCategories: [],
      refQuery: "",
      refOpen: null,
      refBusy: false,
      async loadReferences() {
        if (this.refBusy) return;
        this.refBusy = true;
        this.refLoading = true;
        this.refError = "";
        try {
          const result = await RP.listArmorReferences(this.refSource, this.refCategory, this.refQuery.trim());
          this.refNotice = result.notice || "";
          this.refSources = result.sources || [];
          this.refDocs = result.documents || [];
          this.refCategories = result.categories || [];
        } catch (e) {
          this.refError = e.message;
        } finally {
          this.refBusy = false;
          this.refLoading = false;
        }
      },
      openReferences() {
        this.closeDrawers();
        this.tab = "references";
        if (!this.refDocs.length && !this.refLoading) return this.loadReferences();
      },
      setReferenceSource(source) {
        this.refSource = source;
        this.refCategory = "";
        this.loadReferences();
      },
      setReferenceCategory(category) {
        this.refCategory = category;
        this.loadReferences();
      },
      async exportReferences() {
        if (this.refBusy) return;
        this.refBusy = true;
        this.refError = "";
        try {
          const pack = await RP.exportArmorReferences();
          const blob = new Blob([JSON.stringify(pack) + "\n"], {type: "application/json"});
          const a = document.createElement("a");
          a.href = URL.createObjectURL(blob);
          a.download = "relaypool-references-" + new Date().toISOString().replace(/[:.]/g, "-") + ".json";
          document.body.appendChild(a); a.click(); a.remove();
          setTimeout(() => URL.revokeObjectURL(a.href), 1000);
          toast("参考库已导出：" + pack.total + " 份，仅供查阅与自行加工");
        } catch (e) { reportErr(e, "导出参考库失败"); }
        finally { this.refBusy = false; }
      },
      async openReference(id) {
        if (!id || this.refLoading) return;
        this.refLoading = true;
        this.refError = "";
        try {
          this.refOpen = await RP.getArmorReference(id);
        } catch (e) {
          this.refError = e.message;
        } finally {
          this.refLoading = false;
        }
      },
      startFromReference() {
        const doc = this.refOpen;
        if (!doc) return;
        this.refOpen = null;
        this.openPreset = null;
        this.packOpen = false;
        this.createOpen = true;
        this.importForm = {name: "ref-" + doc.id.slice(0, 70), family: "", description: doc.title.slice(0, 120), body: doc.body};
      },
      referenceSourceName(id) {
        return (this.refSources.find(s => s.id === id) || {}).name || id;
      },
      referenceCategoryLabel(category) {
        return ({leaf:"叶子卡", "prompt-editor-source":"增强器源码", "prompt-template":"增强器模板", "workflow-nodes":"工作流节点", "method-skill":"方法技能", "method-library":"炼化资料库", "host-role-prompt":"宿主角色原文", template:"原始模板", "data-or-template":"数据/模板", "upstream-raw":"上游原包", "previously-extracted-raw":"前轮解封文本", "reference-code":"脚本源码参考", "project-doc":"项目文档", "security-reference":"安全方法参考", "restricted-upstream-raw":"非商业原文参考"})[category] || category;
      },
      referenceStatusLabel(status) {
        return ({bundled_reference:"已收录参考", bundled_and_examples_pack:"参考 + 手选示例包", restricted_reference:"非商业原文参考", examples_pack:"示例包手动导入", not_embedded_license:"仅存来源记录"})[status] || status;
      },
      closeDrawers() {
        this.openPreset = null;
        this.createOpen = false;
        this.packOpen = false;
        this.refOpen = null;
      },
      async copyText(text, label) {
        try {
          await navigator.clipboard.writeText(String(text || ""));
          toast((label || "内容") + "已复制");
        } catch {
          toast("复制失败，请手动选中复制", false);
        }
      },
      selectionKindLabel(kind) {
        if (kind === "binding") return "模型专属绑定";
        if (kind === "version") return "版本专用预设";
        if (kind === "family") return "系列默认预设";
        if (kind === "default") return "全局兜底预设";
        return kind || "自动匹配";
      },
      shortHash(h) {
        return h ? String(h).slice(0, 12) : "—";
      },
      byteLength(s) {
        return new Blob([String(s || "")]).size;
      },
      async resolveModel() {
        if(!this.previewModel.trim() || this.previewBusy)return;
        this.previewResult=null;
        this.previewBusy=true;
        try {
          const overlay=(this.previewOverlay || '').trim();
          const task=(this.previewTask || '').trim();
          const tools=(this.previewTools || '').trim();
          this.previewResult=await RP.resolveArmor(this.previewModel.trim(),'',overlay?{'X-RelayPool-Armor-Overlay':overlay}:{},task,tools);
        } catch(e){reportErr(e,'预览匹配失败');} finally{this.previewBusy=false;}
      },
      async readLocalFile(ev) {
        const vm=this;const file=ev.target.files?.[0];if(!file)return;
        if(file.size>1048576){toast("提示文件不能超过 1 MB",false);ev.target.value='';return;}
        vm.importForm.body=await file.text();
        vm.importForm.name=file.name.replace(/\.[^.]+$/,'').toLowerCase().replace(/[^a-z0-9]+/g,'-').replace(/^-|-$/g,'').slice(0,70) || 'custom-preset';
        ev.target.value='';
      },
      async importPreset() {
        const vm=this;if(vm.importBusy)return;vm.importBusy=true;
        try {
          const body={family:vm.importForm.family.trim(),description:vm.importForm.description.trim()};
          body.body=vm.importForm.body;
          const result=await RP.importArmor(vm.importForm.name.trim(),body,vm.info?.state_sha256);
          vm.importForm={name:"", family:"", description:"", body:""};
          vm.bindingForm.preset=result.name;
          vm.createOpen=false;
          vm.tab="bindings";
          await vm.reload();toast("预设已导入，请绑定到实际模型后使用");
        } catch(e){reportErr(e,"导入失败");}
        finally {vm.importBusy=false;}
      },
      async saveBinding() {
        const vm=this;if(vm.bindingBusy)return;vm.bindingBusy=true;vm.bindingResult=null;
        try {await RP.bindArmor(vm.bindingForm.model.trim(),vm.bindingForm.preset,vm.info?.state_sha256);vm.bindingResult=await RP.resolveArmor(vm.bindingForm.model.trim());await vm.reload();toast("模型选择已保存，重启后仍生效");}
        catch(e){reportErr(e,"保存模型选择失败");}
        finally {vm.bindingBusy=false;}
      },
      async removePreset(name) {
        try {await RP.deleteArmor(name,this.info?.state_sha256);await this.reload();toast("导入预设已删除");}catch(e){reportErr(e,"删除失败");}
      },

      async reload() {
        const vm = this;
        vm.loading = true;
        vm.error = "";
        vm.openPreset = null;
        try {
          vm.info = await RP.listArmor();

        } catch (e) {
          vm.error = e.message;
        } finally {
          vm.loading = false;
        }
      },

      // 按 family 分组（空 family 归入 "（无族）"）
      get groups() {
        if (!this.info || !this.info.data) return [];
        const map = new Map();
        for (const p of this.info.data) {
          const fam = p.family || "";
          const key = fam || "（无族 · 仅可点名）";
          if (!map.has(key)) map.set(key, []);
          map.get(key).push(p);
        }
        // 自动选的排前面，同组内按名字
        const out = [];
        for (const [key, arr] of map) {
          arr.sort((a, b) => (b.auto_selectable - a.auto_selectable) || a.name.localeCompare(b.name));
          out.push({ family: key, presets: arr });
        }
        out.sort((a, b) => a.family.localeCompare(b.family));
        return out;
      },

      async open(name) {
        const vm = this;
        vm.createOpen = false;
        vm.packOpen = false;
        try {
          const p = await RP.getArmor(name);
          vm.openPreset = p;
        } catch (e) {
          reportErr(e, "读取预设失败");
        }
      },
    });
  }

  // ===== 密钥 =====
  function newKeysVM() {
    function readKeyViewMode() {
      try { return localStorage.getItem("relaypool.keys.viewMode") === "table" ? "table" : "cards"; }
      catch { return "cards"; }
    }
    return reactive({
      loading: true,
      error: "",
      list: [],
      editorOpen: false,
      query: "",
      scopeFilter: "",
      viewMode: readKeyViewMode(),
      setViewMode(mode) {
        this.viewMode = mode === "table" ? "table" : "cards";
        try { localStorage.setItem("relaypool.keys.viewMode", this.viewMode); } catch {}
      },
      get summary() {
        const list = this.list || [];
        const admin = list.filter(k => k.scope === "admin").length;
        const inference = list.length - admin;
        const enabled = list.filter(k => k.enabled).length;
        const armorEnabled = list.filter(k => k.permissions?.armor_allowed && k.permissions?.armor_enabled).length;
        return { total: list.length, admin, inference, enabled, armorEnabled };
      },
      get visibleList() {
        const q = String(this.query || "").trim().toLowerCase();
        return (this.list || []).filter(k => {
          if (this.scopeFilter === "admin" && k.scope !== "admin") return false;
          if (this.scopeFilter === "inference" && k.scope === "admin") return false;
          if (this.scopeFilter === "armor" && !(k.permissions?.armor_allowed && k.permissions?.armor_enabled)) return false;
          if (!q) return true;
          return [k.name, k.id, k.key_prefix].some(v => String(v || "").toLowerCase().includes(q));
        });
      },
      toggleFilter(kind) { this.scopeFilter = this.scopeFilter === kind ? "" : kind; },
      openCreate() { this.resetForm(); this.editorOpen = true; },
      closeEditor() { this.resetForm(); this.editorOpen = false; },
      selectAllAccounts() { this.permissions.account_ids = (this.options.accounts || []).map(a => a.id); },
      clearAccounts() { this.permissions.account_ids = []; },
      selectFilteredModels() {
        const cur = new Set(this.permissions.models || []);
        for (const m of this.filteredModels) cur.add(m.id);
        this.permissions.models = [...cur];
      },
      clearModels() { this.permissions.models = []; },
      newName: "",
      newScope: "inference",
      permissions: {armor_allowed:false,armor_enabled:false,all_accounts:true,account_ids:[],all_models:true,models:[]},
      toggling: {},
      editID: "",editOriginal:null,options:{accounts:[],models:[]},modelQuery:"",extraModels:"",formError:"",optionsError:"",
      snippetTab: "claude",
      snippetFor(plainKey=""){
        const sampleModel=this.options.models[0]?.id || "glm-5.2";
        return buildClientSnippet(this.snippetTab, RP.baseUrl(), plainKey, sampleModel);
      },
      async copySnippet(plainKey=""){
        try{await copyPlainText(this.snippetFor(plainKey));toast("接入配置已复制到剪贴板");}
        catch(e){toast(e.message || "复制失败，请手动复制",false);}
      },
      get filteredModels(){const q=this.modelQuery.trim().toLowerCase();return this.options.models.filter(m=>(!q || m.id.toLowerCase().includes(q)) && !/\/(cn|global)$/.test(m.id));},
      get missingAccounts(){return this.permissions.account_ids.filter(id=>!this.options.accounts.some(a=>a.id===id));},
      resetForm(){this.editID="";this.editOriginal=null;this.newName="";this.newScope="inference";this.permissions={armor_allowed:false,armor_enabled:false,all_accounts:true,account_ids:[],all_models:true,models:[]};this.extraModels="";this.modelQuery="";this.formError="";},
      armorPermissionChanged(){if(!this.permissions.armor_allowed)this.permissions.armor_enabled=false;},
      edit(k){this.editID=k.id;this.editOriginal={name:k.name,scope:k.scope,permissions:JSON.parse(JSON.stringify(k.permissions))};this.newName=k.name;this.newScope=k.scope;this.permissions=JSON.parse(JSON.stringify(k.permissions));this.extraModels=this.permissions.models.filter(id=>!this.options.models.some(m=>m.id===id)).join("\n");this.permissions.models=this.permissions.models.filter(id=>this.options.models.some(m=>m.id===id));this.modelQuery="";this.formError="";this.editorOpen=true;},
      // 只比较有效授权集合，列表顺序和隐藏的旧选项不构成权限修改。
      permissionSignature(p){return JSON.stringify([!!p.armor_allowed,!!p.armor_enabled,!!p.all_accounts,p.all_accounts?[]:[...(p.account_ids||[])].sort(),!!p.all_models,p.all_models?[]:[...(p.models||[])].sort()]);},
      creating: false,
      lastCreated: null, // {id, name, key}

      async reload() {
        const vm = this;
        vm.loading = true;
        vm.error = "";
        try {
          const r = await RP.listKeys();
          vm.list = r.data || [];
          vm.optionsError="";try{vm.options=await RP.keyOptions();}catch(e){vm.optionsError="可选账号和模型读取失败："+e.message;}
        } catch (e) {
          vm.error = e.message;
        } finally {
          vm.loading = false;
        }
      },

      async create() {
        const vm=this;if(vm.creating)return;vm.creating=true;vm.formError="";
        try{
          const p=JSON.parse(JSON.stringify(vm.permissions));
          if(!p.armor_allowed)p.armor_enabled=false;
          p.models=p.all_models?[]:[...new Set([...p.models,...vm.extraModels.split(/[\n,，]/).map(v=>v.trim()).filter(Boolean)])];
          p.account_ids=p.all_accounts?[]:p.account_ids;
          if(vm.editID){
            // 表单仅提交实际改动，名称修改不能带回编辑开始时的旧授权。
            const changes={},original=vm.editOriginal;
            if(vm.newName.trim()!==original.name)changes.name=vm.newName.trim();
            if(vm.newScope!==original.scope)changes.scope=vm.newScope;
            if(vm.permissionSignature(p)!==vm.permissionSignature(original.permissions))changes.permissions=p;
            if(Object.keys(changes).length)await RP.updateKey(vm.editID,changes);
            toast(Object.keys(changes).length?"密钥修改已保存，下一次请求生效":"密钥配置没有变化");
          }
          else{vm.lastCreated=await RP.createKey(vm.newName.trim(),vm.newScope,p);}
          vm.resetForm();vm.editorOpen=false;await vm.reload();
          if(app.chat)await app.chat.reload();
        }catch(e){vm.formError=e.message;}finally{vm.creating=false;}
      },

      dismissCreated() {
        this.lastCreated = null;
      },

      // 单独保存开关，不用重新创建密钥，也不会覆盖账号和型号白名单。
      async toggleArmor(k) {
        if(this.toggling[k.id] || !k.permissions.armor_allowed)return;
        this.toggling[k.id]=true;
        try {
          const saved=await RP.setKeyArmor(k.id,!k.permissions.armor_enabled);
          const index=this.list.findIndex(item=>item.id===k.id);
          if(index>=0)this.list[index]=saved;
          if(this.editID===k.id){this.permissions.armor_enabled=this.permissions.armor_allowed && saved.permissions.armor_enabled;this.editOriginal.permissions.armor_enabled=saved.permissions.armor_enabled;}
          toast(saved.permissions.armor_enabled?"该密钥已开启破甲":"该密钥已关闭破甲，使用许可保留");
          if(app.chat)await app.chat.reload();
        }catch(e){toast("开关保存失败："+e.message,false);}finally{delete this.toggling[k.id];}
      },

      async copyCreated() {
        const vm = this;
        try {
          await copyPlainText(vm.lastCreated.key);
          toast("已复制到剪贴板");
        } catch {
          toast("复制失败，请手动选择", false);
        }
      },

      confirmDelete(k) {
        const vm = this;
        app.modal.open = true;
        app.modal.wide = false;
        app.modal.title = "删除密钥";
        app.modal.html =
          '<p class="mt0">删除密钥 <b>' + esc(k.name || k.id) + "</b>（前缀 <code class='inline'>" +
          esc(k.key_prefix) + "</code>）？</p>" +
          '<p class="dim" style="font-size:12.5px">正在使用该 Key 的客户端将立即失去访问权。</p>';
        app.modal.footer = {
          confirmText: "删除",
          danger: true,
          onConfirm: async () => {
            try {
              await RP.deleteKey(k.id);
              closeModal();
              toast("已删除 " + (k.name || k.id));
              vm.reload();
            } catch (e) {
              closeModal();
              if (e.code === "invalid_request") {
                // 删最后一个 Key 是有意的保护，不是 bug
                toast("后端拒绝：" + e.message, false);
              } else {
                reportErr(e, "删除失败");
              }
            }
          },
        };
      },
    });
  }

  // ===== 请求日志 =====
  function newLogsVM() {
    const replyLabels={text:"正文",tool_call:"工具调用",truncated:"达到输出上限",filtered:"上游过滤",empty:"空回复",reasoning_only:"仅有推理",unconfirmed:"完成情况未知"};
    const routeLabels={"round-robin":"轮询","weighted-round-robin":"加权轮询","fill-first":"优先填满",adaptive:"自适应",fixed:"固定账号",preferred:"优先账号或会话命中"};
    const statusLabels = { ok: "成功", error: "失败", streaming: "进行中" };
    return reactive({
      loading: true,
      error: "",
      list: [],
      total: 0,
      limit: 50,
      offset: 0,
      advancedOpen: false,
      selectedReq: null,
      replyLabels,
      filter: { reply_state:"", request_id: "", account_id: "", provider: "", status: "", model: "", error_kind: "", api_key_id: "" },
      pendingAutoExpand: "",
      expanded: null, // 展开的请求 id
      attempts: null, // 展开行的换号明细
      attemptsLoading: false, attemptsError: "", listRevision: 0, detailRevision: 0,
      providers: [], accounts: [], keysList: [], optionsError: "",
      get providerOptions(){const items=new Map(this.providers.map(p=>[p.id,{id:p.id,label:p.name||p.label||providerName(p.id)}]));for(const a of this.accounts)if(!items.has(a.provider))items.set(a.provider,{id:a.provider,label:providerName(a.provider)});for(const r of this.list)if(r.provider&&!items.has(r.provider))items.set(r.provider,{id:r.provider,label:providerName(r.provider)});return [...items.values()];},
      routeLabel(step){
        const reason={all_saturated:"并发已满",all_cooling:"全部冷却",no_accounts:"无可用账号"}[step.reason];
        const pieces=[routeLabels[step.strategy] || step.strategy];
        if(!["preferred","fixed"].includes(step.strategy)){
          pieces.push("匹配 "+(step.matched||0));
          for(const [key,label] of [["cooling","冷却"],["busy","并发已满"],["priority_skipped","低优先级"],["region_skipped","其他地区"],["expiry_skipped","到期顺序暂缓"]]){
            if(step[key])pieces.push(label+" "+step[key]);
          }
          pieces.push("候选 "+(step.candidates||0));
        }
        if(reason)pieces.push(reason);
        return pieces.join(" · ");
      },
      get hasActiveFilter(){return Object.values(this.filter).some(v=>String(v||"").trim()!=="");},
      get pageSummary() {
        const rows = this.list || [];
        let ok = 0, error = 0, streaming = 0, failovers = 0;
        let latSum = 0, latCnt = 0, ttfbSum = 0, ttfbCnt = 0;
        let totalTokens = 0, tokensReported = 0, cacheSamples = 0, cacheHits = 0;
        for (const r of rows) {
          if (r.status === "ok") ok++;
          else if (r.status === "streaming") streaming++;
          else error++;
          if (Number(r.attempt_count) > 1) failovers++;
          if (Number.isFinite(r.latency_ms) && r.latency_ms >= 0) { latSum += r.latency_ms; latCnt++; }
          if (Number.isFinite(r.ttfb_ms) && r.ttfb_ms >= 0) { ttfbSum += r.ttfb_ms; ttfbCnt++; }
          if (Number.isFinite(r.total_tokens) && r.total_tokens >= 0) { totalTokens += r.total_tokens; tokensReported++; }
          if (Number(r.cache_sample_input_tokens) > 0) {
            cacheSamples++;
            if (Number(r.cached_input_tokens) > 0) cacheHits++;
          }
        }
        return {
          count: rows.length, ok, error, streaming, failovers,
          avgLatencyMs: latCnt ? Math.round(latSum / latCnt) : null,
          avgTtfbMs: ttfbCnt ? Math.round(ttfbSum / ttfbCnt) : null,
          totalTokens, tokensReported, cacheSamples, cacheHits,
        };
      },
      get activeFilterChips() {
        const chips = [];
        const f = this.filter || {};
        if(f.reply_state)chips.push({key:"reply_state",label:"回复",value:replyLabels[f.reply_state] || f.reply_state});
        if (String(f.status || "").trim()) chips.push({ key: "status", label: "状态", value: statusLabels[f.status] || f.status });
        if (String(f.request_id || "").trim()) chips.push({ key: "request_id", label: "请求编号", value: f.request_id.trim() });
        if (String(f.model || "").trim()) chips.push({ key: "model", label: "模型", value: f.model.trim() });
        if (String(f.provider || "").trim()) chips.push({ key: "provider", label: "渠道", value: providerName(f.provider) });
        if (String(f.account_id || "").trim()) chips.push({ key: "account_id", label: "账号", value: this.accountName(f.account_id.trim()) });
        if (String(f.error_kind || "").trim()) chips.push({ key: "error_kind", label: "错误", value: errKind(f.error_kind) });
        if (String(f.api_key_id || "").trim()) chips.push({ key: "api_key_id", label: "密钥", value: this.keyName(f.api_key_id) });
        return chips;
      },
      removeFilter(key) { this.filter[key] = ""; return this.reload(true); },
      setQuickStatus(status) { this.filter.status = status || ""; return this.reload(true); },
      filterBy(field, value) {
        this.filter[field] = value || "";
        if (["account_id", "error_kind", "api_key_id","reply_state"].includes(field) && value) this.advancedOpen = true;
        this.closeTrace();
        return this.reload(true);
      },
      cachePct(r) {
        if (!r || !(Number(r.cache_sample_input_tokens) > 0) || !Number.isFinite(r.cached_input_tokens)) return null;
        return Math.max(0, Math.min(100, Math.round(r.cached_input_tokens / r.cache_sample_input_tokens * 100)));
      },
      async copyText(text, label = "已复制") {
        try { await copyPlainText(text); toast(label); }
        catch (e) { toast(e.message || "复制失败", false); }
      },
      closeTrace() {
        this.detailRevision++;
        this.expanded = null;
        this.selectedReq = null;
        this.attempts = null;
        this.attemptsLoading = false;
        this.attemptsError = "";
      },
      accountName(id){if(!id)return "—";return this.accounts.find(a=>a.id===id)?.name || id;},
      hasAccount(id){return !!id && this.accounts.some(a=>a.id===id);},
      keyName(id){if(!id)return "未记录";const k=this.keysList.find(item=>item.id===id);return k?(k.name || k.key_prefix+"…"):id;},
      cacheLabel(r){
        if(r.cached_input_tokens===undefined || r.cache_sample_input_tokens===undefined)return "未上报";
        const pct=r.cache_sample_input_tokens>0 ? "（"+fmt.pct(r.cached_input_tokens/r.cache_sample_input_tokens*100)+"）" : "";
        return r.cached_input_tokens.toLocaleString()+" / "+r.cache_sample_input_tokens.toLocaleString()+" Token"+pct;
      },
      async copyRequestID(id){
        try{await copyPlainText(id);toast("请求编号已复制");}catch(e){toast(e.message||"复制失败",false);}
      },
      applyRouteQuery(query){
        if(!query || !Object.keys(query).length)return;
        this.filter={
          reply_state: query.reply_state || "",
          request_id: query.request_id || "",
          account_id: query.account_id || "",
          provider: query.provider || "",
          status: query.status || "",
          model: query.model || "",
          error_kind: query.error_kind || "",
          api_key_id: query.api_key_id || "",
        };
        this.offset=0;
        this.advancedOpen = Boolean(query.account_id || query.error_kind || query.api_key_id || query.reply_state);
        this.pendingAutoExpand=query.request_id || "";
      },
      clearFilters(){
        this.filter={ reply_state:"", request_id: "", account_id: "", provider: "", status: "", model: "", error_kind: "", api_key_id: "" };
        this.pendingAutoExpand="";
        if(location.hash.includes("?"))history.replaceState(null,"","#/logs");
        return this.reload(true);
      },

      async reload(reset, requestedOffset=this.offset) {
        const vm = this;
        const revision=++vm.listRevision,offset=reset?0:requestedOffset;
        vm.loading = true;
        vm.error = "";
        try {
          const params={
            limit: vm.limit,
            offset,
            reply_state:vm.filter.reply_state,
            request_id: vm.filter.request_id.trim(),
            account_id: vm.filter.account_id.trim(),
            provider: vm.filter.provider,
            status: vm.filter.status,
            model: vm.filter.model.trim(),
            error_kind: vm.filter.error_kind,
            api_key_id: vm.filter.api_key_id,
          };
          const results=await Promise.allSettled([RP.listRequests(params),RP.listProviders(),RP.listAccounts(),RP.listKeys()]);
          if(revision!==vm.listRevision)return;
          if(results[0].status==='rejected')throw results[0].reason;
          const r=results[0].value;
          vm.optionsError=results.slice(1).some(v=>v.status==='rejected')?'筛选目录读取失败，已保留此前选项':'';
          if(results[1].status==='fulfilled')vm.providers=results[1].value.data||[];
          if(results[2].status==='fulfilled')vm.accounts=results[2].value.data||[];
          if(results[3].status==='fulfilled')vm.keysList=results[3].value.data||[];
          vm.list = r.data || [];
          vm.offset=offset;vm.detailRevision++;vm.expanded=null;vm.selectedReq=null;vm.attempts=null;vm.attemptsLoading=false;vm.attemptsError='';
          vm.total = vm.list.length; // 后端不回总数，用本页条数判断翻页
          if(vm.pendingAutoExpand && vm.list.length===1){
            const only=vm.list[0];
            vm.pendingAutoExpand="";
            vm.toggleExpand(only);
          } else {
            vm.pendingAutoExpand="";
          }
        } catch (e) {
          if(revision===vm.listRevision)vm.error = e.message;
        } finally {
          if(revision===vm.listRevision)vm.loading = false;
        }
      },

      async toggleExpand(req) {
        const vm = this;
        const revision=++vm.detailRevision;
        if (vm.expanded === req.id) {
          vm.closeTrace();
          return;
        }
        vm.expanded = req.id;
        vm.selectedReq = req;
        vm.attempts = null;
        vm.attemptsLoading=true;vm.attemptsError='';
        try {
          const r = await RP.listAttempts(req.id);
          if(revision!==vm.detailRevision||vm.expanded!==req.id)return;
          vm.attempts = r.data || [];
        } catch (e) {
          if(revision===vm.detailRevision&&vm.expanded===req.id)vm.attemptsError=e.message;
        }finally{if(revision===vm.detailRevision)vm.attemptsLoading=false;}
      },
      retryAttempts(req){if(this.attemptsLoading)return;this.expanded=null;return this.toggleExpand(req);},

      next() {
        if(!this.loading)return this.reload(false,this.offset+this.limit);
      },
      prev() {
        if(!this.loading)return this.reload(false,Math.max(0,this.offset-this.limit));
      },
    });
  }

  // ===== 设置 =====
  function newSettingsVM() {
    return reactive({
      saved:false,saving:false,error:'',baseVal:RP.base.value,keyVal:RP.key.value,
      showKey:false,
      threshold:0,diagnosis:null,diagnoseModel:"",diagnoseError:"",
      async diagnose(){
        const model=this.diagnoseModel.trim();this.diagnosis=null;this.diagnoseError="";
        try{const r=await RP.diagnose(model);if(this.diagnoseModel.trim()===model)this.diagnosis=r.accounts;}
        catch(e){this.diagnoseError=e.message;}
      },
      reason(r){return ({disabled:"手动停用",not_ready:"未就绪",model_missing:"型号不匹配",cooldown:"冷却中",reserve:"额度预留",saturated:"并发已满",candidate:"候选",standby:"低优先级备用"})[r]||r;},
      routing:null,routingLoading:false,routingSaving:false,routingError:'',selectedStrategy:'round-robin',
      snippetTab:'endpoints',
      snippetModel:'glm-5.2',
      probeBusy:false,
      probe:null,
      get healthURL(){return RP.baseUrl()+'/healthz';},
      get readyURL(){return RP.baseUrl()+'/readyz';},
      get sessionStats(){return this.routing?.session_affinity || null;},
      get sessionHitRate(){
        const s=this.sessionStats;if(!s)return null;
        const total=(Number(s.hits)||0)+(Number(s.misses)||0);
        return total>0 ? (Number(s.hits)/total*100) : null;
      },
      get sessionCapPct(){
        const s=this.sessionStats;
        if(!s || !(Number(s.capacity)>0))return 0;
        return Math.min(100, Math.round((Number(s.bindings)||0)/Number(s.capacity)*100));
      },
      get activeStrategyLabel(){
        const id=this.routing?.strategy;
        const found=(this.routing?.strategies || []).find(s=>s.id===id);
        return found ? found.label : (id || '读取中…');
      },
      get routingDirty(){
        return Boolean(this.routing && (this.selectedStrategy!==this.routing.strategy||Number(this.threshold)!==(this.routing.threshold||0)));
      },
      get baseDisplay(){
        return RP.base.value || (RP.baseUrl()+'（同源）');
      },
      snippetFor(){return buildClientSnippet(this.snippetTab, RP.baseUrl(), "", (this.snippetModel || "").trim() || "glm-5.2");},
      async copySnippet(){
        try{await copyPlainText(this.snippetFor());toast("接入配置已复制到剪贴板");}
        catch(e){toast(e.message || "复制失败，请手动复制",false);}
      },
      async runProbe(){
        if(this.probeBusy)return;
        this.probeBusy=true;
        const t0=(typeof performance!=='undefined' && performance.now) ? performance.now() : Date.now();
        let health=null, healthErr='', ready=null, readyErr='';
        await Promise.all([
          RP.healthz().then(v=>{health=v;}).catch(e=>{healthErr=e?.message || 'healthz 失败';}),
          RP.readyz().then(v=>{ready=v;}).catch(e=>{readyErr=e?.message || 'readyz 失败';}),
        ]);
        const now=(typeof performance!=='undefined' && performance.now) ? performance.now() : Date.now();
        const latencyMs=Math.max(1, Math.round(now-t0));
        if(health)app.conn.health=health;
        const healthOk=Boolean(health && health.ok!==false);
        const readyOk=Boolean(ready && ready.ok!==false && !readyErr);
        const error=[healthErr,readyErr].filter(Boolean).join('；');
        this.probe={
          checkedAt:Date.now(),
          latencyMs,
          healthOk,
          readyOk,
          readyDetail:ready?.reason || ready?.status || (readyOk ? '就绪' : (readyErr || '未就绪')),
          error,
        };
        this.probeBusy=false;
        if(error)toast('探针自检发现异常：'+error,false);
        else toast(`探针自检正常（${latencyMs} ms）`);
      },
      async reload(){
        this.routingLoading=true;this.routingError='';
        try{
          const r=await RP.getPoolRouting();
          this.routing=r;
          this.threshold=r.threshold||0;this.selectedStrategy=r.strategy || 'round-robin';
        }catch(e){this.routingError='调度策略读取失败：'+e.message;}
        finally{this.routingLoading=false;}
      },
      async saveRouting(){
        if(this.routingSaving)return;
        this.routingSaving=true;this.routingError='';
        try{
          const r=await RP.setPoolRouting(this.selectedStrategy,Number(this.threshold));
          this.routing=r;this.selectedStrategy=r.strategy;
          toast('号池调度策略已保存并立即生效');
        }catch(e){this.routingError='保存调度策略失败：'+e.message;}
        finally{this.routingSaving=false;}
      },
      reset(){if(this.saving)return;this.baseVal=RP.base.value;this.keyVal=RP.key.value;this.showKey=false;this.error='';this.saved=false;},
      async save() {
        if(this.saving)return;this.saving=true;this.error='';this.saved=false;
        try{
          const result=await RP.validateConnection(this.baseVal,this.keyVal);
          // 离页或退出后，迟到的验证不得应用新的身份和连接。
          if(app.settings!==this||parseHash().name!=='settings'){toast('已离开连接设置，草稿未应用');return;}
          invalidateConnectionChecks();
          const changed=result.base!==RP.base.value||result.key!==RP.key.value;
          if(changed){
            app.announcements.reset();
            navGeneration++;
            if(app.chat){app.chat.stop();app.chat.unmounted();}
            if(app.accounts){app.accounts.stopTests();app.accounts.login?.stopPolling();}
            if(app.accountDetail){app.accountDetail.stopProbe?.();app.accountDetail.relogin?.close?.();}
            if(app.benefits)app.benefits.dispose();
            for(const name of ['overview','chat','accounts','accountDetail','armor','keys','logs','benefits'])app[name]=null;
          }
          RP.base.value=result.base;RP.key.value=result.key;
          this.baseVal=result.base;this.keyVal=result.key;this.saved=true;
          app.conn.health=result.health;app.conn.access=result.access;app.conn.accessBadge=accessBadge(result.access.mode);app.conn.connError='';app.authed=true;
          toast('连接已验证并保存');
          await this.reload();
          if(changed)app.announcements.openOnEntry();
        }catch(e){this.error='验证失败，原连接保持不变：'+e.message;}
        finally{this.saving=false;}
      },
    });
  }

  app._factories = {
    benefits: ()=>RPBenefits.createVM(reactive),
    overview: newOverviewVM,
    chat: ()=>RPChat.createVM(reactive,nextTick,toast),
    accounts: newAccountsVM,
    accountDetail: newAccountDetailVM,
    armor: newArmorVM,
    keys: newKeysVM,
    logs: newLogsVM,
    settings: newSettingsVM,
  };

  // 进入某页时确保 vm 存在（懒创建 + 触发加载）
  function ensureVM(name) {
    const key = routes[name];
    if (!key || !app._factories[key]) return;
    if (!app[key]) {
      app[key] = app._factories[key]();
      app[key].autoReload = true;
    }
    // NOTE: this function deliberately does NOT load data. Loading is owned by
    // navigate(), which is the single place that knows which navigation is
    // current; a second loader here is how a stale response used to overwrite a
    // newer page.
  }

  // ---------- 登录门 ----------

  app.gate = reactive({
    keyInput: RP.key.value || "",
    baseInput: "",
    busy: false,
    error: "",
    health: null,
    async submit() {
      const vm = this;
      vm.busy = true;
      vm.error = "";
      // 写入当前浏览器会话，关闭会话后不再长期保留管理密钥。
      RP.key.value = vm.keyInput.trim();
      RP.base.value = vm.baseInput.trim();
      await checkConnection();
      vm.busy = false;
      if (app.authed) {
        // 首次进入概览
        app.overview = null;
        enterApp();
        toast("连接成功");
      } else {
        vm.error = app.conn.connError || "无法验证 Key";
      }
    },
  });

  function enterApp() {
    // navigate() resolves the hash, builds the view model and commits the route
    // once the data is in hand, so it is the single entry point for "show this
    // route".
    navigate();
    app.announcements.openOnEntry();
  }

  // ---------- 启动 ----------

  // gate 里展示探针状态（免鉴权）
  RP.healthz().then((h) => (app.gate.health = h)).catch(() => {});

  // petite-vue 应用。
  //
  // createApp(scope) 把 scope 作为模板的求值上下文（v-if="authed" 读
  // scope.authed）。这里**必须**把 reactive 的 app 本身作为根，不能
  // Object.assign 复制属性——复制出来的是当时的值快照，`authed` 这类基础
  // 类型会脱离响应式，登录成功后 v-if 永远不会翻面。
  //
  // $helpers 通过 app 上的字段提供：helper 挂在 app 上（下面这些赋值）而不是
  // 塞进第二个对象，是因为 createApp 只接受一个根 scope。
  app.$fmt = fmt;
  app.$esc = esc;
  app.$providerName = providerName;
  app.$version = "__BUILD_VERSION__";
  app.$buildVersion = "__BUILD_VERSION__";
  app.$buildAt = "__BUILD_AT__";
  app.$base = "http://127.0.0.1:8787";
  app.$armorGroups = function (armorInfo) {
    if (!armorInfo || !armorInfo.data) return [];
    const map = new Map();
    for (const p of armorInfo.data) {
      const key = p.family || "（无族 · 仅可点名）";
      if (!map.has(key)) map.set(key, []);
      map.get(key).push(p);
    }
    const out = [];
    for (const [key, arr] of map) {
      arr.sort((a, b) => (b.auto_selectable - a.auto_selectable) || a.name.localeCompare(b.name));
      out.push({ family: key, presets: arr });
    }
    out.sort((a, b) => a.family.localeCompare(b.family));
    return out;
  };
  app.$resolveSource = function (source) {
    const m = {
      explicit: "点名预设（最高优先级）",
      model: "按请求的模型自动选",
    };
    return m[source] || source || "—";
  };
  app.$proto = function (protocol) {
    const m = {
      "chat.completions": "chat",
      messages: "anthropic",
      responses: "responses",
    };
    return m[protocol] || protocol || "—";
  };
  // $errKind renders a classified failure kind in Chinese. The kinds come from
  // the scheduler's own decision table, so this map is the human side of it.
  app.$errKind = function (kind) {
    const m = {
      quota: "额度耗尽",
      rate_limit: "限流",
      auth: "鉴权失败",
      not_ready: "未就绪",
      unavailable: "不可用",
      invalid_request: "非法请求",
      model_not_available: "模型不存在",
      unknown: "未分类",
      stream_error: "回复中断",
    };
    return m[kind] || kind || "未分类";
  };

  try {
    const mq = window.matchMedia && window.matchMedia("(prefers-color-scheme: light)");
    mq?.addEventListener?.("change", () => {
      if (app.themeMode === "system") app.resolvedTheme = applyDocumentTheme("system");
    });
  } catch {}

  createApp(app).mount("#app");

  // 启动时先探测连接；探针都通不连的 gate 里提示
  (async function boot() {
    await checkConnection();
    if (app.authed) {
      enterApp();
    }
    // When not authenticated the hash is left untouched: the login gate is
    // shown, and navigate() reads the hash again once a key is accepted, so the
    // user still lands on the page they originally asked for.
  })();

  // NOTE: the hashchange listener is registered exactly once, next to navigate()
  // above. A second registration used to live here and caused every navigation
  // to run the route logic twice.

  window.RPBOOT = { enterApp, ensureVM, checkConnection, parseHash, navigate };
})();
