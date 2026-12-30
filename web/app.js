"use strict";

const token = document.querySelector('meta[name="workspace-token"]').content;
const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector) => Array.from(document.querySelectorAll(selector));
const labels = {discovery:"Discovery", results:"Results", verification:"Verification", sender:"Email sender", activity:"Activity", settings:"Settings"};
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
  if (page === "results") loadResults();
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
    if (result.count > 1) notify(result.count+" searches submitted. View the combined list in Results.");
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
    const active = jobs.filter((job) => ["Running","Stopping","Queued"].includes(job.Status)).length;
    $("#connection").replaceChildren(element("i",null,"dot"),document.createTextNode(active ? active + " active" : "Local session"));
    if (!selected && jobs.length) selected = jobs[0].ID;
    updateGroups();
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
    saveBlob(blob,name);
  } catch(error) {notify(error.message,true);}
}

function saveBlob(blob,name) {
  const url=URL.createObjectURL(blob);
  const link=element("a");
  link.href=url;
  link.download=name;
  link.click();
  setTimeout(()=>URL.revokeObjectURL(url),1000);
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
      const info = element("small");
      info.append(document.createTextNode(job.Kind + " · "), statusPill(job.Status));
      button.append(info, element("small",runTime(job)));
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
    if (job.Kind === "Discovery") {
      const view = element("button","View combined results","reset");
      view.onclick = () => {$("#scope").value = job.Batch; location.hash="results";};
      text.append(view);
    }
    if (job.Status === "Running" || job.Status === "Queued") {
      const stop = element("button",job.Status==="Queued" ? "Cancel queued search" : "Stop run","secondary");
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
  const content = job.Log || (job.Status==="Queued" ? "Waiting for a search slot…" : "Waiting for output…");
  if (log.textContent !== content) {
    const atEnd = log.scrollHeight - log.scrollTop - log.clientHeight < 24;
    log.textContent = content;
    if (atEnd) log.scrollTop = log.scrollHeight;
  }
}

async function updateProgress(job,container) {
  try {
    const data = await (await request(fileURL(job,"leads.progress.json"))).json();
    const run = data.run;
    if (container.dataset.revision !== job.Checkpoint) return;
    const reason = {target_reached:"Target reached",time_limit:"Time limit reached",cancelled:"Stopped",sources_exhausted:"Sources exhausted",completed:"Finished",running:"Searching"};
    const statusLabel = reason[run.stop_reason] || job.Status;
    const isActive = job.Status === "Running";

    const dash = element("div",null,"live-dash");
    const stats = [
      {label:"Emails found", value:run.matched_emails, highlight:true},
      {label:"Target", value:run.target || "—"},
      {label:"Sites crawled", value:run.sites_attempted || data.stats?.businesses || 0},
      {label:"Rounds", value:run.rounds || 0}
    ];
    for (const s of stats) {
      const card = element("div",null,"stat" + (s.highlight && isActive ? " active" : ""));
      const val = element("strong", typeof s.value === "number" ? s.value.toLocaleString() : s.value);
      card.append(val, element("small", s.label));
      dash.append(card);
    }
    const info = element("p",null);
    if (run.target) {
      const pct = Math.min(100, Math.round((run.matched_emails / run.target) * 100));
      info.textContent = run.matched_emails + " / " + run.target + " matching emails (" + pct + "%) · " + statusLabel;
    } else {
      info.textContent = run.matched_emails + " matching emails · " + statusLabel;
    }
    const barWrap = element("div",null,"progress-bar");
    const fill = element("div",null,"fill" + (isActive ? " pulse" : ""));
    if (run.target) {
      fill.style.width = Math.min(100, (run.matched_emails / run.target) * 100) + "%";
    } else {
      fill.style.width = run.matched_emails > 0 ? "100%" : "0%";
    }
    barWrap.append(fill);
    container.replaceChildren(dash, info, barWrap);
  } catch {
    if (container.dataset.revision === job.Checkpoint) delete container.dataset.revision;
  }
}

function scoreBadge(score) {
  const badge = element("span",score != null ? score : "—","badge");
  if (score >= 70) badge.classList.add("badge-high");
  else if (score >= 40) badge.classList.add("badge-mid");
  else if (score > 0) badge.classList.add("badge-low");
  else badge.classList.add("badge-unknown");
  if (score >= 70) badge.setAttribute("data-tooltip","High quality lead");
  else if (score >= 40) badge.setAttribute("data-tooltip","Medium quality lead");
  else if (score > 0) badge.setAttribute("data-tooltip","Low quality — verify before outreach");
  return badge;
}

function statusPill(text) {
  const pill = element("span",null,"status-pill");
  const key = (text || "").toLowerCase().replace(/[^a-z]/g,"");
  if (["valid","domainvalid","complete"].includes(key)) pill.classList.add("complete");
  else if (key.includes("invalid") || key.includes("fail")) pill.classList.add("failed");
  else if (key.includes("running") || key.includes("search")) pill.classList.add("running");
  else if (key.includes("stop")) pill.classList.add("stopped");
  else if (key.includes("queue")) pill.classList.add("queued");
  pill.textContent = ({domainvalid:"Domain valid",catchall:"Catch-all",invalid:"Invalid",valid:"Valid",unknown:"Unknown"})[key] || text || "Unchecked";
  return pill;
}

function contactTable(rows,container,combined=false) {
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
  const duplicates = element("input");
  duplicates.type = "checkbox";
  if (combined) {
    const label = element("label","Duplicates only","check");
    label.prepend(duplicates);
    controls.append(label);
  }
  const format = element("select");
  format.setAttribute("aria-label","Export format");
  for (const type of ["CSV","JSON","TXT"]) format.add(new Option(type,type.toLowerCase()));
  const exportButton = element("button","Export","secondary");
  exportButton.onclick = () => exportContacts(matches,format.value);
  const actions = element("div",null,"result-tools exports");
  actions.append(format,exportButton);
  const verify = element("button","Verify matches");
  verify.onclick = () => verifyMatches(matches);
  if (combined) actions.append(verify);
  const table = element("table",null,"results-table");
  const head = table.createTHead().insertRow();
  for (const label of ["Score","Email","Name / business","Status"]) head.append(element("th",label));
  if (combined) {
    table.classList.add("merged");
    head.append(element("th","Found in"));
  }
  const tbody = table.createTBody();
  const pager = element("div",null,"result-tools");
  const count = element("p");
  count.setAttribute("aria-live","polite");
  const prev = element("button","Previous","secondary");
  const next = element("button","Next","secondary");
  pager.append(count,prev,next);
  container.append(controls,actions,table,pager);
  let matches = rows, start = 0;
  const size = 25;
  function draw() {
    exportButton.textContent = "Export "+matches.length+" "+(matches.length===1 ? "contact" : "contacts");
    exportButton.disabled = verify.disabled = !matches.length;
    tbody.replaceChildren();
    for (const row of matches.slice(start,start+size)) {
      const tr = tbody.insertRow();
      const scoreCell = tr.insertCell();
      scoreCell.append(scoreBadge(row.score));
      tr.insertCell().textContent = row.email || "—";
      tr.insertCell().textContent = row.person_name || row.name || row.business_name || row.company || "—";
      const statusCell = tr.insertCell();
      statusCell.append(statusPill(status(row)));
      if (combined) {
        const sources = tr.insertCell();
        if (row.occurrences > 1) {
          const detail = element("details");
          detail.append(element("summary",row.occurrences+" matches"));
          for (const title of row.searches) detail.append(element("p",title));
          sources.append(detail);
        } else sources.textContent = row.searches[0];
      }
    }
    count.textContent = matches.length ? (start+1)+"–"+Math.min(start+size,matches.length)+" of "+matches.length+" contacts" : "No matching contacts";
    prev.disabled = start === 0;
    next.disabled = start+size >= matches.length;
    prev.hidden = next.hidden = matches.length <= size;
  }
  search.oninput = filter.onchange = duplicates.onchange = () => {
    const q = search.value.toLowerCase().trim();
    matches = rows.filter(row => (!duplicates.checked || row.occurrences>1) && (!filter.value || status(row)===filter.value) &&
      (!q || [row.email,row.name,row.person_name,row.business_name,row.company,row.searches].join(" ").toLowerCase().includes(q)));
    start = 0;
    draw();
  };
  prev.onclick = () => {start-=size;draw();controls.scrollIntoView({block:"nearest"});};
  next.onclick = () => {start+=size;draw();controls.scrollIntoView({block:"nearest"});};
  draw();
  return updated => {
    rows=updated;
    const values = new Set(rows.map(status));
    if (filter.value) values.add(filter.value);
    const selectedStatus=filter.value;
    filter.replaceChildren(new Option("All statuses",""),...Array.from(values,v=>new Option(v,v)));
    filter.value=selectedStatus;
    const offset=start;
    search.oninput();
    if (offset && offset<matches.length) {start=offset;draw();}
  };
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

function exportContacts(rows,format) {
  let text, type;
  if (format==="json") {
    type="application/json";
    text=JSON.stringify({leads:rows},null,2);
  } else if (format==="txt") {
    type="text/plain";
    text=rows.map(row=>row.email).join("\n")+"\n";
  } else {
    type="text/csv";
    const keys=new Set(["email",...rows.flatMap(row=>Object.keys(row))]);
    const columns=Array.from(keys);
    const cell=value=>{
      let text=Array.isArray(value) ? value.join(" | ") : String(value ?? "");
      if (/^\s*[=+@-]/.test(text)) text="'"+text;
      return '"'+text.replaceAll('"','""')+'"';
    };
    text="\ufeff"+[columns.map(cell).join(","),...rows.map(row=>columns.map(key=>cell(row[key])).join(","))].join("\r\n")+"\r\n";
  }
  saveBlob(new Blob([text],{type:type+";charset=utf-8"}),"contacts-"+rows.length+"."+format);
}

function verifyMatches(matches) {
  const file = new File([JSON.stringify({leads:matches})],"results.json",{type:"application/json"});
  if (matches.length>10000 || file.size>10*1024*1024) return notify("Narrow the list to 10,000 contacts and 10 MiB or less for verification.",true);
  const transfer = new DataTransfer();
  transfer.items.add(file);
  const select = $('[data-view="verification"] select[name=source]');
  select.value="";
  syncSource(select);
  select.form.elements.contacts.files = transfer.files;
  location.hash="verification";
  notify(matches.length+" contacts loaded for verification.");
}

let lastRevision="", listRequest=0, updateTable, currentScope, savedGroups={};
function updateGroups() {
  const searches = jobs.filter(job => job.Kind==="Discovery");
  const groups = new Map();
  for (const job of searches) {
    if (!groups.has(job.Batch)) groups.set(job.Batch,[]);
    groups.get(job.Batch).push(job);
  }
  const scope = $("#scope");
  const options = Array.from(groups,([id,group]) => [group[0].Title + (group.length>1 ? " + "+(group.length-1)+" more" : "")+" · "+runTime(group[0]),id]);
  for (const g of Object.values(savedGroups).sort((a,b)=>b.created.localeCompare(a.created))) {
    if (groups.has(g.batch)) continue;
    const date = new Date(g.created).toLocaleString();
    options.push([g.title+(g.count>1 ? " + "+(g.count-1)+" more" : "")+" · "+date,g.batch]);
  }
  const groupKey = JSON.stringify(options);
  if (scope.dataset.key !== groupKey) {
    const previous = scope.value;
    scope.dataset.key = groupKey;
    scope.replaceChildren(new Option("All saved searches",""),...options.map(pair=>new Option(...pair)));
    scope.value = options.some(pair => pair[1]===previous) ? previous : "";
  }
  const revision = JSON.stringify(searches.map(job => [job.ID,job.Status,job.Checkpoint]));
  if (location.hash === "#results" && lastRevision && revision !== lastRevision) loadResults();
  lastRevision = revision;
}

async function loadResults() {
  const requestID=++listRequest;
  const group=$("#scope").value;
  const container=$("#combined"), metrics=$("#metrics"), state=$("#list-state");
  if (group!==currentScope) {
    container.replaceChildren();
    metrics.hidden=true;
    state.textContent="Loading contacts…";
    updateTable=null;
    currentScope=group;
  }
  $("#reload").disabled=true;
  try {
    const data=await (await request("/api/results?batch="+encodeURIComponent(group))).json();
    if (requestID!==listRequest) return;
    savedGroups=data.groups;
    updateGroups();
    const rows=data.leads;
    metrics.replaceChildren();
    for (const [label,value] of [["Search reports",data.searches],["Unique emails",rows.length],["Duplicates merged",data.total-rows.length]]) {
      const card=element("div");
      card.append(element("strong",value.toLocaleString()),element("p",label));
      metrics.append(card);
    }
    metrics.hidden=false;
    state.textContent=data.skipped ? data.skipped+" unreadable reports skipped." : "";
    if (!rows.length) {
      state.append(" No contacts yet. ",Object.assign(element("a","Start a search →"),{href:"#discovery"}));
      updateTable=null;
      container.replaceChildren();
    } else if (updateTable) updateTable(rows);
    else updateTable=contactTable(rows,container,true);
  } catch(error) {
    if (requestID===listRequest) state.textContent="Could not refresh results. "+error.message;
  } finally {
    if (requestID===listRequest) $("#reload").disabled=false;
  }
}
$("#scope").onchange=loadResults;
$("#reload").onclick=loadResults;

const discover = $("#discover");
function updateBatch() {
  const field=discover.elements.niche;
  const count=new Set(field.value.split("\n").map(q=>q.trim().replace(/\s+/g," ").toLowerCase()).filter(Boolean)).size;
  if (count>1) discover.elements.multiple.checked=true;
  const many=discover.elements.multiple.checked && !field.disabled;
  field.rows=many ? 4 : 1;
  $("#batch-help").hidden=!many;
  $("#start-label").textContent=many && count>1 ? "Start "+count+" searches" : "Start discovery";
}
discover.elements.niche.oninput=updateBatch;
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
  $("#multi-toggle").hidden = direct;
  updateBatch();
  $("#direct").hidden = !direct;
  const destination = direct ? $("#direct") : $(".advanced",discover);
  if ($("#seeds").parentElement !== destination) destination.prepend($("#seeds"));
  $("#ai-hint").hidden = !settings || settings.aiReady || fields.ai.value === "off";
}
discover.onchange = event => {
  if (event.target === discover.elements.multiple && !event.target.checked && discover.elements.niche.value.trim().includes("\n")) {
    notify("Keep one query in the field to switch to a single search.");
  }
  updateMode();
};
discover.onreset = () => {
  $("details",discover).open = false;
  requestAnimationFrame(updateMode);
};
updateMode();

// Keyboard shortcuts
document.addEventListener("keydown", (e) => {
  if (e.target.tagName === "INPUT" || e.target.tagName === "TEXTAREA" || e.target.tagName === "SELECT") return;
  if (e.altKey || e.shiftKey || $("dialog[open]")) return;
  const key = (e.ctrlKey || e.metaKey ? "mod+" : "") + e.key.toLowerCase();
  const shortcuts = {
    "1": "discovery", "2": "results", "3": "verification", "4": "sender", "5": "activity", "6": "settings",
    "mod+e": () => { const btn = document.querySelector("[data-view]:not([hidden]) .exports button"); if (btn && !btn.disabled) {e.preventDefault(); btn.click();} },
    "mod+r": () => { const btn = $("[data-view]:not([hidden]) #reload"); if (btn && !btn.disabled) {e.preventDefault(); btn.click();} },
    "/": () => { const input = document.querySelector('[data-view]:not([hidden]) input[type=search]'); if (input) { e.preventDefault(); input.focus(); } },
  };
  const action = shortcuts[key];
  if (typeof action === "string") { e.preventDefault(); location.hash = action; }
  else if (typeof action === "function") { action(); }
});

route();
loadSettings().catch((error) => notify(error.message,true));
refreshJobs();
document.addEventListener("visibilitychange",() => {if (!document.hidden) refreshJobs();});
setInterval(() => {if (!document.hidden) refreshJobs();},2500);
