// 账号页的筛选与凭证识别只处理用户主动提供的数据，不读取本机登录文件。
(function(){
  "use strict";
  const credentialKind=input=>{
    const key=input?.api_key || input?.OPENAI_API_KEY;
    return typeof key==="string" && key.trim()?{auth_type:"api_key",key}: {auth_type:"oauth",key:""};
  };
  const state=a=>!a.enabled?"disabled":!a.has_credential?"missing":a.status==="cooldown"?"cooldown":a.status==="ready" && a.ready!==false && (!a.verification_state || a.verification_state==="verified")?"ready":"unverified";
  const isAttention=a=>["cooldown","missing","unverified"].includes(state(a));
  const num=v=>typeof v==="number" && Number.isFinite(v) && v>=0;
  function classifyModel(modelId){
    return (typeof window!=="undefined" && window.RPShared) ? window.RPShared.classifyModel(modelId) : {id:"other",label:"其他模型",order:90};
  }
  function quotaProgress(quota){
    if(!quota || quota.state!=="ok" || !Array.isArray(quota.amounts))return null;
    const item=quota.amounts.find(a=>num(a?.remaining) && num(a?.total) && a.total>0);
    if(!item)return null;
    const pct=Math.max(0,Math.min(100,Math.round(item.remaining/item.total*100)));
    return {
      pct,remaining:item.remaining,total:item.total,used:num(item.used)?item.used:Math.max(0,item.total-item.remaining),
      unit:item.unit||"",label:item.label||"主额度",
      tone:pct<=15?"err":pct<=35?"warn":"ok"
    };
  }
  function groupModels(models,query=""){
    const q=String(query||"").trim().toLowerCase();
    const map=new Map();
    for(const m of (models||[])){
      if(!m || typeof m!=="string")continue;
      if(q && !m.toLowerCase().includes(q) && !classifyModel(m).label.toLowerCase().includes(q))continue;
      const cat=classifyModel(m);
      if(!map.has(cat.id))map.set(cat.id,{id:cat.id,label:cat.label,order:cat.order,models:[]});
      map.get(cat.id).models.push(m);
    }
    return [...map.values()].sort((a,b)=>(a.order-b.order)||a.label.localeCompare(b.label,"zh-CN")).map(g=>({
      ...g,models:[...g.models].sort((a,b)=>a.localeCompare(b))
    }));
  }
  function identityLabel(a){
    if(!a)return "";
    const parts=[];
    if(a.credential_nickname)parts.push(a.credential_nickname);
    if(a.credential_domain)parts.push(a.credential_domain);
    if(!parts.length && a.remote_uid)parts.push("UID:"+a.remote_uid);
    return parts.join(" · ");
  }
  function buildCredential(f,p) {
    const models = [...new Set(f.api_models.split(/[\s,，]+/).filter(Boolean))];
    if (f.auth_type === "api_key" && !f.rawJSON) {
      if (!f.api_key.trim()) throw Error("请填写该平台的 API 密钥");
      if (p.models_required && !models.length) throw Error("该平台需要填写实际模型 ID");
      let endpoint = f.api_base_url.trim().replace(/\/+$/,"");
      if (!endpoint) throw Error("请填写 API 基础地址");
      if (/\/(chat\/completions|responses|messages|models)$/.test(endpoint)) throw Error("请填写基础地址，去掉末尾的具体接口路径");
      if (endpoint.includes("{workspace_id}")) {
        if (!/^[a-zA-Z0-9-]+$/.test(f.workspace_id.trim())) throw Error("请填写有效的百炼业务空间 ID");
        endpoint = endpoint.replaceAll("{workspace_id}",f.workspace_id.trim());
      }
      const preset=(p.endpoints||[]).find(e=>e.url===f.api_base_url.trim().replace(/\/+$/,""));
      if (preset && preset.region !== f.region) throw Error("地区与官方地址不一致，请重新选择站点");
      const apiKey=f.api_key.trim();
      if (/^(Bearer\s+|\{)/i.test(apiKey)) throw Error("密钥栏只填密钥本身，请去掉 Bearer 前缀或从文件导入 JSON");
      const credential={base_url:endpoint,api_key:apiKey,models};
      if(f.provider==="muse-app" && f.bridgeAccount?.trim())credential.bridge_account_id=f.bridgeAccount.trim();
      return JSON.stringify(credential);
    }
    const raw=f.credential.trim();
    if (!raw) {
      if (f.provider==="workbuddy") return "";
      throw Error("请导入本人客户端凭证或使用浏览器授权");
    }
    let value;
    try {value=JSON.parse(raw);} catch {throw Error("凭证不是合法的 JSON");}
    if (!value || typeof value!=="object" || Array.isArray(value)) throw Error("凭证须为 JSON 对象");
    if (["qoder","trae","trae-intl"].includes(f.provider)) {
      if (!value.region && !value.auth?.region) value.region=f.region;
      if (f.provider==="trae"){value.variant=f.trae_variant;value.scene=f.trae_scene;}
    }
    if (f.provider!=="workbuddy" && models.length) value.models=models;
    if (f.provider==="gemini" && value.type!=="service_account" && value.mode!=="vertex" && !f.rawJSON) {
      value.mode="code_assist";
      value.base_url="https://cloudcode-pa.googleapis.com/v1internal";
      for(const k of ["project_id","client_id","client_secret"]) if(f[k].trim())value[k]=f[k].trim();
    }
    return JSON.stringify(value);
  }
  window.RPAccounts={
    buildCredential,
    state,credentialKind,classifyModel,quotaProgress,groupModels,identityLabel,
    region(input,family){
      const auth=input.auth || input;const region=auth.region || input.region;
      if(region==="global" || region==="intl")return "global";
      if(region==="cn")return "cn";
      if(family==="trae-intl")return "global";
      let domain=String(auth.domain || input.domain || "").trim().toLowerCase();
      try{domain=new URL(domain.includes("://")?domain:"https://"+domain).hostname;}catch{return "";}
      const match=base=>domain===base || domain.endsWith("."+base);
      if(family==="workbuddy"){
        if(["workbuddy.ai","codebuddy.ai","workbuddy.com"].some(match))return "global";
        if(["codebuddy.cn","workbuddy.cn","copilot.tencent.com"].some(match))return "cn";
      }
      if(family==="qoder"){if(["qoder.com","qoder.sh"].some(match))return "global";if(match("qoder.cn"))return "cn";}
      if(family==="trae" && match("trae.cn"))return "cn";
      return "";
    },
    filter(list,options){
      const needle=String(options.query || "").trim().toLowerCase();
      let rows=list.filter(a=>(!options.provider || a.provider===options.provider) && (!options.region || a.region===options.region) && (!options.state || (options.state==="attention"?isAttention(a):state(a)===options.state)) && (!needle || [a.name,a.id,a.provider,a.remote_uid,a.credential_nickname,a.credential_domain,a.credential_enterprise_id,a.quota_group,...(a.models || [])].join(" ").toLowerCase().includes(needle)));
      if(options.sort==="name")rows=rows.slice().sort((a,b)=>String(a.name || a.id).localeCompare(String(b.name || b.id),"zh-CN"));
      else if(options.sort==="priority")rows=rows.slice().sort((a,b)=>(Number(b.priority)||0)-(Number(a.priority)||0) || (Number(b.weight)||0)-(Number(a.weight)||0) || String(a.name||a.id).localeCompare(String(b.name||b.id),"zh-CN"));
      else if(options.sort==="state"){const rank={ready:0,cooldown:1,unverified:2,missing:3,disabled:4};rows=rows.slice().sort((a,b)=>(rank[state(a)]??9)-(rank[state(b)]??9) || (Number(b.priority)||0)-(Number(a.priority)||0));}
      else if(options.sort==="traffic")rows=rows.slice().sort((a,b)=>(Number(b.traffic?.requests)||0)-(Number(a.traffic?.requests)||0) || (Number(b.traffic?.total_tokens)||0)-(Number(a.traffic?.total_tokens)||0) || String(a.name||a.id).localeCompare(String(b.name||b.id),"zh-CN"));
      else if(options.sort==="created")rows=rows.slice().sort((a,b)=>(Date.parse(b.created_at)||0)-(Date.parse(a.created_at)||0));
      return rows;
    },
    summary(list){
      return {
        total:list.length,
        enabled:list.filter(a=>a.enabled).length,
        ready:list.filter(a=>state(a)==="ready").length,
        missing:list.filter(a=>!a.has_credential).length,
        cooldown:list.filter(a=>state(a)==="cooldown").length,
        attention:list.filter(isAttention).length,
        autoCheckin:list.filter(a=>a.checkin?.supported && a.auto_checkin).length,
        checkinSupported:list.filter(a=>a.checkin?.supported).length,
        traffic24hRequests:list.reduce((n,a)=>n+(Number(a.traffic?.requests)||0),0),
        traffic24hTokens:list.reduce((n,a)=>n+(Number(a.traffic?.total_tokens)||0),0),
      };
    }
  };
})();
