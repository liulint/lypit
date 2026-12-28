// @vitest-environment jsdom
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,fireEvent,waitFor} from "@testing-library/react";
import DramaStudio from "./DramaStudio";
import {StudioProvider} from "./ui";
import type {Settings} from "./api";
beforeEach(()=>{localStorage.clear();Object.defineProperty(window,"matchMedia",{value:()=>({matches:false,addListener(){},removeListener(){},addEventListener(){},removeEventListener(){}}),writable:true});const computed=window.getComputedStyle;vi.spyOn(window,"getComputedStyle").mockImplementation(el=>computed(el));globalThis.ResizeObserver=class{observe(){}unobserve(){}disconnect(){}};});
afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks()});
it("resets saved settings to the latest version and retains edits after a failed save",async()=>{
 let settings:Settings={version:1,registry_version:1,mode:"remote",vendors:[],image_concurrency:2,video_concurrency:2,text:{model:""},image:{model:""},video:{model:""},voice:{model:""}};
 const saves:Settings[]=[];
 let fail=false;
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
  if(url==="/api/settings"&&init?.method==="PUT"){
   const body=JSON.parse(String(init.body)) as Settings;saves.push(body);
   if(fail)return new Response(JSON.stringify({error:"保存失败，请重试"}),{status:500});
   if(body.version!==settings.version)return new Response(JSON.stringify({error:"内容已变化，请刷新后重试"}),{status:409});
   settings={...body,version:settings.version+1};
  }
  return new Response(JSON.stringify(url==="/api/settings"?{settings,credentials:{},vendor_capabilities:{}}:url==="/api/system"?{tools:{ffmpeg:true,ffprobe:true}}:[]));
 }));
 render(<StudioProvider><DramaStudio/></StudioProvider>);
 await screen.findByText("真实服务");
 fireEvent.click(screen.getByRole("menuitem",{name:"服务配置"}));
 const imageLimit=()=>screen.getByRole("spinbutton",{name:"图片并发数"}) as HTMLInputElement;
 const saveButton=()=>screen.getByRole("button",{name:"保存配置"}) as HTMLButtonElement;
 await waitFor(()=>expect(imageLimit().value).toBe("2"));
 for(const value of [3,4]){
  fireEvent.change(imageLimit(),{target:{value:String(value)}});
  expect(screen.getByText("有未保存修改")).toBeTruthy();
  fireEvent.click(saveButton());
  await waitFor(()=>expect(screen.queryByText("有未保存修改")).toBeNull());
  expect(saveButton().disabled).toBe(true);
  expect(imageLimit().value).toBe(String(value));
 }
 expect(saves.map(s=>s.version)).toEqual([1,2]);
 fail=true;
 fireEvent.change(imageLimit(),{target:{value:"5"}});
 fireEvent.click(saveButton());
 await screen.findByText("保存失败，请重试");
 await waitFor(()=>expect(saveButton().disabled).toBe(false));
 expect(imageLimit().value).toBe("5");
 expect(screen.getByText("有未保存修改")).toBeTruthy();
 fail=false;
 fireEvent.click(saveButton());
 await waitFor(()=>expect(screen.queryByText("有未保存修改")).toBeNull());
 expect(saves.map(s=>s.version)).toEqual([1,2,3,3]);
 fireEvent.click(screen.getByRole("menuitem",{name:"厂商"}));
 await screen.findByRole("button",{name:"新增厂商"});
 expect(screen.queryByText("有未保存修改")).toBeNull();
 expect(screen.queryByText("有未保存的修改")).toBeNull();
});
it("creates a new document workflow without calling legacy project or quote routes",async()=>{
 const calls:{url:string;body?:Record<string,unknown>}[]=[];vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{const body=init?.body?JSON.parse(String(init.body)):undefined;calls.push({url,body});let data:unknown=[];if(url==="/api/settings")data={settings:{version:1,registry_version:1,mode:"mock",vendors:[],text:{model:""},image:{model:""},video:{model:""},voice:{model:""}},credentials:{},vendor_capabilities:{}};if(url==="/api/drama/works"&&body)data={id:"a".repeat(24),...body};if(url.includes("/documents"))data=[{kind:"script",path:"剧集/EP001/剧本.md",text:"",hash:"",version:0,state:"draft",entries:[],issues:[],inputs:{}}];return {ok:true,json:async()=>data}}));
 render(<StudioProvider><DramaStudio/></StudioProvider>);fireEvent.click(await screen.findByRole("button",{name:"新建作品"}));fireEvent.change(screen.getByLabelText("作品名称"),{target:{value:"第一堂课"}});fireEvent.change(screen.getByLabelText("创作意图与必须保留的事实"),{target:{value:"两只猫互相让出暖处"}});fireEvent.click(screen.getByRole("button",{name:"创建作品"}));await waitFor(()=>expect(calls.filter(c=>c.url==="/api/drama/works"&&c.body)).toHaveLength(1)); expect(calls.find(c=>c.url==="/api/drama/works"&&c.body)?.body?.prompt_language).toBe("zh-CN"); await screen.findByText("第一堂课"); await waitFor(()=>expect(screen.getByRole("button",{name:"生成本集剧本"})).toBeTruthy());fireEvent.click(screen.getByRole("button",{name:"生成本集剧本"}));await waitFor(()=>expect(calls.some(c=>c.url.endsWith("/create"))).toBe(true));expect(calls.some(c=>c.url.startsWith("/api/projects")||c.url.includes("/quotes"))).toBe(false);expect(calls.find(c=>c.url.endsWith("/create"))?.body?.kind).toBe("script");
});
it("imports a ZIP as a new work only after confirmation and exposes export in the guided header",async()=>{
 const calls:{url:string;init?:RequestInit}[]=[];
 const work={id:"b".repeat(24),title:"朋友的作品",idea:"分享剧本",duration:5,aspect:"9:16",form:"动画短片",profile:{},profile_hash:""};
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{calls.push({url,init});let data:unknown=[];if(url==="/api/settings")data={settings:{mode:"mock"},credentials:{},vendor_capabilities:{}};if(url.includes("/works/import?"))data=work;return {ok:true,json:async()=>data}}));
 render(<StudioProvider><DramaStudio/></StudioProvider>);
 fireEvent.click(await screen.findByRole("button",{name:"导入作品包"}));
 const file=new File(["zip payload"],"分享作品.zip",{type:"application/zip"});
 fireEvent.change(document.querySelector('input[type="file"][accept=".zip"]')!,{target:{files:[file]}});
 await screen.findByText("分享作品.zip");
 expect(calls.some(c=>c.url.includes("/works/import?"))).toBe(false);
 fireEvent.click(screen.getByRole("button",{name:"导入为新作品"}));
 await screen.findByText("朋友的作品");
 const uploaded=calls.filter(c=>c.url.includes("/works/import?"));expect(uploaded).toHaveLength(1);expect(uploaded[0].init?.body).toBe(file);expect(uploaded[0].init?.headers).toMatchObject({"X-Lypit-Client":"studio"});
 expect(screen.getByRole("link",{name:"导出作品包"}).getAttribute("href")).toBe(`/api/drama/works/${work.id}/package`);
 expect(calls.some(c=>c.url.endsWith("/create")||c.url.includes("/quotes"))).toBe(false);
});

it("defaults tasks to all works and restores the menu and work filter after remount",async()=>{
 const works=[{id:"a",title:"猫咪"},{id:"b",title:"海边"}];
 const calls:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{calls.push(url);let data:unknown=[];
  if(url==="/api/drama/works")data=works;
  if(url==="/api/settings")data={settings:{mode:"remote"},credentials:{},vendor_capabilities:{}};
  if(url.endsWith("/jobs")){const id=url.includes("/a/")?"a":"b";data=[{task:{id,status:"running",message:`${id} 正在制作`},job:{id,kind:"script",candidate:""}}]}
  return {ok:true,json:async()=>data};
 }));
 const mounted=render(<StudioProvider><DramaStudio/></StudioProvider>);
 await screen.findByText("真实服务");fireEvent.click(screen.getByRole("menuitem",{name:"任务"}));
 await screen.findByText("a 正在制作");await screen.findByText("b 正在制作");expect(screen.getAllByText("全部作品").length).toBeGreaterThan(0);
 fireEvent.mouseDown(screen.getByRole("combobox",{name:"作品范围"}));
 fireEvent.click(await screen.findByText("猫咪",{selector:".ant-select-item-option-content"}));
 await waitFor(()=>expect(screen.queryByText("b 正在制作")).toBeNull());
 await screen.findByText("a 正在制作");
 mounted.unmount();calls.length=0;
 render(<StudioProvider><DramaStudio/></StudioProvider>);
 await screen.findByText("a 正在制作");expect(screen.queryByText("b 正在制作")).toBeNull();
 expect(screen.getByRole("menuitem",{name:"任务"}).className).toContain("ant-menu-item-selected");
 expect(calls).toContain("/api/drama/works/a/jobs");expect(calls).not.toContain("/api/drama/works/b/jobs");
 expect(calls.every(url=>!url.includes("/quotes")&&!url.includes("/create"))).toBe(true);
});
it("restores the current work and advanced editor view without submitting work",async()=>{
 localStorage.setItem("lypit.ui.v1.work",JSON.stringify("saved"));
 localStorage.setItem("lypit.ui.v1.guided","false");
 localStorage.setItem("lypit.ui.v1.stage",JSON.stringify("assets"));
 localStorage.setItem("lypit.ui.v1.view",JSON.stringify("source"));
 const fetcher=vi.fn(async(url:string)=>({ok:true,json:async()=>url==="/api/drama/works"?[{id:"saved",title:"已保存的作品",profile:{}}]:url==="/api/settings"?{settings:{mode:"remote"},credentials:{},vendor_capabilities:{}}:url.endsWith("/documents")?[{kind:"assets",text:"已保存的设定",hash:"hash",state:"draft",issues:[],entries:[]}]:[]}));
 vi.stubGlobal("fetch",fetcher);
 render(<StudioProvider><DramaStudio/></StudioProvider>);
 const editor=await screen.findByRole("textbox",{name:"视觉设定原文"});
 await waitFor(()=>expect((editor as HTMLTextAreaElement).value).toBe("已保存的设定"));
 expect(fetcher.mock.calls.every(([url])=>!url.includes("/create")&&!url.includes("/quotes"))).toBe(true);
});
it("falls back from invalid menu and missing work preferences",async()=>{
 localStorage.setItem("lypit.ui.v1.page",JSON.stringify("invalid"));localStorage.setItem("lypit.ui.v1.work",JSON.stringify("removed"));localStorage.setItem("lypit.ui.v1.guided","broken");
 vi.stubGlobal("fetch",vi.fn(async()=>({ok:true,json:async()=>[]})));
 render(<StudioProvider><DramaStudio/></StudioProvider>);
 await screen.findByRole("button",{name:"新建作品"});
 await waitFor(()=>expect(localStorage.getItem("lypit.ui.v1.work")).toBe('""'));
 expect(screen.getByRole("menuitem",{name:"作品"}).className).toContain("ant-menu-item-selected");
});
