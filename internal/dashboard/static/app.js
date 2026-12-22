const el = id => document.getElementById(id);
const count = n => n.toLocaleString("en-US");
const green = "#59e4af";
const send = el("send");
let running = false;
let online = false;

Chart.defaults.color = "#969eac";
Chart.defaults.animation = false;
const traffic = new Chart(el("traffic"), {
  type: "line",
  data: { datasets: [{
    label: "Requests/s", data: [], borderColor: green, borderWidth: 2,
    backgroundColor: "#59e4af15", fill: true, tension: 0.22, pointRadius: 0,
  }] },
  options: {
    maintainAspectRatio: false,
    interaction: { intersect: false, mode: "index" },
    plugins: { legend: {display: false}, tooltip: {callbacks: {
      title: items => Math.abs(items[0].parsed.x) + "s ago"
    }} },
    scales: {
      x: { type: "linear", min: -60, max: 0, grid: {display: false},
        ticks: {stepSize: 10, callback: x => x ? x + "s" : "Now"} },
      y: { beginAtZero: true, suggestedMax: 5, grid: {color: "#282c32"},
        ticks: {maxTicksLimit: 6, precision: 0} }
    }
  }
});
const ring = new Chart(el("codes"), {
  type: "doughnut", data: {datasets: [{data: [], borderWidth: 0}]},
  options: {cutout: "82%", plugins: {legend: {display: false}, tooltip: {enabled: false}}}
});

function showCodes(codes) {
  const labels = Object.keys(codes);
  const colors = labels.map(code => code === "429" ? "#fbc56a" :
    code >= 500 ? "#ff8787" : code >= 400 ? "#b7a1ff" : code >= 300 ? "#75baff" : green);
  ring.data.labels = labels;
  ring.data.datasets[0].data = labels.length ? Object.values(codes) : [1];
  ring.data.datasets[0].backgroundColor = labels.length ? colors : ["#292d33"];
  ring.update();
  el("key").textContent = labels.length ? "" : "No responses yet";
  labels.forEach((code, i) => {
    const row = document.createElement("div");
    const label = document.createElement("span");
    const dot = document.createElement("i");
    dot.style.backgroundColor = colors[i];
    label.append(dot, code);
    row.append(label, count(codes[code]));
    el("key").append(row);
  });
}

function render(data) {
  const {Total, AverageMS, Hits, Misses, Nodes, Traffic, Codes} = data;
  const healthy = Nodes.filter(n => n.Healthy).length;
  const latest = Traffic.at(-1);
  el("rate").textContent = latest ? latest.RPS.toLocaleString("en-US", {maximumFractionDigits:1}) : "—";
  el("latency").textContent = Total ? AverageMS.toFixed(2) : "—";
  el("ratio").textContent = Hits + Misses ? (100 * Hits / (Hits + Misses)).toFixed(1) + "%" : "—";
  el("lookup").textContent = count(Hits) + " hits · " + count(Misses) + (Misses === 1 ? " miss" : " misses");
  el("healthy").textContent = healthy + " / " + Nodes.length;
  el("total").textContent = count(Total);
  traffic.data.datasets[0].data = Traffic.map(p => ({
    x: Math.round((p.Time - latest.Time) / 1000), y: +p.RPS.toFixed(2)
  }));
  traffic.update();
  showCodes(Codes);
  el("nodes").replaceChildren();
  for (const n of Nodes) {
    const row = el("nodes").insertRow();
    row.insertCell().textContent = n.Host;
    const health = row.insertCell();
    health.textContent = n.Healthy ? "Healthy" : "Down";
    health.className = n.Healthy ? "ok" : "bad";
    const circuit = row.insertCell();
    circuit.textContent = n.Circuit;
    if (n.Circuit !== "Closed") circuit.className = "bad";
  }
  el("subtitle").textContent = "Updated " + new Date().toLocaleTimeString() + " · Every 2 seconds";
}

async function poll() {
  try {
    const res = await fetch("/dashboard/stats", {signal: AbortSignal.timeout(4000)});
    if (!res.ok) throw Error(res.status);
    render(await res.json());
    online = true;
  } catch (err) {
    online = false;
    el("subtitle").textContent = "Data unavailable or stale. Retrying…";
    console.warn(err);
  }
  el("connection").textContent = online ? "Live" : "Disconnected";
  el("connection").className = online ? "ok" : "bad";
  send.disabled = running || !online;
  setTimeout(poll, 2000);
}

// One bounded demo from the browser. Only the bundled read-only paths are used.
send.onclick = async () => {
  running = true;
  send.disabled = true;
  el("result").textContent = "";
  const cached = "/api/v1/users?demo=" + Date.now();
  let successes = 0;
  for (let i = 0; i < 100; i++) {
    send.querySelector("span").textContent = "Sending " + (i + 1) + " / 100";
    try {
      const response = await fetch(i % 4 === 0 ? "/baseline" : cached, {signal: AbortSignal.timeout(3000)});
      await response.text();
      if (response.ok) successes++;
    } catch { break; }
    await new Promise(resolve => setTimeout(resolve, 90));
  }
  el("result").textContent = successes + " of 100 demo requests succeeded.";
  send.querySelector("span").textContent = "Send 100 requests";
  running = false;
  send.disabled = !online;
};
poll();
