// Industry Calculator page. The plan (what the user picked) lives here and
// is sent to /industry/calculate on every change; the server works it out
// and this renders the result. Settings and structure choices that aren't
// "this calculation only" are saved for the user as they change.
(function () {
    "use strict";

    const $ = (id) => document.getElementById(id);
    let state = null;          // from /industry/state
    let plan = newPlan();
    let result = null;
    let currentId = "";
    let calcTimer = null;
    let calcSeq = 0;
    let settingsTimer = null;
    const openSteps = new Set(); // intermediate steps the user opened
    let closedTop = false;

    function newPlan() {
        return {blueprintId: 0, runs: 1, buildLevels: -1, build: {}, me: {}, decryptor: {}, source: {},
            skills: {}, atSell: {}, noImport: {}, price: {}, export: false, facilities: {}};
    }

    // ---------- formatting ----------
    const iskFmt = new Intl.NumberFormat("en-US", {minimumFractionDigits: 2, maximumFractionDigits: 2});
    const intFmt = new Intl.NumberFormat("en-US", {maximumFractionDigits: 0});
    const qtyFmt = new Intl.NumberFormat("en-US", {maximumFractionDigits: 2});
    const pctFmt = new Intl.NumberFormat("en-US", {style: "percent", minimumFractionDigits: 2, maximumFractionDigits: 2});
    const isk = (n) => iskFmt.format(n || 0);
    const qty = (n) => Number.isInteger(n) ? intFmt.format(n) : qtyFmt.format(n);

    function el(tag, attrs, ...children) {
        const node = document.createElement(tag);
        for (const [k, v] of Object.entries(attrs || {})) {
            if (v === undefined || v === null || v === false) continue;
            if (k === "class") node.className = v;
            else if (k === "text") node.textContent = v;
            else if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
            else if (k in node && typeof v !== "string") node[k] = v;
            else node.setAttribute(k, v === true ? "" : v);
        }
        for (const c of children.flat()) {
            if (c === null || c === undefined || c === false) continue;
            node.append(c instanceof Node ? c : document.createTextNode(String(c)));
        }
        return node;
    }

    function icon(typeId, bp) {
        const variation = bp ? "&variation=bp" : "";
        return el("img", {class: "type-icon", src: "/image?category=types&id=" + typeId + "&size=32" + variation,
            alt: "", loading: "lazy", width: 24, height: 24});
    }

    async function request(url, body) {
        const opts = body === undefined ? {} : {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)};
        const res = await fetch(url, opts);
        if (!res.ok) throw new Error((await res.text()).trim() || res.statusText);
        return res.json();
    }

    function showMessage(text, bad) {
        const box = $("calc-messages");
        box.replaceChildren();
        if (text) box.append(el("p", {class: "notice " + (bad ? "notice-bad" : ""), text}));
    }

    // ---------- calculating ----------
    function recalc() {
        clearTimeout(calcTimer);
        calcTimer = setTimeout(runCalc, 250);
    }

    async function runCalc() {
        updateSaveButtons();
        if (!plan.blueprintId) {
            $("calc-result").hidden = true;
            renderStructures();
            return;
        }
        const seq = ++calcSeq;
        try {
            const r = await request("/industry/calculate", plan);
            if (seq !== calcSeq) return;
            result = r;
            render();
        } catch (e) {
            if (seq !== calcSeq) return;
            showMessage("Couldn't calculate: " + e.message, true);
        }
    }

    function render() {
        const r = result;
        $("calc-result").hidden = false;
        const box = $("calc-messages");
        box.replaceChildren();
        for (const w of r.warnings) box.append(el("p", {class: "notice", text: w}));
        $("result-title").replaceChildren(icon(r.productId), " ", r.product);
        if (!$("calc-blueprint").value) $("calc-blueprint").value = r.blueprint;
        renderTotals(r);
        renderBought(r);
        renderSteps(r);
        renderLeftovers(r);
        renderStructures();
    }

    function renderTotals(r) {
        const t = r.totals;
        const cell = (label, value, cls) => el("div", {class: "total " + (cls || "")}, el("span", {class: "muted", text: label}), el("strong", {text: value}));
        const profitClass = (n) => n >= 0 ? "good" : "bad";
        $("result-totals").replaceChildren(
            cell("Makes", qty(t.outputUnits) + " units"),
            cell("Materials", isk(t.materials)),
            cell("Import hauling", isk(t.hauling)),
            cell("Job costs", isk(t.jobCosts)),
            cell("Invention and copying jobs", isk(t.invention)),
            cell("Total cost", isk(t.totalCost), "strong"),
            cell("Cost per unit", isk(t.costPerUnit)),
            cell("Sells for" + (t.outputOverridden ? " (your price)" : " (Jita sell)"), isk(t.revenue)),
            cell("Sales tax", isk(t.salesTax)),
            cell("Broker's fee", isk(t.brokerFee)),
            cell("Export hauling", isk(t.exportHauling)),
            cell("Profit", isk(t.profit), profitClass(t.profit) + " strong"),
            cell("Margin", pctFmt.format(t.margin), profitClass(t.profit)),
            cell("Leftovers", isk(t.leftovers)),
            cell("Profit with leftovers", isk(t.profitWithLeftovers), profitClass(t.profitWithLeftovers)),
        );
        const price = $("output-price");
        if (document.activeElement !== price) price.value = t.outputOverridden ? t.outputPrice : "";
        price.placeholder = isk(t.outputOverridden ? 0 : t.outputPrice) + " Jita sell";
        $("output-export").checked = !!plan.export;
    }

    function priceInput(typeId, overridden, unitPrice) {
        const input = el("input", {type: "number", min: "0", step: "any", class: "price-input",
            value: overridden ? String(unitPrice) : "", placeholder: isk(unitPrice)});
        input.addEventListener("change", function () {
            const v = input.value.trim();
            if (v === "" || isNaN(Number(v)) || Number(v) < 0) delete plan.price[typeId];
            else plan.price[typeId] = Number(v);
            recalc();
        });
        return input;
    }

    function setBuild(typeId, build) {
        plan.build[typeId] = build;
        recalc();
    }

    function renderBought(r) {
        const body = $("bought-table").querySelector("tbody");
        body.replaceChildren();
        let cost = 0, hauling = 0, volume = 0;
        for (const b of r.bought) {
            cost += b.cost; hauling += b.hauling; volume += b.volume;
            const side = el("select", {class: "side-select", disabled: b.overridden},
                el("option", {value: "buy", text: "Jita buy"}), el("option", {value: "sell", text: "Jita sell"}));
            side.value = b.overridden ? (plan.atSell[b.typeId] ? "sell" : "buy") : b.side;
            side.addEventListener("change", function () {
                if (side.value === "sell") plan.atSell[b.typeId] = true; else delete plan.atSell[b.typeId];
                recalc();
            });
            const importBox = el("input", {type: "checkbox", checked: b.import});
            importBox.addEventListener("change", function () {
                if (importBox.checked) delete plan.noImport[b.typeId]; else plan.noImport[b.typeId] = true;
                recalc();
            });
            body.append(el("tr", {class: b.noPrice ? "no-price" : ""},
                el("td", {}, icon(b.typeId), " ", b.name, b.overridden ? el("span", {class: "badge", text: "your price"}) : null),
                el("td", {class: "num", text: qty(b.quantity)}),
                el("td", {}, side, (!b.overridden && b.side === "sell" && !plan.atSell[b.typeId]) ? el("span", {class: "muted small", text: " no buy orders"}) : null),
                el("td", {class: "num"}, priceInput(b.typeId, b.overridden, b.unitPrice)),
                el("td", {class: "num", text: isk(b.cost)}),
                el("td", {class: "num", text: qty(Math.round(b.volume * 100) / 100)}),
                el("td", {}, importBox),
                el("td", {class: "num", text: isk(b.hauling)}),
                el("td", {class: "row-action"}, b.buildable ? el("button", {type: "button", class: "btn btn-secondary btn-sm",
                    text: "Build", onclick: () => setBuild(b.typeId, true)}) : null),
            ));
        }
        if (!r.bought.length) body.append(el("tr", {}, el("td", {class: "empty", colspan: 9, text: "Nothing to buy."})));
        $("bought-table").querySelector("tfoot").replaceChildren(el("tr", {},
            el("th", {text: "Total"}), el("th"), el("th"), el("th"), el("th", {class: "num", text: isk(cost)}),
            el("th", {class: "num", text: qty(Math.round(volume * 100) / 100)}), el("th"),
            el("th", {class: "num", text: isk(hauling)}), el("th")));
    }

    function renderSteps(r) {
        const box = $("result-steps");
        box.replaceChildren(el("p", {class: "muted hint", text: "Steps, top first. Click a step to open it."}));
        for (const s of r.steps) {
            box.append(renderStep(s));
        }
    }

    function renderStep(s) {
        const meCell = s.meEditable
            ? (function () {
                const input = el("input", {type: "number", min: "0", max: "10", step: "1", value: String(s.me), class: "me-input"});
                input.addEventListener("change", function () {
                    const v = Math.round(Number(input.value));
                    if (!isNaN(v)) { plan.me[s.blueprintId] = Math.min(Math.max(v, 0), 10); recalc(); }
                });
                return input;
            })()
            : el("strong", {text: String(s.me)});
        const levelLabel = s.level === 0 ? "Top step" : "Level " + s.level;
        const head = el("div", {class: "step-head"},
            el("h3", {}, icon(s.typeId), " ", s.name, " ", el("span", {class: "badge", text: s.activity === "reaction" ? "Reaction" : "Manufacturing"})),
            el("span", {class: "muted", text: levelLabel + " · " + s.category + (s.facility ? " · " + s.facility : " · no structure")}));
        const facts = el("div", {class: "step-facts"},
            fact("Runs", qty(s.runs)),
            fact("Makes", qty(s.made) + (s.level ? " (needs " + qty(s.needed) + ")" : "")),
            s.level ? fact("Leftover", qty(s.leftover)) : null,
            s.activity === "reaction" ? null : el("div", {class: "fact"}, el("span", {class: "muted", text: "ME"}), meCell),
            fact("Structure and rigs", s.materialMultiplier < 1 ? "−" + pctFmt.format(1 - s.materialMultiplier) + " materials" : "no material bonus"),
            fact("Job cost", isk(s.job.total), jobTitle(s.job)),
        );
        if (s.level === 0) {
            const runs = el("input", {type: "number", min: "1", step: "1", value: String(plan.runs), class: "me-input"});
            runs.addEventListener("change", function () { setRuns(runs.value); });
            facts.firstChild.replaceChildren(el("span", {class: "muted", text: "Runs"}), runs);
        }
        const rows = s.inputs.map(function (i) {
            let action = null;
            if (i.buildable) {
                action = el("button", {type: "button", class: "btn btn-sm " + (i.built ? "btn-primary" : "btn-secondary"),
                    text: i.built ? "Build" : "Buy", title: i.built ? "Built in another step; click to buy it instead" : "Bought; click to build it",
                    onclick: () => setBuild(i.typeId, !i.built)});
            }
            return el("tr", {},
                el("td", {}, icon(i.typeId), " ", i.name),
                el("td", {class: "num", text: qty(i.quantity)}),
                el("td", {}, action || el("span", {class: "muted", text: "Buy"})),
                el("td", {class: "num", text: i.built ? "" : isk(i.unitPrice)}),
                el("td", {class: "num", text: i.built ? "built" : isk(i.cost)}));
        });
        const table = el("div", {class: "table-wrap"}, el("table", {},
            el("thead", {}, el("tr", {}, el("th", {text: "Input"}), el("th", {class: "num", text: "Quantity"}),
                el("th", {text: "Build or buy"}), el("th", {class: "num", text: "Price each"}), el("th", {class: "num", text: "Cost"}))),
            el("tbody", {}, rows)));
        const open = openSteps.has(s.typeId) || (s.level === 0 && !closedTop);
        const summary = el("summary", {}, head, facts);
        // typing in the step's own fields mustn't open or close it
        summary.addEventListener("click", function (e) {
            if (e.target.closest("input, select")) e.preventDefault();
        });
        summary.addEventListener("keyup", function (e) {
            if (e.target.closest("input, select")) e.preventDefault();
        });
        const details = el("details", {class: "card step", open}, summary,
            s.invention ? renderInvention(s) : null, table);
        details.addEventListener("toggle", function () {
            if (s.level === 0) closedTop = !details.open;
            else if (details.open) openSteps.add(s.typeId);
            else openSteps.delete(s.typeId);
        });
        return details;
    }

    function fact(label, value, title) {
        return el("div", {class: "fact", title: title || null}, el("span", {class: "muted", text: label}), el("strong", {text: value}));
    }

    function jobTitle(j) {
        return "Estimated item value " + isk(j.eiv) + "\nSystem index " + pctFmt.format(j.index) +
            (j.multiplier < 1 ? " × " + j.multiplier.toFixed(4) + " (structure)" : "") + ": " + isk(j.indexCost) +
            "\nFacility tax: " + isk(j.tax) + "\nSCC surcharge 4%: " + isk(j.scc);
    }

    function renderInvention(s) {
        const inv = s.invention;
        const bp = s.blueprintId;
        const source = el("select", {}, inv.sources.map((src) => el("option", {value: String(src.id),
            text: src.name + " (" + pctFmt.format(src.probability) + ", " + src.runs + " run" + (src.runs === 1 ? "" : "s") + ")"})));
        source.value = String(inv.sourceId);
        source.addEventListener("change", function () { plan.source[bp] = Number(source.value); recalc(); });
        const dec = el("select", {}, el("option", {value: "0", text: "No decryptor"}),
            state.decryptors.map((d) => el("option", {value: String(d.id),
                text: d.name + " (×" + d.probability + " chance, " + sign(d.runs) + " runs, " + sign(d.me) + " ME, " + sign(d.te) + " TE)"})));
        dec.value = String(inv.decryptorId || 0);
        dec.addEventListener("change", function () {
            if (dec.value === "0") delete plan.decryptor[bp]; else plan.decryptor[bp] = Number(dec.value);
            recalc();
        });
        const skill = function (key, label) {
            const input = el("input", {type: "number", min: "0", max: "5", step: "1", value: String(inv.skills[key]), class: "me-input"});
            input.addEventListener("change", function () {
                const s2 = Object.assign({}, inv.skills, plan.skills[bp] || {});
                s2[key] = Math.min(Math.max(Math.round(Number(input.value)) || 0, 0), 5);
                plan.skills[bp] = s2;
                recalc();
            });
            return el("label", {class: "skill"}, el("span", {class: "muted", text: label}), input);
        };
        const mats = inv.materials.map((m) => el("li", {}, icon(m.typeId), " ", qty(m.quantity), " × ", m.name, " ",
            el("span", {class: "muted", text: "= " + isk(m.cost)})));
        return el("div", {class: "invention"},
            el("h4", {text: inv.relic ? "Reverse engineering" : "Invention"}),
            el("div", {class: "calc-grid"},
                el("label", {}, el("span", {class: "muted", text: inv.relic ? "Relic" : "Invented from"}), source),
                el("label", {}, el("span", {class: "muted", text: "Decryptor"}), dec),
                el("div", {class: "skills"}, skill("encryption", "Encryption skill"), skill("science1", "Science skill 1"), skill("science2", "Science skill 2"))),
            el("div", {class: "step-facts"},
                fact("Chance", pctFmt.format(inv.chance)),
                fact("Runs per copy", qty(inv.runsPerCopy)),
                fact("Attempts needed", qty(Math.round(inv.attempts * 100) / 100)),
                inv.relic ? null : fact("Copying jobs", isk(inv.copy.total), jobTitle(inv.copy)),
                fact("Invention jobs", isk(inv.job.total), jobTitle(inv.job)),
                fact("Invention total", isk(inv.total)),
                fact("Structure", inv.facility || "none")),
            el("ul", {class: "invention-materials"}, mats));
    }

    const sign = (n) => (n > 0 ? "+" : "") + n;

    function renderLeftovers(r) {
        const body = $("leftovers-table").querySelector("tbody");
        body.replaceChildren(...r.leftovers.map((l) => el("tr", {},
            el("td", {}, icon(l.typeId), " ", l.name), el("td", {class: "num", text: qty(l.quantity)}),
            el("td", {class: "num", text: isk(l.price)}), el("td", {class: "num", text: isk(l.value)}))));
        if (!r.leftovers.length) body.append(el("tr", {}, el("td", {class: "empty", colspan: 4, text: "No leftovers."})));
        $("leftovers-table").querySelector("tfoot").replaceChildren(el("tr", {}, el("th", {text: "Total"}), el("th"), el("th"),
            el("th", {class: "num", text: isk(r.totals.leftovers)})));
    }

    // ---------- structures ----------
    const defaultRows = [
        {key: "manufacturing", label: "Manufacturing (default)"},
        {key: "reaction", label: "Reactions (default)"},
        {key: "invention", label: "Invention and copying"},
    ];

    function structureById(id) {
        return state.structures.find((s) => s.id === id);
    }

    function chosen(key) {
        if (plan.facilities[key] !== undefined) return {id: plan.facilities[key], calcOnly: true};
        return {id: (state.settings.facilities || {})[key] || 0, calcOnly: false};
    }

    function renderStructures() {
        const body = $("structures-table").querySelector("tbody");
        body.replaceChildren();
        const rows = defaultRows.slice();
        if (result) {
            for (const c of result.categories) {
                if (c.key !== "invention") rows.push({key: c.key, label: c.label});
            }
        }
        for (const row of rows) body.append(structureRow(row));
    }

    function structureRow(row) {
        const choice = chosen(row.key);
        const isDefault = !row.key.includes(":");
        const select = el("select", {class: "structure-select"},
            el("option", {value: "0", text: isDefault ? "None" : "Use the default"}),
            state.structures.map((s) => el("option", {value: String(s.id), text: s.name})));
        select.value = String(choice.id || 0);
        const only = el("input", {type: "checkbox", checked: choice.calcOnly, "aria-label": "This calculation only"});
        select.addEventListener("change", () => chooseStructure(row.key, Number(select.value), only.checked));
        only.addEventListener("change", () => chooseStructure(row.key, Number(select.value), only.checked));

        let id = choice.id;
        let inherited = false;
        if (!id && !isDefault) {
            const activity = row.key.split(":")[0];
            id = chosen(activity).id;
            inherited = true;
        }
        const s = id ? structureById(id) : null;
        const activity = row.key.split(":")[0];
        const indexActivity = activity === "invention" ? "invention" : activity;
        let rigsCell = el("td", {class: "muted", text: s ? "" : "–"});
        if (s) {
            rigsCell = el("td", {}, s.station ? el("span", {class: "muted", text: "NPC station"}) :
                (s.rigs.length ? s.rigs.map((r) => el("div", {class: "rig-name", text: r.name.replace(/^Standup /, "")})) : el("span", {class: "muted", text: "No rigs entered"})),
                s.rigSource === "personal" ? el("span", {class: "badge badge-warn", text: "Not actual rigs", title: "You changed these from what ESI shows; only you see them."}) : null,
                s.rigSource === "esi" ? el("span", {class: "badge", text: "From ESI"}) : null);
        }
        return el("tr", {class: inherited ? "inherited" : ""},
            el("td", {text: row.label}),
            el("td", {}, select, inherited && s ? el("div", {class: "muted small", text: "Default: " + s.name}) : null),
            el("td", {}, only),
            el("td", {}, s ? s.system + (s.band ? " (" + s.band + "-sec)" : "") : "–"),
            el("td", {class: "num", text: s && s.costIndex[indexActivity] !== undefined ? pctFmt.format(s.costIndex[indexActivity]) : "–"}),
            el("td", {class: "num", text: s ? s.tax + "%" : "–"}),
            rigsCell,
            el("td", {class: "row-action"}, s ? el("button", {type: "button", class: "btn btn-secondary btn-sm", text: "Rigs and tax",
                onclick: () => openRigs(s)}) : null));
    }

    // what a user setting was before this page last changed it, so ticking
    // "This calculation only" right after picking a structure doesn't
    // leave the pick saved for every calculation
    const settingBefore = {};

    function chooseStructure(key, id, calcOnly) {
        const facilities = state.settings.facilities = state.settings.facilities || {};
        if (calcOnly) {
            plan.facilities[key] = id;
            if (key in settingBefore) {
                if (settingBefore[key]) facilities[key] = settingBefore[key]; else delete facilities[key];
                delete settingBefore[key];
                saveSettings(true);
            }
        } else {
            delete plan.facilities[key];
            if (!(key in settingBefore)) settingBefore[key] = facilities[key] || 0;
            if (id) facilities[key] = id; else delete facilities[key];
            saveSettings(true);
        }
        renderStructures();
        recalc();
    }

    let rigsFor = null;

    function openRigs(s) {
        rigsFor = s;
        $("rigs-structure").textContent = s.name + " · " + (s.type || "") + " · " + s.system;
        const note = $("rigs-note");
        note.hidden = false;
        if (s.station) {
            note.textContent = "NPC stations have no rigs. Their facility tax is 0.25%.";
        } else if (s.rigSource === "esi" || s.rigSource === "personal") {
            note.textContent = "ESI shows this structure's actual rigs: " + (s.fittedRigs.map((r) => r.name).join(", ") || "none") +
                ". Changing them here only changes them for you, marked Not actual rigs.";
        } else {
            note.textContent = "ESI can't show this structure's rigs, so they're entered by hand and shared with everyone.";
        }
        const size = rigSize(s.type);
        const current = s.rigs.map((r) => r.id);
        const options = state.rigs.filter((r) => !size || !r.size || r.size === size || current.includes(r.id));
        document.querySelectorAll(".rig-select").forEach(function (select, i) {
            select.replaceChildren(el("option", {value: "0", text: "None"}),
                ...options.map((r) => el("option", {value: String(r.id), text: r.name})));
            select.value = String(s.rigs[i] ? s.rigs[i].id : 0);
            select.disabled = s.station;
        });
        $("rig-tax").value = String(s.tax);
        $("rigs-reset").style.display = s.rigSource === "personal" ? "" : "none";
        $("rigs-dialog").showModal();
    }

    function rigSize(type) {
        if (/Raitaru|Athanor/.test(type || "")) return "M";
        if (/Azbel|Tatara/.test(type || "")) return "L";
        if (/Sotiyo/.test(type || "")) return "XL";
        return "";
    }

    async function saveStructure(body) {
        try {
            const updated = await request("/industry/structure", body);
            const i = state.structures.findIndex((s) => s.id === updated.id);
            if (i >= 0) state.structures[i] = updated; else state.structures.push(updated);
            renderStructures();
            recalc();
        } catch (e) {
            showMessage("Couldn't save the structure: " + e.message, true);
        }
    }

    $("rigs-dialog").addEventListener("close", function () {
        const s = rigsFor;
        if ($("rigs-dialog").returnValue !== "save" || !s) return;
        const body = {id: s.id};
        const tax = Number($("rig-tax").value);
        if ($("rig-tax").value !== "" && !isNaN(tax) && tax !== s.tax) body.tax = tax;
        if (!s.station) {
            const rigs = [...document.querySelectorAll(".rig-select")].map((x) => Number(x.value)).filter((x) => x);
            const before = s.rigs.map((r) => r.id);
            if (rigs.join() !== before.join()) body.rigs = rigs;
        }
        if (body.tax !== undefined || body.rigs !== undefined) saveStructure(body);
    });
    $("rigs-reset").addEventListener("click", function () {
        $("rigs-dialog").close("cancel");
        if (rigsFor) saveStructure({id: rigsFor.id, resetRigs: true});
    });

    // ---------- settings ----------
    const settingInputs = {"set-hauling": "haulingRate", "set-export": "exportRate", "set-sales": "salesTax", "set-broker": "brokerFee"};

    function fillSettings() {
        for (const [id, key] of Object.entries(settingInputs)) $(id).value = String(state.settings[key] ?? 0);
    }

    function saveSettings(now) {
        clearTimeout(settingsTimer);
        settingsTimer = setTimeout(async function () {
            try {
                state.settings = await request("/industry/settings", state.settings);
                recalc();
            } catch (e) {
                showMessage("Couldn't save your settings: " + e.message, true);
            }
        }, now ? 0 : 400);
    }

    for (const [id, key] of Object.entries(settingInputs)) {
        $(id).addEventListener("change", function () {
            const v = Number($(id).value);
            state.settings[key] = isNaN(v) ? 0 : Math.max(v, 0);
            saveSettings();
        });
    }

    // ---------- the plan's own inputs ----------
    function setRuns(value) {
        const v = Math.round(Number(value));
        plan.runs = v >= 1 ? v : 1;
        $("calc-runs").value = String(plan.runs);
        recalc();
    }

    $("calc-runs").addEventListener("change", () => setRuns($("calc-runs").value));
    $("calc-levels").addEventListener("change", function () {
        plan.buildLevels = Number($("calc-levels").value);
        plan.build = {};
        recalc();
    });
    $("calc-blueprint-id").addEventListener("change", function () {
        const id = Number($("calc-blueprint-id").value);
        if (!id || id === plan.blueprintId) return;
        const keep = plan;
        plan = newPlan();
        plan.blueprintId = id;
        plan.runs = keep.runs;
        plan.buildLevels = keep.buildLevels;
        plan.facilities = keep.facilities;
        result = null;
        recalc();
    });
    $("output-price").addEventListener("change", function () {
        const v = $("output-price").value.trim();
        if (!result) return;
        if (v === "" || isNaN(Number(v)) || Number(v) < 0) delete plan.price[result.productId];
        else plan.price[result.productId] = Number(v);
        recalc();
    });
    $("output-price-reset").addEventListener("click", function () {
        if (result) delete plan.price[result.productId];
        $("output-price").value = "";
        recalc();
    });
    $("output-export").addEventListener("change", function () {
        plan.export = $("output-export").checked;
        recalc();
    });

    // ---------- saving ----------
    function fillSaved() {
        const select = $("calc-saved");
        select.replaceChildren(el("option", {value: "", text: "New calculation"}),
            ...state.calculations.map((c) => el("option", {value: String(c.id), text: c.name})));
        select.value = currentId;
    }

    function updateSaveButtons() {
        $("calc-save").disabled = !plan.blueprintId || !$("calc-name").value.trim();
        $("calc-delete").disabled = !currentId;
    }

    $("calc-name").addEventListener("input", updateSaveButtons);
    $("calc-save").addEventListener("click", async function () {
        const name = $("calc-name").value.trim();
        if (!name || !plan.blueprintId) return;
        const existing = state.calculations.find((c) => c.name === name);
        if (existing && String(existing.id) !== currentId && !confirm("Replace the saved calculation \"" + name + "\"?")) return;
        try {
            const saved = await request("/industry/save", {name, plan});
            state.calculations = saved.calculations;
            currentId = String(saved.id);
            fillSaved();
            updateSaveButtons();
            if (result) render();
            $("calc-messages").prepend(el("p", {class: "notice notice-good", text: "Saved \"" + name + "\"."}));
        } catch (e) {
            showMessage("Couldn't save: " + e.message, true);
        }
    });
    $("calc-delete").addEventListener("click", async function () {
        const c = state.calculations.find((x) => String(x.id) === currentId);
        if (!c || !confirm("Delete the saved calculation \"" + c.name + "\"?")) return;
        try {
            state.calculations = (await request("/industry/delete", {id: c.id})).calculations;
            currentId = "";
            fillSaved();
            updateSaveButtons();
        } catch (e) {
            showMessage("Couldn't delete: " + e.message, true);
        }
    });
    $("calc-saved").addEventListener("change", async function () {
        const id = $("calc-saved").value;
        if (!id) {
            currentId = "";
            plan = newPlan();
            result = null;
            $("calc-blueprint").value = "";
            $("calc-name").value = "";
            fillPlanInputs();
            recalc();
            return;
        }
        try {
            const loaded = await request("/industry/load?id=" + encodeURIComponent(id));
            currentId = String(loaded.id);
            plan = Object.assign(newPlan(), loaded.plan);
            for (const k of ["build", "me", "decryptor", "source", "skills", "atSell", "noImport", "price", "facilities"]) plan[k] = plan[k] || {};
            $("calc-name").value = loaded.name;
            $("calc-blueprint").value = "";
            fillPlanInputs();
            history.replaceState(null, "", "/industry?calc=" + currentId);
            recalc();
        } catch (e) {
            showMessage("Couldn't load it: " + e.message, true);
        }
    });

    function fillPlanInputs() {
        $("calc-runs").value = String(plan.runs || 1);
        $("calc-levels").value = String(plan.buildLevels);
        $("calc-blueprint-id").value = plan.blueprintId ? String(plan.blueprintId) : "";
        $("output-export").checked = !!plan.export;
        updateSaveButtons();
    }

    // ---------- start ----------
    (async function start() {
        try {
            state = await request("/industry/state");
        } catch (e) {
            showMessage("Couldn't load the calculator: " + e.message, true);
            return;
        }
        state.settings.facilities = state.settings.facilities || {};
        fillSettings();
        fillSaved();
        renderStructures();
        const wanted = new URLSearchParams(location.search).get("calc");
        if (wanted && state.calculations.some((c) => String(c.id) === wanted)) {
            $("calc-saved").value = wanted;
            $("calc-saved").dispatchEvent(new Event("change"));
        }
        updateSaveButtons();
    })();
})();
