"use strict";

const token = document.querySelector('meta[name="workspace-token"]').content;
const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector) => Array.from(document.querySelectorAll(selector));
const labels = {discovery:"Discovery", verification:"Verification", sender:"Email sender", activity:"Activity", settings:"Settings"};
let jobs = [], selected = "", detailKey = "", settings, notification, refreshBusy = false;

function element(tag, value, className) {
  const node = document.createElement(tag);
  if (value != null) node.textContent = value;
  if (className) node.className = className;
  return node;
}

async function request(path, options = {}) {
  const response = await fetch(path, {...options, headers: {"X-LeadForge-Token": token, ...options.headers}});
  if (!response.ok) throw new Error((await response.text()).trim() || "The workspace request failed.");
  return response;
}

function notify(message, error = false) {
  const toast = $("#toast");
  toast.textContent = message;
  toast.classList.toggle("error", error);
  toast.hidden = false;
  clearTimeout(notification);
  notification = setTimeout(() => {toast.hidden = true;}, 5500);
}

function route() {
  const hash = location.hash.slice(1);
  const page = Object.hasOwn(labels,hash) ? hash : "discovery";
  $$("[data-view]").forEach((view) => {view.hidden = view.dataset.view !== page;});
  $$("[data-page]").forEach((link) => {
    if (link.dataset.page === page) link.setAttribute("aria-current","page");
    else link.removeAttribute("aria-current");
  });
  $("#breadcrumb").textContent = "Workspace / " + labels[page];
  document.title = labels[page] + " · LeadForge";
  window.scrollTo(0,0);
  if (page === "activity") {renderActivity();refreshJobs();}
}
window.addEventListener("hashchange",route);

$$(".task").forEach((form) => form.addEventListener("submit",async (event) => {
  event.preventDefault();
  const button = $("button[type=submit], button:not([type])",form);
  button.disabled = true;
  try {
    const body = new FormData(form);
    body.set("kind",form.dataset.kind);
    const result = await (await request("/api/jobs",{method:"POST",body})).json();
    selected = result.id;
    detailKey = "";
    location.hash = "activity";
    await refreshJobs();
  } catch (error) {notify(error.message,true);}
  finally {button.disabled = false;}
}));

function runTime(job) {
  return new Date(job.Started).toLocaleTimeString([], {hour:"2-digit",minute:"2-digit",second:"2-digit"});
}

function syncSource(select) {
  const file = select.form.elements.contacts;
  file.disabled = Boolean(select.value);
  file.required = !file.disabled;
  file.closest("label").hidden = file.disabled;
}
for (const select of $$('select[name="source"]')) {
  select.onchange = () => syncSource(select);
  syncSource(select);
}

async function refreshJobs() {
  if (refreshBusy) return;
  refreshBusy = true;
  try {
    jobs = await (await request("/api/jobs")).json();
    const sources = jobs.filter(job => ["Complete","Stopped"].includes(job.Status)).flatMap(job =>
      job.Files.filter(file => ["leads.csv","checked.ready.csv"].includes(file)).map(file =>
        [[job.Title || job.Kind,runTime(job),file].join(" · "), job.ID + "/" + file]));
    const key = JSON.stringify(sources);
    for (const select of $$('select[name="source"]')) {
      if (select.dataset.key === key) continue;
      const current = select.value;
      select.dataset.key = key;
      select.replaceChildren(new Option("Upload a file",""),...sources.map(pair => new Option(...pair)));
      select.value = current;
      if (select.selectedIndex < 0) select.selectedIndex = 0;
      syncSource(select);
    }
    const active = jobs.filter((job) => ["Running","Stopping"].includes(job.Status)).length;
    $("#connection").replaceChildren(element("i",null,"dot"),document.createTextNode(active ? active + " active" : "Local session"));
    if (!selected && jobs.length) selected = jobs[0].ID;
    if (location.hash === "#activity") renderActivity();
  } catch {
    $("#connection").textContent = "Disconnected";
  } finally {refreshBusy = false;}
}

function fileURL(job,name) {
  return "/api/jobs/" + encodeURIComponent(job.ID) + "/files/" + encodeURIComponent(name);
}

async function download(job,name) {
  try {
    const blob = await (await request(fileURL(job,name))).blob();
    const url = URL.createObjectURL(blob);
    const link = element("a");
    link.href = url;
    link.download = name;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url),1000);
  } catch(error) {notify(error.message,true);}
}

function renderActivity() {
  const list = $("#runs");
  const runKey = JSON.stringify(jobs.map(({ID,Kind,Status}) => [ID,Kind,Status,ID===selected]));
  if (list.dataset.key !== runKey) {
    list.dataset.key = runKey;
    list.replaceChildren();
    if (!jobs.length) list.append(element("p","No runs yet."));
    jobs.forEach((job) => {
      const button = element("button",job.Title || job.Kind,"secondary");
      button.classList.toggle("selected",job.ID===selected);
      button.append(element("small",job.Kind + " · " + job.Status),element("small",runTime(job)));
      button.onclick = () => {selected=job.ID;renderActivity();};
      list.append(button);
    });
  }
  const job = jobs.find((item) => item.ID === selected);
  if (!job) return;
  const pane = $("#run-detail");
  const key = JSON.stringify([job.ID,job.Status,job.Files]);
  if (detailKey !== key) {
    detailKey = key;
    const title = element("div",null,"panel-title");
    const text = element("div");
    text.append(element("h2",job.Title || job.Kind),element("p",[job.Kind,job.Status,runTime(job)].join(" · ")));
    title.append(text);
    if (job.Status === "Running") {
      const stop = element("button","Stop run","secondary");
      stop.onclick = async () => {
        stop.disabled = true;
        try {await request("/api/jobs/"+job.ID+"/stop",{method:"POST"});await refreshJobs();}
        catch(error) {notify(error.message,true);stop.disabled=false;}
      };
      title.append(stop);
    }
    const files = element("details");
    files.hidden = !job.Files.length;
    files.append(element("summary","Download reports (" + job.Files.length + ")"));
    const downloads = element("div",null,"files");
    files.append(downloads);
    (job.Files || []).forEach((name) => {
      const button = element("button",name,"secondary");
      button.onclick = () => download(job,name);
      downloads.append(button);
    });
    const results = element("div");
    const log = element("details");
    log.open = job.Status !== "Ready";
    log.append(element("summary","Run output"),element("pre","Waiting for output…"));
    const progress = element("div");
    progress.id = "progress";
    log.id = "output";
    pane.replaceChildren(title,progress,results,files,log);
    const resultFile = ["campaign.preview.json","checked.json","leads.json"].find((name) => job.Files?.includes(name));
    if (resultFile) showResults(job,resultFile,results);
  }
  const progress = $("#progress",pane);
  if (job.Checkpoint && job.Checkpoint !== progress.dataset.revision) {
    progress.dataset.revision = job.Checkpoint;
    updateProgress(job,progress);
  }
  const log = $("#output pre",pane);
  const content = job.Log || "Waiting for output…";
  if (log.textContent !== content) {
    const atEnd = log.scrollHeight - log.scrollTop - log.clientHeight < 24;
    log.textContent = content;
    if (atEnd) log.scrollTop = log.scrollHeight;
  }
}

async function updateProgress(job,container) {
  try {
    const {run} = await (await request(fileURL(job,"leads.progress.json"))).json();
    if (container.dataset.revision !== job.Checkpoint) return;
    const reason = {target_reached:"Target reached",time_limit:"Time limit reached",cancelled:"Stopped",sources_exhausted:"Sources exhausted",completed:"Finished",running:"Searching"};
    if (!run.target) {container.textContent = run.matched_emails+" matching emails";return;}
    const bar = element("progress");
    bar.max = run.target;
    bar.value = run.matched_emails;
    bar.setAttribute("aria-label","Matching emails");
    container.replaceChildren(element("p",run.matched_emails+" / "+run.target+" matching emails · "+(reason[run.stop_reason] || job.Status)),bar);
  } catch {
    if (container.dataset.revision === job.Checkpoint) delete container.dataset.revision;
  }
}

function contactTable(rows,container) {
  const controls = element("div",null,"result-tools");
  const search = element("input");
  search.type = "search";
  search.placeholder = "Search email, name or company";
  search.setAttribute("aria-label",search.placeholder);
  const filter = element("select");
  filter.setAttribute("aria-label","Filter by status");
  const status = row => row.verification_status || row.status || "Unchecked";
  filter.add(new Option("All statuses",""));
  for (const value of new Set(rows.map(status))) filter.add(new Option(value,value));
  controls.append(search,filter);
  const table = element("table",null,"results-table");
  const head = table.createTHead().insertRow();
  for (const label of ["Email","Name / business","Status"]) head.append(element("th",label));
  const tbody = table.createTBody();
  const pager = element("div",null,"result-tools");
  const count = element("p");
  count.setAttribute("aria-live","polite");
  const prev = element("button","Previous","secondary");
  const next = element("button","Next","secondary");
  pager.append(count,prev,next);
  container.append(controls,table,pager);
  let matches = rows, start = 0;
  const size = 25;
  function draw() {
    tbody.replaceChildren();
    for (const row of matches.slice(start,start+size)) {
      const tr = tbody.insertRow();
      for (const value of [row.email,row.person_name || row.name || row.business_name || row.company,status(row)]) tr.insertCell().textContent = value || "—";
    }
    count.textContent = matches.length ? (start+1)+"–"+Math.min(start+size,matches.length)+" of "+matches.length+" contacts" : "No matching contacts";
    prev.disabled = start === 0;
    next.disabled = start+size >= matches.length;
    prev.hidden = next.hidden = matches.length <= size;
  }
  search.oninput = filter.onchange = () => {
    const q = search.value.toLowerCase().trim();
    matches = rows.filter(row => (!filter.value || status(row)===filter.value) &&
      (!q || [row.email,row.name,row.person_name,row.business_name,row.company].join(" ").toLowerCase().includes(q)));
    start = 0;
    draw();
  };
  prev.onclick = () => {start-=size;draw();controls.scrollIntoView({block:"nearest"});};
  next.onclick = () => {start+=size;draw();controls.scrollIntoView({block:"nearest"});};
  draw();
}

async function showResults(job,name,container) {
  try {
    const data = await (await request(fileURL(job,name))).json();
    if (name === "campaign.preview.json") {
      data.messages ??= [];
      data.skipped ??= [];
      container.append(element("p",data.messages.length + " eligible · " + data.skipped.length + " skipped"));
      if (job.Status === "Ready" && data.messages.length) {
        const send = element("button",data.messages[0].test ? "Send this test" : "Send reviewed batch");
        send.onclick = () => confirmSend(job,data.messages.length);
        const actions = element("footer");
        actions.append(send);
        container.append(actions);
      }
      for (const message of data.messages) {
        const item = element("details",null,"preview-item");
        item.append(element("summary",message.to + " · " + message.subject),element("pre",message.text));
        container.append(item);
      }
      for (const skip of data.skipped.slice(0,20)) container.append(element("p",skip.email + " · " + skip.reason));
      return;
    }
    const rows = data.leads || [];
    if (!rows.length) {
      container.append(element("p","No contacts found. Try a broader search or check the run output."));
      return;
    }
    const verified = name === "checked.json";
    const file = verified ? "checked.ready.csv" : "leads.csv";
    const actions = element("div",null,"result-tools");
    const size = verified ? data.stats.ready : rows.length;
    actions.append(element("p",verified ? size+" of "+rows.length+" ready" : rows.length+" contacts"));
    if (size && job.Files.includes(file) && ["Complete","Stopped"].includes(job.Status)) {
      const action = element("button",verified ? "Open ready list in sender" : "Verify full list");
      action.onclick = () => {
        const page = verified ? "sender" : "verification";
        const select = $('[data-view="'+page+'"] select[name=source]');
        select.value = job.ID+"/"+file;
        syncSource(select);
        location.hash = page;
      };
      actions.append(action);
    }
    container.append(actions);
    contactTable(rows,container);
  } catch(error) {container.append(element("p",error.message));}
}

function confirmSend(job,count) {
  const dialog = $("#confirm");
  $("#confirm-copy").textContent = "Send " + count + (count === 1 ? " email" : " emails") + " from this preview through your configured SMTP server.";
  dialog.returnValue = "cancel";
  dialog.addEventListener("close",async () => {
    if (dialog.returnValue !== "send") return;
    try {await request("/api/jobs/"+job.ID+"/send",{method:"POST"});await refreshJobs();}
    catch(error) {notify(error.message,true);}
  },{once:true});
  dialog.showModal();
}

async function loadSettings(kind) {
  settings = await (await request("/api/settings")).json();
  $("#version").textContent = "VERSION " + settings.version;
  $("#ai-status").textContent = settings.aiReady ? "An AI provider is configured." : "Choose a provider to enable assisted search and the AI agent.";
  $("#smtp-status").textContent = settings.sender.host ? (settings.passwordReady ? "SMTP settings and password available." : "SMTP settings saved.") : "Enter the submission details from your email provider.";
  updateMode();
  if (kind !== "sender") {
    const ai = $("[data-settings=ai]");
    const selector = ai.elements.provider;
    selector.replaceChildren(new Option("Choose a provider",""));
    for (const p of settings.providers) selector.add(new Option(p.label,p.key));
    for (const [name,value] of Object.entries(settings.ai)) if (ai.elements[name] && name!=="apiKey") ai.elements[name].value=value || "";
  }
  if (kind === "ai") return;
  const sender = $("[data-settings=sender]");
  for (const [name,value] of Object.entries(settings.sender)) if (sender.elements[name]) sender.elements[name].value=value || "";
}

$("[data-settings=ai]").elements.provider.addEventListener("change",(event) => {
  const p = settings?.providers.find((item) => item.key===event.target.value);
  const form = event.target.form;
  form.elements.baseUrl.value=p?.base || "";
  form.elements.model.value=p?.model || "";
  form.elements.apiKey.value="";
});
$("[data-settings=sender]").elements.tls.addEventListener("change",(event) => {
  const port = event.target.form.elements.port;
  if (["465","587",""].includes(port.value)) port.value = event.target.value === "implicit" ? "465" : "587";
});
$$(".settings").forEach((form) => form.addEventListener("submit",async (event) => {
  event.preventDefault();
  const data = Object.fromEntries(new FormData(form));
  const kind = form.dataset.settings;
  const payload = kind === "ai" ? {kind,ai:data} : {kind,password:data.password,sender:{...data,port:Number(data.port),password:undefined}};
  const button = $("button",form);
  button.disabled = true;
  try {
    await request("/api/settings",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(payload)});
    for (const input of form.querySelectorAll("input[type=password]")) input.value = "";
    await loadSettings(kind);
    notify("Settings saved.");
  } catch(error) {notify(error.message,true);}
  finally {button.disabled = false;}
}));

$("#sample").onclick = () => {
  if (!settings) return;
  const form = $("#sample").form;
  for (const field of ["subject","body","html"]) if (!form.elements[field].value.trim()) form.elements[field].value=settings[field];
};

const discover = $("#discover");
function updateMode() {
  const fields = discover.elements;
  const direct = fields.mode.value === "direct";
  const buyers = fields.mode.value === "buyers";
  for (const field of [fields.niche,fields.location]) {
    field.closest("label").hidden = direct;
    field.disabled = direct;
  }
  $("#query-label").textContent = buyers ? "Product to sell" : "Business niche";
  fields.niche.placeholder = buyers ? "e.g. coloring books" : "e.g. independent bookstores";
  $("#direct").hidden = !direct;
  const destination = direct ? $("#direct") : $(".advanced",discover);
  if ($("#seeds").parentElement !== destination) destination.prepend($("#seeds"));
  $("#ai-hint").hidden = !settings || settings.aiReady || fields.ai.value === "off";
}
discover.onchange = updateMode;
discover.onreset = () => {
  $("details",discover).open = false;
  requestAnimationFrame(updateMode);
};
updateMode();

route();
loadSettings().catch((error) => notify(error.message,true));
refreshJobs();
document.addEventListener("visibilitychange",() => {if (!document.hidden) refreshJobs();});
setInterval(() => {if (!document.hidden) refreshJobs();},2500);
