/* Service Callback & Rework Analyzer: talks to the local API on the same
   address. Every figure shown is computed by the server; this file only draws.
   All text goes in through textContent, never innerHTML. */
(function () {
  "use strict";
  var $ = function (id) { return document.getElementById(id); };
  var state = null, analysis = null, editing = null;

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined && text !== null) e.textContent = text;
    return e;
  }
  function add(parent) { for (var i = 1; i < arguments.length; i++) if (arguments[i]) parent.appendChild(arguments[i]); return parent; }
  function pct(tenths) { return Math.floor(tenths / 10) + "." + (tenths % 10) + "%"; }
  function plural(n, one, many) { return n + " " + (n === 1 ? one : many); }

  function flash(msg, level) {
    var f = $("flash");
    f.textContent = msg; f.dataset.level = level || ""; f.hidden = !msg;
    if (msg && level === "bad") f.scrollIntoView({ block: "nearest" });
  }

  function api(method, path, body, raw) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) {
      opts.body = raw ? body : JSON.stringify(body);
      opts.headers["Content-Type"] = raw ? "text/csv" : "application/json";
    }
    return fetch(path, opts).then(function (r) {
      return r.text().then(function (t) {
        var data = null;
        try { data = t ? JSON.parse(t) : null; } catch (e) { throw new Error("The tool answered something it should not (" + r.status + "). Is it still running?"); }
        if (!r.ok) throw new Error((data && data.error) || ("Request failed: " + r.status));
        return data;
      });
    }, function () { throw new Error("Could not reach the tool. Is it still running in its window?"); });
  }

  // ---------- tabs ----------
  var tabs = document.querySelectorAll("[data-tab]");
  function show(name) {
    tabs.forEach(function (b) { b.setAttribute("aria-pressed", b.dataset.tab === name ? "true" : "false"); });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.dataset.tab); }); });

  // ---------- loading ----------
  function asOfQuery() { var v = $("asof").value; return v ? "?asOf=" + encodeURIComponent(v) : ""; }

  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      $("asof").max = s.today;
      $("j-date").max = s.today;
      $("datafile").textContent = s.dataFile;
      $("columns").textContent = s.columns.join(",") + "\n";
      if (document.activeElement !== $("s-window")) $("s-window").value = s.settings.windowDays;
      if (document.activeElement !== $("s-min")) $("s-min").value = s.settings.minJobs;
      renderJobs();
      return api("GET", "api/analysis" + asOfQuery());
    }).then(function (a) {
      analysis = a;
      $("export").href = "api/links.csv" + asOfQuery();
      renderAll();
    }).catch(function (e) {
      analysis = null;
      flash(e.message, "bad");
      ["counts", "warnings", "dims", "pareto", "callback-list", "lookalikes"].forEach(function (id) { $(id).textContent = ""; });
      add($("counts"), el("p", "warn-box bad", "No analysis is shown: " + e.message));
    });
  }

  function renderAll() {
    var s = analysis.summary, set = analysis.settings;
    var wl = $("windowline"); wl.textContent = "";
    add(wl, document.createTextNode("Window "), el("strong", "", plural(s.windowDays, "day", "days")),
      document.createTextNode(" · as of "), el("strong", "", s.asOf));
    var banner = $("draft-banner");
    banner.hidden = set.confirmed;
    banner.textContent = set.confirmed ? "" : "The " + set.windowDays + "-day window is this tool's starting value, not your policy yet. Every figure below uses it. Set your own window under Settings.";
    renderCounts(s);
    renderWarnings();
    renderDims();
    renderPareto();
    renderCallbacks();
  }

  function count(n, label, lead) {
    var c = el("div", "c" + (lead ? " lead" : ""));
    return add(c, el("div", "n", n), el("div", "l", label));
  }

  function renderCounts(s) {
    var box = $("counts"); box.textContent = "";
    if (s.jobs === 0) {
      add(box, el("p", "empty", "No jobs yet. Add them one at a time under Add a job, or import a CSV under Jobs & import. Until then there is nothing to judge, and no rate is shown."));
      return;
    }
    add(box,
      count(s.closedJobs ? pct(s.rateTenths) : "none yet", s.closedJobs ? s.closedCalledBack + " of " + plural(s.closedJobs, "closed job", "closed jobs") + " came back" : "no job's window has closed yet, so no rate can be given", true),
      count(s.callbacks, "callbacks counted, all dates"),
      count(s.openJobs, "jobs still inside the window, left out of the rate" + (s.openCalledBack ? " (" + s.openCalledBack + " already back)" : "")),
      count(s.excluded, "repeat visits you marked unrelated"),
      count(s.unlinkable, "jobs that could not be linked"));
  }

  function warn(text, bad) { return el("p", "warn-box" + (bad ? " bad" : ""), text); }

  function renderWarnings() {
    var box = $("warnings"), s = analysis.summary; box.textContent = "";
    if (s.unlinkable) add(box, warn(plural(s.unlinkable, "job has", "jobs have") + " no asset ID and lack a customer or a model, so no callback on them can ever be found. They count as jobs that held. Add an asset ID, or the customer and model, under Jobs.", true));
    if (s.staleNotes.length) add(box, warn("These jobs carry a root cause or a \"not a callback\" mark but are not callbacks as the data stands now (the window or a date changed), so the note is ignored: " + s.staleNotes.join(", ") + "."));
    if (s.sameDay) add(box, warn(plural(s.sameDay, "repeat visit was", "repeat visits were") + " on the same day as the earlier one. Which came first was taken from the job numbers (JC-9 before JC-10)."));
    if (s.laterThanAsOf) add(box, warn(plural(s.laterThanAsOf, "job is", "jobs are") + " dated after " + s.asOf + " and left out."));
    var assets = analysis.assetLookAlikes.length + analysis.customerLookAlikes.length;
    if (assets) add(box, warn(plural(assets, "pair", "pairs") + " of asset IDs or customers differ by a character or two. If any are one appliance, its callbacks are missing. See Callbacks."));
  }

  function lookAlikeLine(list, what) {
    if (!list.length) return null;
    var p = el("p", "alike", "Look-alike " + what + ": ");
    p.appendChild(document.createTextNode(list.slice(0, 12).map(function (l) { return "\u201c" + l.a + "\u201d and \u201c" + l.b + "\u201d"; }).join("; ") +
      (list.length > 12 ? "; and " + (list.length - 12) + " more" : "") + ". If two are the same, correct the spelling under Jobs; until then they are counted apart."));
    return p;
  }

  function barRow(label, variants, fraction, figs, chips, cls, fillCls) {
    var row = el("div", "barrow" + (cls ? " " + cls : ""));
    var lbl = el("div", "lbl", label);
    if (variants && variants.length) add(lbl, el("span", "var", "also typed as: " + variants.join(", ")));
    var bar = el("div", "bar"), fill = el("span", "fill" + (fillCls ? " " + fillCls : ""));
    fill.style.width = Math.max(0, Math.min(100, fraction * 100)).toFixed(1) + "%"; // CSSOM, allowed by the CSP
    bar.appendChild(fill);
    bar.setAttribute("role", "presentation");
    var f = el("div", "figs");
    figs.forEach(function (x) { f.appendChild(x); });
    chips.forEach(function (c) { if (c) f.appendChild(c); });
    return add(row, lbl, bar, f);
  }

  function renderDims() {
    var box = $("dims"); box.textContent = "";
    if (!analysis.summary.jobs) return;
    var names = { "Technician": "By technician", "Product model": "By product model", "Fault code": "By fault code", "Spare part": "By spare part fitted" };
    analysis.dimensions.forEach(function (d) {
      var sec = add(el("div", "dim"), el("h3", "", names[d.name] || d.name));
      var bars = el("div", "bars");
      d.groups.forEach(function (g) {
        var figs = g.jobs ? [el("strong", "", pct(g.rateTenths)), document.createTextNode(" " + g.calledBack + " of " + g.jobs + " closed")]
          : [el("strong", "", "no rate"), document.createTextNode(" no closed jobs")];
        if (g.open) figs.push(document.createTextNode(" · " + g.open + " open" + (g.openCalledBack ? " (" + g.openCalledBack + " back)" : "")));
        figs.push(el("br"));
        bars.appendChild(barRow(g.label, g.variants, g.jobs ? g.rateTenths / 1000 : 0, figs,
          [g.tooFew ? el("span", "chip warn", "too few jobs to judge") : null, g.notRecorded ? el("span", "chip", "not recorded") : null],
          g.tooFew ? "few" : "", g.tooFew || g.notRecorded ? "muted" : ""));
      });
      add(sec, bars);
      if (analysis.summary.closedJobs) add(sec, el("p", "refline", "All jobs: " + pct(analysis.summary.rateTenths) + ". Groups with fewer than " + analysis.settings.minJobs + " closed jobs are listed last."));
      add(sec, lookAlikeLine(d.lookAlikes, d.name.toLowerCase() + " spellings"));
      box.appendChild(sec);
    });
  }

  function renderPareto() {
    var box = $("pareto"); box.textContent = "";
    var p = analysis.pareto;
    if (!p.length) {
      add(box, el("p", "empty", analysis.summary.jobs ? "No counted callbacks as of " + analysis.summary.asOf + " with a " + analysis.summary.windowDays + "-day window. That is a finding only if every job is in this tool and linked; check the unlinkable count under Callback rates." : "No jobs yet."));
      return;
    }
    var max = p[0].count, bars = el("div", "bars");
    p.forEach(function (c) {
      bars.appendChild(barRow(c.label, null, c.count / max,
        [el("strong", "", String(c.count)), document.createTextNode(" · " + pct(c.shareTenths) + " · running " + pct(c.cumTenths)), el("br")],
        [c.vitalFew ? el("span", "chip bad", "vital few") : null, c.notRecorded ? el("span", "chip warn", "cause not recorded") : null],
        "", c.notRecorded ? "muted" : (c.vitalFew ? "vital" : "")));
    });
    add(box, bars, el("p", "refline", plural(analysis.summary.callbacks, "counted callback", "counted callbacks") + " in all. Shares are rounded half up to a tenth of a per cent; the running share is worked from the running count, so it ends at exactly 100%."));
  }

  function jobById(id) {
    for (var i = 0; i < state.jobs.length; i++) if (state.jobs[i].id === id) return state.jobs[i];
    return null;
  }

  function causeList() {
    var dl = document.getElementById("cause-options") || document.body.appendChild(el("datalist"));
    dl.id = "cause-options"; dl.textContent = "";
    var seen = {};
    state.jobs.forEach(function (j) {
      var k = j.rootCause.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");
      if (j.rootCause && !seen[k]) { seen[k] = 1; var o = el("option"); o.value = j.rootCause; dl.appendChild(o); }
    });
  }

  function renderCallbacks() {
    causeList();
    var la = $("lookalikes"); la.textContent = "";
    add(la, lookAlikeLine(analysis.assetLookAlikes, "asset IDs"), lookAlikeLine(analysis.customerLookAlikes, "customers"));
    var box = $("callback-list"); box.textContent = "";
    var list = analysis.links.filter(function (l) { return l.callback; }).reverse();
    if (!list.length) {
      add(box, el("p", "empty", analysis.summary.jobs ? "No repair visit falls inside the window of an earlier visit as of " + analysis.summary.asOf + "." : "No jobs yet."));
      return;
    }
    list.forEach(function (l, i) {
      var j = jobById(l.jobId), p = jobById(l.priorId);
      if (!j || !p) return;
      var rec = el("div", "record " + (l.counted ? "counted" : "excluded"));
      add(rec, add(el("div", "head"), el("strong", "", j.jobNo + " · " + j.date),
        el("span", "", l.gapDays + " days after " + p.jobNo + " (" + p.date + ")"),
        el("span", "chip " + (l.counted ? "bad" : ""), l.counted ? "counted" : "marked unrelated"),
        el("span", "chip", l.basis === "asset" ? "same asset ID" : "same customer and model (an asset ID is missing)"),
        el("span", "chip" + (l.sameFault ? " warn" : ""), l.sameFault ? "same fault code" : "different or unrecorded fault"),
        l.sameDay ? el("span", "chip", "same day") : null));
      add(rec, el("p", "meta", "Charged to " + p.technician + "'s " + p.kind + " on " + p.date + (p.fault ? ", fault " + p.fault : "") + (p.parts.length ? ", parts " + p.parts.join("; ") : "") +
        ". Repeat visit by " + j.technician + (j.fault ? ", fault " + j.fault : "") + ". " + [j.asset && "Asset " + j.asset, j.customer && "Customer " + j.customer, j.model && "Model " + j.model].filter(Boolean).join(", ") + "."));
      if (!l.counted) add(rec, el("p", "meta", "Unrelated because: " + j.notCallbackReason));
      var acts = el("div", "acts");
      var rcF = el("div", "field"), rcId = "rc-" + i;
      var rcL = el("label", "", "Why the earlier repair did not hold"); rcL.htmlFor = rcId;
      var rc = el("input"); rc.type = "text"; rc.id = rcId; rc.value = j.rootCause; rc.setAttribute("list", "cause-options"); rc.placeholder = "Wrong diagnosis, faulty spare, workmanship…";
      add(rcF, rcL, add(el("div", "inp"), rc));
      var ncF = el("div", "field"), ncId = "nc-" + i;
      var ncL = el("label", "", "Unrelated? Give the reason"); ncL.htmlFor = ncId;
      var nc = el("input"); nc.type = "text"; nc.id = ncId; nc.value = j.notCallbackReason; nc.placeholder = "Leave empty if it is a callback";
      add(ncF, ncL, add(el("div", "inp"), nc));
      var save = el("button", "btn primary small", "Save " + j.jobNo); save.type = "button";
      save.addEventListener("click", function () {
        var next = Object.assign({}, j, { rootCause: rc.value, notCallback: nc.value.trim() !== "", notCallbackReason: nc.value });
        api("PUT", "api/job", next).then(function () { flash("Saved " + j.jobNo + ".", "ok"); return load(); }).catch(function (e) { flash(e.message, "bad"); });
      });
      add(acts, rcF, ncF, save);
      add(rec, acts);
      box.appendChild(rec);
    });
  }

  // ---------- jobs ----------
  function renderJobs() {
    var box = $("job-list"); box.textContent = "";
    var q = $("job-filter").value.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");
    var key = function (s) { return (s || "").toLowerCase().replace(/[^\p{L}\p{N}]/gu, ""); };
    var list = state.jobs.filter(function (j) { return !q || [j.jobNo, j.asset, j.customer, j.technician].some(function (f) { return key(f).indexOf(q) >= 0; }); });
    if (!state.jobs.length) { add(box, el("p", "empty", "No jobs yet.")); return; }
    if (!list.length) { add(box, el("p", "empty", "No job matches that.")); return; }
    var shown = list.slice(0, 200);
    shown.forEach(function (j) {
      var rec = el("div", "record");
      add(rec, add(el("div", "head"), el("strong", "", j.jobNo + " · " + j.date), el("span", "chip", j.kind), el("span", "", j.technician)));
      add(rec, el("p", "meta", [j.asset && "Asset " + j.asset, j.customer && "customer " + j.customer, j.model && "model " + j.model, j.fault && "fault " + j.fault, j.parts.length && "parts " + j.parts.join("; ")].filter(Boolean).join(" · ") || "No asset, customer or model recorded: this job cannot be linked."));
      add(rec, el("p", "meta", "Typed in " + j.recordedAt.replace("T", " ").slice(0, 16)));
      var acts = el("div", "acts");
      var ed = el("button", "btn ghost small", "Edit " + j.jobNo); ed.type = "button";
      ed.addEventListener("click", function () { startEdit(j); });
      var del = el("button", "btn ghost small", "Delete " + j.jobNo); del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete job " + j.jobNo + " of " + j.date + "? Callbacks linked to it will be re-linked or disappear.")) return;
        api("DELETE", "api/job?id=" + j.id).then(function () { flash("Deleted " + j.jobNo + ".", "ok"); return load(); }).catch(function (e) { flash(e.message, "bad"); });
      });
      add(rec, add(acts, ed, del));
      box.appendChild(rec);
    });
    if (list.length > shown.length) add(box, el("p", "empty", "Showing the newest 200 of " + list.length + ". Use Find to narrow it."));
  }
  $("job-filter").addEventListener("input", renderJobs);

  var fields = { jobNo: "j-no", date: "j-date", kind: "j-kind", technician: "j-tech", asset: "j-asset", customer: "j-customer", model: "j-model", fault: "j-fault" };
  function startEdit(j) {
    editing = j;
    Object.keys(fields).forEach(function (k) { $(fields[k]).value = j[k]; });
    $("j-parts").value = j.parts.join("; ");
    $("add-title").textContent = "Edit job " + j.jobNo;
    $("j-cancel").hidden = false;
    show("add");
  }
  function clearForm() {
    editing = null;
    $("job-form").reset();
    $("add-title").textContent = "Add a completed job";
    $("j-cancel").hidden = true;
  }
  $("j-cancel").addEventListener("click", clearForm);
  // take "today" at the moment of entry, not when the page was opened
  $("j-date").addEventListener("focus", function () { if (state) api("GET", "api/state").then(function (s) { state.today = s.today; $("j-date").max = s.today; $("asof").max = s.today; }).catch(function () {}); });

  $("job-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var j = editing ? Object.assign({}, editing) : { id: 0, rootCause: "", notCallback: false, notCallbackReason: "", recordedAt: "" };
    Object.keys(fields).forEach(function (k) { j[k] = $(fields[k]).value; });
    j.parts = $("j-parts").value.split(";");
    api("PUT", "api/job", j).then(function (saved) {
      flash((editing ? "Changed " : "Saved ") + saved.jobNo + ".", "ok");
      clearForm();
      return load();
    }).catch(function (e) { flash(e.message, "bad"); });
  });

  $("import-run").addEventListener("click", function () {
    var file = $("import-file").files[0], errs = $("import-errors");
    errs.hidden = true;
    if (!file) { flash("Choose a CSV file first.", "bad"); return; }
    file.text().then(function (text) {
      return api("POST", "api/jobs.csv", text, true);
    }).then(function (r) {
      flash("Imported " + plural(r.imported, "job", "jobs") + "; " + r.total + " on the register now.", "ok");
      $("import-file").value = "";
      return load();
    }).catch(function (e) {
      errs.textContent = e.message; errs.hidden = false;
      flash("Nothing was imported. The reasons are under the Import button.", "bad");
    });
  });

  $("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "api/settings", { windowDays: $("s-window").value, minJobs: $("s-min").value }).then(function (s) {
      flash("Saved: a " + s.windowDays + "-day window, " + s.minJobs + " closed jobs to judge a group.", "ok");
      return load();
    }).catch(function (e) { flash(e.message, "bad"); });
  });

  $("asof").addEventListener("change", function () { flash(""); load(); });
  $("print").addEventListener("click", function () { show("rates"); window.print(); });

  load();
})();
