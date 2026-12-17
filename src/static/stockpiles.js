// Stockpiles page: opens the New Stockpile and Add Item dialogs, switches
// the New Stockpile dialog between a station or structure and a whole
// system, switches the Add Item dialog between items and blueprint runs, and
// fills in counts, with a per-structure breakdown for system-wide
// stockpiles. Lists the containers at a station or structure for the New
// Stockpile dialog and Change Container.
(function () {
    const addItemTarget = document.getElementById("add-item-stockpile");
    const addItemStockpileId = document.getElementById("add-item-stockpile-id");
    const typeInput = document.getElementById("add-item-type");
    const typeLabel = document.getElementById("add-item-type-label");
    const quantityInput = document.getElementById("add-item-quantity");
    const quantityLabel = document.getElementById("add-item-quantity-label");
    const runsChoice = document.getElementById("kind-runs");

    function updateKind() {
        const runs = runsChoice.checked;
        typeLabel.textContent = runs ? "Blueprint" : "Item";
        typeInput.placeholder = runs
            ? "Type 3 or more letters of the blueprint name"
            : "Type 3 or more letters of the item name";
        quantityLabel.textContent = runs ? "Runs wanted" : "Quantity wanted";
    }

    // Blueprint Runs only suggests blueprints.
    typeInput.suggestParams = function () {
        return { kind: document.querySelector("input[name=kind]:checked").value };
    };

    document.querySelectorAll("input[name=kind]").forEach(function (radio) {
        radio.addEventListener("change", function () {
            typeInput.resetSuggestion();
            updateKind();
            typeInput.focus();
        });
    });

    // Fills a container select with the containers at the place, grouped as
    // the server lists them, keeping the selected one.
    function loadContainers(select, placeId) {
        const keep = select.value;
        const current = Array.from(select.options).find(function (o) { return o.value === keep; });
        const keepLabel = current ? current.textContent : "";
        select.replaceChildren(new Option("Whole station or structure", ""));
        if (!placeId) return Promise.resolve();
        return fetch("/stockpiles/containers?place_id=" + encodeURIComponent(placeId))
            .then(function (r) {
                if (!r.ok) throw new Error(r.status);
                return r.json();
            })
            .then(function (choices) {
                const groups = {};
                choices.forEach(function (choice) {
                    let group = groups[choice.group];
                    if (!group) {
                        group = document.createElement("optgroup");
                        group.label = choice.group;
                        groups[choice.group] = group;
                        select.appendChild(group);
                    }
                    group.appendChild(new Option(choice.label, choice.value));
                });
                if (keep && !choices.some(function (c) { return c.value === keep; })) {
                    // the current container isn't there any more
                    select.appendChild(new Option(keepLabel + " (not found)", keep));
                }
                select.value = keep;
            })
            .catch(function () {
                if (keep) select.appendChild(new Option(keepLabel, keep));
                select.value = keep;
            });
    }

    // New Stockpile: picking a station or structure lists its containers.
    const placeIdInput = document.getElementById("stockpile-structure-id");
    const containerSelect = document.getElementById("stockpile-container");
    placeIdInput.addEventListener("change", function () {
        containerSelect.value = "";
        containerSelect.disabled = !placeIdInput.value;
        loadContainers(containerSelect, placeIdInput.value);
    });

    // Change Container: list the containers the first time it's used.
    document.querySelectorAll(".container-form select").forEach(function (select) {
        let loaded = false;
        function load() {
            if (loaded) return;
            loaded = true;
            loadContainers(select, select.form.dataset.placeId);
        }
        select.addEventListener("focus", load);
        select.addEventListener("pointerdown", load);
    });

    // New Stockpile: only the picked scope's field is shown and sent.
    function updateScope() {
        const scope = document.querySelector("input[name=scope]:checked").value;
        document.querySelectorAll(".scope-fields").forEach(function (fields) {
            const shown = fields.dataset.scope === scope;
            fields.hidden = !shown;
            fields.querySelectorAll("input[data-suggest]").forEach(function (input) {
                input.disabled = !shown;
            });
        });
        containerSelect.disabled = scope !== "place" || !placeIdInput.value;
    }

    document.querySelectorAll("input[name=scope]").forEach(function (radio) {
        radio.addEventListener("change", function () {
            updateScope();
            const field = document.querySelector(".scope-fields:not([hidden]) input[data-suggest]");
            field.resetSuggestion();
            field.focus();
        });
    });

    // Generate From: the settings show once a stockpile is picked.
    const sourceSelect = document.getElementById("stockpile-source");
    const generationFields = document.querySelector(".generation-fields");
    function updateGeneration() {
        generationFields.hidden = !sourceSelect.value;
        generationFields.disabled = !sourceSelect.value;
    }
    sourceSelect.addEventListener("change", updateGeneration);

    // The New Stockpile dialog doubles as Edit Stockpile when opened by a
    // button with data-edit, filled in from the button's data.
    function setUpStockpileDialog(form, button) {
        const editing = button.hasAttribute("data-edit");
        const d = button.dataset;
        const editId = document.getElementById("stockpile-edit-id");
        form.action = editing ? form.dataset.editAction : form.dataset.createAction;
        document.getElementById("new-stockpile-title").textContent = editing ? "Edit Stockpile" : "New Stockpile";
        document.getElementById("new-stockpile-submit").textContent = editing ? "Save" : "Create Stockpile";
        editId.disabled = !editing;
        editId.value = editing ? d.stockpileId : "";
        Array.from(sourceSelect.options).forEach(function (option) {
            option.disabled = editing && option.value === d.stockpileId;
        });
        document.querySelectorAll(".cascade-field").forEach(function (field) {
            field.hidden = editing;
            field.querySelectorAll("input").forEach(function (input) { input.disabled = editing; });
        });
        if (editing) {
            document.getElementById("stockpile-name").value = d.name;
            document.getElementById(d.scope === "system" ? "scope-system" : "scope-place").checked = true;
            if (d.scope === "system") {
                document.getElementById("stockpile-system").value = d.systemName;
                document.getElementById("stockpile-system-id").value = d.systemId;
            } else {
                document.getElementById("stockpile-structure").value = d.placeName;
                placeIdInput.value = d.placeId;
                containerSelect.replaceChildren(new Option("Whole station or structure", ""));
                if (d.container) containerSelect.appendChild(new Option(d.containerLabel, d.container));
                containerSelect.value = d.container || "";
                loadContainers(containerSelect, d.placeId);
            }
            sourceSelect.value = d.sourceId || "";
            if (d.sourceId) {
                document.getElementById("stockpile-percent").value = d.percent;
                document.getElementById("stockpile-me-tech1").value = d.meTech1;
                document.getElementById("stockpile-me-tech2").value = d.meTech2;
                document.getElementById("stockpile-me-faction").value = d.meFaction;
                document.getElementById("stockpile-rig").value = d.rig;
            }
        }
        updateScope();
        updateGeneration();
    }

    document.querySelectorAll("[data-open-dialog]").forEach(function (button) {
        button.addEventListener("click", function () {
            const dialog = document.getElementById(button.dataset.openDialog);
            const form = dialog.querySelector("form");
            form.reset();
            dialog.querySelectorAll("input[data-suggest]").forEach(function (input) {
                input.resetSuggestion();
            });
            if (dialog.id === "add-item") {
                addItemTarget.textContent = button.dataset.stockpileName;
                addItemStockpileId.value = button.dataset.stockpileId;
                updateKind();
                const changing = Boolean(button.dataset.typeId);
                document.getElementById("add-item-title").textContent = changing ? button.textContent.trim() + " Item" : "Add Item";
                document.getElementById("add-item-submit").textContent = changing ? "Save" : "Add to Stockpile";
                if (button.dataset.typeId) {
                    // Override or Edit: change one item's amount
                    if (button.dataset.kind === runsChoice.value) {
                        runsChoice.checked = true;
                        updateKind();
                    }
                    typeInput.value = button.dataset.typeName;
                    document.getElementById("add-item-type-id").value = button.dataset.typeId;
                    quantityInput.value = button.dataset.quantity;
                }
            }
            if (dialog.id === "new-stockpile") setUpStockpileDialog(form, button);
            dialog.showModal();
            if (button.dataset.typeId) quantityInput.select();
        });
    });

    document.querySelectorAll("[data-close-dialog]").forEach(function (button) {
        button.addEventListener("click", function () {
            button.closest("dialog").close();
        });
    });

    function withUnit(cell, n, unitText) {
        cell.textContent = n.toLocaleString("en-US") + " ";
        const unit = document.createElement("span");
        unit.className = "unit";
        unit.textContent = unitText;
        cell.appendChild(unit);
    }

    // inProduction is how many running jobs will add, or null when not
    // known or not counted (blueprint runs).
    function showCount(cell, count, unitText, wanted, inProduction) {
        withUnit(cell, count, unitText);
        cell.dataset.sortValue = count;
        cell.classList.add(count >= wanted ? "stock-met" : "stock-short");
        const projected = inProduction ? (wanted > 0 ? (count + inProduction) / wanted : 1) : null;
        showProgress(cell, Math.max(wanted - count, 0), unitText, wanted > 0 ? count / wanted : 1, projected);
    }

    // Fills in an In Production cell: how many running jobs will make, a
    // dash when that isn't counted, with emptyTitle saying why. sources,
    // when given, say which jobs it comes from, most jobs first, and show
    // as the cell's tooltip.
    function showProduction(row, inProduction, emptyTitle, sources) {
        const cell = row.querySelector(".production-cell");
        if (!cell) return;
        if (inProduction === null) {
            const dash = document.createElement("span");
            dash.className = "muted";
            dash.textContent = "—";
            cell.replaceChildren(dash);
            cell.title = emptyTitle;
            cell.dataset.sortValue = -1;
            return;
        }
        withUnit(cell, inProduction, "units");
        cell.title = (sources || []).map(function (source) {
            return source.jobs.toLocaleString("en-US") + "x " + source.name + " (" +
                source.units.toLocaleString("en-US") + " units)";
        }).join("\n");
        cell.dataset.sortValue = inProduction;
        cell.classList.toggle("muted", inProduction === 0);
        cell.classList.toggle("in-production", inProduction > 0);
    }

    // 1234567890 -> "1.23b"
    function shortIsk(v) {
        const units = [[1e12, "t"], [1e9, "b"], [1e6, "m"], [1e3, "k"]];
        for (const [size, suffix] of units) {
            if (Math.abs(v) >= size) return (v / size).toFixed(2) + suffix;
        }
        return v.toFixed(2);
    }

    // Shows an ISK value, or a dash with emptyTitle when value is null.
    function showValue(cell, value, emptyTitle) {
        if (value === null) {
            const dash = document.createElement("span");
            dash.className = "muted";
            dash.textContent = "—";
            cell.replaceChildren(dash);
            cell.title = emptyTitle;
            cell.dataset.sortValue = -1; // below a value of 0
            return;
        }
        cell.textContent = shortIsk(value) + " ";
        const unit = document.createElement("span");
        unit.className = "unit";
        unit.textContent = "ISK";
        cell.appendChild(unit);
        cell.title = value.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + " ISK";
        cell.dataset.sortValue = value;
    }

    // Fills in the Stockpile Value and Missing Value cells at the Jita sell
    // price, or dashes when there's no price.
    function showValues(row, count, missing, price, emptyTitle) {
        const priced = typeof price === "number";
        showValue(row.querySelector(".stock-value"), priced ? count * price : null, emptyTitle);
        showValue(row.querySelector(".missing-value"), priced ? missing * price : null, emptyTitle);
    }

    // Shows a level bar in a Level cell: the bar stops at full, but the
    // percent shows any extra, e.g. 130%. projected, when above fraction, is
    // the level once the running jobs are delivered, drawn as a dashed fill
    // past the solid one.
    function showLevel(level, fraction, projected) {
        level.parentElement.dataset.sortValue = fraction;
        level.parentElement.dataset.projected = projected > fraction ? projected : fraction;
        const filled = Math.min(fraction, 1);
        const fill = level.querySelector(".level-fill");
        fill.style.width = (filled * 100) + "%";
        // red at empty, through amber, to green at full
        fill.style.backgroundColor = "hsl(" + Math.round(filled * 120) + ", 70%, 45%)";
        const ahead = level.querySelector(".level-projected");
        if (ahead && projected > fraction) {
            const willFill = Math.min(projected, 1);
            ahead.style.width = (willFill * 100) + "%";
            ahead.style.setProperty("--projected-color", "hsl(" + Math.round(willFill * 120) + ", 70%, 45%)");
            ahead.hidden = false;
            level.title = "Once the jobs in production are delivered: " + Math.floor(projected * 100) + "%";
        } else if (ahead) {
            ahead.hidden = true;
            level.removeAttribute("title");
        }
        level.querySelector(".level-percent").textContent = Math.floor(fraction * 100) + "%";
        level.hidden = false;
    }

    // Fills in a stockpile's total row: the summed Stockpile Value and
    // Missing Value of its priced items, and the average level of all its
    // items, with overstocked ones counting as full so they don't hide
    // shortages.
    function showTotals(table) {
        const total = table.querySelector("tfoot .stockpile-total");
        if (!total) return;
        let stock = 0, missing = 0, priced = 0, levels = 0, projected = 0, rows = 0;
        table.tBodies[0].querySelectorAll("tr").forEach(function (row) {
            const level = row.querySelector(".level-cell");
            if (!level || level.dataset.sortValue === undefined) return;
            rows++;
            levels += Math.min(Number(level.dataset.sortValue), 1);
            projected += Math.min(Number(level.dataset.projected), 1);
            const value = Number(row.querySelector(".stock-value").dataset.sortValue);
            if (value >= 0) {
                priced++;
                stock += value;
                missing += Number(row.querySelector(".missing-value").dataset.sortValue);
            }
        });
        if (rows === 0) {
            // nothing counted, e.g. the stockpile's container is gone
            total.querySelectorAll(".value-cell").forEach(function (c) { c.textContent = ""; });
            return;
        }
        showLevel(total.querySelector(".level"), levels / rows, projected / rows);
        const unpricedTitle = "None of these items have a Jita sell price";
        showValue(total.querySelector(".stock-value"), priced > 0 ? stock : null, unpricedTitle);
        showValue(total.querySelector(".missing-value"), priced > 0 ? missing : null, unpricedTitle);
    }

    // Fills in the Missing and Level cells next to an In Station cell.
    // fraction is how much of Wanted is in station; the bar stops at full,
    // but the percent shows any extra, e.g. 130%. projected is the fraction
    // once production is delivered, or null.
    function showProgress(cell, missing, unitText, fraction, projected) {
        const row = cell.closest("tr");
        const missingCell = row.querySelector(".missing-cell");
        withUnit(missingCell, missing, unitText);
        missingCell.dataset.sortValue = missing;
        missingCell.classList.toggle("stock-short", missing > 0);
        missingCell.classList.toggle("muted", missing === 0);

        showLevel(row.querySelector(".level"), fraction, projected);
    }

    // Adds a system-wide stockpile item's per-structure counts as rows under
    // it, hidden until its arrow is clicked. Each shows what's at one station
    // or structure, and for items, what that's worth.
    function addBreakdown(row, places, runs, price) {
        if (!places || places.length === 0) return;
        const columns = row.cells.length;
        row.breakdownRows = places.map(function (place) {
            const sub = document.createElement("tr");
            sub.className = "breakdown-row";
            sub.hidden = true;
            const name = document.createElement("td");
            name.colSpan = 3;
            name.className = "breakdown-place";
            name.textContent = place.name;
            const count = document.createElement("td");
            count.className = "num";
            if (runs) {
                if (place.runs.bpo) {
                    count.textContent = "BPO";
                    count.title = place.runs.runs > 0
                        ? "An original is here, plus " + place.runs.runs.toLocaleString("en-US") + " runs on copies"
                        : "An original is here";
                } else {
                    withUnit(count, place.runs.runs, "runs");
                }
            } else {
                withUnit(count, place.units, "units");
            }
            const blank = document.createElement("td");
            blank.colSpan = 3; // Missing, In Production and Level
            const value = document.createElement("td");
            value.className = "num";
            if (!runs && typeof price === "number") showValue(value, place.units * price, "");
            const rest = document.createElement("td");
            rest.colSpan = columns - 8;
            sub.append(name, count, blank, value, rest);
            return sub;
        });
        row.after(...row.breakdownRows);

        const toggle = document.createElement("button");
        toggle.type = "button";
        toggle.className = "breakdown-toggle";
        toggle.setAttribute("aria-expanded", "false");
        toggle.title = "Show how many are at each station and structure";
        toggle.setAttribute("aria-label", "Show each station and structure");
        toggle.addEventListener("click", function () {
            const open = toggle.getAttribute("aria-expanded") !== "true";
            toggle.setAttribute("aria-expanded", open ? "true" : "false");
            row.breakdownRows.forEach(function (sub) { sub.hidden = !open; });
        });
        row.cells[0].querySelector(".item-name").prepend(toggle);
    }

    // Fill in the In Station column from the assets saved by the hourly
    // refresh.
    const countCells = document.querySelectorAll("[data-count-key]");
    if (countCells.length > 0) {
        fetch("/stockpiles/counts")
            .then(function (r) {
                if (!r.ok) throw new Error(r.status);
                return r.json();
            })
            .then(function (data) {
                let anyRuns = false;
                const missing = new Set((data.missingContainers || []).map(String));
                countCells.forEach(function (cell) {
                    const wanted = Number(cell.dataset.wanted);
                    if (missing.has(cell.dataset.countKey.split("-")[0])) {
                        // the stockpile's container is gone, so nothing is counted
                        const notFound = document.createElement("span");
                        notFound.className = "muted";
                        notFound.title = "This stockpile's container isn't at the station or structure any more";
                        notFound.textContent = "Container not found";
                        cell.replaceChildren(notFound);
                        cell.dataset.sortValue = -1;
                        cell.closest("tr").querySelectorAll(".missing-cell, .production-cell, .value-cell").forEach(function (c) {
                            c.textContent = "";
                        });
                        return;
                    }
                    if (cell.hasAttribute("data-runs")) {
                        anyRuns = true;
                        const found = data.runs[cell.dataset.countKey] || { runs: 0, bpo: false };
                        addBreakdown(cell.closest("tr"), (data.places || {})[cell.dataset.countKey], true);
                        if (found.bpo) {
                            // an original makes as many runs as wanted
                            cell.textContent = "BPO";
                            cell.title = found.runs > 0
                                ? "An original is here, plus " + found.runs.toLocaleString("en-US") + " runs on copies"
                                : "An original is here";
                            cell.classList.add("stock-met");
                            // an original outranks any number of runs
                            cell.dataset.sortValue = Number.MAX_SAFE_INTEGER;
                            showProgress(cell, 0, "runs", 1, null);
                            showProduction(cell.closest("tr"), null, "Only items are counted in production");
                            showValues(cell.closest("tr"), 0, 0, null, "Blueprint runs aren't valued");
                            return;
                        }
                        showCount(cell, found.runs, "runs", wanted, null);
                        showProduction(cell.closest("tr"), null, "Only items are counted in production");
                        showValues(cell.closest("tr"), 0, 0, null, "Blueprint runs aren't valued");
                        return;
                    }
                    const count = data.counts[cell.dataset.countKey] || 0;
                    const typeId = cell.dataset.countKey.split("-")[1];
                    const inProduction = data.inProduction ? (data.inProduction[typeId] || 0) : null;
                    showCount(cell, count, "units", wanted, inProduction);
                    showProduction(cell.closest("tr"), inProduction,
                        "Couldn't work out what's in production right now. Reload in a minute to try again.",
                        (data.productionSources || {})[typeId]);
                    addBreakdown(cell.closest("tr"), (data.places || {})[cell.dataset.countKey], false,
                        (data.prices || {})[typeId]);
                    showValues(cell.closest("tr"), count, Math.max(wanted - count, 0), (data.prices || {})[typeId],
                        "No Jita sell price for this item");
                });
                document.querySelectorAll("table.sortable").forEach(showTotals);
                const notes = [];
                if (!data.characterAssets) notes.push("None of your characters' assets are saved yet, so they aren't counted. They're saved every hour once you've signed in with the Character assets permission.");
                if (!data.corpAssets) notes.push("None of your corporations' assets are saved, so only your characters' are counted. Corporation assets need the Corporation assets permission and the Director role.");
                if (anyRuns && !data.characterBlueprints) notes.push("None of your characters' blueprints are saved, so their runs aren't counted. Sign in again with the Character blueprints permission.");
                if (anyRuns && !data.corpBlueprints) notes.push("None of your corporations' blueprints are saved, so their runs aren't counted. That needs the Corporation blueprints permission and the Director role.");
                document.querySelectorAll(".count-note").forEach(function (note) {
                    note.textContent = notes.join(" ");
                    note.hidden = notes.length === 0;
                });
            })
            .catch(function () {
                countCells.forEach(function (cell) {
                    const unavailable = document.createElement("span");
                    unavailable.className = "muted";
                    unavailable.title = "Couldn't read your saved assets. Reload to try again.";
                    unavailable.textContent = "Unavailable";
                    cell.replaceChildren(unavailable);
                    cell.closest("tr").querySelectorAll(".missing-cell, .production-cell, .value-cell").forEach(function (c) {
                        c.textContent = "";
                    });
                });
                document.querySelectorAll("tfoot .value-cell").forEach(function (c) {
                    c.textContent = "";
                });
            });
    }

    // Click a column heading to sort that stockpile's table by it: ascending
    // first, then descending on the next click. Tables start sorted by item
    // name, which is how the server lists them. Rows still loading their
    // counts sort as if empty.
    const collator = new Intl.Collator("en", { numeric: true, sensitivity: "base" });

    function sortValue(row, column, type) {
        const cell = row.cells[column];
        const raw = cell.dataset.sortValue !== undefined ? cell.dataset.sortValue : cell.textContent.trim();
        return type === "number" ? (Number(raw) || 0) : raw;
    }

    document.querySelectorAll("table.sortable").forEach(function (table) {
        const headers = table.querySelectorAll("th[data-sort]");
        headers.forEach(function (th) {
            // a button inside the heading makes it reachable by keyboard
            const button = document.createElement("button");
            button.type = "button";
            button.className = "sort-button";
            button.append(...th.childNodes);
            th.appendChild(button);

            button.addEventListener("click", function () {
                const ascending = th.getAttribute("aria-sort") !== "ascending";
                headers.forEach(function (other) { other.removeAttribute("aria-sort"); });
                th.setAttribute("aria-sort", ascending ? "ascending" : "descending");

                const column = th.cellIndex;
                const type = th.dataset.sort;
                const body = table.tBodies[0];
                const rows = Array.from(body.rows).filter(function (row) {
                    return !row.querySelector("td.empty") && !row.classList.contains("breakdown-row");
                });
                rows.sort(function (a, b) {
                    const x = sortValue(a, column, type);
                    const y = sortValue(b, column, type);
                    let order = type === "number" ? x - y : collator.compare(x, y);
                    if (order === 0) {
                        // ties keep a steady order, by item name
                        order = collator.compare(sortValue(a, 0, "text"), sortValue(b, 0, "text"));
                        return order;
                    }
                    return ascending ? order : -order;
                });
                // each item's per-structure rows stay under it
                rows.forEach(function (row) { body.append(row, ...(row.breakdownRows || [])); });
            });
        });
    });
})();
