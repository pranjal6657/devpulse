const $=(s,e=document)=>e.querySelector(s);
const esc=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
async function api(path,opt={}){
  const r=await fetch('/api'+path,{...opt,headers:{'Content-Type':'application/json','X-Requested-With':'devpulse'},body:opt.body?JSON.stringify(opt.body):undefined});
  if(r.status===401){location.replace('login.html');throw new Error('Sign in required')}
  const j=await r.json().catch(()=>({}));
  if(!r.ok)throw new Error(j.error||'Request failed');
  return j;
}
const LABEL={UP:'Up',DOWN:'Down',DEGRADED:'Degraded',UNKNOWN:'Pending'};
const SEV={CRITICAL:['down','Critical'],WARNING:['degraded','Warning'],INFO:['unknown','Info']};
const LVL={ERROR:'down',WARN:'degraded',INFO:'unknown'};
const pill=s=>`<span class="pill ${s.toLowerCase()}">${LABEL[s]||s}</span>`;
const ago=t=>{if(!t)return'never';const s=Math.max(0,(Date.now()-new Date(t))/1000);return s<60?Math.round(s)+'s ago':s<3600?Math.round(s/60)+'m ago':s<86400?Math.round(s/3600)+'h ago':Math.round(s/86400)+'d ago'};
const clock=t=>new Date(t).toLocaleTimeString([],{hour:'2-digit',minute:'2-digit',second:'2-digit'});
const stamp=t=>new Date(t).toLocaleString([],{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit',second:'2-digit'});
const span=(a,b)=>{const s=Math.round(((b?new Date(b):Date.now())-new Date(a))/1000);return s<60?s+'s':s<3600?Math.floor(s/60)+'m '+s%60+'s':Math.floor(s/3600)+'h '+Math.floor(s%3600/60)+'m'};
const head=(t,r='')=>`<header class="top"><h1>${t}</h1><div class="topr">${r}<span class="live" id="live"><i></i><span>Live</span></span></div></header>`;
function toast(m){const t=$('#toast');t.textContent=m;t.classList.add('show');clearTimeout(toast.h);toast.h=setTimeout(()=>t.classList.remove('show'),2600)}

let chart=null,page=null;
const css=v=>getComputedStyle(document.body).getPropertyValue(v).trim();
const bars=(r=[])=>`<span class="bars" title="Last 30 checks, oldest to newest">${'<i></i>'.repeat(Math.max(0,30-r.length))}${[...r].reverse().map(s=>`<i class="${s.toLowerCase()}"></i>`).join('')}</span>`;
document.documentElement.dataset.theme=localStorage.getItem('dp_theme')||(matchMedia('(prefers-color-scheme:dark)').matches?'dark':'light');
$('#theme').onclick=()=>{const d=document.documentElement.dataset.theme==='dark'?'light':'dark';document.documentElement.dataset.theme=d;localStorage.setItem('dp_theme',d);if(chart){chart.destroy();chart=null}page&&page.update().catch(()=>{})};
$('#logout').onclick=async()=>{await fetch('/api/auth/logout',{method:'POST',headers:{'X-Requested-With':'devpulse'}}).catch(()=>{});location.replace('login.html')};
api('/auth/me').then(u=>{$('#who').textContent=u.username||u.email}).catch(()=>{});
function lineChart(el,labels,data){
  if(chart&&chart.canvas===el){chart.data.labels=labels;chart.data.datasets[0].data=data;chart.update('none');return}
  if(chart)chart.destroy();
  chart=new Chart(el,{type:'line',data:{labels,datasets:[{data,borderColor:'#2fb36d',backgroundColor:'rgba(47,179,109,.12)',fill:true,tension:.35,pointRadius:0,borderWidth:2}]},
    options:{animation:false,maintainAspectRatio:false,plugins:{legend:{display:false}},scales:{x:{grid:{display:false},ticks:{maxTicksLimit:6,color:css('--mute')}},y:{beginAtZero:true,grid:{color:css('--line')},ticks:{color:css('--mute'),callback:v=>v+' ms'}}}}});
}

// ---------- Overview ----------
function overview(el){
  el.innerHTML=head('Overview')+`<section class="kpis" id="kpis"></section>
  <section class="row two"><div class="card"><div class="ch"><h3>Response time</h3><span class="sub">Average across applications, last hour</span></div><div class="chartbox"><canvas id="lat"></canvas></div></div>
  <div class="card"><h3>Uptime, last 24 hours</h3><div class="gauge" id="gauge"></div></div></section>
  <section class="row three"><div class="card"><h3>Applications</h3><div class="mini" id="apps"></div></div><div class="card"><h3>Open incidents</h3><div class="mini" id="incs"></div></div><div class="card"><h3>Recent logs</h3><div class="mini" id="logs"></div></div></section>`;
  const kpi=(l,v,p,c)=>`<div class="card kpi"><div class="l">${l}${p?`<span class="pill ${c}">${p}</span>`:''}</div><b>${v}</b></div>`;
  return{async update(){
    const [s,apps,logs,incs]=await Promise.all([api('/summary'),api('/apps'),api('/logs?limit=7'),api('/incidents?limit=30')]);
    const c=s.counts;
    $('#kpis').innerHTML=kpi('Applications',s.total,c.UP+' up','up')+kpi('Down',c.DOWN,c.DOWN?'Needs attention':'All clear',c.DOWN?'down':'up')+kpi('Degraded',c.DEGRADED,c.DEGRADED?'Slow':'None',c.DEGRADED?'degraded':'up')+kpi('Active alerts',s.active_alerts,'','')+kpi('Avg response',Math.round(s.avg_latency_ms)+'<small> ms</small>','','');
    const p=s.uptime_24h,col=p<95?'#e0483f':p<99.5?'#e0a40b':'#2fb36d',has=s.latency_series.length||p>0;
    const arc='M10 90A80 80 0 0 1 170 90';
    $('#gauge').innerHTML=`<svg viewBox="0 0 180 100"><path d="${arc}" fill="none" stroke="#ececea" stroke-width="14" stroke-linecap="round"/><path d="${arc}" fill="none" stroke="${col}" stroke-width="14" stroke-linecap="round" stroke-dasharray="${p*2.513} 251.3"/></svg><div class="gv"><b>${has?p.toFixed(1)+'%':'–'}</b><span>${has?'checks that passed':'Waiting for first check'}</span></div>`;
    lineChart($('#lat'),s.latency_series.map(x=>clock(x.t).slice(0,5)),s.latency_series.map(x=>Math.round(x.ms)));
    $('#apps').innerHTML=apps.length?apps.map(a=>`<div><div class="t"><a class="name" href="#/apps/${a.id}">${esc(a.name)}</a><span>${a.latency_ms??'–'} ms, checked ${ago(a.last_checked)}</span>${bars(a.recent)}</div>${pill(a.status)}</div>`).join(''):'<p class="empty">No applications yet. <a href="#/apps">Add your first one</a> to start monitoring.</p>';
    const open=incs.filter(i=>i.status==='OPEN');
    $('#incs').innerHTML=open.length?open.map(i=>`<div><div class="t"><b>${esc(i.title)}</b><span>Open for ${span(i.created_at)}</span></div>${pill('DOWN')}</div>`).join(''):'<p class="empty">No open incidents. Everything is running.</p>';
    $('#logs').innerHTML=logs.length?logs.map(l=>`<div><div class="t"><b style="font-weight:500">${esc(l.message)}</b><span>${esc(l.app_name||'system')}, ${ago(l.created_at)}</span></div><span class="pill ${LVL[l.level]}">${l.level}</span></div>`).join(''):'<p class="empty">No logs yet.</p>';
  }}
}

// ---------- Applications ----------
function appsPage(el){
  el.innerHTML=head('Applications','<button class="btn" id="add">Add application</button>')+`<div class="card tw"><table><thead><tr><th>Application</th><th>Status</th><th>Last 30 checks</th><th>Response</th><th>Last check</th><th></th></tr></thead><tbody id="rows"></tbody></table></div>`;
  $('#add').onclick=()=>appForm();
  let list=[];
  el.onclick=async e=>{
    const b=e.target.closest('[data-a]');if(b){e.stopPropagation();const a=list.find(x=>x.id==b.dataset.id);
      if(b.dataset.a==='edit')appForm(a);
      if(b.dataset.a==='del'&&confirm(`Delete ${a.name}? Its history will be removed.`)){await api('/apps/'+a.id,{method:'DELETE'});toast('Application deleted');page.update()}return}
    const r=e.target.closest('tr[data-go]');if(r)location.hash='#/apps/'+r.dataset.go;
  };
  return{async update(){
    list=await api('/apps');
    $('#rows').innerHTML=list.length?list.map(a=>`<tr class="clickable" data-go="${a.id}"><td><a class="name" href="#/apps/${a.id}">${esc(a.name)}</a><div class="url">${esc(a.url)}</div></td><td>${pill(a.status)}</td><td>${bars(a.recent)}</td><td class="m">${a.latency_ms??'–'} ms</td><td>${ago(a.last_checked)}</td><td style="white-space:nowrap"><button class="btn ghost sm" data-a="edit" data-id="${a.id}">Edit</button> <button class="btn ghost sm danger" data-a="del" data-id="${a.id}">Delete</button></td></tr>`).join(''):'<tr><td colspan="6" class="empty">Add your first application to start monitoring it.</td></tr>';
  }}
}

function appForm(a){
  const m=$('#modal'),v=k=>esc(a?.[k]??'');
  m.innerHTML=`<div class="overlay"><form class="dlg" id="f"><h2>${a?'Edit application':'Add application'}</h2>
  <label>Name<input name="name" required maxlength="80" value="${v('name')}" placeholder="Payment API"></label>
  <label>URL to check<input name="url" type="url" required value="${v('url')}" placeholder="https://api.example.com/health"></label>
  <label>Description<input name="description" maxlength="300" value="${v('description')}" placeholder="What does it do?"></label>
  <label>Check every (seconds)<input name="interval_sec" type="number" min="5" max="3600" value="${a?.interval_sec||30}"></label>
  <p class="err" id="err" role="alert"></p><div class="acts"><button type="button" class="btn ghost" id="x">Cancel</button><button class="btn">${a?'Save changes':'Add application'}</button></div></form></div>`;
  const close=()=>m.innerHTML='';$('#x').onclick=close;$('.overlay').onmousedown=e=>{if(e.target.classList.contains('overlay'))close()};
  document.onkeydown=e=>{if(e.key==='Escape')close()};$('#f input').focus();
  $('#f').onsubmit=async e=>{e.preventDefault();const d=Object.fromEntries(new FormData(e.target));d.interval_sec=parseInt(d.interval_sec)||30;
    try{await api(a?'/apps/'+a.id:'/apps',{method:a?'PUT':'POST',body:d});close();toast(a?'Changes saved':'Application added');page.update()}catch(x){$('#err').textContent=x.message}};
}

// ---------- Application details ----------
function appDetail(el,id){
  el.innerHTML=`<a class="back" href="#/apps">Back to applications</a><div id="dh"></div>
  <section class="kpis" id="ds"></section>
  <section class="row two"><div class="card"><h3>Response time, last 40 checks</h3><div class="chartbox"><canvas id="lat"></canvas></div></div><div class="card"><h3>Recent logs</h3><div class="mini" id="logs"></div></div></section>
  <div class="card tw"><h3>Recent checks</h3><table><thead><tr><th>Time</th><th>Result</th><th>HTTP</th><th>Response</th><th>Detail</th></tr></thead><tbody id="chk"></tbody></table></div>`;
  let cur;
  el.onclick=async e=>{const b=e.target.closest('[data-a]');if(!b)return;
    if(b.dataset.a==='check'){b.disabled=true;await api(`/apps/${id}/check`,{method:'POST'}).catch(x=>toast(x.message));toast('Check complete');page.update()}
    if(b.dataset.a==='edit')appForm(cur);
    if(b.dataset.a==='del'&&confirm(`Delete ${cur.name}? Its history will be removed.`)){await api('/apps/'+id,{method:'DELETE'});location.hash='#/apps'}};
  return{async update(){
    const [d,logs]=await Promise.all([api('/apps/'+id),api(`/logs?app_id=${id}&limit=8`)]);cur=d.app;const a=d.app;
    $('#dh').innerHTML=head(esc(a.name)+' '+pill(a.status),'<button class="btn ghost" data-a="check">Check now</button><button class="btn ghost" data-a="edit">Edit</button><button class="btn ghost danger" data-a="del">Delete</button>')+`<p class="url" style="margin:-8px 0 16px">${esc(a.url)}${a.description?' — '+esc(a.description):''}</p>`;
    const k=(l,v)=>`<div class="card kpi"><div class="l">${l}</div><b>${v}</b></div>`;
    $('#ds').innerHTML=k('Response time',(a.latency_ms??'–')+'<small> ms</small>')+k('Uptime, 24 hours',d.uptime_24h.toFixed(1)+'<small>%</small>')+k('Check interval',a.interval_sec+'<small> s</small>')+k('Last check',`<span style="font-size:20px">${ago(a.last_checked)}</span>`);
    const c=[...d.checks].reverse();lineChart($('#lat'),c.map(x=>clock(x.checked_at)),c.map(x=>x.latency_ms));
    $('#logs').innerHTML=logs.length?logs.map(l=>`<div><div class="t"><b style="font-weight:500">${esc(l.message)}</b><span>${ago(l.created_at)}</span></div><span class="pill ${LVL[l.level]}">${l.level}</span></div>`).join(''):'<p class="empty">No logs for this application yet.</p>';
    $('#chk').innerHTML=d.checks.slice(0,10).map(x=>`<tr><td class="m">${clock(x.checked_at)}</td><td>${pill(x.status)}</td><td class="m">${x.status_code||'–'}</td><td class="m">${x.latency_ms} ms</td><td class="url">${esc(x.error)}</td></tr>`).join('')||'<tr><td colspan="5" class="empty">Waiting for the first check.</td></tr>';
  }}
}

// ---------- Alerts ----------
function alertsPage(el){
  let f='active';
  el.innerHTML=head('Alerts','<div class="seg" id="seg"><button data-f="active" class="on">Active</button><button data-f="all">All</button></div>')+`<div class="card tw"><table><thead><tr><th>Severity</th><th>Alert</th><th>Application</th><th>Started</th><th>Status</th></tr></thead><tbody id="rows"></tbody></table></div>`;
  $('#seg').onclick=e=>{const b=e.target.closest('button');if(!b)return;f=b.dataset.f;$('#seg').querySelectorAll('button').forEach(x=>x.classList.toggle('on',x===b));page.update()};
  return{async update(){
    const l=await api('/alerts'+(f==='active'?'?status=active':''));
    $('#rows').innerHTML=l.length?l.map(a=>`<tr><td><span class="pill ${SEV[a.severity][0]}">${SEV[a.severity][1]}</span></td><td><b>${esc(a.title)}</b><div class="url">${esc(a.description)}</div></td><td><a href="#/apps/${a.app_id}">${esc(a.app_name)}</a></td><td>${stamp(a.created_at)}</td><td>${a.status==='ACTIVE'?'<span class="pill down">Active</span>':`<span class="pill up">Resolved</span> <span class="url">after ${span(a.created_at,a.resolved_at)}</span>`}</td></tr>`).join(''):`<tr><td colspan="5" class="empty">${f==='active'?'No active alerts. Alerts appear here when an application goes down or slows.':'No alerts yet.'}</td></tr>`;
  }}
}

// ---------- Incidents ----------
function incidentsPage(el){
  el.innerHTML=head('Incidents')+'<div id="list"></div>';
  let busy=false;
  const li=a=>a&&a.length?a.map(c=>`<li>${esc(c)}</li>`).join(''):'';
  const view=a=>`<div class="ai"><div class="aih"><b>AI suggestion</b><span class="pill unknown">${esc(a.provider)}</span></div><p>${esc(a.summary)}</p>${a.causes&&a.causes.length?`<h4>Likely causes</h4><ul>${li(a.causes)}</ul>`:''}${a.steps&&a.steps.length?`<h4>What to try</h4><ol>${li(a.steps)}</ol>`:''}<p class="sub">${esc(a.note||'')} Suggestions only, not a guaranteed diagnosis.</p></div>`;
  el.onclick=async e=>{const b=e.target.closest('[data-an]');if(!b||busy)return;busy=true;b.disabled=true;b.textContent='Analysing...';
    try{const a=await api(`/incidents/${b.dataset.an}/analyze`,{method:'POST'});$('#ai-'+b.dataset.an).innerHTML=view(a);b.textContent='Analyse again'}catch(x){toast(x.message);b.textContent='Analyse with AI'}
    b.disabled=false;busy=false};
  return{async update(){
    const l=await api('/incidents');if(busy)return;
    $('#list').innerHTML=l.length?l.map(i=>`<article class="card inc"><header><div><h2>${esc(i.title)}</h2><span class="sub">${esc(i.app_name)}, started ${stamp(i.created_at)}, ${i.status==='OPEN'?'open for':'lasted'} ${span(i.created_at,i.resolved_at)}</span></div><div class="topr">${i.status==='OPEN'?'<span class="pill down">Open</span>':'<span class="pill up">Resolved</span>'}<button class="btn ghost sm" data-an="${i.id}">${i.analysis?'Analyse again':'Analyse with AI'}</button></div></header><ol class="tl">${i.events.map(e=>`<li><time>${clock(e.at)}</time>${esc(e.message)}</li>`).join('')}</ol><div id="ai-${i.id}">${i.analysis?view(i.analysis):''}</div></article>`).join(''):'<div class="card empty">No incidents yet. One opens automatically when an application goes down.</div>';
  }}
}

// ---------- Logs ----------
function logsPage(el){
  let off=0;const N=50;
  el.innerHTML=head('Logs')+`<div class="filters"><select id="fa"><option value="">All applications</option></select><select id="fl"><option value="">All levels</option><option>ERROR</option><option>WARN</option><option>INFO</option></select><input id="fq" type="search" placeholder="Search messages" style="min-width:220px;flex:1;max-width:360px"></div>
  <div class="card tw"><table><thead><tr><th>Time</th><th>Level</th><th>Application</th><th>Message</th></tr></thead><tbody id="rows"></tbody></table><div class="pager"><button class="btn ghost sm" id="newer">Newer</button><button class="btn ghost sm" id="older">Older</button></div></div>`;
  api('/apps').then(a=>$('#fa').insertAdjacentHTML('beforeend',a.map(x=>`<option value="${x.id}">${esc(x.name)}</option>`).join('')));
  let h;const reset=()=>{off=0;page.update()};
  $('#fa').onchange=$('#fl').onchange=reset;$('#fq').oninput=()=>{clearTimeout(h);h=setTimeout(reset,300)};
  $('#newer').onclick=()=>{off=Math.max(0,off-N);page.update()};$('#older').onclick=()=>{off+=N;page.update()};
  return{async update(){
    const p=new URLSearchParams({limit:N,offset:off});if($('#fa').value)p.set('app_id',$('#fa').value);if($('#fl').value)p.set('level',$('#fl').value);if($('#fq').value)p.set('q',$('#fq').value);
    const l=await api('/logs?'+p);
    $('#rows').innerHTML=l.length?l.map(x=>`<tr><td class="m" style="white-space:nowrap">${stamp(x.created_at)}</td><td><span class="pill ${LVL[x.level]}">${x.level}</span></td><td>${esc(x.app_name||'system')}</td><td>${esc(x.message)}</td></tr>`).join(''):`<tr><td colspan="4" class="empty">No logs match. Send one with <code>curl -X POST ${location.origin}/api/ingest/logs -H "X-API-Key: YOUR_INGEST_KEY" -H "Content-Type: application/json" -d '{"level":"INFO","message":"hello"}'</code></td></tr>`;
    $('#newer').disabled=off===0;$('#older').disabled=l.length<N;
  }}
}

// ---------- Settings ----------
function settingsPage(el){
  el.innerHTML=head('Settings')+`<section class="row two"><form class="card" id="sf" style="display:grid;gap:14px;align-content:start"><h3>Monitoring rules</h3>
  <label>Mark an application Degraded when it responds slower than (ms)<input name="slow_ms" type="number" min="100" max="30000" required></label>
  <label>Keep logs and check history for (days)<input name="retention_days" type="number" min="1" max="90" required></label>
  <p class="err" id="serr" role="alert"></p><div><button class="btn">Save settings</button></div></form>
  <div class="card"><h3>Notifications and security</h3><div class="mini" id="info"></div><div style="margin-top:14px"><button class="btn ghost" id="tw">Send test notification</button></div><p class="sub" style="margin-top:12px">These are set in the server's .env file and need a restart to change.</p></div></section>
  <section class="row"><form class="card" id="pf" style="display:grid;gap:14px;max-width:520px"><h3>Change password</h3>
  <label>Current password<input name="current" type="password" autocomplete="current-password" required></label>
  <label>New password (10 or more characters)<input name="new" type="password" autocomplete="new-password" minlength="10" maxlength="128" required></label>
  <p class="err" id="perr" role="alert"></p><div><button class="btn">Update password</button></div><p class="sub">Other devices are signed out when you change it.</p></form></section>`;
  let loaded=false;
  $('#pf').onsubmit=async e=>{e.preventDefault();const d=Object.fromEntries(new FormData(e.target));
    try{await api('/auth/password',{method:'POST',body:d});e.target.reset();$('#perr').textContent='';toast('Password updated')}catch(x){$('#perr').textContent=x.message}};
  $('#sf').onsubmit=async e=>{e.preventDefault();const d=Object.fromEntries(new FormData(e.target));
    try{await api('/settings',{method:'PUT',body:{slow_ms:+d.slow_ms,retention_days:+d.retention_days}});$('#serr').textContent='';toast('Settings saved')}catch(x){$('#serr').textContent=x.message}};
  $('#tw').onclick=async()=>{try{await api('/settings/test-webhook',{method:'POST'});toast('Test notification sent')}catch(x){toast(x.message)}};
  return{async update(){
    const s=await api('/settings');
    if(!loaded){loaded=true;$('#sf').slow_ms.value=s.slow_ms;$('#sf').retention_days.value=s.retention_days}
    $('#tw').hidden=!s.can_test_webhook;
    const row=(l,on,t,f)=>`<div><div class="t"><b style="font-weight:500">${l}</b></div><span class="pill ${on?'up':'degraded'}">${on?t:f}</span></div>`;
    $('#info').innerHTML=row('Webhook alerts (Slack or Discord)',s.webhook_configured,'Configured','Not set')+row('Log ingestion key (INGEST_KEY)',s.ingest_enabled,'Enabled','Disabled')+row('AI helper',true,s.ai_provider==='rules'?'Rule-based':s.ai_provider,'')+row('Checks can reach private networks',!s.allow_private_targets,'Blocked','Allowed');
  }}
}

// ---------- router ----------
const routes={'':overview,overview,apps:null,alerts:alertsPage,incidents:incidentsPage,logs:logsPage,settings:settingsPage};
async function refresh(){
  if(!page)return;const live=$('#live');
  try{await page.update();live&&live.classList.remove('off');live&&(live.lastChild.textContent='Live')}
  catch(e){live&&live.classList.add('off');live&&(live.lastChild.textContent='Cannot reach the API')}
  api('/summary').then(s=>{[['#nb-alerts',s.active_alerts],['#nb-inc',s.open_incidents]].forEach(([q,n])=>{$(q).hidden=!n;$(q).textContent=n})}).catch(()=>{});
}
function route(){
  const [name='',arg]=location.hash.replace(/^#\/?/,'').split('/');
  if(chart){chart.destroy();chart=null}
  $('#modal').innerHTML='';
  document.querySelectorAll('.nav a').forEach(a=>a.classList.toggle('on',a.dataset.r===(name||'overview')));
  const fn=name==='apps'?(arg?appDetail:appsPage):routes[name]||overview;
  const el=$('#view');el.onclick=null;page=fn(el,arg);refresh();
}
addEventListener('hashchange',route);setInterval(refresh,5000);route();
