// 账号页的筛选与凭证识别只处理用户主动提供的数据，不读取本机登录文件。
(function(){
  "use strict";
  const credentialKind=input=>{
    const key=input?.api_key || input?.OPENAI_API_KEY;
    return typeof key==="string" && key.trim()?{auth_type:"api_key",key}: {auth_type:"oauth",key:""};
  };
  const state=a=>!a.enabled?"disabled":!a.has_credential?"missing":a.status==="cooldown"?"cooldown":a.status==="ready" && a.ready!==false?"ready":"unverified";
  const isAttention=a=>["cooldown","missing","unverified"].includes(state(a));
  const num=v=>typeof v==="number" && Number.isFinite(v) && v>=0;
  function classifyModel(modelId){
    const raw=String(modelId||"").trim().toLowerCase();
    const clean=raw.includes("/")?raw.slice(raw.indexOf("/")+1):raw;
    if(/^(auto|default|fast|smart|balanced|reasoning|coding|code|agent|pro|mini|lite)$/.test(clean))return {id:"routing",label:"智能路由档位",order:60};
    if(/(kling|jimeng|sora|vidu|flux|dall-e|imagen|midjourney|seedance|seedream|video|image|cogview|wanx|veo|luma|runway|hailuo)/.test(clean))return {id:"media",label:"图像与视频",order:55};
    if(clean.includes("deepseek"))return {id:"deepseek",label:"DeepSeek",order:10};
    if(/(^|[-_/])(chatglm|glm|zhipu)/.test(clean)||clean.includes("glm"))return {id:"glm",label:"GLM · 智谱",order:15};
    if(clean.includes("kimi")||clean.includes("moonshot"))return {id:"kimi",label:"Kimi",order:20};
    if(clean.includes("hunyuan")||/^hy\d/.test(clean))return {id:"hunyuan",label:"腾讯混元",order:25};
    if(clean.includes("minimax")||clean.includes("abab"))return {id:"minimax",label:"MiniMax",order:30};
    if(clean.includes("qwen")||clean.includes("qwq"))return {id:"qwen",label:"通义千问",order:32};
    if(clean.includes("claude"))return {id:"claude",label:"Claude",order:35};
    if(/^(gpt|o1|o3|o4|chatgpt)/.test(clean)||clean.includes("codex"))return {id:"openai",label:"OpenAI / GPT",order:40};
    if(clean.includes("gemini"))return {id:"gemini",label:"Gemini",order:45};
    if(clean.includes("mimo"))return {id:"mimo",label:"小米 MiMo",order:48};
    if(clean.startsWith("step-")||clean.includes("stepfun"))return {id:"step",label:"阶跃星辰",order:50};
    if(clean.includes("doubao")||clean.includes("skylark"))return {id:"doubao",label:"豆包 · 字节",order:52};
    return {id:"other",label:"其他模型",order:70};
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
      if(q && !m.toLowerCase().includes(q))continue;
      const cat=classifyModel(m);
      if(!map.has(cat.id))map.set(cat.id,{id:cat.id,label:cat.label,order:cat.order,models:[]});
      map.get(cat.id).models.push(m);
    }
    return [...map.values()].sort((a,b)=>(a.order-b.order)||a.label.localeCompare(b.label,"zh-CN")).map(g=>({
      ...g,models:[...g.models].sort((a,b)=>a.localeCompare(b))
    }));
  }
  window.RPAccounts={
    state,credentialKind,classifyModel,quotaProgress,groupModels,
    region(input,family){
      const auth=input.auth || input;const region=auth.region || input.region;
      if(region==="global" || region==="intl")return "global";
      if(region==="cn")return "cn";
      if(family==="trae-intl")return "global";
      let domain=String(auth.domain || input.domain || "").trim().toLowerCase();
      try{domain=new URL(domain.includes("://")?domain:"https://"+domain).hostname;}catch{return "";}
      const match=base=>domain===base || domain.endsWith("."+base);
      if(family==="workbuddy"){
        if(["www.workbuddy.ai","www.codebuddy.ai"].some(match))return "global";
        if(["codebuddy.cn","copilot.tencent.com"].some(match))return "cn";
      }
      if(family==="qoder"){if(["qoder.com","qoder.sh"].some(match))return "global";if(match("qoder.cn"))return "cn";}
      if(family==="trae" && match("trae.cn"))return "cn";
      return "";
    },
    filter(list,options){
      const needle=String(options.query || "").trim().toLowerCase();
      let rows=list.filter(a=>(!options.provider || a.provider===options.provider) && (!options.region || a.region===options.region) && (!options.state || (options.state==="attention"?isAttention(a):state(a)===options.state)) && (!needle || [a.name,a.id,a.provider,...(a.models || [])].join(" ").toLowerCase().includes(needle)));
      if(options.sort==="name")rows=rows.slice().sort((a,b)=>String(a.name || a.id).localeCompare(String(b.name || b.id),"zh-CN"));
      else if(options.sort==="priority")rows=rows.slice().sort((a,b)=>(Number(b.priority)||0)-(Number(a.priority)||0) || (Number(b.weight)||0)-(Number(a.weight)||0) || String(a.name||a.id).localeCompare(String(b.name||b.id),"zh-CN"));
      else if(options.sort==="state"){const rank={ready:0,cooldown:1,unverified:2,missing:3,disabled:4};rows=rows.slice().sort((a,b)=>(rank[state(a)]??9)-(rank[state(b)]??9) || (Number(b.priority)||0)-(Number(a.priority)||0));}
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
      };
    }
  };
})();
