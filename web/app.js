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

async function refreshJobs() {
  if (refreshBusy) return;
  refreshBusy = true;
  try {
    jobs = await (await request("/api/jobs")).json();
    for (const select of $$('select[name="source"]')) {
      const current = select.value;
      select.replaceChildren(new Option("Upload a file",""));
      for (const job of jobs.filter((item) => ["Complete","Stopped"].includes(item.Status))) {
        for (const name of job.Files.filter((file) => ["leads.csv","checked.ready.csv"].includes(file))) {
          select.add(new Option(job.Kind + " · " + name + " · " + job.ID.slice(4),job.ID + "/" + name));
        }
      }
      select.value = current;
      if (select.selectedIndex < 0) select.selectedIndex = 0;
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
      const button = element("button",job.Kind,"secondary");
      button.classList.toggle("selected",job.ID===selected);
      button.append(element("small",job.Status));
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
    text.append(element("h2",job.Kind),element("p",job.Status));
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
    const files = element("div",null,"files");
    (job.Files || []).forEach((name) => {
      const button = element("button",name,"secondary");
      button.onclick = () => download(job,name);
      files.append(button);
    });
    const results = element("div");
    const log = element("details");
    log.open = job.Status !== "Ready";
    log.append(element("summary","Run output"),element("pre","Waiting for output…"));
    pane.replaceChildren(title,files,results,log);
    const resultFile = ["campaign.preview.json","checked.json","leads.json"].find((name) => job.Files?.includes(name));
    if (resultFile) showResults(job,resultFile,results);
  }
  const log = $("pre",pane);
  const content = job.Log || "Waiting for output…";
  if (log.textContent !== content) {
    const atEnd = log.scrollHeight - log.scrollTop - log.clientHeight < 24;
    log.textContent = content;
    if (atEnd) log.scrollTop = log.scrollHeight;
  }
}

async function showResults(job,name,container) {
  try {
    const data = await (await request(fileURL(job,name))).json();
    if (name === "campaign.preview.json") {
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
    container.append(element("p",rows.length + " contacts" + (rows.length > 100 ? " · first 100 shown" : "")));
    if (!rows.length) return;
    const table = element("table",null,"results-table");
    const head = element("tr");
    for (const label of ["Email","Name / business","Status"]) head.append(element("th",label));
    const header = element("thead");header.append(head);
    const tbody = element("tbody");
    for (const row of rows.slice(0,100)) {
      const tr = element("tr");
      for (const value of [row.email,row.person_name || row.business_name,row.verification_status || row.status]) tr.append(element("td",value || "—"));
      tbody.append(tr);
    }
    table.append(header,tbody);
    container.append(table);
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

async function loadSettings() {
  settings = await (await request("/api/settings")).json();
  $("#version").textContent = "VERSION " + settings.version;
  $("#ai-status").textContent = settings.aiReady ? "An AI provider is configured." : "Choose a provider to enable assisted search and the AI agent.";
  $("#smtp-status").textContent = settings.sender.host ? (settings.passwordReady ? "SMTP settings and password available." : "SMTP settings saved.") : "Enter the submission details from your email provider.";
  const ai = $("[data-settings=ai]");
  const selector = ai.elements.provider;
  selector.replaceChildren(new Option("Choose a provider",""));
  for (const p of settings.providers) selector.add(new Option(p.label,p.key));
  for (const [name,value] of Object.entries(settings.ai)) if (ai.elements[name] && name!=="apiKey") ai.elements[name].value=value || "";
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
    await loadSettings();
    notify("Settings saved.");
  } catch(error) {notify(error.message,true);}
  finally {button.disabled = false;}
}));

$("#sample").onclick = () => {
  if (!settings) return;
  const form = $("#sample").form;
  for (const field of ["subject","body","html"]) if (!form.elements[field].value.trim()) form.elements[field].value=settings[field];
};

$("#discover").elements.mode.onchange = (event) => {
  const direct = event.target.value === "direct";
  const form = event.target.form;
  form.elements.niche.closest("label").hidden=direct;
  form.elements.location.closest("label").hidden=direct;
  form.elements.niche.disabled=direct;
  form.elements.location.disabled=direct;
  if (direct) $("details",form).open=true;
};

route();
loadSettings().catch((error) => notify(error.message,true));
refreshJobs();
setInterval(refreshJobs,2500);
