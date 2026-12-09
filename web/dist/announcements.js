(function () {
  "use strict";
  const empty=()=>({release:"",published_on:"",title:"更新公告",summary:"",changes:[],history:[]});
  function parseRelease(value) {
    if(!value||typeof value.release!=="string"||!value.release.trim()||typeof value.published_on!=="string"||
      !/^\d{4}-\d{2}-\d{2}$/.test(value.published_on)||typeof value.title!=="string"||!value.title.trim()||
      typeof value.summary!=="string"||!Array.isArray(value.changes)||!value.changes.length||
      value.changes.some(x=>!x||typeof x.title!=="string"||typeof x.description!=="string"))throw Error("公告内容暂时无法读取");
    return {release:value.release,published_on:value.published_on,title:value.title,summary:value.summary,
      changes:value.changes.map(x=>({title:x.title,description:x.description}))};
  }
  function parse(value) {
    const current=parseRelease(value),history=value.history===undefined?[]:value.history;
    if(!Array.isArray(history))throw Error("历史公告暂时无法读取");
    const seen=new Set([current.release]);
    current.history=history.map(item=>{
      const release=parseRelease(item);
      if(seen.has(release.release))throw Error("公告版本重复");
      seen.add(release.release);
      return release;
    });
    return current;
  }
  const muteStorageKey="relaypool.announcements.mutedRelease";
  function readMuted(){try{return window.localStorage?.getItem(muteStorageKey)||"";}catch{return "";}}
  function writeMuted(release){try{if(!window.localStorage)return;if(release)window.localStorage.setItem(muteStorageKey,release);else window.localStorage.removeItem(muteStorageKey);}catch{}}
  function createVM(reactive,nextTick) {
    let revision=0,shownOnEntry=false,returnFocus=null;
    const identity=()=>RP.baseUrl()+"\n"+RP.key.value;
    const dialog=()=>document.getElementById("release-announcement");
    const vm=reactive({
      data:empty(),loading:false,error:"",muteCurrent:false,
      syncMuteState(){this.muteCurrent=!!(this.data.release && readMuted()===this.data.release);},
      setMuteCurrent(checked){this.muteCurrent=!!checked;if(this.data.release)writeMuted(this.muteCurrent?this.data.release:"");},
      async openOnEntry(){
        if(shownOnEntry)return;
        shownOnEntry=true;
        const muted=readMuted();
        if(!muted){await this.show();return;}
        const rev=++revision,who=identity();
        try{
          const parsed=parse(await RP.announcements());
          if(rev!==revision||who!==identity())return;
          this.data=parsed;this.syncMuteState();
          if(parsed.release!==muted){
            writeMuted("");this.muteCurrent=false;
            await nextTick();
            if(rev!==revision||who!==identity())return;
            const el=dialog();
            if(el&&!el.open){returnFocus=document.activeElement;el.showModal();el.querySelector("[data-announcement-dismiss]")?.focus();}
          }
        }catch{
          // 静默预检失败时不打断进入工作台，用户仍可从顶部按钮主动打开查看与重试。
        }
      },
      async show(){
        const rev=++revision,who=identity();
        this.loading=true;this.error="";this.data=empty();this.muteCurrent=false;
        await nextTick();
        if(rev!==revision||who!==identity())return;
        const el=dialog();
        if(!el){this.loading=false;return;}
        if(!el.open){returnFocus=document.activeElement;el.showModal();el.querySelector("[data-announcement-dismiss]")?.focus();}
        try{
          const value=await RP.announcements();
          if(rev===revision&&who===identity()){this.data=parse(value);this.syncMuteState();}
        }catch(e){if(rev===revision&&who===identity())this.error="更新公告读取失败："+e.message;}
        finally{if(rev===revision&&who===identity())this.loading=false;}
      },
      close(){
        revision++;this.loading=false;
        if(dialog()?.open)dialog().close();
      },
      showHistory(){
        const heading=dialog()?.querySelector("#announcement-history-title");
        heading?.scrollIntoView({block:"start"});
        heading?.focus({preventScroll:true});
      },
      onClosed(){
        revision++;this.loading=false;
        if(returnFocus?.isConnected)returnFocus.focus();
        returnFocus=null;
      },
      reset(){shownOnEntry=false;this.close();this.data=empty();this.error="";this.muteCurrent=false;}
    });
    return vm;
  }
  window.RPAnnouncements={createVM,parse};
})();
