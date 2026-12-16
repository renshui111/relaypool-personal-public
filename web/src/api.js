// relaypool 控制台 — 后端 API 客户端
//
// 约定（见 docs/API.md）：
// - 鉴权：Authorization: Bearer <key>（也接受 x-api-key）
// - 错误信封统一：{"error":{"message","type","code"}}
// - token 字段可能缺失（未知 ≠ 0）
//
// 全部方法返回 {ok, status, data} 或抛异常由调用方决定。

(function () {
  "use strict";

  const LS_KEY = "relaypool.console.key";
  const LS_BASE = "relaypool.console.base";

  // ---- state ----
  // 密钥仅保存在当前会话；首次升级移走旧的长期副本，不打断已有登录。
  let keyValue = "";
  try {
    keyValue = sessionStorage.getItem(LS_KEY) || localStorage.getItem(LS_KEY) || "";
    if (keyValue) sessionStorage.setItem(LS_KEY, keyValue);
    localStorage.removeItem(LS_KEY);
  } catch { /* 存储被禁用时仍可使用内存中的密钥。 */ }
  let baseValue = "";
  try { baseValue = localStorage.getItem(LS_BASE) || ""; } catch { /* 使用当前页面地址。 */ }

  const key = {
    get value() {
      return keyValue;
    },
    set value(v) {
      keyValue = v || "";
      try {
        if (keyValue) sessionStorage.setItem(LS_KEY, keyValue);
        else sessionStorage.removeItem(LS_KEY);
        localStorage.removeItem(LS_KEY);
      } catch { /* 当前页面继续使用内存状态。 */ }
    },
    // Re-read what is in storage right now (e.g. after another tab changed it).
    reload() {
      try { keyValue = sessionStorage.getItem(LS_KEY) || ""; } catch { /* 保留内存状态。 */ }
      try { baseValue = localStorage.getItem(LS_BASE) || ""; } catch { /* 保留当前连接。 */ }
      return keyValue;
    },
  };
  const base = {
    get value() {
      return baseValue;
    },
    set value(v) {
      baseValue = v || "";
      try {
        if (baseValue) localStorage.setItem(LS_BASE, baseValue);
        else localStorage.removeItem(LS_BASE);
      } catch { /* 当前页面继续使用内存中的地址。 */ }
    },
  };

  function defaultBase() {
    // 页面本身就是后端服务的（/console/），同源最省事。
    if (location.protocol.startsWith("http")) {
      return location.origin;
    }
    return "http://127.0.0.1:8787";
  }

  function baseUrl() {
    if (!baseValue) return defaultBase();
    // 去掉末尾斜杠，避免 //admin/...
    return baseValue.replace(/\/+$/, "");
  }

  function saveSettings() {
    // The setters already persist; this exists for callers that want to force
    // both values through in one step.
    key.value = keyValue;
    base.value = baseValue;
  }

  let unauthorizedHandler = null;
  function setOnUnauthorized(fn) {
    unauthorizedHandler = typeof fn === "function" ? fn : null;
  }
  // 使用独立草稿探测目标；验证失败不得改写当前连接或浏览器存储。
  async function validateConnection(draftBase, draftKey) {
    const raw=String(draftBase||'').trim(),credential=String(draftKey||'').trim();
    let target=defaultBase();
    if(raw){
      let url;try{url=new URL(raw);}catch{throw Error('后端地址须为完整的 HTTP 或 HTTPS 地址');}
      if(!['http:','https:'].includes(url.protocol)||url.username||url.password||url.search||url.hash)throw Error('后端地址不能包含用户名、密码、查询参数或片段');
      target=url.href.replace(/\/+$/,'');
    }
    if(!credential)throw Error('请填写目标后端的管理密钥');
    const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),15000);
    const read=async(path,authenticated)=>{
      const response=await fetch(target+path,{headers:authenticated?{Authorization:'Bearer '+credential}:{},signal:controller.signal,redirect:'error',cache:'no-store',credentials:'omit'});
      const value=await response.json();if(!response.ok)throw new ApiError(response.status,value);return value;
    };
    try{const health=await read('/healthz',false),access=await read('/admin/access',true);return {base:raw?target:'',key:credential,health,access};}
    catch(e){if(controller.signal.aborted)throw Error('连接验证超时，原连接保持不变');throw e;}
    finally{clearTimeout(timer);}
  }

  class ApiError extends Error {
    constructor(status, payload) {
      const msg =
        payload && payload.error && payload.error.message
          ? payload.error.message
          : "HTTP " + status;
      super(msg);
      this.status = status;
      this.code = (payload && payload.error && payload.error.code) || "";
      this.payload = payload;
    }
  }

  /**
   * request("GET", "/admin/accounts") -> 解析后的 JSON
   * 失败抛 ApiError（401 时自动进入"未鉴权"状态）。
   */
  async function request(method, path, body, extraHeaders = {}, options = {}) {
    // Pick up a key stored by another tab or an earlier page load, so the very
    // first request after a hash-only navigation still carries a credential.
    if (!keyValue) key.reload();
    const headers = { ...extraHeaders };
    if (keyValue) headers["Authorization"] = "Bearer " + keyValue;
    let payload;
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      payload = JSON.stringify(body);
    }
    let resp;
    try {
      resp = await fetch(baseUrl() + path, {
        method: method,
        headers: headers,
        body: payload,
        redirect: "error",
        cache: "no-store",
        signal: options.signal,
      });
    } catch (e) {
      // 网络层失败（后端没起 / 地址错）
      const err = new ApiError(0, null);
      err.message = "无法连接后端：" + (e && e.message ? e.message : e);
      err.code = "network_error";
      throw err;
    }
    if (resp.status === 204) return null;
    let data = null;
    const text = await resp.text();
    if (text) {
      try {
        data = JSON.parse(text);
      } catch {
        data = { raw: text };
      }
    }
    if (!resp.ok) {
      if (resp.status === 401 && keyValue && unauthorizedHandler) {
        unauthorizedHandler();
      }
      throw new ApiError(resp.status, data);
    }
    return data;
  }

  const editHeaders = hash => hash ? {"If-Match": '"' + hash + '"'} : {};
  const api = {
    request,
    stream,
    ApiError,
    key,
    base,
    baseUrl,
    saveSettings,
    validateConnection,
    setOnUnauthorized,
    get authed() {
      return !!keyValue;
    },

    // ---- 探针（免鉴权）----
    healthz: () => request("GET", "/healthz"),
    readyz: () => request("GET", "/readyz"),
    version: () => request("GET", "/version"),

    // ---- 访问与路由策略 ----
    access: () => request("GET", "/admin/access"),
    getPoolRouting: () => request("GET", "/admin/pool/routing"),
    setPoolRouting: (strategy,threshold) => request("PUT", "/admin/pool/routing", { strategy,threshold }),
    diagnose: model=>request("GET","/admin/pool/diagnose?model="+encodeURIComponent(model)),

    // ---- 账号 ----
    setAccountEgress: (id, data) => request("PUT", "/admin/accounts/" + encodeURIComponent(id) + "/egress", data),
    testAccountEgress: id => request("POST", "/admin/accounts/" + encodeURIComponent(id) + "/egress/test", {}),
    listAccounts: () => request("GET", "/admin/accounts"),
    accountsOverview: (window = "24h") =>
      request("GET", "/admin/accounts/overview" + (window ? "?window=" + encodeURIComponent(window) : "")),
    batchAccountQuotas: (ids = [], refresh = false) =>
      request("POST", "/admin/accounts/quotas", { ids, refresh: !!refresh }),
    batchAccounts: (body) => request("POST", "/admin/accounts/batch", body),
    listProviders: () => request("GET", "/admin/providers"),
    listArmorSources: () => request("GET", "/admin/armor/sources"),
    listArmorSourceFiles: (id) => request("GET", "/admin/armor/sources/" + encodeURIComponent(id)),
    previewArmorSource: (id, path) => request("GET", "/admin/armor/sources/" + encodeURIComponent(id) + "/preview?path=" + encodeURIComponent(path)),
    listArmorReferences: (source, category, query) => {
      const params = new URLSearchParams();
      if (source) params.set("source", source);
      if (category) params.set("category", category);
      if (query) params.set("q", query);
      const suffix = params.toString();
      return request("GET", "/admin/armor/references" + (suffix ? "?" + suffix : ""));
    },
    getArmorReference: id => request("GET", "/admin/armor/references/" + encodeURIComponent(id)),
    exportArmorReferences: () => request("GET", "/admin/armor/references-export"),
    importArmor: (name, body, hash) => request("PUT", "/admin/armor/" + encodeURIComponent(name), body, editHeaders(hash)),
    deleteArmor: (name, hash) => request("DELETE", "/admin/armor/" + encodeURIComponent(name), undefined, editHeaders(hash)),
    bindArmor: (model, preset, hash) => request("PUT", "/admin/armor/bindings", {model, preset}, editHeaders(hash)),
    exportArmorPack: name => request("GET", "/admin/armor/pack" + (name ? "?name="+encodeURIComponent(name) : "")),
    armorAudit: before => request("GET", "/admin/armor/pack/audit" + (before ? "?before="+encodeURIComponent(before) : "")),
    previewArmorPack: (pack, mode) => request("POST", "/admin/armor/pack/preview?mode=" + encodeURIComponent(mode), pack),
    importArmorPack: (pack, mode, hash, target) => request("PUT", "/admin/armor/pack?mode=" + encodeURIComponent(mode), pack, {
      "If-Match": '"' + hash + '"', "X-Expected-State-SHA256": target,
    }),
    armorHistory: () => request("GET", "/admin/armor/pack/history"),
    previewArmorRevision: id => request("POST", "/admin/armor/pack/history/" + encodeURIComponent(id) + "/preview"),
    restoreArmorRevision: (id, hash, target) => request("PUT", "/admin/armor/pack/history/" + encodeURIComponent(id) + "/restore", undefined, {
      "If-Match": '"' + hash + '"', "X-Expected-State-SHA256": target,
    }),
    previewAccount: (body) => request("POST", "/admin/accounts/preview", body),
    createAccount: (body) => request("POST", "/admin/accounts", body),
    getAccount: (id) => request("GET", "/admin/accounts/" + encodeURIComponent(id)),
    imageStatus: id => request("GET","/v1/images/tasks/"+encodeURIComponent(id)),
    cancelVideo: id => request("DELETE","/v1/videos/"+encodeURIComponent(id)),
    generateMedia: (id,kind,body,op="generations",asyncImage=false) => request("POST","/v1/"+(kind==="video"?"videos":"images")+"/"+op+(asyncImage?"/async":""),body,{"X-RelayPool-Account":id}),
    async downloadVideo(id){
      const r=await fetch(baseUrl()+"/v1/videos/"+encodeURIComponent(id)+"/content",{headers:{Authorization:"Bearer "+key.value},redirect:"error",cache:"no-store"});
      if(!r.ok || !r.headers.get("content-type")?.startsWith("video/mp4"))throw Error("视频暂时不可用，请检查任务状态或使用上游链接");
      const url=URL.createObjectURL(await r.blob());
      const link=document.createElement("a");link.href=url;link.download="video.mp4";link.click();
      setTimeout(()=>URL.revokeObjectURL(url),30000);
    },
    videoStatus: (id) => request("GET","/v1/videos/"+encodeURIComponent(id)),
    getVerification: (id) => request("GET", "/admin/accounts/" + encodeURIComponent(id) + "/inspect/verification", undefined, {}, {signal:AbortSignal.timeout(15000)}),
    setVerification: (id, data) => request("PUT", "/admin/accounts/" + encodeURIComponent(id) + "/inspect/verification", data),
    getAccountDetail: (id) => request("GET", "/admin/accounts/" + encodeURIComponent(id) + "/inspect/detail", undefined, {}, {signal:AbortSignal.timeout(15000)}),
    getAccountQuota: (id, refresh=false) => request("GET", "/admin/accounts/" + encodeURIComponent(id) + "/inspect/quota" + (refresh ? "?refresh=1" : "")),
    getAccountCatalog: (id) => request("GET", "/admin/accounts/" + encodeURIComponent(id) + "/inspect/catalog"),
    patchAccount: (id, body) => request("PATCH", "/admin/accounts/" + encodeURIComponent(id), body),
    clearAccountCooldown: (id, model = "") =>
      request("POST", "/admin/accounts/" + encodeURIComponent(id) + "/cooldown/clear", model ? { model } : {}),
    putAccountModels: (id, models) =>
      request("PUT", "/admin/accounts/" + encodeURIComponent(id) + "/models", { models }),
    deleteAccount: (id) => request("DELETE", "/admin/accounts/" + encodeURIComponent(id)),
    setAccountEnabled: (id, enabled) =>
      request("POST", "/admin/accounts/" + encodeURIComponent(id) + "/enabled", { enabled: !!enabled }),
    putCredential: (id, payload) =>
      request("PUT", "/admin/accounts/" + encodeURIComponent(id) + "/credential", { payload }),

    // ---- 浏览器登录加号 ----
    // 三步：start 拿授权链接 → 用户在浏览器登录 → status 轮询拿凭证。
    // 手机/浏览器登录后网关自动建号并启用，无需手工粘贴 token。
    completeLogin: (id, callback_url) => request("POST", "/admin/accounts/login/" + encodeURIComponent(id) + "/complete", {callback_url}),
    checkinAccount: (id) => request("POST", "/admin/accounts/" + encodeURIComponent(id) + "/checkin", {}),
    checkinSchedule: () => request("GET", "/admin/checkin/schedule"),
    announcements: () => request("GET", "/admin/announcements"),
    listBenefits: (query) => request("GET", "/admin/benefits?" + new URLSearchParams(query)),
    benefitDetail: (id) => request("GET", "/admin/benefits/" + encodeURIComponent(id)),
    startLogin: (body) => request("POST", "/admin/accounts/login/start", body),
    loginStatus: (id) => request("GET", "/admin/accounts/login/" + encodeURIComponent(id)),
    cancelLogin: (id) =>
      request("POST", "/admin/accounts/login/" + encodeURIComponent(id) + "/cancel"),

    // ---- 破甲 ----
    listArmor: () => request("GET", "/admin/armor"),
    getArmor: (name) => request("GET", "/admin/armor/" + encodeURIComponent(name)),
    // resolveArmor reports which preset a model would receive. Selection is by
    // model, so there is no account parameter any more.
resolveArmor: (model, account = "", extraHeaders = {}, task = "", tools = "") => request("GET", "/admin/armor/resolve?model=" + encodeURIComponent(model) + (account ? "&account_id=" + encodeURIComponent(account) : "") + (task ? "&task=" + encodeURIComponent(task) : "") + (tools ? "&tools=" + encodeURIComponent(tools) : ""), undefined, extraHeaders),

    // ---- 密钥 ----
    listKeys: () => request("GET", "/admin/keys"),
    createKey: (name, scope = "inference", permissions) => request("POST", "/admin/keys", { name: name || "", scope, ...(permissions ? {permissions} : {}) }),
    updateKey: (id, body) => request("PATCH", "/admin/keys/" + encodeURIComponent(id), body),
    setKeyArmor: (id, enabled) => request("PUT", "/admin/keys/" + encodeURIComponent(id) + "/armor", {enabled}),
    setCurrentKeyArmor: (enabled) => request("PUT", "/v1/key/armor", {enabled}),
    keyOptions: () => request("GET", "/admin/keys/options"),
    keyPermissions: () => request("GET", "/v1/key/permissions"),
    deleteKey: (id) => request("DELETE", "/admin/keys/" + encodeURIComponent(id)),

    // ---- 统计与概览 ----
    // One call returns every aggregate the overview needs, so the cards and the
    // chart can never disagree about the same window.
    stats: (window, filter) => {
      const q = [];
      if (window) q.push("window=" + encodeURIComponent(window));
      if (filter && filter.provider) q.push("provider=" + encodeURIComponent(filter.provider));
      if (filter && filter.account_id) q.push("account_id=" + encodeURIComponent(filter.account_id));
      return request("GET", "/admin/stats" + (q.length ? "?" + q.join("&") : ""));
    },
    overview: (params) => {
      const p = params || {};
      const q = [];
      if (p.window) q.push("window=" + encodeURIComponent(p.window));
      if (p.provider) q.push("provider=" + encodeURIComponent(p.provider));
      if (p.account_id) q.push("account_id=" + encodeURIComponent(p.account_id));
      if (p.include_static !== undefined && p.include_static !== null) q.push("include_static=" + encodeURIComponent(String(p.include_static)));
      if (p.recent_limit) q.push("recent_limit=" + encodeURIComponent(String(p.recent_limit)));
      return request("GET", "/admin/overview" + (q.length ? "?" + q.join("&") : ""));
    },

    // ---- 日志 ----
    listRequests: (params) => {
      params = params || {};
      const q = Object.keys(params)
        .filter((k) => params[k] !== "" && params[k] !== null && params[k] !== undefined)
        .map((k) => k + "=" + encodeURIComponent(params[k]))
        .join("&");
      return request("GET", "/admin/requests" + (q ? "?" + q : ""));
    },
    listAttempts: (reqId) => request("GET", "/admin/requests/" + encodeURIComponent(reqId) + "/attempts"),
  };

  window.RP = api;

  // 共用流读取器：处理跨包中文、CRLF、多行事件及断线，取消会释放连接。
  async function stream(path, body, onEvent, signal, onHeaders, extraHeaders = {}) {
    if (!keyValue) key.reload();
    const resp = await fetch(baseUrl() + path, {method:"POST", headers:{"Content-Type":"application/json", "Authorization":"Bearer " + keyValue, ...extraHeaders}, body:JSON.stringify(body), signal, redirect:"error", cache:"no-store"});
    // 错误响应同样带有请求与预设诊断，先读取头再处理错误。
    if (onHeaders) onHeaders(resp.headers);
    if (!resp.ok) {
      let data; try {data=await resp.json();} catch {data=null;}
      if (resp.status === 401 && keyValue && unauthorizedHandler) {
        unauthorizedHandler();
      }
      throw new ApiError(resp.status,data);
    }
    if (!resp.body || !(resp.headers.get("content-type")||"").includes("text/event-stream")) throw new Error("后端没有返回消息流");
    const reader=resp.body.getReader();
    const decoder=new TextDecoder();
    let buffer="", terminal=false;
    function consume() {
      let match;
      while ((match=/\r?\n\r?\n/.exec(buffer))) {
        const frame=buffer.slice(0,match.index); buffer=buffer.slice(match.index+match[0].length);
        const value=frame.split(/\r?\n/).filter(line=>line.startsWith("data:")).map(line=>line.slice(5).replace(/^ /,"")).join("\n");
        if (!value) continue;
        if(value==="[DONE]"){terminal=true;continue;}
        const event=JSON.parse(value);
        if(event.error)throw new ApiError(502,event);
        if(event.type==="done")terminal=true;
        onEvent(event);
      }
    }
    try {
      for (;;) {
        const {done,value}=await reader.read();
        if(done){buffer+=decoder.decode();consume();break;}
        buffer+=decoder.decode(value,{stream:true});consume();
        if(buffer.length>2*1024*1024)throw new Error("消息流单个事件超过大小限制");
      }
      if (!terminal) throw new Error("连接提前结束，回复可能不完整");
    } finally {await reader.cancel().catch(()=>{});reader.releaseLock();}
  }
})();
