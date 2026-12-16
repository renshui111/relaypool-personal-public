// 完整聊天工作区；会话只保存在当前浏览器，模型调用仍由后端号池执行。
(function(){
  "use strict";
  const historyPrefix="relaypool.chat.v1.";
  const makeID=()=>Date.now().toString(36)+Math.random().toString(36).slice(2,10);
  function storageKey(){return historyPrefix+encodeURIComponent(RP.baseUrl());}
  const enterSendKey="relaypool.chat.enterSend";
  function readEnterSend(){try{return localStorage.getItem(enterSendKey)==="1";}catch{return false;}}
  function saveEnterSend(v){try{localStorage.setItem(enterSendKey,v?"1":"0");}catch{}}
  const providerLabels={workbuddy:"WorkBuddy",officeace:"果办 OfficeAce",codearts:"华为云码道",qoder:"Qoder",trae:"Trae",claude:"Claude",gemini:"Gemini",codex:"Codex",openai:"OpenAI","openai-compatible":"兼容 API",deepseek:"DeepSeek",grok:"Grok",qwen:"通义千问",glm:"GLM 智谱",kimi:"Kimi",doubao:"豆包",hunyuan:"腾讯混元",mimo:"小米 MiMo"};
  function chatProviderLabel(p){return providerLabels[p]||p||""; }
  function classifyChatModel(m){
    const id=typeof m==="string"?m:(m?.id||"");
    const raw=id.toLowerCase();
    const clean=raw.includes("/")?raw.slice(raw.indexOf("/")+1):raw;
    const isRoute=/^(auto|default|fast|smart|balanced|reasoning|coding|code|agent|pro|mini|lite)$/.test(clean);
    let catId="other",catLabel="其他模型",catOrder=70;
    if(isRoute){catId="routing";catLabel="智能路由档位";catOrder=60;}
    else if(/(kling|jimeng|sora|vidu|flux|dall-e|imagen|midjourney|seedance|seedream|video|image|cogview|wanx|veo|luma|runway|hailuo)/.test(clean)){catId="media";catLabel="图像与视频";catOrder=55;}
    else if(clean.includes("deepseek")){catId="deepseek";catLabel="DeepSeek";catOrder=10;}
    else if(/(^|[-_/])(chatglm|glm|zhipu)/.test(clean)||clean.includes("glm")){catId="glm";catLabel="GLM · 智谱";catOrder=15;}
    else if(clean.includes("kimi")||clean.includes("moonshot")){catId="kimi";catLabel="Kimi";catOrder=20;}
    else if(clean.includes("hunyuan")||/^hy\d/.test(clean)){catId="hunyuan";catLabel="腾讯混元";catOrder=25;}
    else if(clean.includes("minimax")||clean.includes("abab")){catId="minimax";catLabel="MiniMax";catOrder=30;}
    else if(clean.includes("qwen")||clean.includes("qwq")){catId="qwen";catLabel="通义千问";catOrder=32;}
    else if(clean.includes("claude")){catId="claude";catLabel="Claude";catOrder=35;}
    else if(/^(gpt|o1|o3|o4|chatgpt)/.test(clean)||clean.includes("codex")){catId="openai";catLabel="OpenAI / GPT";catOrder=40;}
    else if(clean.includes("gemini")){catId="gemini";catLabel="Gemini";catOrder=45;}
    else if(clean.includes("mimo")){catId="mimo";catLabel="小米 MiMo";catOrder=48;}
    else if(clean.startsWith("step-")||clean.includes("stepfun")){catId="step";catLabel="阶跃星辰";catOrder=50;}
    else if(clean.includes("doubao")||clean.includes("skylark")){catId="doubao";catLabel="豆包 · 字节";catOrder=52;}
    const providers=Array.isArray(m?.providers)?m.providers:(m?.owned_by?[m.owned_by]:[]);
    return {id,catId,catLabel,catOrder,providers};
  }
  const tokenLimits=[1024,2048,4096,8192,16384,32768];
  const chatStarters=[
    {tag:"架构代码",title:"重构并排查代码隐患",desc:"逐行审视边界条件、并发竞争与可维护性，给出可直接落地的修复补丁。",prompt:"请作为资深系统工程师帮我审查下面这段代码，指出潜在的边界漏洞、性能瓶颈，并给出精简重构版本：\n\n"},
    {tag:"深度思考",title:"复杂方案推演与选型",desc:"从成本、延迟、扩展性三个维度对比技术路线，输出结构化决策矩阵。",prompt:"我正在设计一个高可靠服务模块，请帮我从架构复杂度、首字延迟与可维护性三个维度分析可选方案，并用表格对比：\n\n"},
    {tag:"文档提炼",title:"长文档要点与行动清单",desc:"把零散需求或会议记录提炼为清晰的目标、风险与可执行步骤。",prompt:"请把下面这段内容提炼成「核心结论 / 关键风险 / 待办清单」三部分，要求直击重点、避免空话：\n\n"},
    {tag:"多号实测",title:"快速验证模型推理与格式",desc:"用一条轻量提示检查响应延迟、Markdown 表格排版与代码规范。",prompt:"请用三行总结 HTTP/3 相比 HTTP/2 的核心改进，并附一个简短的对比表格和 5 行 Go 伪代码示例。"}
  ];
  const systemTemplates=[
    {name:"精简中文专家",text:"请使用简洁、准确的简体中文回答。技术问题先给核心结论与关键代码，再按需补充原理解释，避免客套铺垫。"},
    {name:"代码架构审查",text:"请以资深代码审阅者的视角回答：优先检查正确性、边界条件与安全性；给出具体文件/行级建议与最小改动方案。"},
    {name:"清空指令",text:""}
  ];
  function normalizeConversationList(data){
    if(!Array.isArray(data))return [];
    return data.slice(0,50).filter(c=>c && typeof c.id==="string" && typeof c.title==="string" && Array.isArray(c.messages) && c.messages.every(m=>m && ["user","assistant"].includes(m.role) && typeof m.content==="string" && m.content.length<=100000)).map(c=>({...c,model:typeof c.model==="string"?c.model:"",account:typeof c.account==="string"?c.account:"",system:typeof c.system==="string"?c.system:"",draft:typeof c.draft==="string"?c.draft.slice(0,30000):"",maxTokens:tokenLimits.includes(Number(c.maxTokens))?Number(c.maxTokens):2048,requestUsage:c.requestUsage!==false,injectArmor:c.injectArmor!==false,singleAttempt:c.singleAttempt===true,messages:c.messages.slice(-200).map(m=>({...m,status:m.status==="streaming"?"stopped":m.status}))}));
  }
  // 仅按三反引号围栏切分纯文本与代码段，绝不解析 HTML，避免模型输出导致脚本注入。
  function parseBlocks(raw){
    const text=typeof raw==="string"?raw:"";
    if(!text.includes("```"))return [{id:0,kind:"text",lang:"",text}];
    const lines=text.split(/\r?\n/),blocks=[];
    let inCode=false,lang="",buf=[];
    const flush=(kind,language)=>{
      const body=buf.join("\n");
      if(kind==="code" || body.length){blocks.push({id:blocks.length,kind,lang:language,text:body});}
      buf=[];
    };
    for(const line of lines){
      const trimmed=line.trimStart();
      if(!inCode && trimmed.startsWith("```")){
        flush("text","");
        inCode=true;
        lang=trimmed.slice(3).trim().slice(0,32);
      }else if(inCode && /^```\s*$/.test(trimmed)){
        flush("code",lang);
        inCode=false;
        lang="";
      }else{
        buf.push(line);
      }
    }
    if(buf.length || inCode)flush(inCode?"code":"text",inCode?lang:"");
    return blocks.length?blocks:[{id:0,kind:"text",lang:"",text}];
  }
  // 零 HTML / 零 v-html 的结构化纯文本 Markdown AST 解析：所有片段最终都以文本节点插值渲染。
  function parseInline(text){
    const s=typeof text==="string"?text:"";
    if(!s)return [{id:0,t:"text",v:""}];
    if(s.length>24000)return [{id:0,t:"text",v:s}];
    const out=[];
    let i=0,plain="",sid=0;
    const flushPlain=()=>{if(plain){out.push({id:sid++,t:"text",v:plain});plain="";}};
    while(i<s.length){
      if(s[i]==="`"){
        const end=s.indexOf("`",i+1);
        if(end>i+1 && !s.slice(i+1,end).includes("\n")){
          flushPlain();
          out.push({id:sid++,t:"code",v:s.slice(i+1,end)});
          i=end+1;continue;
        }
      }
      if(s[i]==="*" && s[i+1]==="*"){
        const end=s.indexOf("**",i+2);
        if(end>i+2 && !s.slice(i+2,end).includes("\n")){
          flushPlain();
          out.push({id:sid++,t:"bold",v:s.slice(i+2,end)});
          i=end+2;continue;
        }
      }
      if(s[i]==="~" && s[i+1]==="~"){
        const end=s.indexOf("~~",i+2);
        if(end>i+2 && !s.slice(i+2,end).includes("\n")){
          flushPlain();
          out.push({id:sid++,t:"strike",v:s.slice(i+2,end)});
          i=end+2;continue;
        }
      }
      if(s[i]==="*" && s[i+1]!=="*" && s[i+1]!==" "){
        const end=s.indexOf("*",i+1);
        if(end>i+1 && s[end-1]!==" " && !s.slice(i+1,end).includes("\n")){
          flushPlain();
          out.push({id:sid++,t:"italic",v:s.slice(i+1,end)});
          i=end+1;continue;
        }
      }
      plain+=s[i++];
    }
    flushPlain();
    return out.length?out:[{id:0,t:"text",v:s}];
  }
  function splitTableRow(line){
    let inner=line.trim();
    if(inner.startsWith("|"))inner=inner.slice(1);
    if(inner.endsWith("|"))inner=inner.slice(0,-1);
    return inner.split("|").map(c=>c.trim());
  }
  function parseRichBlocks(raw){
    const text=typeof raw==="string"?raw:"";
    if(!text)return [];
    if(text.length>120000)return [{id:0,kind:"p",spans:[{id:0,t:"text",v:text}]}];
    const blocks=[];
    let bid=0;
    const addTextBlocks=chunk=>{
      const lines=chunk.split(/\r?\n/);
      let i=0;
      while(i<lines.length){
        const line=lines[i],trimmed=line.trim();
        if(!trimmed){i++;continue;}
        if(/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)){
          blocks.push({id:bid++,kind:"hr"});
          i++;continue;
        }
        const hm=trimmed.match(/^(#{1,4})\s+(.+)$/);
        if(hm){
          blocks.push({id:bid++,kind:"heading",level:hm[1].length,spans:parseInline(hm[2])});
          i++;continue;
        }
        if(trimmed.includes("|") && i+1<lines.length && /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/.test(lines[i+1])){
          const headers=splitTableRow(trimmed).map((cell,ci)=>({id:ci,spans:parseInline(cell)}));
          const rows=[];
          i+=2;
          while(i<lines.length && lines[i].trim() && lines[i].includes("|")){
            const rawCells=splitTableRow(lines[i]);
            const norm=headers.map((_,ci)=>({id:ci,spans:parseInline(rawCells[ci]||"")}));
            rows.push({id:rows.length,cells:norm});
            i++;
          }
          blocks.push({id:bid++,kind:"table",headers,rows});
          continue;
        }
        if(/^\s*>\s?/.test(line)){
          const qLines=[];
          while(i<lines.length && /^\s*>\s?/.test(lines[i])){
            qLines.push({id:qLines.length,spans:parseInline(lines[i].replace(/^\s*>\s?/,""))});
            i++;
          }
          blocks.push({id:bid++,kind:"quote",lines:qLines});
          continue;
        }
        if(/^\s*[-*+]\s+/.test(line)){
          const items=[];
          while(i<lines.length && /^\s*[-*+]\s+/.test(lines[i])){
            items.push({id:items.length,spans:parseInline(lines[i].replace(/^\s*[-*+]\s+/,""))});
            i++;
          }
          blocks.push({id:bid++,kind:"ul",items});
          continue;
        }
        if(/^\s*\d+\.\s+/.test(line)){
          const items=[];
          while(i<lines.length && /^\s*\d+\.\s+/.test(lines[i])){
            items.push({id:items.length,spans:parseInline(lines[i].replace(/^\s*\d+\.\s+/,""))});
            i++;
          }
          blocks.push({id:bid++,kind:"ol",items});
          continue;
        }
        const pLines=[];
        while(i<lines.length){
          const cur=lines[i],ct=cur.trim();
          if(!ct || /^(-{3,}|\*{3,}|_{3,})$/.test(ct) || /^(#{1,4})\s+/.test(ct) || /^\s*>\s?/.test(cur) || /^\s*[-*+]\s+/.test(cur) || /^\s*\d+\.\s+/.test(cur))break;
          if(ct.includes("|") && i+1<lines.length && /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/.test(lines[i+1]))break;
          pLines.push(cur);
          i++;
        }
        blocks.push({id:bid++,kind:"p",spans:parseInline(pLines.join("\n"))});
      }
    };
    for(const part of parseBlocks(text)){
      if(part.kind==="code")blocks.push({id:bid++,kind:"code",lang:part.lang,text:part.text});
      else addTextBlocks(part.text);
    }
    return blocks.length?blocks:[{id:0,kind:"p",spans:parseInline(text)}];
  }
  function newConversation(){return {id:makeID(),title:"新对话",model:"",account:"",system:"",draft:"",maxTokens:2048,requestUsage:true,injectArmor:true,singleAttempt:false,updated:Date.now(),messages:[]};}
  function loadHistory(key=storageKey()){
    try {
      const raw=localStorage.getItem(key);
      if(!raw || raw.length>2*1024*1024)return [];
      return normalizeConversationList(JSON.parse(raw));
    }catch{return [];}
  }
  function activeConversation(history,key){try{return history.find(c=>c.id===localStorage.getItem(key+".active"))||history[0];}catch{return history[0];}}
  function download(name,text){
    const url=URL.createObjectURL(new Blob([text],{type:"text/plain;charset=utf-8"}));
    const link=document.createElement("a");link.href=url;link.download=name;link.click();setTimeout(()=>URL.revokeObjectURL(url),1000);
  }
  async function copy(text){
    if(navigator.clipboard && window.isSecureContext){try{await navigator.clipboard.writeText(text);return;}catch{/* 浏览器拒绝剪贴板权限时使用文本复制。 */}}
    const active=document.activeElement,start=active?.selectionStart,end=active?.selectionEnd,direction=active?.selectionDirection;
    const input=document.createElement("textarea");input.value=text;input.style.position="fixed";input.style.opacity="0";
    // 局域网 HTTP 的复制不能抢走草稿焦点，失败时也必须移除临时文本框。
    try{document.body.append(input);input.select();if(!document.execCommand("copy"))throw new Error("浏览器不能复制，请手动选中消息复制");}
    finally{input.remove();if(active?.isConnected){active.focus({preventScroll:true});if(typeof start==="number" && typeof end==="number" && active.setSelectionRange)active.setSelectionRange(start,end,direction);}}
  }
  window.RPChat={createVM(reactive,nextTick,toast){
    let controller=null,saveTimer=null,scrollPending=false,forceScroll=false,resizeObserver=null,observedPane=null,paneHeight=0,layoutPending=false;
    let savedKey=storageKey();
    const history=loadHistory(savedKey);if(!history.length)history.push(newConversation());
    const active=activeConversation(history,savedKey);
    const vm=reactive({
      // 手机按需展开模型和账号选项，把主要空间留给对话；不改变选择或存储。
      modelControlsOpen:false,
      sidebarCollapsed:false,
      inspectorOpen:false,
      modelPickerOpen:false,
      modelCategory:"all",
      pendingClear:false,
      enterToSend:readEnterSend(),
      starters:chatStarters,
      systemTemplates:systemTemplates,
      conversations:history,activeID:active.id,models:[],accounts:[],accountsLoaded:false,keyPolicy:null,input:active.draft,busy:false,stopping:false,error:"",notice:"",storageError:"",loading:false,manualModel:false,modelQuery:"",historyQuery:"",historyOpen:false,renaming:false,titleInput:"",pendingDelete:false,followOutput:true,
      armorPreview:null,armorPreviewError:"",armorPreviewBusy:false,armorPreviewSequence:0,armorSwitchBusy:false,
      get injectArmor(){return this.current.injectArmor!==false;},
      set injectArmor(value){this.current.injectArmor=!!value;},
      get keyArmorAllowed(){return !!(this.keyPolicy?.armor_allowed || this.armorPreview?.key_armor_allowed);},
      get keyArmorEnabled(){return !!(this.keyPolicy?.armor_enabled || this.armorPreview?.key_armor_enabled);},
      get armorChipState(){
        if(!this.injectArmor)return {tone:"off",label:"本会话不注入"};
        if(this.armorPreviewBusy)return {tone:"muted",label:"诊断中"};
        if(this.armorPreview?.effective)return {tone:"on",label:"注入破甲：开"};
        if(this.keyPolicy && !this.keyArmorEnabled)return {tone:"muted",label:"密钥总开关关"};
        return {tone:"muted",label:"无匹配预设"};
      },
      toggleInjectArmor(){
        if(this.busy)return;
        this.injectArmor=!this.injectArmor;
        this.persist();
        this.inspectArmor();
      },
      async enableKeyArmor(){
        if(this.busy || this.armorSwitchBusy || typeof RP.setCurrentKeyArmor!=="function")return;
        this.armorSwitchBusy=true;
        try{
          await RP.setCurrentKeyArmor(true);
          if(this.keyPolicy)this.keyPolicy.armor_enabled=true;
          this.injectArmor=true;
          this.persist();
          toast("已开启当前密钥破甲总开关");
          await this.inspectArmor();
        }catch(e){toast("开启失败："+e.message,false);}
        finally{this.armorSwitchBusy=false;}
      },
      async inspectArmor(task=""){
        const model=this.current.model.trim(),account=this.current.account,inject=this.injectArmor,sequence=++this.armorPreviewSequence;
        this.armorPreview=null;this.armorPreviewError="";this.armorPreviewBusy=false;
        if(!model || typeof RP.resolveArmor!=="function")return;
        this.armorPreviewBusy=true;
        try{
          const body=String(task||"").trim().slice(0,8192);
          const result=inject ? await RP.resolveArmor(model,account,{},body) : await RP.resolveArmor(model,account,{"X-RelayPool-Armor":"0"},body);
          if(sequence===this.armorPreviewSequence && model===this.current.model.trim() && account===this.current.account && inject===this.injectArmor)this.armorPreview=result;
        }
        catch(e){if(sequence===this.armorPreviewSequence)this.armorPreviewError="预设诊断读取失败："+e.message;}
        finally{if(sequence===this.armorPreviewSequence)this.armorPreviewBusy=false;}
      },
      modelChanged(){this.persist();this.inspectArmor();},
      // 只说明提示是否进入网关请求；失败时不能称为上游已执行。
      armorExplanation(message){
        const labels={injected:"预设已加入网关请求",disabled:"当前密钥未启用破甲",request_disabled:"本次请求关闭预设",model_disabled:"这个型号已单独关闭",no_presets:"没有加载预设",unknown_model:"实际型号无法识别，未加入预设",no_matching_preset:"这个系列没有可用预设",selection_forbidden:"不允许请求指定预设",configuration_error:"预设配置不可用"};
        const label=labels[message.armor_status] || (message.armor==="none"?"本次未应用预设":message.armor && message.armor!=="unknown"?"网关报告已应用预设":"没有收到预设诊断");
        return label+(message.status==="failed"?"；请求失败，上游执行未确认":"；不代表模型限制已被突破");
      },
      get current(){return this.conversations.find(c=>c.id===this.activeID)||this.conversations[0];},
      get maxTokens(){return this.current.maxTokens;},
      set maxTokens(value){this.current.maxTokens=Number(value);},
      get requestUsage(){return this.current.requestUsage;},
      set requestUsage(value){this.current.requestUsage=!!value;},
      get shouldRequestUsage(){const provider=this.selectedAccount?.provider||this.models.find(m=>m.id===this.current.model)?.owned_by;return this.requestUsage && ["openai","openai-compatible","deepseek","grok","qwen","glm","kimi","doubao","hunyuan","mimo"].includes(provider);},
      get enabledAccounts(){return this.accounts.filter(a=>a.enabled && this.accountAllowed(a.id));},
      accountAllowed(id){return !!this.keyPolicy && (this.keyPolicy.all_accounts || this.keyPolicy.account_ids.includes(id));},
      modelAllowed(id,channel=""){
        if(!this.keyPolicy)return false;
        if(this.keyPolicy.all_models)return true;
        const canon=v=>String(v).trim().toLowerCase().replace(/[_ ]/g,"-");
        // Pinned accounts and variants already identify the channel. Preserve
        // any organization prefix in the upstream model name.
        const slash=id.indexOf("/");
        if(!channel && slash>0){channel=id.slice(0,slash);id=id.slice(slash+1);}
        const resolve=name=>{
          const value=canon(name);
          const row=this.models.find(m=>m && (canon(m.id)===value ||
            (m.variants||[]).some(v=>(!channel || v.provider===channel)&&canon(v.model)===value)));
          return row?canon(row.id):value;
        };
        const model=resolve(id);
        return this.keyPolicy.models.some(rule=>{
          const at=rule.indexOf("/");
          if(at<0)return resolve(rule)===model;
          if(rule.slice(0,at)===channel && resolve(rule.slice(at+1))===model)return true;
          // Treat organization/name as a bare model only when confirmed
          // by the permission-filtered server catalog.
          return canon(rule)===model && this.models.some(m=>canon(m.id)===model &&
            (m.variants||[]).some(v=>v.provider===channel && canon(v.model)===canon(id)));
        });
      },
      get selectedAccount(){return this.accounts.find(a=>a.id===this.current.account);},
      get availableModels(){
        const models=this.current.account ? (this.selectedAccount?.models||[]).map(id=>({id})) : this.models;
        const seen=new Set();return models.filter(m=>{if(!m || typeof m.id!=="string" || !m.id || seen.has(m.id) || !((!this.current.account && Array.isArray(m.variants) && m.variants.length ? m.variants.some(v=>this.modelAllowed(v.model,v.provider)) : this.modelAllowed(m.id,this.selectedAccount?.provider||m.owned_by||""))))return false;seen.add(m.id);return true;});
      },
      get filteredModels(){const query=this.modelQuery.trim().toLowerCase();return this.availableModels.filter(m=>!query || [m.id,...(m.providers||[]),...(m.variants||[]).map(v=>v.model)].some(v=>v.toLowerCase().includes(query)));},
      get modelVariants(){return this.current.account?[]:(this.models.find(m=>m.id===this.current.model)?.variants||[]);},
      modelLabel(m){const n=m.providers?.length||0;return m.id+(n>1?' · '+n+' 个平台自动选号':'');},
      providerLabel(p){return chatProviderLabel(p);},
      get activeModelMeta(){
        const id=this.current.model||"";
        const found=this.models.find(m=>m.id===id);
        const info=classifyChatModel(found||{id});
        return {id,catLabel:info.catLabel,providers:info.providers.map(p=>chatProviderLabel(p)),variantCount:this.modelVariants.length};
      },
      get modelPickerCategories(){
        const map=new Map();
        for(const m of this.availableModels){
          const info=classifyChatModel(m);
          if(!map.has(info.catId))map.set(info.catId,{id:info.catId,label:info.catLabel,order:info.catOrder,count:0});
          map.get(info.catId).count++;
        }
        return [...map.values()].sort((a,b)=>(a.order-b.order)||a.label.localeCompare(b.label));
      },
      get pickerFilteredModels(){
        const q=this.modelQuery.trim();
        const list=this.filteredModels;
        const rows=(q || !this.modelCategory || this.modelCategory==="all") ? list : list.filter(m=>classifyChatModel(m).catId===this.modelCategory);
        return rows.map(m=>{
          const info=classifyChatModel(m);
          return {id:m.id,catLabel:info.catLabel,providers:info.providers,providerText:info.providers.map(p=>chatProviderLabel(p)).join(" · "),variantCount:(m.variants||[]).length};
        });
      },
      toggleSidebar(){this.sidebarCollapsed=!this.sidebarCollapsed;},
      toggleInspector(){this.inspectorOpen=!this.inspectorOpen;if(this.inspectorOpen)this.modelPickerOpen=false;this.pendingClear=false;},
      toggleModelPicker(){this.modelPickerOpen=!this.modelPickerOpen;if(this.modelPickerOpen){this.inspectorOpen=false;nextTick(()=>document.getElementById("chat-model-search")?.focus?.());}},
      closeModelPicker(){this.modelPickerOpen=false;},
      pickModel(modelId){if(this.busy)return;this.current.model=modelId;this.manualModel=false;this.modelPickerOpen=false;this.modelChanged();},
      toggleEnterToSend(){this.enterToSend=!this.enterToSend;saveEnterSend(this.enterToSend);},
      clearMessages(){if(this.busy)return;this.current.messages=[];this.pendingClear=false;this.error="";this.notice="当前会话消息已清空";this.persist();this.scroll(true);},
      applyStarter(promptText){if(this.busy)return;this.input=promptText;this.draftChanged();nextTick(()=>document.getElementById("chat-input")?.focus?.());},
      applySystemTemplate(text){if(this.busy)return;this.current.system=text;this.persist();},
      onComposerKeydown(event){
        if(!event || event.isComposing)return;
        const isCmdEnter=(event.ctrlKey || event.metaKey) && event.key==="Enter";
        const isPlainEnter=this.enterToSend && event.key==="Enter" && !event.shiftKey && !event.ctrlKey && !event.metaKey && !event.altKey;
        if(isCmdEnter || isPlainEnter){event.preventDefault();this.send();}
      },
      formatTime(ts){
        if(!Number.isFinite(ts))return "";
        const d=new Date(ts),now=new Date();
        if(d.toDateString()===now.toDateString())return String(d.getHours()).padStart(2,"0")+":"+String(d.getMinutes()).padStart(2,"0");
        return String(d.getMonth()+1).padStart(2,"0")+"-"+String(d.getDate()).padStart(2,"0");
      },
      get filteredConversations(){const query=this.historyQuery.trim().toLowerCase();return this.conversations.filter(c=>!query || c.title.toLowerCase().includes(query));},
      get accountName(){return this.current.account ? this.selectedAccount?.name||"原指定账号不可用" : "号池自动调度";},
      get accountProblem(){if(!this.accountsLoaded)return "账号列表尚未读取，请刷新重试";if(this.current.account){const a=this.selectedAccount;if(!this.accountAllowed(this.current.account))return "当前密钥未获准调用原指定账号，请重新选择";if(!a)return "原指定账号已删除，请重新选择账号";if(!a.enabled)return "指定账号已停用，请重新选择或到账号池启用";if(!a.has_credential)return "指定账号未配置凭证，请到账号池补充";}else if(!this.enabledAccounts.some(a=>a.has_credential))return "暂无启用且已配置凭证的账号，请先到账号池添加";return "";},
      get canSend(){return !this.busy && !this.loading && !this.accountProblem && !!this.input.trim() && !!this.current.model.trim();},
      get canRetry(){const m=this.current.messages,n=m.length;return !this.busy && !this.loading && !this.accountProblem && !!this.current.model.trim() && n>=2 && m[n-2].role==="user" && m[n-1].role==="assistant" && ["failed","stopped"].includes(m[n-1].status);},
      get canRegenerate(){const m=this.current.messages,n=m.length;return !this.busy && !this.loading && !this.accountProblem && !!this.current.model.trim() && n>=2 && m[n-2].role==="user" && m[n-1].role==="assistant" && m[n-1].status==="complete";},
      get canEditLast(){const m=this.current.messages,n=m.length;return !this.busy && !this.loading && n>=2 && m[n-2].role==="user" && m[n-1].role==="assistant";},
      blocks(text){return parseBlocks(text);},
      richBlocks(text){return parseRichBlocks(text);},
      editLast(){
        if(!this.canEditLast)return;
        const pair=this.current.messages.splice(-2,2);
        this.input=pair[0].content;
        this.error="";this.notice="上一条提问已退回输入框，修改后可重新发送";
        this.persist();this.resizeInput();
        nextTick(()=>document.getElementById("chat-input")?.focus?.());
      },
      applyRouteQuery(query){
        if(!query || this.busy)return;
        let created=false;
        if(query.account!==undefined){
          const validAccount = query.account==="" || this.accounts.some(a=>a.id===query.account);
          if(validAccount){
            if(this.current.messages.length && this.current.account!==query.account && this.conversations.length<50){
              this.create();
              created=true;
            }
            this.current.account=query.account;
            this.accountChanged();
          }
        }
        if(query.model){
          if(!created && this.current.messages.length && this.current.model!==query.model && this.conversations.length<50){
            this.create();
          }
          this.current.model=query.model;
          if(this.availableModels.length){
            this.manualModel=!this.availableModels.some(m=>m.id===query.model);
          }
          this.modelChanged();
        }
      },
      get modelListed(){return this.availableModels.some(m=>m.id===this.current.model);},
      get modelVisible(){return this.filteredModels.some(m=>m.id===this.current.model);},
      toggleModelInput(){if(this.busy)return;this.manualModel=!this.manualModel;},
      persist(){
        clearTimeout(saveTimer);saveTimer=null;this.current.draft=this.input;
        try{const value=JSON.stringify(this.conversations);if(value.length>2*1024*1024)throw new Error("会话历史超过 2 MB，请导出后删除旧会话");localStorage.setItem(savedKey,value);localStorage.setItem(savedKey+".active",this.activeID);this.storageError="";}catch(e){this.storageError="历史未保存："+e.message;}
      },
      // 输入时延迟保存，避免每个按键都序列化全部历史；切换和发送立即落盘。
      draftChanged(){this.current.draft=this.input;clearTimeout(saveTimer);saveTimer=setTimeout(()=>this.persist(),500);this.resizeInput();},
      resizeInput(){nextTick(()=>{const el=document.getElementById("chat-input");if(el){el.style.height="auto";el.style.height=Math.min(200,Math.max(46,el.scrollHeight))+"px";}});},
      async reload(){
        if(this.loading || this.busy)return;this.loading=true;this.error="";
        // 不同后端的会话分开保存，切换连接后恢复对应历史。
        if(storageKey()!==savedKey){this.persist();savedKey=storageKey();const restored=loadHistory(savedKey);if(!restored.length)restored.push(newConversation());this.conversations=restored;this.activeID=activeConversation(restored,savedKey).id;this.input=this.current.draft;this.renaming=false;this.pendingDelete=false;this.modelQuery="";this.historyQuery="";this.models=[];this.accounts=[];this.accountsLoaded=false;this.notice="";this.followOutput=true;}
        try{const [models,accounts,key]=await Promise.allSettled([RP.request("GET","/v1/models"),RP.listAccounts(),RP.keyPermissions()]);const errors=[];if(key.status==="fulfilled")this.keyPolicy=key.value.permissions;else{this.keyPolicy=null;errors.push("密钥权限读取失败，请刷新重试");}if(models.status==="fulfilled")this.models=models.value.data||[];else errors.push("模型目录读取失败，未更新的目录仅供参考");if(accounts.status==="fulfilled"){this.accounts=accounts.value.data||[];this.accountsLoaded=true;}else errors.push("账号列表读取失败，请刷新重试");this.error=errors.join("；");if(!this.current.model && this.availableModels.length)this.current.model=this.availableModels[0].id;}finally{this.loading=false;this.inspectArmor();this.resizeInput();this.scroll();}
      },
      select(id){if(this.busy || !this.conversations.some(c=>c.id===id))return;this.persist();this.activeID=id;this.input=this.current.draft;this.error="";this.notice="";this.renaming=false;this.pendingDelete=false;this.pendingClear=false;this.modelPickerOpen=false;this.modelQuery="";this.persist();this.inspectArmor();this.resizeInput();this.scroll(true);},
      create(){if(this.busy)return;if(this.conversations.length>=50){toast("最多保留 50 个会话，请先导出或删除旧会话",false);return;}this.persist();const c=newConversation();c.model=this.current.model;c.account=this.current.account;c.maxTokens=this.maxTokens;c.requestUsage=this.requestUsage;c.injectArmor=this.injectArmor;c.singleAttempt=this.current.singleAttempt;this.conversations.unshift(c);this.activeID=c.id;this.input="";this.error="";this.notice="";this.historyQuery="";this.renaming=false;this.pendingDelete=false;this.pendingClear=false;this.modelPickerOpen=false;this.persist();this.inspectArmor();this.resizeInput();this.scroll(true);},
      requestRemove(){if(!this.busy)this.pendingDelete=true;},
      remove(){if(this.busy || !this.pendingDelete)return;this.conversations=this.conversations.filter(c=>c.id!==this.activeID);if(!this.conversations.length)this.conversations.push(newConversation());this.activeID=this.conversations[0].id;this.input=this.current.draft;this.pendingDelete=false;this.renaming=false;this.error="";this.notice="";this.persist();this.inspectArmor();this.resizeInput();this.scroll(true);},
      beginRename(){if(this.busy)return;this.titleInput=this.current.title;this.renaming=true;nextTick(()=>document.getElementById("chat-title-input")?.focus());},
      rename(){const title=this.titleInput.trim();if(!title)return;this.current.title=title.slice(0,60);this.renaming=false;this.persist();},
      accountChanged(){this.manualModel=false;this.modelQuery="";this.current.model=this.availableModels[0]?.id||"";this.modelChanged();},
      // 路由先读取数据再挂载，挂载后才能恢复长对话的最新位置。
      mounted(){this.unmounted();observedPane=document.getElementById("chat-messages");paneHeight=observedPane?.clientHeight||0;this.resizeInput();this.scroll(true);if(typeof ResizeObserver!=="undefined" && observedPane){resizeObserver=new ResizeObserver(()=>{if(observedPane && observedPane.clientHeight!==paneHeight){paneHeight=observedPane.clientHeight;layoutPending=true;this.scroll();}});resizeObserver.observe(observedPane);}},
      unmounted(){resizeObserver?.disconnect();resizeObserver=null;observedPane=null;paneHeight=0;layoutPending=false;},
      onScroll(){const el=document.getElementById("chat-messages");if(!el)return;if(el===observedPane && el.clientHeight!==paneHeight){paneHeight=el.clientHeight;layoutPending=true;this.scroll();return;}if(!layoutPending)this.followOutput=el.scrollHeight-el.clientHeight-el.scrollTop<=48;},
      // 合并同一帧的滚动；用户回看旧消息时不抢回底部。
      scroll(force=false){if(force){this.followOutput=true;forceScroll=true;}if(scrollPending)return;scrollPending=true;nextTick(()=>requestAnimationFrame(()=>{scrollPending=false;const el=document.getElementById("chat-messages");if(el && (forceScroll || this.followOutput))el.scrollTop=el.scrollHeight;forceScroll=false;layoutPending=false;}));},
      stop(){if(controller){this.stopping=true;controller.abort();}},
      elapsed(message){const ms=message.elapsed_ms;if(!Number.isFinite(ms))return "";return ms<1000 ? Math.round(ms)+" 毫秒" : (ms/1000).toFixed(1)+" 秒";},
      ttfbLabel(message){const ms=message?.ttfb_ms;if(!Number.isFinite(ms) || ms<0)return "";return "首字 "+(ms<1000?Math.round(ms)+"ms":(ms/1000).toFixed(1)+"s");},
      usageLabel(message){const u=message.usage;if(!u)return "用量未上报";const counts=[["prompt_tokens","输入"],["completion_tokens","输出"],["total_tokens","总量"]].filter(([key])=>Number.isInteger(u[key]) && u[key]>=0).map(([key,label])=>label+" "+u[key]);if(!counts.length)return "用量未上报";let label=counts.join(" · ")+" Token";if(Number.isInteger(u.cached_tokens) && u.cached_tokens>0)label+=" · 缓存命中 "+u.cached_tokens;return label;},
      async copyText(text,label="消息已复制"){try{await copy(text);toast(label);}catch(e){toast(e.message,false);}},
      async copy(message){return this.copyText(message.content,"消息已复制");},
      export(){const c=this.current;download("聊天记录-"+c.id+".md", "# "+c.title+"\n\n模型："+c.model+"\n\n"+c.messages.map(m=>"## "+(m.role==="user"?"你":"助手")+"\n\n"+m.content+(m.status!=="complete"?"\n\n["+(m.status==="stopped"?"已停止":"回复不完整")+"]":"")+(m.previous?"\n\n### 上次未完成的回复\n\n"+(m.previous.reasoning?"思考过程：\n\n"+m.previous.reasoning+"\n\n":"")+m.previous.content:"")).join("\n\n"));},
      exportAllJSON(){
        this.persist();
        const payload=JSON.stringify({format:"relaypool.chat-backup",version:1,exported_at:new Date().toISOString(),conversations:this.conversations},null,2)+"\n";
        download("relaypool-chat-backup-"+new Date().toISOString().slice(0,10)+".json",payload);
        toast("已导出全部会话 JSON 备份");
      },
      mergeBackupText(raw){
        if(typeof raw!=="string" || raw.length>2*1024*1024)throw new Error("备份文件不能超过 2 MB");
        let parsed;try{parsed=JSON.parse(raw);}catch{throw new Error("备份文件不是合法的 JSON");}
        const list=Array.isArray(parsed)?parsed:(parsed?.format==="relaypool.chat-backup" && Array.isArray(parsed.conversations)?parsed.conversations:null);
        if(!list)throw new Error("未识别的会话备份格式");
        const incoming=normalizeConversationList(list);
        if(!incoming.length)throw new Error("备份中没有可导入的有效会话");
        const existing=new Map(this.conversations.map(c=>[c.id,c]));
        let added=0;
        for(const conv of incoming){
          if(!existing.has(conv.id)){
            if(existing.size>=50)break;
            existing.set(conv.id,conv);
            added++;
          }
        }
        const merged=[...existing.values()];
        if(JSON.stringify(merged).length>2*1024*1024)throw new Error("合并后超过浏览器 2 MB 存储上限，请先删除部分旧会话");
        this.conversations=merged;
        if(!this.conversations.some(c=>c.id===this.activeID))this.activeID=this.conversations[0].id;
        this.input=this.current.draft;
        this.persist();
        return added;
      },
      async importBackupFile(ev){
        const file=ev.target.files?.[0];if(!file)return;
        try{
          if(file.size>2*1024*1024)throw new Error("备份文件不能超过 2 MB");
          const added=this.mergeBackupText(await file.text());
          toast(added?`已导入 ${added} 个新会话`:"备份中的会话已全部存在");
        }catch(e){toast("导入失败："+e.message,false);}
        finally{ev.target.value="";}
      },
      retry(){if(this.canRetry)return this.send(true);},
      regenerate(){if(this.canRegenerate)return this.send(true,true);},
      async send(retry=false,forceRegen=false){
        if(this.busy || this.loading)return;
        if(retry && !(forceRegen?this.canRegenerate:this.canRetry))return;
        const c=this.current,text=retry ? c.messages[c.messages.length-2].content : this.input.trim();
        if(!text)return;
        // The gateway auto-routes overlays from the latest user turn; refresh
        // the diagnostic with this exact text before sending.
        if(this.injectArmor)this.inspectArmor(text);
        if(this.accountProblem){this.error=this.accountProblem;return;}
        if(!c.model.trim()){this.error="请先选择或输入模型名称";return;}
        if(text.length>30000){this.error="单条消息不能超过 30000 字符";return;}
        if(!retry && c.messages.length+2>200){this.error="本会话已达 200 条消息，请新建会话";return;}
        if(!tokenLimits.includes(Number(this.maxTokens))){this.error="请选择有效的输出上限";return;}
        // 只有完整问答进入后续上下文，取消或失败的回复保留展示但不重发。
        const messages=[];
        if(c.system.trim())messages.push({role:"system",content:c.system.trim()});
        const contextEnd=c.messages.length-(retry?2:0);
        for(let i=0;i+1<contextEnd;i+=2){const u=c.messages[i],a=c.messages[i+1];if(u.role==="user" && a.role==="assistant" && a.status==="complete")messages.push({role:"user",content:u.content},{role:"assistant",content:a.content});}
        messages.push({role:"user",content:text});
        if(JSON.stringify(messages).length>600000){this.error="对话上下文过大，请新建会话";return;}
        const started=Date.now();
        const answer=reactive({id:makeID(),role:"assistant",content:"",reasoning:"",status:"streaming",time:started,model:c.model,account:"",finish:"",armor:"",armor_status:"",armor_sha256:"",armor_bytes:null,armor_tool_overlay:"",armor_skills:"",armor_skills_count:0,request_id:"",error:"",ttfb_ms:null,elapsed_ms:null,usage:null});
        // 只保留最近一份有内容的未完成回复，不叠加进上下文，也不混用两次用量。
        if(retry){const last=c.messages.at(-1),prior=(last.content || last.reasoning)?last:last.previous;if(prior)answer.previous={content:prior.content||"",reasoning:prior.reasoning||"",model:prior.model,account:prior.account,armor:prior.armor,usage:prior.usage,elapsed_ms:prior.elapsed_ms};}
        if(retry)c.messages.splice(-1,1,answer);else{c.messages.push({id:makeID(),role:"user",content:text,status:"complete",time:started},answer);this.input="";}
        if(c.title==="新对话")c.title=text.slice(0,30);
        c.updated=started;this.error="";this.notice="";this.busy=true;this.stopping=false;this.modelPickerOpen=false;controller=new AbortController();this.persist();this.resizeInput();this.scroll(true);
        const path=c.account?"/admin/accounts/"+encodeURIComponent(c.account)+"/chat/completions":"/v1/chat/completions";
        try {
          const body={model:c.model.trim(),messages,stream:true,max_tokens:Number(this.maxTokens)};
          if(this.shouldRequestUsage)body.stream_options={include_usage:true};
          const streamArgs=[path,body,event=>{
            const usage=event.usage;
            if(usage && typeof usage==="object"){
              const counts={};
              for(const key of ["prompt_tokens","completion_tokens","total_tokens"])if(Number.isInteger(usage[key]) && usage[key]>=0)counts[key]=usage[key];
              const cached=usage.prompt_tokens_details?.cached_tokens ?? usage.input_tokens_details?.cached_tokens ?? usage.prompt_cache_hit_tokens ?? usage.cache_read_input_tokens;
              if(Number.isInteger(cached) && cached>=0)counts.cached_tokens=cached;
              if(Object.keys(counts).length)answer.usage={...answer.usage,...counts};
            }
            const choice=event.choices && event.choices[0];if(!choice)return;
            const delta=choice.delta||{};
            if(answer.ttfb_ms===null && ((typeof delta.content==="string" && delta.content.length) || (typeof delta.reasoning_content==="string" && delta.reasoning_content.length))){
              answer.ttfb_ms=Date.now()-started;
            }
            if(typeof delta.content==="string")answer.content+=delta.content;
            if(typeof delta.reasoning_content==="string")answer.reasoning+=delta.reasoning_content;
            if(event.model)answer.model=event.model;
            if(choice.finish_reason)answer.finish=choice.finish_reason;
            if(answer.content.length+answer.reasoning.length>100000){controller.abort();throw new Error("回复超过 100000 字符，已停止接收");}
            this.scroll();
          },controller.signal,headers=>{
            answer.account=headers.get("X-RelayPool-Account")||"";
            const attempts=Number(headers.get("X-RelayPool-Attempts"));
            if(Number.isInteger(attempts) && attempts>0)answer.attempts=attempts;
            // 记录本次响应的实际预设，不用页面开关推测这条消息是否应用。
            answer.armor=headers.get("X-RelayPool-Armor-Applied")||"unknown";
            answer.armor_status=headers.get("X-RelayPool-Armor-Status")||"";
            answer.armor_sha256=headers.get("X-RelayPool-Armor-SHA256")||"";
            answer.armor_tool_overlay=headers.get("X-RelayPool-Armor-Tool-Overlay")||"";
            answer.armor_skills=headers.get("X-RelayPool-Armor-Skills")||"";
            const sc=headers.get("X-RelayPool-Armor-Skills-Count");
            answer.armor_skills_count=sc!==null && /^\d+$/.test(sc)?Number(sc):(answer.armor_skills?answer.armor_skills.split(",").filter(Boolean).length:0);
            answer.request_id=headers.get("X-Request-ID")||"";
            const bytes=headers.get("X-RelayPool-Armor-Bytes");answer.armor_bytes=bytes!==null && /^\d+$/.test(bytes)?Number(bytes):null;
          }];
          const extra={};
          if(!this.injectArmor)extra["X-RelayPool-Armor"]="0";
          if(c.singleAttempt)extra["X-RelayPool-Max-Attempts"]="1";
          if(Object.keys(extra).length)streamArgs.push(extra);
          await RP.stream(...streamArgs);
          if(!answer.content.trim())throw new Error("上游没有返回可显示的文本");
          answer.status="complete";
          delete answer.previous;
          if(answer.finish==="length")this.notice="回复达到输出上限，可在对话设置中调高上限后发送‘继续’";
        }catch(e){answer.status=e.name==="AbortError"?"stopped":"failed";if(answer.status==="stopped")this.notice="已停止生成，已收到的内容仍保留";else{answer.error=e.message||"回复失败，请重试";this.error=answer.error;}}
        finally{answer.elapsed_ms=Date.now()-started;this.busy=false;this.stopping=false;controller=null;this.persist();this.scroll();}
      }
    });
    return vm;
  }};
  window.RPChat.parseBlocks=parseBlocks;
  window.RPChat.parseRichBlocks=parseRichBlocks;
  // 刷新或关闭页面前立即保存，补上输入延迟保存尚未触发的草稿。
  window.addEventListener("pagehide",()=>window.RPAPP?.chat?.persist());
})();
