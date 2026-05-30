package dashboard

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/rs/zerolog/log"
	"github.com/yourorg/metrics-alerting/internal/alertengine"
	"github.com/yourorg/metrics-alerting/internal/models"
	"github.com/yourorg/metrics-alerting/internal/store"
)

// Server holds all dependencies for the HTTP dashboard.
type Server struct {
	store     *store.Store
	engine    *alertengine.Engine
	startedAt time.Time
	router    *mux.Router
}

// New wires up all routes and returns a ready Server.
func New(s *store.Store, e *alertengine.Engine) *Server {
	srv := &Server{store: s, engine: e, startedAt: time.Now()}
	r := mux.NewRouter()

	// API v1
	api := r.PathPrefix("/api/v1").Subrouter()
	api.HandleFunc("/status", srv.handleStatus).Methods(http.MethodGet)
	api.HandleFunc("/alerts", srv.handleAlerts).Methods(http.MethodGet)
	api.HandleFunc("/alerts/active", srv.handleActiveAlerts).Methods(http.MethodGet)
	api.HandleFunc("/rules", srv.handleRules).Methods(http.MethodGet)
	api.HandleFunc("/metrics", srv.handleMetrics).Methods(http.MethodGet)
	api.HandleFunc("/metrics/{name}", srv.handleMetricDetail).Methods(http.MethodGet)

	// Health / readiness
	r.HandleFunc("/health", srv.handleHealth).Methods(http.MethodGet)
	r.HandleFunc("/ready", srv.handleReady).Methods(http.MethodGet)

	// Embedded dashboard UI
	r.HandleFunc("/", srv.handleUI).Methods(http.MethodGet)

	// Logging middleware
	r.Use(loggingMiddleware)

	srv.router = r
	return srv
}

// Handler returns the http.Handler for use with http.ListenAndServe.
func (s *Server) Handler() http.Handler { return s.router }

// ── Handlers ─────────────────────────────────────────────────────────────────

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	window := 60 * time.Second
	allKeys := s.store.AllSeriesNames()
	summary := make(map[string]*models.MetricWindow)
	seen := make(map[string]struct{})

	for _, key := range allKeys {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 {
			continue
		}
		name, src := parts[0], parts[1]
		if _, ok := seen[name]; ok {
			continue // show first source per metric in top-level summary
		}
		seen[name] = struct{}{}
		if w2 := s.store.WindowStats(name, src, window); w2 != nil {
			summary[name] = w2
		}
	}

	snap := &models.DashboardSnapshot{
		GeneratedAt:   time.Now(),
		TotalSamples:  s.store.TotalSamples(),
		ActiveAlerts:  s.engine.ActiveAlerts(),
		RecentAlerts:  s.engine.RecentAlerts(20),
		MetricSummary: summary,
		AlertRules:    s.engine.Rules(),
		UptimeSecs:    time.Since(s.startedAt).Seconds(),
	}
	jsonOK(w, snap)
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	n := 50
	jsonOK(w, map[string]interface{}{
		"alerts": s.engine.RecentAlerts(n),
		"count":  len(s.engine.RecentAlerts(n)),
	})
}

func (s *Server) handleActiveAlerts(w http.ResponseWriter, r *http.Request) {
	active := s.engine.ActiveAlerts()
	sort.Slice(active, func(i, j int) bool {
		return active[i].FiredAt.After(active[j].FiredAt)
	})
	jsonOK(w, map[string]interface{}{
		"alerts": active,
		"count":  len(active),
	})
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, map[string]interface{}{"rules": s.engine.Rules()})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	allKeys := s.store.AllSeriesNames()
	type entry struct {
		Metric string `json:"metric"`
		Source string `json:"source"`
	}
	entries := make([]entry, 0, len(allKeys))
	for _, k := range allKeys {
		parts := strings.SplitN(k, "|", 2)
		if len(parts) == 2 {
			entries = append(entries, entry{parts[0], parts[1]})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Metric < entries[j].Metric })
	jsonOK(w, map[string]interface{}{"metrics": entries, "count": len(entries)})
}

func (s *Server) handleMetricDetail(w http.ResponseWriter, r *http.Request) {
	name := mux.Vars(r)["name"]
	window := 60 * time.Second
	allKeys := s.store.AllSeriesNames()
	var windows []*models.MetricWindow
	for _, key := range allKeys {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 || parts[0] != name {
			continue
		}
		if mw := s.store.WindowStats(name, parts[1], window); mw != nil {
			windows = append(windows, mw)
		}
	}
	if len(windows) == 0 {
		jsonErr(w, fmt.Sprintf("metric %q not found", name), http.StatusNotFound)
		return
	}
	jsonOK(w, map[string]interface{}{"metric": name, "windows": windows})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.store.TotalSamples() == 0 {
		jsonErr(w, "no samples ingested yet", http.StatusServiceUnavailable)
		return
	}
	jsonOK(w, map[string]string{"status": "ready"})
}

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, dashboardHTML)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func jsonOK(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Debug().
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Dur("duration", time.Since(start)).
			Msg("http")
	})
}

// dashboardHTML is a self-contained metrics dashboard served at /.
const dashboardHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Metrics & Alerting Dashboard</title>
<style>
  :root{--bg:#0f1117;--surface:#1a1d27;--border:#2a2d3a;--text:#e2e8f0;--muted:#64748b;
        --green:#22c55e;--yellow:#eab308;--red:#ef4444;--blue:#3b82f6;--purple:#a855f7}
  *{box-sizing:border-box;margin:0;padding:0}
  body{background:var(--bg);color:var(--text);font-family:'Inter',system-ui,sans-serif;
       font-size:14px;min-height:100vh}
  header{background:var(--surface);border-bottom:1px solid var(--border);
         padding:16px 24px;display:flex;align-items:center;justify-content:space-between}
  header h1{font-size:18px;font-weight:700;letter-spacing:.5px}
  header h1 span{color:var(--blue)}
  #uptime{color:var(--muted);font-size:12px}
  main{padding:24px;display:grid;gap:20px}
  .stats-row{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:12px}
  .card{background:var(--surface);border:1px solid var(--border);border-radius:10px;padding:16px}
  .card h2{font-size:11px;text-transform:uppercase;letter-spacing:1px;color:var(--muted);margin-bottom:8px}
  .stat-value{font-size:32px;font-weight:700;line-height:1}
  .stat-label{font-size:12px;color:var(--muted);margin-top:4px}
  .green{color:var(--green)} .yellow{color:var(--yellow)} .red{color:var(--red)}
  .blue{color:var(--blue)} .purple{color:var(--purple)}
  .badge{display:inline-block;padding:2px 8px;border-radius:999px;font-size:11px;font-weight:600}
  .badge.critical{background:rgba(239,68,68,.15);color:var(--red);border:1px solid rgba(239,68,68,.3)}
  .badge.warning{background:rgba(234,179,8,.15);color:var(--yellow);border:1px solid rgba(234,179,8,.3)}
  .badge.info{background:rgba(59,130,246,.15);color:var(--blue);border:1px solid rgba(59,130,246,.3)}
  .badge.resolved{background:rgba(34,197,94,.15);color:var(--green);border:1px solid rgba(34,197,94,.3)}
  .badge.firing{background:rgba(239,68,68,.15);color:var(--red);border:1px solid rgba(239,68,68,.3)}
  table{width:100%;border-collapse:collapse}
  th{text-align:left;font-size:11px;text-transform:uppercase;letter-spacing:.8px;
     color:var(--muted);padding:8px 12px;border-bottom:1px solid var(--border)}
  td{padding:9px 12px;border-bottom:1px solid rgba(42,45,58,.5);vertical-align:middle}
  tr:last-child td{border-bottom:none}
  tr:hover td{background:rgba(255,255,255,.02)}
  .section-header{display:flex;align-items:center;justify-content:space-between;margin-bottom:12px}
  .section-title{font-size:14px;font-weight:600}
  .pulse{animation:pulse 2s infinite}
  @keyframes pulse{0%,100%{opacity:1}50%{opacity:.5}}
  .empty{color:var(--muted);text-align:center;padding:24px;font-size:13px}
  .refresh-btn{background:var(--blue);color:#fff;border:none;border-radius:6px;
               padding:6px 14px;font-size:12px;cursor:pointer;font-weight:600}
  .refresh-btn:hover{opacity:.85}
  .metric-bar{height:4px;background:var(--border);border-radius:2px;margin-top:6px}
  .metric-bar-fill{height:100%;border-radius:2px;transition:width .4s}
  #status-dot{width:8px;height:8px;border-radius:50%;background:var(--green);
              display:inline-block;margin-right:6px}
</style>
</head>
<body>
<header>
  <h1>⚡ <span>Metrics</span> &amp; Alerting</h1>
  <div style="display:flex;align-items:center;gap:16px">
    <span id="uptime">Loading...</span>
    <button class="refresh-btn" onclick="refresh()">↺ Refresh</button>
  </div>
</header>
<main>
  <div class="stats-row" id="stats-row"></div>
  <div class="card">
    <div class="section-header">
      <div class="section-title">🔥 Active Alerts</div>
      <span id="active-count" class="badge info">0</span>
    </div>
    <table><thead><tr>
      <th>Rule</th><th>Metric</th><th>Value</th><th>Threshold</th>
      <th>Severity</th><th>Fired</th><th>Source</th>
    </tr></thead><tbody id="active-tbody"></tbody></table>
  </div>
  <div style="display:grid;grid-template-columns:1fr 1fr;gap:20px">
    <div class="card">
      <div class="section-header">
        <div class="section-title">📋 Alert History</div>
      </div>
      <table><thead><tr>
        <th>Rule</th><th>State</th><th>Value</th><th>Time</th>
      </tr></thead><tbody id="history-tbody"></tbody></table>
    </div>
    <div class="card">
      <div class="section-header">
        <div class="section-title">📊 Key Metrics (1 min avg)</div>
      </div>
      <div id="metrics-grid"></div>
    </div>
  </div>
  <div class="card">
    <div class="section-header">
      <div class="section-title">📏 Alert Rules</div>
      <span id="rules-count" class="badge info">0</span>
    </div>
    <table><thead><tr>
      <th>Name</th><th>Metric</th><th>Condition</th><th>For</th><th>Severity</th>
    </tr></thead><tbody id="rules-tbody"></tbody></table>
  </div>
</main>
<script>
async function refresh(){
  try{
    const r=await fetch('/api/v1/status');
    const d=await r.json();
    renderStatus(d);
  }catch(e){console.error(e)}
}

function fmtUptime(s){
  const h=Math.floor(s/3600),m=Math.floor((s%3600)/60),sec=Math.floor(s%60);
  return h>0?h+'h '+m+'m':m>0?m+'m '+sec+'s':sec+'s';
}
function fmtTime(ts){
  if(!ts)return'—';
  const d=new Date(ts);
  return d.toLocaleTimeString();
}
function fmtDur(ns){
  const s=ns/1e9;
  if(s<60)return Math.round(s)+'s';
  return Math.round(s/60)+'m';
}
function severity(s){
  return'<span class="badge '+s+'">'+s+'</span>';
}
function stateLabel(s){
  return'<span class="badge '+s+'">'+s+'</span>';
}

function barColor(v,warn,crit){
  if(v>=crit)return'var(--red)';
  if(v>=warn)return'var(--yellow)';
  return'var(--green)';
}

const KEY_METRICS=[
  {key:'system.cpu.usage_pct',label:'CPU Usage',unit:'%',warn:70,crit:85},
  {key:'system.memory.usage_pct',label:'Memory Usage',unit:'%',warn:75,crit:90},
  {key:'app.http.error_rate_pct',label:'HTTP Error Rate',unit:'%',warn:5,crit:15},
  {key:'app.http.latency_ms',label:'P50 Latency',unit:'ms',warn:200,crit:500},
  {key:'app.http.requests_per_sec',label:'Req/sec',unit:'',warn:0,crit:0},
  {key:'app.db.pool_usage_pct',label:'DB Pool Usage',unit:'%',warn:60,crit:80},
];

function renderStatus(d){
  // Uptime
  document.getElementById('uptime').innerHTML=
    '<span id="status-dot"></span>Uptime: '+fmtUptime(d.uptime_secs)+
    ' · '+d.total_samples.toLocaleString()+' samples';

  // Stat cards
  const activeCount=d.active_alerts?d.active_alerts.length:0;
  const critCount=(d.active_alerts||[]).filter(a=>a.severity==='critical').length;
  document.getElementById('stats-row').innerHTML=`
    <div class="card">
      <h2>Total Samples</h2>
      <div class="stat-value blue">${d.total_samples.toLocaleString()}</div>
      <div class="stat-label">ingested</div>
    </div>
    <div class="card">
      <h2>Active Alerts</h2>
      <div class="stat-value ${activeCount>0?'red':'green'}">${activeCount}</div>
      <div class="stat-label">${critCount} critical</div>
    </div>
    <div class="card">
      <h2>Alert Rules</h2>
      <div class="stat-value purple">${d.alert_rules?d.alert_rules.length:0}</div>
      <div class="stat-label">configured</div>
    </div>
    <div class="card">
      <h2>Recent Events</h2>
      <div class="stat-value yellow">${d.recent_alerts?d.recent_alerts.length:0}</div>
      <div class="stat-label">last 20</div>
    </div>
  `;

  // Active alerts table
  const active=d.active_alerts||[];
  document.getElementById('active-count').textContent=active.length;
  document.getElementById('active-count').className='badge '+(active.length>0?'critical':'info');
  document.getElementById('active-tbody').innerHTML=active.length===0
    ?'<tr><td colspan="7" class="empty">✅ No active alerts</td></tr>'
    :active.map(a=>`<tr>
      <td><b>${a.rule_name}</b></td>
      <td style="color:var(--muted);font-size:12px">${a.metric_name}</td>
      <td><b>${typeof a.value==='number'?a.value.toFixed(2):a.value}</b></td>
      <td>${a.threshold}</td>
      <td>${severity(a.severity)}</td>
      <td>${fmtTime(a.fired_at)}</td>
      <td style="color:var(--muted)">${a.source}</td>
    </tr>`).join('');

  // History
  const hist=(d.recent_alerts||[]).slice().reverse();
  document.getElementById('history-tbody').innerHTML=hist.length===0
    ?'<tr><td colspan="4" class="empty">No recent alerts</td></tr>'
    :hist.slice(0,15).map(a=>`<tr>
      <td>${a.rule_name}</td>
      <td>${stateLabel(a.state)}</td>
      <td>${typeof a.value==='number'?a.value.toFixed(2):a.value}</td>
      <td style="color:var(--muted)">${fmtTime(a.fired_at)}</td>
    </tr>`).join('');

  // Key metrics grid
  const ms=d.metric_summary||{};
  document.getElementById('metrics-grid').innerHTML=KEY_METRICS.map(m=>{
    const w=ms[m.key];
    if(!w)return`<div style="padding:8px 0;border-bottom:1px solid var(--border);color:var(--muted)">${m.label}: <i>no data</i></div>`;
    const pct=m.crit>0?Math.min(w.last/m.crit*100,100):Math.min(w.last/Math.max(w.max,1)*100,100);
    const col=m.crit>0?barColor(w.last,m.warn,m.crit):'var(--blue)';
    return`<div style="padding:8px 0;border-bottom:1px solid var(--border)">
      <div style="display:flex;justify-content:space-between">
        <span style="color:var(--muted);font-size:12px">${m.label}</span>
        <span style="font-weight:600;color:${col}">${w.last.toFixed(1)}${m.unit}</span>
      </div>
      <div class="metric-bar"><div class="metric-bar-fill" style="width:${pct}%;background:${col}"></div></div>
      <div style="font-size:11px;color:var(--muted);margin-top:3px">avg ${w.avg.toFixed(1)} · min ${w.min.toFixed(1)} · max ${w.max.toFixed(1)}</div>
    </div>`;
  }).join('');

  // Rules table
  const rules=d.alert_rules||[];
  document.getElementById('rules-count').textContent=rules.length;
  document.getElementById('rules-tbody').innerHTML=rules.map(r=>`<tr>
    <td><b>${r.name}</b></td>
    <td style="color:var(--muted);font-size:12px">${r.metric_name}</td>
    <td>${r.condition} ${r.threshold}</td>
    <td>${r.for_duration>0?fmtDur(r.for_duration):'immediate'}</td>
    <td>${severity(r.severity)}</td>
  </tr>`).join('');
}

refresh();
setInterval(refresh,5000);
</script>
</body>
</html>`
